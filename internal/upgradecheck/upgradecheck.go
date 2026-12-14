// Package upgradecheck is the read-only "what to update on the servers"
// query: it walks the Infisical environments' application folders, resolves
// each instance's target version and reads the version its container runs,
// then reports one row per (environment, app, variant). It updates one
// instance only through Apply, which runs the release-ssh-compose core
// (internal/deploy) for it.
package upgradecheck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/deploy"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/infisical"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/proc"
)

// The statuses of a row.
const (
	StatusUpdate   = "update"     // the running version is not the target
	StatusUpToDate = "up-to-date" // it is
	StatusMissing  = "missing"    // no such container yet: a first deploy
	StatusDisabled = "disabled"   // DOCKER_DEPLOY_ENABLED is off
	StatusError    = "error"      // the target or the running version could not be read
)

// The query's sources: the user's global inventory (deploy.servers and
// deploy.instances) or Infisical's folders.
const (
	SourceConfig    = "config"
	SourceInfisical = "infisical"
)

// DefaultEnvironments are the Infisical environments walked when none is
// configured (source config walks the inventory's).
var DefaultEnvironments = []string{"development", "staging", "production-blue", "production-green"}

// Settings are the query's configuration: the user's personal settings.
type Settings struct {
	// Source is SourceConfig or SourceInfisical.
	Source string
	// Inventory is source config's data.
	Inventory deploy.Inventory
	// ProjectID and Domain are source infisical's.
	ProjectID    string
	Domain       string
	Environments []string
	Conn         deploy.Connection
	// Env is the environment of the infisical, docker and gh commands.
	Env []string
}

// conn is the connection with d's runner, which runs every command.
func (s Settings) conn(d Deps) deploy.Connection {
	c := s.Conn
	c.SSH.Proc = d.Proc
	return c
}

// Deps are the query's effects.
type Deps struct {
	Proc proc.Runner
	// IsLocal reports whether a DOCKER_SSH_HOST is this machine (with the
	// user's allow_local only); nil means deploy.IsLocalHost.
	IsLocal func(string) bool
	// Output receives the compose script's output during Apply.
	Output io.Writer
	Sleep  func(context.Context, time.Duration) error
}

// Row is one instance.
type Row struct {
	Environment string `json:"environment"`
	App         string `json:"app"`
	Variant     string `json:"variant"`
	Container   string `json:"container"`
	Server      string `json:"server,omitempty"`
	Host        string `json:"host"`
	Local       bool   `json:"local,omitempty"`
	Strategy    string `json:"strategy,omitempty"`
	Image       string `json:"image,omitempty"`
	Declared    string `json:"declared,omitempty"`
	Target      string `json:"target,omitempty"`
	Running     string `json:"running,omitempty"`
	Status      string `json:"status"`
	Reason      string `json:"reason,omitempty"`
}

// Skip is an application (or, with App empty, an environment) left out of
// the rows, with why.
type Skip struct {
	Environment string `json:"environment"`
	App         string `json:"app,omitempty"`
	Reason      string `json:"reason"`
}

// Report is the query's result.
type Report struct {
	Rows    []Row  `json:"rows"`
	Skipped []Skip `json:"skipped"`
}

// Check walks every configured environment and reports its instances.
func Check(ctx context.Context, d Deps, s Settings) (Report, error) {
	envs := s.Environments
	switch s.Source {
	case SourceInfisical:
		if s.ProjectID == "" {
			return Report{}, errors.New("the Infisical project id is not set: nerv-release configure --set ssh-compose.infisical_project_id=<id>")
		}
		if len(envs) == 0 {
			envs = DefaultEnvironments
		}
	case SourceConfig:
		if len(envs) == 0 {
			envs = s.Inventory.Environments()
		}
	default:
		return Report{}, fmt.Errorf("unknown source %q (config or infisical)", s.Source)
	}
	rep := Report{Rows: []Row{}, Skipped: []Skip{}}
	for _, env := range envs {
		apps, err := s.apps(ctx, d.Proc, env)
		if err != nil {
			rep.Skipped = append(rep.Skipped, Skip{Environment: env, Reason: err.Error()})
			continue
		}
		for _, app := range apps {
			row, _, err := inspect(ctx, d, s, env, app)
			if err != nil {
				rep.Skipped = append(rep.Skipped, Skip{Environment: env, App: app, Reason: err.Error()})
				continue
			}
			rep.Rows = append(rep.Rows, row)
		}
	}
	slices.SortStableFunc(rep.Rows, func(a, b Row) int {
		if r := envRank(a.Environment) - envRank(b.Environment); r != 0 {
			return r
		}
		if c := strings.Compare(a.App, b.App); c != 0 {
			return c
		}
		return strings.Compare(a.Variant, b.Variant)
	})
	return rep, nil
}

