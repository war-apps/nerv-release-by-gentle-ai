package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/war-apps/nerv-kit-by-gentle-ai/aiworkflow"
	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"

	nervrelease "github.com/war-apps/nerv-release-by-gentle-ai"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/install"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/version"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/workflowconfig"
)

const installUsage = `Usage: nerv-release install [--no-configure]
                           [--with-provider <name>]... [--without-provider <name>]...

Materializes and registers the nerv-release plugin marketplace in
Claude Code: the core release plugin, plus every provider that was
enabled as <name>@nerv (carried over) or already <name>@nerv-release
(refreshed); on a fresh machine with none enabled anywhere, every
provider release bundles today (release-bash,
release-conventional-commits, release-docker-compose, release-github,
release-script, release-ssh-compose), never an optional provider. When
nerv's own release@nerv or one of its 6 provider plugins is enabled,
this disables it (only after a successful install, and never touching
any other nerv plugin), so /release:* is not duplicated.

Optional providers (infisical: release-infisical, the Infisical source
of the deploy data) are installed only when activated: --with-provider
<name> activates one, --without-provider <name> deactivates it; an
active one is kept. Otherwise, when the global release.yaml already uses
Infisical (its keys, the old ssh-compose infisical_project_id or
infisical_domain, or upgrade_source: infisical) it is activated with a
note; on a terminal install asks "Activate the Infisical source
provider? [y/N]"; without one it prints the --with-provider command.
When the global release.yaml holds the old ssh-compose Infisical keys,
a terminal is offered to migrate them (nerv-release migrate --user);
without one, the command is printed.

On a terminal, offers to run nerv-release configure's interactive
wizard once installed. --no-configure skips that offer entirely;
without a terminal, it prints how to run it later instead of prompting.
When the version being installed is the one already installed, the
offer becomes "Change the configuration? [y/N]" instead: the wizard
runs only on a y.
`

func runInstall(args []string, stdout, stderr io.Writer, opts options) int {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	noConfigure := fs.Bool("no-configure", false, "")
	var withProviders, withoutProviders stringList
	fs.Var(&withProviders, "with-provider", "")
	fs.Var(&withoutProviders, "without-provider", "")
	if err := fs.Parse(args); err != nil {
		fmt.Fprint(stderr, installUsage)
		return 2
	}
	optional, err := install.OptionalProviders(nervrelease.ProvidersFS())
	if err != nil {
		fmt.Fprintf(stderr, "nerv-release install: %v\n", err)
		return 1
	}
	with, err := resolveOptional(withProviders, optional)
	if err == nil {
		withoutProviders, err = resolveOptional(withoutProviders, optional)
	}
	if err != nil {
		fmt.Fprintf(stderr, "nerv-release install: %v\n", err)
		return 2
	}

	home, err := resolveHome(opts.Home)
	if err != nil {
		fmt.Fprintf(stderr, "nerv-release install: %v\n", err)
		return 2
	}

	releaseRunner := opts.Runner
	if releaseRunner == nil {
		releaseRunner = runner.ExecRunner{}
	}
	deps := install.Deps{
		Home:           home,
		SettingsPath:   filepath.Join(home, ".claude", "settings.json"),
		MarketplaceDir: filepath.Join(home, ".nerv-release", "marketplace"),
		CoreFS:         nervrelease.CoreFS(),
		ExtensionsFS:   nervrelease.ProvidersFS(),
		Runner:         releaseRunner,
		Now:            time.Now(),
		Stdout:         stdout,
	}

	// Read before install.Install re-materializes the marketplace, so it is
	// the version the previous install left.
	installed := installedPluginVersion(deps.MarketplaceDir)
	globalPath := aiworkflow.UserConfigPath(home, runtime.GOOS, workflowconfig.Tool)
	deps.Activate, deps.Deactivate = chooseOptional(optional, with, withoutProviders, deps.SettingsPath, readGlobal(globalPath), stdout, opts)

	result, err := install.Install(deps)
	if err != nil {
		fmt.Fprintf(stderr, "nerv-release install: %v\n", err)
		return 1
	}

	fmt.Fprintln(stdout, "nerv-release installed.")
	for _, name := range result.CarriedOverProviders {
		fmt.Fprintf(stdout, "Carried over %s: now installed as %s@nerv-release.\n", name, name)
	}
	for _, name := range result.BundledProviders {
		fmt.Fprintf(stdout, "Installed %s@nerv-release (release bundles it).\n", name)
	}
	for _, id := range result.DisabledLegacyPlugins {
		fmt.Fprintf(stdout, "Disabled %s so /release:* is not duplicated with nerv-release's own plugin.\n", id)
	}
	for _, name := range result.ActivatedOptional {
		fmt.Fprintf(stdout, "Activated %s@nerv-release.\n", name)
	}
	for _, name := range result.DeactivatedOptional {
		fmt.Fprintf(stdout, "Deactivated %s@nerv-release.\n", name)
	}
	if err := offerInfisicalMigration(globalPath, stdout, opts); err != nil {
		fmt.Fprintf(stderr, "nerv-release install: %v\n", err)
		return 1
	}

	offerConfigure(home, installed, *noConfigure, stdout, stderr, opts)

	fmt.Fprintln(stdout, "Restart Claude Code for the change to take effect.")
	return 0
}

// offerConfigure is install's end-of-run configuration step: on a
// terminal (and unless --no-configure), asks whether to run
// nerv-release configure's interactive wizard right now; without a
// terminal, prints how to run it later instead of prompting. When
// installed (the version the previous install left) is the version being
// installed, it asks whether to change the configuration instead,
// defaulting to No.
func offerConfigure(home, installed string, noConfigure bool, stdout, stderr io.Writer, opts options) {
	if noConfigure {
		return
	}
	if opts.IsTerminal == nil || !opts.IsTerminal() || opts.Stdin == nil {
		fmt.Fprintln(stdout, "Run `nerv-release configure` to set your provider and personal settings.")
		return
	}

	current, err := version.PluginVersion(nervrelease.CoreFS())
	sameVersion := err == nil && current == installed
	if sameVersion {
		fmt.Fprintf(stdout, "nerv-release %s is already installed. Change the configuration? [y/N]: ", current)
	} else {
		fmt.Fprint(stdout, "Run nerv-release configure now? [Y/n]: ")
	}
	line, _ := readAnswer(opts.Stdin)
	answer := strings.ToLower(strings.TrimSpace(line))
	if answer == "" && sameVersion {
		return
	}
	if answer != "" && answer != "y" && answer != "yes" {
		return
	}

	runConfigureWizard(configureDeps(home), opts.Stdin, stdout, stderr, "")
}

// installedPluginVersion is the version of the release plugin an earlier
// install materialized under marketplaceDir/plugin, or "" when there is
// none (or it cannot be read).
func installedPluginVersion(marketplaceDir string) string {
	v, err := version.PluginVersion(os.DirFS(filepath.Join(marketplaceDir, "plugin")))
	if err != nil {
		return ""
	}
	return v
}
