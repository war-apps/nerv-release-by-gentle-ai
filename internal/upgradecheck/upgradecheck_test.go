package upgradecheck

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/deploy"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/infisical"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/proc"
)

// world fakes infisical (folders and exports), docker buildx, gh and the
// servers (whatever runs through ssh: the last argument is the command).
type world struct {
	folders  map[string]string // env -> folders JSON (missing = failure)
	secrets  map[string]string // env:path -> export JSON
	buildx   map[string]string // image:tag -> json .Image
	releases string            // gh release list JSON
	running  map[string]string // container -> label ("" = no such container)
	updates  []string          // update commands run
	cmds     []proc.Command
}

func (w *world) Run(_ context.Context, c proc.Command) (proc.Result, error) {
	w.cmds = append(w.cmds, c)
	arg := func(flag string) string { return c.Args[slices.Index(c.Args, flag)+1] }
	fail := func(msg string) (proc.Result, error) {
		return proc.Result{Stderr: []byte(msg)}, errors.New("exit status 1")
	}
	switch {
	case c.Name == "infisical" && c.Args[0] == "secrets":
		if out, ok := w.folders[arg("--env")]; ok {
			return proc.Result{Stdout: []byte(out)}, nil
		}
		return fail("error: environment not found")
	case c.Name == "infisical" && c.Args[0] == "export":
		if out, ok := w.secrets[arg("--env")+":"+arg("--path")]; ok {
			return proc.Result{Stdout: []byte(out)}, nil
		}
		return fail("error: folder not found")
	case c.Name == "docker":
		if out, ok := w.buildx[c.Args[3]]; ok {
			return proc.Result{Stdout: []byte(out)}, nil
		}
		return fail("not found")
	case c.Name == "gh":
		if w.releases == "" {
			return fail("not found")
		}
		return proc.Result{Stdout: []byte(w.releases)}, nil
	}
	remote := c.Args[len(c.Args)-1]
	switch {
	case strings.HasPrefix(remote, "cd "):
		w.updates = append(w.updates, remote)
		for name := range w.running {
			if strings.Contains(remote, "'"+name+"'") {
				w.running[name] = "1.4.0"
			}
		}
		return proc.Result{}, nil
	case strings.HasPrefix(remote, "docker ps"):
		return proc.Result{Stdout: []byte("Up 1 minute (healthy)\n")}, nil
	case strings.HasPrefix(remote, "docker inspect"):
		for name, label := range w.running {
			if strings.HasSuffix(remote, "'"+name+"'") {
				if label == "" {
					return fail("Error: No such object: " + name)
				}
				return proc.Result{Stdout: []byte(label + "\n")}, nil
			}
		}
		return fail("Error: No such object")
	}
	return proc.Result{}, nil
}

const server01 = `[{"key":"DOCKER_SSH_HOST","value":"10.0.0.1"},{"key":"DOCKER_SSH_USER","value":"deploy"},{"key":"DOCKER_SSH_PASS","value":"s3cr3t"},` +
	`{"key":"DOCKER_COMPOSE_PATH","value":"/srv/apps"},{"key":"DOCKER_COMPOSE_SCRIPT","value":"./manage.sh"}]`

func app(name, variant, version string, extra ...string) string {
	kv := []string{
		`{"key":"DOCKER_CONTAINER_NAME","value":"` + name + `"}`,
		`{"key":"DOCKER_CONTAINER_VARIANT","value":"` + variant + `"}`,
		`{"key":"DOCKER_IMAGE","value":"ghcr.io/acme/` + name + `"}`,
		`{"key":"DOCKER_IMAGE_VERSION","value":"` + version + `"}`,
		`{"key":"DOCKER_DEPLOY_HOST","value":"srv_01"}`,
	}
	return "[" + strings.Join(append(kv, extra...), ",") + "]"
}

// worldSource is the source provider over the fake world: the
// release-infisical reader and folder listing run against its infisical
// answers.
type worldSource struct{ w *world }

func (s worldSource) ListApps(ctx context.Context, env string) ([]string, error) {
	return infisical.ListApps(ctx, s.w, "p-1", "", nil, env)
}

