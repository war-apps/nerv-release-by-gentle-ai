package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/proc"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/provider"
)

// ComposeDeps are the effects of the release-ssh-compose operations.
type ComposeDeps struct {
	// Proc runs ssh, sshpass and the source provider.
	Proc proc.Runner
	// Exe is the nerv-release executable, which runs a source provider
	// (release-infisical) as `<Exe> provider <plugin> read`.
	Exe string
	// InventoryPath is the user's global release.yaml, whose
	// deploy.servers and deploy.instances are source config's data.
	InventoryPath string
	// Inventory, when set, loads the inventory from the user's resolved
	// layers (the repository's local release.local.yaml over the global
	// file) instead of reading InventoryPath.
	Inventory func() (Inventory, error)
	// Getenv reads the NERV_DEPLOY_* data of source env and the password
	// variables (password_env) of source config.
	Getenv func(string) string
	// Home expands a leading ~/ in the key and known_hosts files.
	Home string
	// Env is the environment of the source provider and ssh; nil means
	// os.Environ.
	Env []string
	// Output receives progress (stderr); the response goes to stdout.
	Output io.Writer
	// Sleep waits between health checks; nil means a real wait.
	Sleep func(context.Context, time.Duration) error
	// IsLocal reports whether a DOCKER_SSH_HOST is this machine; nil means
	// IsLocalHost.
	IsLocal func(string) bool
	// GOOS is the operating system; empty means runtime.GOOS.
	GOOS string
	// Stat checks plink_path in the preflight; nil means os.Stat.
	Stat func(string) (os.FileInfo, error)
}

func (d ComposeDeps) goos() string {
	if d.GOOS != "" {
		return d.GOOS
	}
	return runtime.GOOS
}

// composeRequest is the part of the provider request (the common
// envelope, provider.Request, with deploy's payload) the operations read.
type composeRequest struct {
	Operation string            `json:"operation"`
	Config    map[string]string `json:"config"`
	Payload   struct {
		Target   string `json:"target"`
		Artifact struct {
			Version string `json:"version"`
			Branch  string `json:"branch"`
			Tag     string `json:"tag"`
		} `json:"artifact"`
	} `json:"payload"`
}

// The operations of the release-ssh-compose provider.
const (
	opPreflight = "preflight"
	opDeploy    = "deploy"
	opVerify    = "verify"
)

// RunComposeOp is `nerv-release provider release-ssh-compose <op>`, the native
// operations of the release-ssh-compose provider: it reads the request on
// stdin and prints one JSON response (the common envelope). preflight
// checks the config before nerv-release deploy writes anything and answers, in
// data.requires, the tools it needs on PATH besides the provider's
// requires: sshpass for password authentication, infisical for source
// infisical. deploy and verify read the environment's deploy data from its
// source, then deploy runs the host's compose script (pull, up) and verify
// waits for the container's health and checks its version label. It
// returns 0 (ok or skipped) or 1 (failed). An environment whose
// DOCKER_DEPLOY_ENABLED is off, or whose DOCKER_IMAGE_VERSION points at
// other releases, is skipped.
func RunComposeOp(ctx context.Context, op string, stdin io.Reader, stdout io.Writer, deps ComposeDeps) int {
	resp := composeOp(ctx, op, stdin, deps)
	data, _ := json.Marshal(resp)
	fmt.Fprintf(stdout, "%s\n", data)
	if resp.Failure() {
		return 1
	}
	return 0
}