// envRank orders production first, as the updates are processed.
func envRank(env string) int {
	if i := slices.Index([]string{"production-green", "production-blue", "staging", "development"}, env); i >= 0 {
		return i
	}
	return 4
}

// apps lists env's applications: its inventory entries (source config) or
// its Infisical application folders.
func (s Settings) apps(ctx context.Context, p proc.Runner, env string) ([]string, error) {
	if s.Source == SourceConfig {
		return s.Inventory.Apps(env), nil
	}
	return listApps(ctx, p, s, env)
}

// getenv reads a variable of s.Env (a server's password_env).
func (s Settings) getenv(name string) string {
	for _, kv := range s.Env {
		if k, v, ok := strings.Cut(kv, "="); ok && k == name {
			return v
		}
	}
	return ""
}

// listApps lists the environment's application folders (a root folder
// whose name starts with _ is not an application).
func listApps(ctx context.Context, p proc.Runner, s Settings, env string) ([]string, error) {
	args := []string{"secrets", "folders", "get", "--silent", "--env", env, "--path", "/", "--projectId", s.ProjectID, "-o", "json"}
	if s.Domain != "" {
		args = append(args, "--domain", s.Domain)
	}
	res, err := p.Run(ctx, proc.Command{Name: "infisical", Args: args, Env: s.Env})
	if err != nil {
		detail := strings.TrimSpace(string(res.Stderr))
		if detail != "" {
			detail = ": " + lastLine(detail)
		}
		return nil, fmt.Errorf("listing Infisical %s (infisical secrets folders get: %v%s; check `infisical login`)", env, err, detail)
	}
	var folders []struct {
		FolderName string `json:"folderName"`
	}
	if err := json.Unmarshal(res.Stdout, &folders); err != nil {
		return nil, fmt.Errorf("listing Infisical %s: the CLI did not print a JSON list of folders", env)
	}
	var apps []string
	for _, f := range folders {
		if f.FolderName != "" && !strings.HasPrefix(f.FolderName, "_") {
			apps = append(apps, f.FolderName)
		}
	}
	slices.Sort(apps)
	return apps, nil
}

// inspect builds one application's row: its target, the version running,
// and the status. An error means the application is skipped (its data is
// incomplete); a failure to read a version is a row with StatusError.
func inspect(ctx context.Context, d Deps, s Settings, env, app string) (Row, deploy.Target, error) {
	t, err := readTarget(ctx, d, s, env, app)
	if err != nil {
		return Row{}, t, err
	}
	row := Row{Environment: env, App: app, Variant: t.Variant, Container: t.Container, Server: t.Server, Host: t.Host, Local: t.Local,
		Strategy: t.Strategy, Image: t.Image, Declared: t.ImageVersion}
	if !t.Enabled {
		row.Status = StatusDisabled
		return row, t, nil
	}
	target, err := ResolveTarget(ctx, d.Proc, s.Env, t.Image, t.ImageVersion, s.Conn.Verify.VersionLabel)
	if err != nil {
		row.Status, row.Reason = StatusError, err.Error()
		return row, t, nil
	}
	row.Target = target
	running, missing, err := runningVersion(ctx, s.conn(d), t)
	switch {
	case err != nil:
		row.Status, row.Reason = StatusError, err.Error()
	case missing:
		row.Status = StatusMissing
	case strings.TrimPrefix(running, "v") == target:
		row.Running, row.Status = running, StatusUpToDate
	default:
		row.Running, row.Status = running, StatusUpdate
	}
	return row, t, nil
}