func (s worldSource) ReadApp(ctx context.Context, env, app string) (deploy.Data, error) {
	return infisical.Reader{Proc: s.w, ProjectID: "p-1", AppPath: "/" + app, RequireServer: true}.Read(ctx, env)
}

func settings(w *world) Settings {
	return Settings{
		Provider:     worldSource{w},
		Source:       SourceInfisical,
		Environments: []string{"development", "staging", "production-green"},
		Conn: deploy.Connection{
			SSH:    deploy.SSH{Auth: "password", KnownHosts: "/kh", Port: 22, ConnectTimeout: 10 * time.Second, GOOS: "linux"},
			Verify: deploy.Verify{Healthy: true, VersionLabel: "org.opencontainers.image.version", Timeout: time.Minute},
		},
	}
}

func deps(w *world) Deps {
	return Deps{Proc: w, Sleep: func(context.Context, time.Duration) error { return nil }}
}

func newWorld() *world {
	return &world{
		folders: map[string]string{
			"development": `[{"folderName":"api"},{"folderName":"_servers"},{"folderName":"web"},{"folderName":"nohost"}]`,
			"staging":     `[{"folderName":"api"}]`,
		},
		secrets: map[string]string{
			"development:/api":             app("api", "alpha", "alpha"),
			"development:/web":             app("web", "alpha", "1.2.0", `{"key":"DOCKER_DEPLOY_ENABLED","value":"false"}`),
			"development:/nohost":          `[{"key":"DOCKER_CONTAINER_NAME","value":"nohost"},{"key":"DOCKER_CONTAINER_VARIANT","value":"alpha"}]`,
			"development:/_servers/srv_01": server01,
			"staging:/api":                 app("api", "beta", "1.4.0"),
			"staging:/_servers/srv_01":     server01,
		},
		buildx: map[string]string{
			"ghcr.io/acme/api:alpha": `{"config":{"Labels":{"org.opencontainers.image.version":"v1.5.0-alpha.2"}}}`,
		},
		running: map[string]string{"api-alpha": "1.5.0-alpha.2", "api-beta": ""},
	}
}

func TestCheck_ReportsEveryInstanceAndSkip(t *testing.T) {
	w := newWorld()
	rep, err := Check(context.Background(), deps(w), settings(w))
	if err != nil {
		t.Fatal(err)
	}
	type key struct{ env, container, status, target, running string }
	var got []key
	for _, r := range rep.Rows {
		got = append(got, key{r.Environment, r.Container, r.Status, r.Target, r.Running})
	}
	want := []key{
		{"staging", "api-beta", StatusMissing, "1.4.0", ""},
		{"development", "api-alpha", StatusUpToDate, "1.5.0-alpha.2", "1.5.0-alpha.2"},
		{"development", "web-alpha", StatusDisabled, "", ""},
	}
	if !slices.Equal(got, want) {
		t.Errorf("rows\n got %v\nwant %v", got, want)
	}
	reasons := map[string]string{}
	for _, s := range rep.Skipped {
		reasons[s.Environment+"/"+s.App] = s.Reason
	}
	if !strings.Contains(reasons["development/nohost"], "DOCKER_DEPLOY_HOST") {
		t.Errorf("nohost skip reason %q", reasons["development/nohost"])
	}
	if !strings.Contains(reasons["production-green/"], "environment not found") {
		t.Errorf("production-green skip %v", rep.Skipped)
	}
	for _, c := range w.cmds {
		if c.Name == "infisical" && slices.Contains(c.Args, "/_servers") && c.Args[0] == "export" {
			t.Error("_servers was read as an app")
		}
	}
	if strings.Contains(rep.Text(), "s3cr3t") {
		t.Error("the password is in the report")
	}
}

func TestCheck_UpdateAvailableAndErrors(t *testing.T) {
	w := newWorld()
	w.running["api-alpha"] = "1.5.0-alpha.1"
	w.running["api-beta"] = "1.3.0"
	rep, _ := Check(context.Background(), deps(w), settings(w))
	statuses := map[string]string{}
	for _, r := range rep.Rows {
		statuses[r.Environment+"/"+r.Container] = r.Status
	}
	if statuses["development/api-alpha"] != StatusUpdate || statuses["staging/api-beta"] != StatusUpdate {
		t.Errorf("statuses %v", statuses)
	}

	w = newWorld()
	delete(w.buildx, "ghcr.io/acme/api:alpha")
	rep, _ = Check(context.Background(), deps(w), settings(w))
	for _, r := range rep.Rows {
		if r.Container == "api-alpha" && (r.Status != StatusError || r.Reason == "") {
			t.Errorf("unresolvable rolling tag: %+v", r)
		}
	}
}

