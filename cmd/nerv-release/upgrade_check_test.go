package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/war-apps/nerv-kit-by-gentle-ai/aiworkflow"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/proc"
)

// testSelfExe is the nerv-release executable the tests name: serversProc
// runs its source-provider commands in process.
const testSelfExe = "nerv-release-test"

// serversProc fakes infisical and one server for upgrade-check; a
// `nerv-release provider ...` command (the source provider) runs in
// process with the same fakes.
type serversProc struct {
	cmds []proc.Command
	home string
}

func (p *serversProc) Run(_ context.Context, c proc.Command) (proc.Result, error) {
	if c.Name == testSelfExe {
		var out, errOut bytes.Buffer
		code := run(c.Args, &out, &errOut, options{Home: p.home, DeployProc: p, Stdin: bytes.NewReader(c.Stdin)})
		if code != 0 {
			return proc.Result{Stdout: out.Bytes(), Stderr: errOut.Bytes()}, errors.New("exit status 1")
		}
		return proc.Result{Stdout: out.Bytes(), Stderr: errOut.Bytes()}, nil
	}
	p.cmds = append(p.cmds, c)
	at := func(flag string) string { return c.Args[slices.Index(c.Args, flag)+1] }
	switch {
	case c.Name == "infisical" && c.Args[0] == "secrets":
		return proc.Result{Stdout: []byte(`[{"folderName":"api"},{"folderName":"_servers"}]`)}, nil
	case c.Name == "infisical" && at("--path") == "/api":
		return proc.Result{Stdout: []byte(`[{"key":"DOCKER_CONTAINER_NAME","value":"api"},{"key":"DOCKER_CONTAINER_VARIANT","value":"beta"},` +
			`{"key":"DOCKER_IMAGE_VERSION","value":"1.4.0"},{"key":"DOCKER_DEPLOY_HOST","value":"srv_01"}]`)}, nil
	case c.Name == "infisical" && at("--path") == "/_servers/srv_01":
		return proc.Result{Stdout: []byte(`[{"key":"DOCKER_SSH_HOST","value":"10.0.0.1"},{"key":"DOCKER_SSH_USER","value":"deploy"},` +
			`{"key":"DOCKER_COMPOSE_PATH","value":"/srv/apps"},{"key":"DOCKER_COMPOSE_SCRIPT","value":"./manage.sh"}]`)}, nil
	case c.Name == "ssh":
		return proc.Result{Stdout: []byte("1.3.0\n")}, nil
	}
	return proc.Result{}, errors.New("unexpected command " + c.Name)
}

func upgradeCheckOptions(t *testing.T, global string) (options, *serversProc) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("APPDATA", filepath.Join(home, "AppData"))
	if global != "" {
		path := aiworkflow.UserConfigPath(home, runtime.GOOS, "release")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(global), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p := &serversProc{home: home}
	return options{Home: home, DeployProc: p, SelfExe: testSelfExe}, p
}

const keyAuthGlobal = "deploy:\n  providers:\n    infisical:\n      project_id: p-1\n    ssh-compose:\n      upgrade_source: infisical\n      ssh_auth: key\n      ssh_key_file: /k\n" +
	"      upgrade_environments: staging\n"

func TestUpgradeCheck_ReportsFromTheGlobalSettings(t *testing.T) {
	opts, p := upgradeCheckOptions(t, keyAuthGlobal)
	var stdout, stderr bytes.Buffer
	code := run([]string{"upgrade-check", "--json"}, &stdout, &stderr, opts)
	if code != 0 {
		t.Fatalf("exit %d, stderr %s", code, stderr.String())
	}
	var rep struct {
		Rows []struct{ Environment, Container, Status, Target, Running string }
	}
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("stdout %q: %v", stdout.String(), err)
	}
	if len(rep.Rows) != 1 || rep.Rows[0].Container != "api-beta" || rep.Rows[0].Status != "update" || rep.Rows[0].Target != "1.4.0" || rep.Rows[0].Running != "1.3.0" {
		t.Errorf("rows %+v", rep.Rows)
	}
	for _, c := range p.cmds {
		if c.Name == "infisical" && slices.Contains(c.Args, "--env") && c.Args[slices.Index(c.Args, "--env")+1] != "staging" {
			t.Errorf("walked another environment: %q", c.Args)
		}
	}
}

func TestUpgradeCheck_EnvFlagOverridesTheConfiguredEnvironments(t *testing.T) {
	opts, p := upgradeCheckOptions(t, keyAuthGlobal)
	var stdout, stderr bytes.Buffer
	run([]string{"upgrade-check", "--env", "development", "--json"}, &stdout, &stderr, opts)
	if c := p.cmds[0]; c.Args[slices.Index(c.Args, "--env")+1] != "development" {
		t.Errorf("first command %q", c.Args)
	}
}

