package main

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/config"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/install"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/legacymigrate"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/workflowconfig"
)

// infisicalPlugin is the optional Infisical source provider's plugin.
const infisicalPlugin = "release-infisical"

// optionalLabels name an optional provider in install's prompt.
var optionalLabels = map[string]string{infisicalPlugin: "Infisical source"}

// shortName is a provider plugin's name without its release- prefix.
func shortName(plugin string) string { return strings.TrimPrefix(plugin, "release-") }

// resolveOptional maps the --with-provider/--without-provider values
// (infisical or release-infisical) to optional provider plugins; any
// other name is refused.
func resolveOptional(names, optional []string) ([]string, error) {
	var out []string
	for _, n := range names {
		plugin := "release-" + shortName(n)
		if !slices.Contains(optional, plugin) {
			var short []string
			for _, o := range optional {
				short = append(short, shortName(o))
			}
			return nil, fmt.Errorf("%q is not an optional provider (%s)", n, strings.Join(short, ", "))
		}
		out = append(out, plugin)
	}
	return out, nil
}

// readGlobal parses the global release.yaml at path (nil when missing or
// unreadable).
func readGlobal(path string) *config.Document {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return config.Parse(string(data))
}

// oldInfisicalKeys reports whether doc still holds the old ssh-compose
// Infisical keys (workflowconfig.MovedUserKeys).
func oldInfisicalKeys(doc *config.Document) bool {
	return doc != nil && workflowconfig.RefuseMovedUserKeys(doc, "") != nil
}

// infisicalInUse reports whether the global release.yaml uses Infisical:
// the provider's keys, the old ones, or upgrade_source: infisical.
func infisicalInUse(doc *config.Document) bool {
	if doc == nil {
		return false
	}
	for _, path := range []string{"deploy.providers.infisical.project_id", "deploy.providers.infisical.domain"} {
		if v, ok := doc.Scalar(path); ok && v != "" {
			return true
		}
	}
	v, _ := doc.Scalar("deploy.providers.ssh-compose.upgrade_source")
	return v == "infisical" || oldInfisicalKeys(doc)
}

// chooseOptional decides, for each optional provider, whether install
// activates or deactivates it: the flags first; an enabled one is kept;
// Infisical in use in the global release.yaml activates it with a note;
// otherwise a terminal is asked (default no) and any other run is told
// the flag.
func chooseOptional(optional, with, without []string, settingsPath string, global *config.Document, stdout io.Writer, opts options) (activate, deactivate []string) {
	terminal := opts.IsTerminal != nil && opts.IsTerminal() && opts.Stdin != nil
	for _, plugin := range optional {
		switch {
		case slices.Contains(without, plugin):
			deactivate = append(deactivate, plugin)
		case slices.Contains(with, plugin):
			activate = append(activate, plugin)
		case install.Enabled(settingsPath, plugin):
		case plugin == infisicalPlugin && infisicalInUse(global):
			fmt.Fprintln(stdout, "Infisical is in use in your release.yaml: activating the infisical provider.")
			activate = append(activate, plugin)
		case terminal:
			label := optionalLabels[plugin]
			if label == "" {
				label = shortName(plugin)
			}
			fmt.Fprintf(stdout, "Activate the %s provider? [y/N]: ", label)
			line, _ := readAnswer(opts.Stdin)
			if a := strings.ToLower(strings.TrimSpace(line)); a == "y" || a == "yes" {
				activate = append(activate, plugin)
			}
		default:
			fmt.Fprintf(stdout, "Optional provider %s is not active: nerv-release install --with-provider %s\n", plugin, shortName(plugin))
		}
	}
	return activate, deactivate
}

// offerGlobalMigration offers, on a terminal (default no), nerv-release
// migrate --user for the global release.yaml at path when it needs it:
// legacy keys to convert (the old ssh-compose Infisical keys among them)
// or a defaults: block to fold. Any other run, or a no, is told the
// command. It never changes install's exit code (upgrade re-runs install):
// a failure is a warning.
func offerGlobalMigration(path string, stdout io.Writer, opts options) {
	warn := func(what string, err error) {
		fmt.Fprintf(stdout, "Warning: cannot %s %s for the migration offer: %v\n", what, path, err)
	}
	p, err := legacymigrate.Compute(legacymigrate.Options{UserPath: path, ExtensionsFS: extensionsFS(opts)})
	if err != nil {
		warn("read", err)
		return
	}
	fold, err := layered.FoldDefaults(path, time.Now(), true, nil)
	if err != nil {
		warn("read", err)
		return
	}
	if p.Empty() && len(fold.Changes) == 0 {
		return
	}
	if opts.IsTerminal != nil && opts.IsTerminal() && opts.Stdin != nil {
		fmt.Fprintf(stdout, "Migrate %s now? [y/N]: ", path)
		line, _ := readAnswer(opts.Stdin)
		if a := strings.ToLower(strings.TrimSpace(line)); a == "y" || a == "yes" {
			if !p.Empty() {
				if err := applyMigration(p, false, stdout); err != nil {
					warn("migrate", err)
					return
				}
			}
			if len(fold.Changes) > 0 {
				if err := foldUserDefaults(path, fold, false, stdout, opts); err != nil {
					warn("migrate", err)
				}
			}
			return
		}
	}
	fmt.Fprintf(stdout, "%s needs migrating: run nerv-release migrate --user --dry-run to see the steps, then nerv-release migrate --user\n", path)
}