func TestCheck_OnlyTheNamedEnvironments(t *testing.T) {
	w := newWorld()
	s := settings(w)
	s.Environments = []string{"staging"}
	rep, _ := Check(context.Background(), deps(w), s)
	if len(rep.Rows) != 1 || rep.Rows[0].Environment != "staging" {
		t.Errorf("rows %+v", rep.Rows)
	}
}

func TestResolveTarget(t *testing.T) {
	w := newWorld()
	ctx := context.Background()
	for declared, want := range map[string]string{"v1.4.0": "1.4.0", "1.4.0-rc.1": "1.4.0-rc.1"} {
		if got, err := ResolveTarget(ctx, w, nil, "ghcr.io/acme/api", declared, "org.opencontainers.image.version"); err != nil || got != want {
			t.Errorf("%s: %q, %v", declared, got, err)
		}
	}
	if got, err := ResolveTarget(ctx, w, nil, "ghcr.io/acme/api", "alpha", "org.opencontainers.image.version"); err != nil || got != "1.5.0-alpha.2" {
		t.Errorf("buildx: %q, %v", got, err)
	}
	w.releases = `[{"tagName":"v2.0.0-rc.1","isPrerelease":true,"isLatest":false},{"tagName":"v1.9.0-alpha.3","isPrerelease":true,"isLatest":false},{"tagName":"v1.8.0","isPrerelease":false,"isLatest":true}]`
	for declared, want := range map[string]string{"latest": "1.8.0", "beta": "2.0.0-rc.1", "alpha": "1.9.0-alpha.3", "nightly": "1.8.0"} {
		got, err := ResolveTarget(ctx, w, nil, "ghcr.io/acme/web", declared, "org.opencontainers.image.version")
		if err != nil || got != want {
			t.Errorf("gh %s: %q, %v; want %s", declared, got, err, want)
		}
	}
	if c := w.cmds[len(w.cmds)-1]; c.Name != "gh" || !slices.Contains(c.Args, "acme/web") {
		t.Errorf("gh lookup %v", c)
	}
	if _, err := ResolveTarget(ctx, w, nil, "ghcr.io/acme/web", "", "l"); err == nil {
		t.Error("no DOCKER_IMAGE_VERSION resolved")
	}
}

func TestPlan_ShowsTheExactCommandAndBlueGreenWarning(t *testing.T) {
	w := newWorld()
	w.secrets["staging:/api"] = app("api", "blue", "1.4.0", `{"key":"DOCKER_DEPLOY_STRATEGY","value":"blue-green"}`)
	w.running["api-blue"] = "1.3.0"
	p, err := MakePlan(context.Background(), deps(w), settings(w), "staging", "api")
	if err != nil {
		t.Fatal(err)
	}
	if p.Command != "cd '/srv/apps' && './manage.sh' pull --container 'api-blue' && './manage.sh' up --container 'api-blue'" ||
		p.Where != "deploy@10.0.0.1" || p.Target != "1.4.0" || p.Running != "1.3.0" || p.Warning == "" {
		t.Errorf("plan %+v", p)
	}
	if len(w.updates) != 0 {
		t.Error("the plan ran the update")
	}
}

func TestApply_UpdatesAndVerifiesTheTarget(t *testing.T) {
	w := newWorld()
	w.running["api-beta"] = "1.3.0"
	res, err := Apply(context.Background(), deps(w), settings(w), "staging", "api")
	if err != nil || res.Status != deploy.StatusDeployed || res.Running != "1.4.0" || len(w.updates) != 1 {
		t.Fatalf("result %+v, err %v, updates %v", res, err, w.updates)
	}
}

func TestApply_RefusesADisabledInstance(t *testing.T) {
	w := newWorld()
	if _, err := Apply(context.Background(), deps(w), settings(w), "development", "web"); err == nil || !strings.Contains(err.Error(), "DOCKER_DEPLOY_ENABLED") {
		t.Errorf("err %v", err)
	}
	if len(w.updates) != 0 {
		t.Error("a disabled instance was updated")
	}
}