func TestUpgradeCheck_NeedsTheProjectID(t *testing.T) {
	opts, p := upgradeCheckOptions(t, "")
	var stdout, stderr bytes.Buffer
	code := run([]string{"upgrade-check", "--source", "infisical"}, &stdout, &stderr, opts)
	if code != 1 || !strings.Contains(stderr.String(), "nerv-release configure --set infisical.project_id=") || len(p.cmds) != 0 {
		t.Errorf("exit %d, stderr %q, %d commands", code, stderr.String(), len(p.cmds))
	}
}

func TestUpgradeCheck_PlanShowsTheCommandWithoutRunningIt(t *testing.T) {
	opts, p := upgradeCheckOptions(t, keyAuthGlobal)
	var stdout, stderr bytes.Buffer
	code := run([]string{"upgrade-check", "plan", "staging/api"}, &stdout, &stderr, opts)
	if code != 0 || !strings.Contains(stdout.String(), "ssh deploy@10.0.0.1") ||
		!strings.Contains(stdout.String(), "./manage.sh' pull --container 'api-beta'") {
		t.Errorf("exit %d, stdout %s, stderr %s", code, stdout.String(), stderr.String())
	}
	for _, c := range p.cmds {
		if c.Name == "ssh" && strings.HasPrefix(c.Args[len(c.Args)-1], "cd ") {
			t.Error("plan ran the update")
		}
	}
}

func TestUpgradeCheck_ApplyNeedsYesAndASelector(t *testing.T) {
	opts, p := upgradeCheckOptions(t, keyAuthGlobal)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"upgrade-check", "apply", "staging/api"}, &stdout, &stderr, opts); code != 1 || !strings.Contains(stderr.String(), "--yes") || len(p.cmds) != 0 {
		t.Errorf("without --yes: exit %d, stderr %q", code, stderr.String())
	}
	stderr.Reset()
	if code := run([]string{"upgrade-check", "apply", "staging", "--yes"}, &stdout, &stderr, opts); code != 2 || !strings.Contains(stderr.String(), "<environment>/<app>") {
		t.Errorf("bad selector: exit %d, stderr %q", code, stderr.String())
	}
}

// local-deploy-config S4: by default the query reads the global
// inventory, without Infisical.
func TestUpgradeCheck_DefaultsToTheGlobalInventory(t *testing.T) {
	global := "deploy:\n  providers:\n    ssh-compose:\n      ssh_auth: key\n      ssh_key_file: /k\n" +
		"  servers:\n    srv_01:\n      host: 10.0.0.1\n      user: deploy\n      compose_path: /srv/apps\n      compose_script: ./manage.sh\n" +
		"  instances:\n    staging:\n      api:\n        server: srv_01\n        container: api\n        variant: beta\n        version: 1.4.0\n"
	opts, p := upgradeCheckOptions(t, global)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"upgrade-check", "--json"}, &stdout, &stderr, opts); code != 0 || !strings.Contains(stdout.String(), `"container": "api-beta"`) {
		t.Fatalf("exit %d, stdout %s, stderr %s", code, stdout.String(), stderr.String())
	}
	for _, c := range p.cmds {
		if c.Name == "infisical" {
			t.Errorf("ran infisical: %q", c.Args)
		}
	}
	stderr.Reset()
	if code := run([]string{"upgrade-check", "--source", "vault"}, &stdout, &stderr, opts); code != 2 {
		t.Errorf("unknown source: exit %d, stderr %q", code, stderr.String())
	}
}

// An empty inventory is a refusal naming the global file, not an empty
// table.
func TestUpgradeCheck_EmptyInventoryNamesTheGlobalFile(t *testing.T) {
	opts, _ := upgradeCheckOptions(t, "deploy:\n  providers:\n    ssh-compose:\n      ssh_auth: key\n      ssh_key_file: /k\n")
	var stdout, stderr bytes.Buffer
	code := run([]string{"upgrade-check"}, &stdout, &stderr, opts)
	if code != 1 || !strings.Contains(stderr.String(), "no deploy.instances in ") || !strings.Contains(stderr.String(), "release.yaml") {
		t.Errorf("exit %d, stderr %q", code, stderr.String())
	}
}

func TestUpgradeCheckUsageNamesTheInfisicalProviderKeys(t *testing.T) {
	if !strings.Contains(upgradeCheckUsage, "deploy.providers.infisical (nerv-release configure): project_id and domain") ||
		strings.Contains(upgradeCheckUsage, "infisical_project_id") {
		t.Errorf("usage:\n%s", upgradeCheckUsage)
	}
}

// A user who upgraded without migrating is told the exact command, never
// "the project id is not set".
func TestUpgradeCheck_RefusesMovedInfisicalUserKeys(t *testing.T) {
	opts, p := upgradeCheckOptions(t, "deploy:\n  providers:\n    ssh-compose:\n      upgrade_source: infisical\n      infisical_project_id: p-1\n")
	var stdout, stderr bytes.Buffer
	code := run([]string{"upgrade-check"}, &stdout, &stderr, opts)
	if code != 1 || !strings.Contains(stderr.String(), "run nerv-release migrate --user") || len(p.cmds) != 0 {
		t.Errorf("exit %d, stderr %q, %d commands", code, stderr.String(), len(p.cmds))
	}
}