// readTarget reads one application's deploy data (its server from
// /_servers/<DOCKER_DEPLOY_HOST>/) and builds its target.
func readTarget(ctx context.Context, d Deps, s Settings, env, app string) (deploy.Target, error) {
	var data deploy.Data
	var err error
	if s.Source == SourceConfig {
		data, err = s.Inventory.Data(env, app, s.getenv)
	} else {
		data, err = infisical.Reader{Proc: d.Proc, ProjectID: s.ProjectID, AppPath: "/" + app, Domain: s.Domain, Env: s.Env, RequireServer: true}.Read(ctx, env)
	}
	if err != nil {
		return deploy.Target{}, err
	}
	isLocal := d.IsLocal
	if isLocal == nil {
		isLocal = deploy.IsLocalHost
	}
	auth := s.Conn.SSH.Auth
	if s.Conn.AllowLocal && isLocal(data["DOCKER_SSH_HOST"]) {
		auth = deploy.AuthLocal
	}
	return deploy.NewTarget(env, data, auth)
}

// runningVersion reads the version label of t's container; missing is
// true when there is no such container.
func runningVersion(ctx context.Context, c deploy.Connection, t deploy.Target) (string, bool, error) {
	ssh := c.SSH
	cctx, cancel := context.WithTimeout(ctx, c.Verify.Timeout)
	defer cancel()
	out, err := ssh.Run(cctx, t, deploy.LabelCommand(t, c.Verify.VersionLabel), nil)
	if err != nil {
		if strings.Contains(err.Error(), "No such object") || strings.Contains(err.Error(), "No such container") {
			return "", true, nil
		}
		return "", false, fmt.Errorf("reading the version of %s on %s: %v", t.Container, t.Where(), err)
	}
	return strings.TrimSpace(out), false, nil
}

var semverRe = regexp.MustCompile(`^v?\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)

// ResolveTarget is the version an instance should run: a semver
// DOCKER_IMAGE_VERSION as it is (without a leading v); a rolling tag
// (latest, alpha, beta, ...) the version label of the image it points at
// (docker buildx imagetools), or else the newest matching release of the
// image's repository on GitHub (gh release list).
func ResolveTarget(ctx context.Context, p proc.Runner, env []string, image, declared, label string) (string, error) {
	switch {
	case declared == "":
		return "", errors.New("no DOCKER_IMAGE_VERSION")
	case semverRe.MatchString(declared):
		return strings.TrimPrefix(declared, "v"), nil
	case image == "":
		return "", fmt.Errorf("rolling tag %q without DOCKER_IMAGE", declared)
	}
	res, err := p.Run(ctx, proc.Command{Name: "docker", Args: []string{"buildx", "imagetools", "inspect", image + ":" + declared, "--format", "{{json .Image}}"}, Env: env})
	if err == nil {
		re := regexp.MustCompile(`"` + regexp.QuoteMeta(label) + `"\s*:\s*"([^"]+)"`)
		if m := re.FindSubmatch(res.Stdout); m != nil {
			return strings.TrimPrefix(string(m[1]), "v"), nil
		}
	}
	repo := githubRepo(image)
	res, err = p.Run(ctx, proc.Command{Name: "gh", Args: []string{"release", "list", "--repo", repo, "--limit", "20", "--json", "tagName,isPrerelease,isLatest"}, Env: env})
	if err != nil {
		return "", fmt.Errorf("resolving %s:%s: neither its image label nor the releases of %s could be read", image, declared, repo)
	}
	var releases []struct {
		TagName  string `json:"tagName"`
		IsLatest bool   `json:"isLatest"`
	}
	if err := json.Unmarshal(res.Stdout, &releases); err != nil {
		return "", fmt.Errorf("resolving %s:%s: gh did not print a JSON list of releases", image, declared)
	}
	match := func(tag string) bool {
		switch declared {
		case "latest":
			return false
		case "alpha":
			return strings.Contains(tag, "-alpha.")
		case "beta":
			return strings.Contains(tag, "-rc.") || strings.Contains(tag, "-beta.")
		}
		return strings.Contains(tag, "-"+declared+".")
	}
	for _, r := range releases {
		if match(r.TagName) {
			return strings.TrimPrefix(r.TagName, "v"), nil
		}
	}
	for _, r := range releases {
		if r.IsLatest {
			return strings.TrimPrefix(r.TagName, "v"), nil
		}
	}
	return "", fmt.Errorf("resolving %s:%s: no release of %s matches", image, declared, repo)
}