// local-deploy-config S4: with source config the query reads the global
// inventory (no infisical, no project id) and, with no environments
// configured, walks every environment it holds.
func TestCheck_SourceConfigReadsTheInventory(t *testing.T) {
	inv, err := deploy.ParseInventory([]byte("deploy:\n  servers:\n    srv_01:\n      host: 10.0.0.1\n      user: deploy\n      password_env: SRV_PASS\n" +
		"      compose_path: /srv/apps\n      compose_script: ./manage.sh\n  instances:\n    staging:\n      api:\n        server: srv_01\n" +
		"        container: api\n        variant: beta\n        version: 1.4.0\n    qa:\n      web:\n        server: srv_01\n        container: web\n" +
		"        variant: qa\n        version: 2.0.0\n"))
	if err != nil {
		t.Fatal(err)
	}
	w := newWorld()
	w.running["api-beta"] = "1.3.0"
	w.running["web-qa"] = "2.0.0"
	s := settings(w)
	s.Provider, s.Environments, s.Source, s.Inventory = nil, nil, SourceConfig, inv
	s.Env = []string{"SRV_PASS=s3cr3t"}
	rep, err := Check(context.Background(), deps(w), s)
	if err != nil {
		t.Fatal(err)
	}
	type key struct{ env, container, status string }
	var got []key
	for _, r := range rep.Rows {
		got = append(got, key{r.Environment, r.Container, r.Status})
	}
	if want := []key{{"staging", "api-beta", StatusUpdate}, {"qa", "web-qa", StatusUpToDate}}; !slices.Equal(got, want) {
		t.Errorf("rows %v, want %v (skipped %v)", got, want, rep.Skipped)
	}
	for _, c := range w.cmds {
		if c.Name == "infisical" {
			t.Errorf("source config ran infisical: %q", c.Args)
		}
	}
	p, err := MakePlan(context.Background(), deps(w), s, "staging", "api")
	if err != nil || p.Where != "deploy@10.0.0.1" {
		t.Errorf("plan %+v, %v", p, err)
	}
}

// The source provider's own refusal reaches the report verbatim, as the
// environment's skip reason.
func TestCheckInfisicalProviderError(t *testing.T) {
	w := newWorld()
	s := settings(w)
	s.Environments = []string{"staging"}
	s.Provider = failingSource{errors.New("reading deploy data from source infisical: listing Infisical staging: no access")}
	rep, err := Check(context.Background(), deps(w), s)
	if err != nil || len(rep.Skipped) != 1 || rep.Skipped[0].Reason != "reading deploy data from source infisical: listing Infisical staging: no access" {
		t.Errorf("report %+v, err %v", rep, err)
	}
}

func TestCheckInfisicalNeedsAProvider(t *testing.T) {
	w := newWorld()
	s := settings(w)
	s.Provider = nil
	if _, err := Check(context.Background(), deps(w), s); err == nil || !strings.Contains(err.Error(), "nerv-release install --with-provider infisical") {
		t.Errorf("err %v", err)
	}
}

type failingSource struct{ err error }

func (f failingSource) ListApps(context.Context, string) ([]string, error) { return nil, f.err }
func (f failingSource) ReadApp(context.Context, string, string) (deploy.Data, error) {
	return nil, f.err
}

// With source infisical and no environments configured, upgrade-check
// walks production, staging, development, prod and dev, in that order.
func TestCheck_InfisicalWalksTheDefaultEnvironments(t *testing.T) {
	w := newWorld()
	s := settings(w)
	s.Environments = nil
	if _, err := Check(context.Background(), deps(w), s); err != nil {
		t.Fatal(err)
	}
	var envs []string
	for _, c := range w.cmds {
		if c.Name == "infisical" && c.Args[0] == "secrets" {
			envs = append(envs, c.Args[slices.Index(c.Args, "--env")+1])
		}
	}
	if want := []string{"production", "staging", "development", "prod", "dev"}; !slices.Equal(envs, want) {
		t.Errorf("environments walked = %q, want %q", envs, want)
	}
}