func composeOp(ctx context.Context, op string, stdin io.Reader, deps ComposeDeps) provider.Response {
	answer := func(status, format string, args ...any) provider.Response {
		return provider.Response{Status: status, Message: fmt.Sprintf(format, args...)}
	}
	fail := func(format string, args ...any) provider.Response {
		return answer(provider.StatusFailed, format, args...)
	}
	if op != opPreflight && op != opDeploy && op != opVerify {
		return fail("unknown operation %q (want preflight, deploy or verify)", op)
	}
	var req composeRequest
	if err := json.NewDecoder(stdin).Decode(&req); err != nil {
		return fail("reading the request on stdin: %v", err)
	}
	if req.Operation != op {
		return fail("the request is for operation %q, not %s", req.Operation, op)
	}
	if op == opPreflight {
		// The ~/ of the key and known_hosts files is not expanded: the
		// preflight checks the config, it reads no file.
		cfg, err := composeConfig(req.Config, "")
		if err != nil {
			return fail("%v", err)
		}
		// plink is a path, not a name on PATH: it is checked here.
		if deps.goos() == "windows" && cfg.ssh.Auth == "password" {
			stat := deps.Stat
			if stat == nil {
				stat = os.Stat
			}
			if _, err := stat(cfg.plink); cfg.plink == "" || err != nil {
				return fail("plink is not installed at %q: ssh_auth password needs PuTTY's plink on Windows (set ssh-compose.plink_path, or use ssh_auth key)", cfg.plink)
			}
		}
		data, _ := json.Marshal(struct {
			Requires []string `json:"requires"`
		}{cfg.toolsOn(deps.goos())})
		return provider.Response{Status: provider.StatusOK, Data: data}
	}
	cfg, err := composeConfig(req.Config, deps.Home)
	if err != nil {
		return fail("%v", err)
	}
	env := deps.Env
	if env == nil {
		env = os.Environ()
	}
	data, err := newSource(cfg, deps, env).Read(ctx, cfg.environment)
	if err != nil {
		return fail("%v", err)
	}
	isLocal := deps.IsLocal
	if isLocal == nil {
		isLocal = IsLocalHost
	}
	auth := cfg.ssh.Auth
	if cfg.allowLocal && isLocal(data["DOCKER_SSH_HOST"]) {
		auth = AuthLocal
	}
	t, err := NewTarget(cfg.environment, data, auth)
	if !t.Enabled {
		return answer(provider.StatusSkipped, "%s: DOCKER_DEPLOY_ENABLED is off", cfg.environment)
	}
	a := req.Payload.Artifact
	rel := Release{Version: a.Version, GitTag: a.Tag, Branch: a.Branch}
	if err != nil {
		return fail("%v", err)
	}
	// An environment that names no DOCKER_IMAGE_VERSION is refused, so a
	// prerelease never reaches an environment by default.
	d, serr := Select(t, rel)
	if serr != nil {
		return fail("%v", serr)
	}
	if !d.Deploy {
		return answer(provider.StatusSkipped, "%s: %s", cfg.environment, d.Reason)
	}
	ssh := SSH{Proc: deps.Proc, Auth: cfg.ssh.Auth, KeyFile: cfg.ssh.KeyFile, KnownHosts: cfg.ssh.KnownHosts, Port: cfg.ssh.Port,
		ConnectTimeout: cfg.ssh.ConnectTimeout, Env: env, GOOS: deps.goos(), Plink: cfg.plink}
	r := Runner{SSH: ssh, Verify: cfg.verify, Release: rel, Output: deps.Output, Sleep: deps.Sleep, UpdateTimeout: cfg.updateTimeout}
	if op == opDeploy {
		if err := r.Update(ctx, t); err != nil {
			return fail("%s: %v", cfg.environment, err)
		}
		return answer(provider.StatusOK, "%s: %s updated on %s", cfg.environment, t.Container, t.Where())
	}
	res := r.Check(ctx, t)
	if res.Status != StatusDeployed {
		return fail("%s: %s", cfg.environment, res.Error)
	}
	return answer(provider.StatusOK, "%s: %s %s, version %s", cfg.environment, t.Container, res.Health, res.Running)
}

type composeSettings struct {
	environment, source string
	// app is the instance's application (source config).
	app string
	// plink is plink.exe's path (auth password on windows).
	plink string
	// allowLocal lets a target whose host is this machine run locally
	// (the user's own opt-in: never decided by the deploy data alone).
	allowLocal bool
	// appPath is the application's Infisical folder (source infisical).
	appPath       string
	ssh           SSHConfig
	verify        Verify
	updateTimeout time.Duration
}

// tools are the programs the settings need besides the provider's
// requires (docker, ssh): sshpass for password authentication, the
// infisical CLI for source infisical.
// toolsOn is the tools the settings need on PATH on goos: sshpass for
// auth password (except on windows, where plink_path is checked by the
// preflight instead), infisical for source infisical.
func (s composeSettings) toolsOn(goos string) []string {
	var tools []string
	if s.ssh.Auth == "password" {
		if goos != "windows" {
			tools = append(tools, "sshpass")
		}
	}
	if s.source == "infisical" {
		tools = append(tools, "infisical")
	}
	return tools
}