// githubRepo is owner/name from an image reference: its registry host
// (ghcr.io, ...), tag and digest removed.
func githubRepo(image string) string {
	ref, _, _ := strings.Cut(image, "@")
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		ref = ref[:i]
	}
	if first, rest, ok := strings.Cut(ref, "/"); ok && (strings.ContainsAny(first, ".:") || first == "localhost") {
		ref = rest
	}
	return ref
}

func lastLine(s string) string {
	lines := strings.Split(s, "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// Text is the report as a markdown table, then the skipped applications.
func (r Report) Text() string {
	var b strings.Builder
	b.WriteString("| Environment | App | Variant | Container | Server | Target | Running | Status |\n|---|---|---|---|---|---|---|---|\n")
	for _, row := range r.Rows {
		server := row.Host
		if row.Server != "" {
			server = row.Host + " (" + row.Server + ")"
		}
		if row.Local {
			server += " local"
		}
		status := row.Status
		if row.Reason != "" {
			status += ": " + row.Reason
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s | %s | %s |\n", row.Environment, row.App, row.Variant, row.Container, server,
			orDash(row.Target), orDash(row.Running), status)
	}
	if len(r.Skipped) > 0 {
		b.WriteString("\nSkipped:\n")
		for _, s := range r.Skipped {
			where := s.Environment
			if s.App != "" {
				where += "/" + s.App
			}
			fmt.Fprintf(&b, "- %s: %s\n", where, s.Reason)
		}
	}
	return b.String()
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// Plan is what updating one instance would do, without doing it.
type Plan struct {
	Row
	// Where is user@host, or "<host> (local)".
	Where string `json:"where"`
	// Command is the exact command the update runs there.
	Command string `json:"command"`
	// Warning is set for a blue-green instance.
	Warning string `json:"warning,omitempty"`
}

// MakePlan inspects one instance (env and its application folder) and
// says what updating it runs.
func MakePlan(ctx context.Context, d Deps, s Settings, env, app string) (Plan, error) {
	row, t, err := inspect(ctx, d, s, env, app)
	if err != nil {
		return Plan{}, err
	}
	p := Plan{Row: row, Where: t.Where(), Command: deploy.UpdateCommand(t)}
	if t.Strategy == "blue-green" {
		p.Warning = fmt.Sprintf("blue-green: %s is recreated in place; if %s is the live color, its traffic goes down during the update (the proxy is not checked)", t.Container, t.Variant)
	}
	return p, nil
}

// Apply updates one instance to its target version with the
// release-ssh-compose core (the compose script's pull and up), then
// verifies it is healthy and runs the target version.
func Apply(ctx context.Context, d Deps, s Settings, env, app string) (deploy.Result, error) {
	row, t, err := inspect(ctx, d, s, env, app)
	if err != nil {
		return deploy.Result{}, err
	}
	switch row.Status {
	case StatusDisabled:
		return deploy.Result{}, fmt.Errorf("%s/%s: DOCKER_DEPLOY_ENABLED is off", env, app)
	case StatusError:
		if row.Target == "" {
			return deploy.Result{}, fmt.Errorf("%s/%s: %s", env, app, row.Reason)
		}
	}
	r := deploy.Runner{SSH: s.conn(d).SSH, Verify: s.Conn.Verify, Release: deploy.Release{Version: row.Target}, Output: d.Output,
		Sleep: d.Sleep, UpdateTimeout: s.Conn.UpdateTimeout}
	res := r.Deploy(ctx, t)
	if res.Status != deploy.StatusDeployed {
		return res, fmt.Errorf("%s/%s: %s", env, app, res.Error)
	}
	return res, nil
}
