package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	nervrelease "github.com/war-apps/nerv-release-by-gentle-ai"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/deploy"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/deployprovider"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/proc"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/upgradecheck"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/workflowconfig"
)

const upgradeCheckUsage = `Usage: nerv-release upgrade-check [--source config|infisical] [--env <name> ...] [--json]
       nerv-release upgrade-check plan <environment>/<app> [--source config|infisical] [--json]
       nerv-release upgrade-check apply <environment>/<app> --yes [--source config|infisical] [--json]

With no subcommand, reports what to update on the servers, read-only: for
every instance (source config, the default: deploy.instances of your
global release.yaml, on the servers of its deploy.servers; source
infisical: every application folder of the Infisical environments,
folders starting with _ excluded), its target version (a semver
DOCKER_IMAGE_VERSION as it is; a rolling tag resolved through the image's
version label, else the newest matching GitHub release) and the version
its container runs, read over SSH (or locally with allow_local). Each row
is update, up-to-date, missing (first deploy), disabled or error; the
applications left out are listed with why.

plan says what updating one instance runs, and where, without running it
(with a warning for blue-green). apply runs it with the release-ssh-compose
core (the server's compose script: pull, then up) and verifies the
container is healthy and runs the target version; it needs --yes.

Every setting is personal, in your global release.yaml under
deploy.providers.ssh-compose (nerv-release configure): upgrade_source
(config or infisical), upgrade_environments (the environments walked;
empty: every inventory environment, or Infisical's development, staging,
production-blue and production-green), ssh_auth, ssh_key_file,
ssh_known_hosts, ssh_connect_timeout, plink_path and allow_local;
deploy.providers.infisical (nerv-release configure): project_id and domain
(source infisical, read through the optional release-infisical provider:
nerv-release install --with-provider infisical); and deploy.servers and
deploy.instances (source config). --source replaces
upgrade_source and --env replaces upgrade_environments for this run.

Exit codes: 0 done, 1 refused or failed, 2 usage error.
`

// envList collects repeated --env flags.
type envList []string

func (e *envList) String() string     { return strings.Join(*e, ",") }
func (e *envList) Set(v string) error { *e = append(*e, v); return nil }

func runUpgradeCheck(args []string, stdout, stderr io.Writer, opts options) int {
	sub := ""
	if len(args) > 0 && (args[0] == "plan" || args[0] == "apply") {
		sub, args = args[0], args[1:]
	}
	selector := ""
	if sub != "" && len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		selector, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet("upgrade-check", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var envs envList
	fs.Var(&envs, "env", "")
	asJSON := fs.Bool("json", false, "")
	source := fs.String("source", "", "")
	yes := fs.Bool("yes", false, "")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 || (sub == "" && *yes) || (sub != "" && len(envs) > 0) ||
		(*source != "" && *source != upgradecheck.SourceConfig && *source != upgradecheck.SourceInfisical) {
		fmt.Fprint(stderr, upgradeCheckUsage)
		return 2
	}
	env, app, ok := strings.Cut(selector, "/")
	if sub != "" && (!ok || env == "" || app == "" || strings.Contains(app, "/")) {
		fmt.Fprintf(stderr, "nerv-release upgrade-check %s: name the instance as <environment>/<app>\n", sub)
		return 2
	}
	if sub == "apply" && !*yes {
		fmt.Fprintf(stderr, "nerv-release upgrade-check apply: pass --yes to update %s (run `nerv-release upgrade-check plan %s` first to see what it runs)\n", selector, selector)
		return 1
	}

	s, err := upgradeCheckSettings(opts, *source)
	if err != nil {
		fmt.Fprintf(stderr, "nerv-release upgrade-check: %v\n", err)
		return 1
	}
	if len(envs) > 0 {
		s.Environments = envs
	}
	var runner proc.Runner = proc.ExecRunner{}
	if opts.DeployProc != nil {
		runner = opts.DeployProc
	}
	d := upgradecheck.Deps{Proc: runner, Output: stderr, Sleep: opts.DeploySleep}
	ctx := context.Background()

	switch sub {
	case "plan":
		p, err := upgradecheck.MakePlan(ctx, d, s, env, app)
		if err != nil {
			fmt.Fprintf(stderr, "nerv-release upgrade-check plan: %v\n", err)
			return 1
		}
		if *asJSON {
			return writeJSON(stdout, p)
		}
		target := p.Target
		if target == "" {
			target = "unresolved: " + p.Reason
		}
		how := "ssh " + p.Where
		if p.Local {
			how = "local: " + p.Host
		}
		fmt.Fprintf(stdout, "%s/%s %s: %s -> %s (%s)\n%s %q\n", env, app, p.Container, orNoneVersion(p.Running), target, p.Status, how, p.Command)
		if p.Warning != "" {
			fmt.Fprintf(stdout, "Warning: %s\n", p.Warning)
		}
		return 0
	case "apply":
		res, err := upgradecheck.Apply(ctx, d, s, env, app)
		if *asJSON {
			writeJSON(stdout, res)
		}
		if err != nil {
			fmt.Fprintf(stderr, "nerv-release upgrade-check apply: %v\n", err)
			return 1
		}
		if !*asJSON {
			fmt.Fprintf(stdout, "%s/%s: %s %s, version %s\n", env, app, res.Container, res.Health, res.Running)
		}
		return 0
	}
	rep, err := upgradecheck.Check(ctx, d, s)
	if err != nil {
		fmt.Fprintf(stderr, "nerv-release upgrade-check: %v\n", err)
		return 1
	}
	if *asJSON {
		return writeJSON(stdout, rep)
	}
	fmt.Fprint(stdout, rep.Text())
	return 0
}

func orNoneVersion(v string) string {
	if v == "" {
		return "(none)"
	}
	return v
}

func writeJSON(w io.Writer, v any) int {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return 2
	}
	fmt.Fprintln(w, string(data))
	return 0
}