// composeConfig reads and checks the provider's config keys (their
// defaults are already applied by nerv-release deploy).
func composeConfig(c map[string]string, home string) (composeSettings, error) {
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	s := composeSettings{environment: c["environment"], source: c["source"], app: c["app"]}
	if s.environment == "" {
		add("config.environment is required")
	}
	if !slices.Contains(Sources, s.source) {
		add("config.source %q must be one of %s", s.source, strings.Join(Sources, ", "))
	}
	if s.source == "config" && s.app == "" {
		add("config.app is required by source config (set source: env for the NERV_DEPLOY_* variables)")
	}
	s.appPath = c["infisical_app_path"]
	if s.source == "infisical" && s.appPath == "" {
		add("config.infisical_app_path is required by source infisical")
	}
	s.plink = c["plink_path"]
	if v := c["allow_local"]; v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			add("config.allow_local %q is not a bool", v)
		}
		s.allowLocal = b
	}
	s.ssh = SSHConfig{Auth: c["ssh_auth"], KeyFile: expandHome(c["ssh_key_file"], home), KnownHosts: expandHome(c["ssh_known_hosts"], home)}
	if !slices.Contains(SSHAuths, s.ssh.Auth) {
		add("config.ssh_auth %q must be one of %s", s.ssh.Auth, strings.Join(SSHAuths, ", "))
	}
	if s.ssh.Auth == "key" && s.ssh.KeyFile == "" {
		add("config.ssh_key_file is required by ssh_auth key")
	}
	if s.ssh.KnownHosts == "" {
		add("config.ssh_known_hosts is required")
	}
	port, err := strconv.Atoi(c["ssh_port"])
	if err != nil || port < 1 || port > 65535 {
		add("config.ssh_port %q is not a port", c["ssh_port"])
	}
	s.ssh.Port = port
	healthy, err := strconv.ParseBool(c["verify_healthy"])
	if err != nil {
		add("config.verify_healthy %q is not a bool", c["verify_healthy"])
	}
	s.verify = Verify{Healthy: healthy, VersionLabel: c["version_label"]}
	if s.verify.VersionLabel == "" {
		add("config.version_label is required")
	}
	for _, k := range []string{"ssh_connect_timeout", "update_timeout", "verify_timeout"} {
		if d, err := time.ParseDuration(c[k]); err != nil || d <= 0 {
			add("config.%s %q is not a positive Go duration", k, c[k])
		} else {
			switch k {
			case "ssh_connect_timeout":
				s.ssh.ConnectTimeout = d
			case "update_timeout":
				s.updateTimeout = d
			case "verify_timeout":
				s.verify.Timeout = d
			}
		}
	}
	if len(problems) > 0 {
		return s, fmt.Errorf("release-ssh-compose: %s", strings.Join(problems, "; "))
	}
	return s, nil
}

// expandHome expands a leading ~/ to home.
func expandHome(p, home string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok && home != "" {
		return filepath.Join(home, filepath.FromSlash(rest))
	}
	return p
}

// Connection is what reaching a release-ssh-compose server needs, read
// from the provider's config keys (no environment nor app: a query walks
// them itself).
type Connection struct {
	SSH           SSH
	AllowLocal    bool
	Verify        Verify
	UpdateTimeout time.Duration
}

// ConnectionFromConfig checks the provider's connection keys in c (the
// manifest's defaults and the user's values) with the deploy's own rules.
func ConnectionFromConfig(c map[string]string, home, goos string, env []string, p proc.Runner) (Connection, error) {
	keys := map[string]string{}
	for k, v := range c {
		keys[k] = v
	}
	// A query names no environment nor app: placeholders pass the checks
	// that need them.
	keys["environment"], keys["source"] = "-", "env"
	cfg, err := composeConfig(keys, home)
	if err != nil {
		return Connection{}, err
	}
	ssh := SSH{Proc: p, Auth: cfg.ssh.Auth, KeyFile: cfg.ssh.KeyFile, KnownHosts: cfg.ssh.KnownHosts, Port: cfg.ssh.Port,
		ConnectTimeout: cfg.ssh.ConnectTimeout, Env: env, GOOS: goos, Plink: cfg.plink}
	return Connection{SSH: ssh, AllowLocal: cfg.allowLocal, Verify: cfg.verify, UpdateTimeout: cfg.updateTimeout}, nil
}

// newSource is the target's deploy data source: the release-infisical
// source provider (source infisical; never gated on its activation, so
// CI keeps deploying), the global inventory (source config) or the
// NERV_DEPLOY_* variables (source env).
func newSource(cfg composeSettings, deps ComposeDeps, env []string) Source {
	switch cfg.source {
	case "infisical":
		return ProviderSource{Proc: deps.Proc, Exe: deps.Exe, Plugin: "release-infisical", AppPath: cfg.appPath, Env: env}
	case "config":
		return ConfigSource{Path: deps.InventoryPath, Load: deps.Inventory, App: cfg.app, Getenv: deps.Getenv}
	}
	return EnvSource{Getenv: deps.Getenv}
}