// upgradeCheckSettings reads the query's settings: release-ssh-compose's
// keys from the user's global release.yaml (personal keys only), over the
// manifest's defaults. No repository file is read.
func upgradeCheckSettings(opts options, source string) (upgradecheck.Settings, error) {
	home, err := resolveHome(opts.Home)
	if err != nil {
		return upgradecheck.Settings{}, err
	}
	wc, err := workflowconfig.Load(home, runtime.GOOS, "")
	if err != nil {
		return upgradecheck.Settings{}, err
	}
	if err := workflowconfig.RefuseMovedUserKeys(wc.User, wc.UserPath); err != nil {
		return upgradecheck.Settings{}, err
	}
	fsys := opts.ExtensionsFS
	if fsys == nil {
		fsys = nervrelease.ExtensionsFS()
	}
	if wc.Personal, err = workflowconfig.LoadPersonal(fsys); err != nil {
		return upgradecheck.Settings{}, err
	}
	m, err := deployprovider.Load(fsys, "release-ssh-compose")
	if err != nil {
		return upgradecheck.Settings{}, err
	}
	value := userProviderValue(wc)
	c := map[string]string{}
	for _, k := range m.Config {
		c[k.Key] = k.Default
		if v, ok := value("ssh-compose", k.Key); ok {
			c[k.Key] = v
		}
	}
	if source == "" {
		source = c["upgrade_source"]
	}
	var inv deploy.Inventory
	switch source {
	case upgradecheck.SourceInfisical:
		if project, _ := value("infisical", "project_id"); project == "" {
			return upgradecheck.Settings{}, fmt.Errorf("the Infisical project id is not set: nerv-release configure --set infisical.project_id=<id>")
		}
	case upgradecheck.SourceConfig:
		if inv, err = deploy.LoadInventory(wc.UserPath); err != nil {
			return upgradecheck.Settings{}, err
		}
		if len(inv.Environments()) == 0 {
			return upgradecheck.Settings{}, fmt.Errorf("no deploy.instances in %s: add your servers (deploy.servers) and instances (deploy.instances) there, or pass --source infisical", wc.UserPath)
		}
	default:
		return upgradecheck.Settings{}, fmt.Errorf("ssh-compose.upgrade_source %q must be config or infisical", source)
	}
	var runner proc.Runner = proc.ExecRunner{}
	if opts.DeployProc != nil {
		runner = opts.DeployProc
	}
	env := os.Environ()
	conn, err := deploy.ConnectionFromConfig(c, home, runtime.GOOS, env, runner)
	if err != nil {
		return upgradecheck.Settings{}, err
	}
	envs := strings.Fields(c["upgrade_environments"])
	var src upgradecheck.SourceProvider
	if source == upgradecheck.SourceInfisical {
		src = deploy.ProviderSource{Proc: runner, Exe: selfExe(opts), Plugin: "release-infisical", Env: env}
	}
	return upgradecheck.Settings{Source: source, Inventory: inv, Provider: src, Environments: envs, Conn: conn, Env: env}, nil
}
