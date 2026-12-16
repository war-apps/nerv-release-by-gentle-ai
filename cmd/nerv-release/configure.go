package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/war-apps/nerv-kit-by-gentle-ai/aiworkflow"
	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"

	nervrelease "github.com/war-apps/nerv-release-by-gentle-ai"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/configure"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/install"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/workflowconfig"
)

const configureUsage = `Usage: nerv-release configure [--print] [--json] [--set key=value] [--scope global|repo|local] [--cwd <dir>] [--answers <file>]

With no mode flag: on a terminal, runs the interactive wizard (for every
provider with a scope: user key, asks whether to configure it, then
prompts each key with its manifest prompt and current value or
default, with a diff and a confirmation before writing); without a
terminal, prints the current configuration and how to set a key (no
prompts). When the optional infisical provider is active (nerv-release
install --with-provider infisical), the wizard first asks the deploy
data source of upgrade-check (config or infisical) and asks the
infisical keys (deploy.providers.infisical.project_id and domain) only
when infisical is chosen; --set infisical.<key>=<value> sets them even
before the provider is active.

--print            Print the global release.yaml: its config path,
                    every scope: user key's resolved value, and every
                    known provider's config schema.
--json             Render --print as JSON instead of text.
--set key=value    Set one provider's key (<provider>.<key>). May be
                    given more than once.
--scope <scope>    Where --set and the wizard save: global (default, the
                    global release.yaml), repo (the repository's
                    .ai-workflow/release.yaml; scope: repo keys only) or
                    local (.ai-workflow/release.local.yaml, only you; git
                    is made to ignore it). On a terminal in an initialized
                    repository the wizard asks instead.
--cwd <dir>        The repository --scope repo|local saves to (default:
                    the working directory).
--answers <file>   Drive the interactive wizard from a file instead of
                    a real terminal, one answer per line. A missing
                    file is treated as empty.
`

// stringList is a repeatable flag.Value, for --set.
type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

// runConfigure is `nerv-release configure` (R-S2, U6).
func runConfigure(args []string, stdout, stderr io.Writer, opts options) int {
	fs := flag.NewFlagSet("configure", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	printFlag := fs.Bool("print", false, "")
	jsonFlag := fs.Bool("json", false, "")
	answersFlag := fs.String("answers", "", "")
	scopeFlag := fs.String("scope", "", "")
	cwdFlag := fs.String("cwd", "", "")
	var sets stringList
	fs.Var(&sets, "set", "")
	if err := fs.Parse(args); err != nil {
		fmt.Fprint(stderr, configureUsage)
		return 2
	}

	home, err := resolveHome(opts.Home)
	if err != nil {
		fmt.Fprintf(stderr, "nerv-release configure: %v\n", err)
		return 2
	}
	deps := configureDeps(home)
	deps.Runner = opts.Runner
	if deps.Runner == nil {
		deps.Runner = defaultOptions().Runner
	}

	scope := layered.Global
	if *scopeFlag != "" {
		if scope, err = configure.ParseScope(*scopeFlag); err != nil {
			fmt.Fprintf(stderr, "nerv-release configure: %v\n", err)
			return 2
		}
		if len(sets) == 0 && (*printFlag || *jsonFlag) {
			fmt.Fprintln(stderr, "nerv-release configure: --scope applies to --set and the interactive wizard")
			return 2
		}
	}
	dir := *cwdFlag
	if dir == "" {
		if dir, err = os.Getwd(); err != nil {
			fmt.Fprintf(stderr, "nerv-release configure: %v\n", err)
			return 1
		}
	}
	// The repository's layers are resolved only to save there or to ask
	// where to save: printing and a global save never read the repository,
	// so a broken or tracked local file cannot stop them.
	terminalWizard := len(sets) == 0 && !*printFlag && !*jsonFlag && *answersFlag == "" &&
		opts.IsTerminal != nil && opts.IsTerminal() && opts.Stdin != nil
	paths := layered.Paths{Tool: workflowconfig.Tool, Global: deps.GlobalPath}
	if scope != layered.Global || terminalWizard {
		if paths, err = workflowconfig.LayeredPaths(context.Background(), deps.Runner, home, runtime.GOOS, dir); err != nil {
			fmt.Fprintf(stderr, "nerv-release configure: %v\n", err)
			return 1
		}
	}
	deps.Paths, deps.Scope = paths, layered.Layer(*scopeFlag)

	for _, kv := range sets {
		result, err := configure.SetScoped(deps, paths, scope, kv)
		switch {
		case errors.Is(err, configure.ErrPersonalInRepo):
			fmt.Fprintf(stderr, "nerv-release configure: %v\n", err)
			return 2
		case errors.Is(err, configure.ErrNotInitialized):
			fmt.Fprintf(stderr, "nerv-release configure: %s is not initialized for nerv-release: run nerv-release init\n", dir)
			return 1
		case err != nil:
			fmt.Fprintf(stderr, "nerv-release configure: %v\n", err)
			return 1
		}
		line := fmt.Sprintf("%s: %s -> %s", result.Key, orDash(result.Old), result.New)
		switch scope {
		case layered.Repo:
			line += fmt.Sprintf(" [repo: %s]", paths.Repo)
		case layered.Local:
			line += fmt.Sprintf(" [local: %s]", paths.Local)
		}
		fmt.Fprintln(stdout, line)
	}

	flagMode := len(sets) > 0 || *printFlag || *jsonFlag
	if flagMode {
		if len(sets) > 0 && !*printFlag && !*jsonFlag {
			return 0
		}
		return printConfigure(deps, stdout, stderr, *jsonFlag)
	}

	// No mode flag: the interactive wizard, driven by --answers when
	// given, otherwise the real terminal; without either, print the
	// current configuration and how to set a key (no prompts).
	switch {
	case *answersFlag != "":
		in, err := openAnswersFile(*answersFlag)
		if err != nil {
			fmt.Fprintf(stderr, "nerv-release configure: %v\n", err)
			return 2
		}
		return runConfigureWizard(deps, in, stdout, stderr, dir)
	case opts.IsTerminal != nil && opts.IsTerminal() && opts.Stdin != nil:
		deps.AskScope = true
		return runConfigureWizard(deps, opts.Stdin, stdout, stderr, dir)
	default:
		if code := printConfigure(deps, stdout, stderr, false); code != 0 {
			return code
		}
		fmt.Fprintln(stdout, "\nstdin is not a terminal: set a key with --set key=value, or run on a terminal (or with --answers <file>) to configure interactively.")
		return 0
	}
}

// runConfigureWizard runs the interactive wizard against in, reporting
// configure.ErrInputClosed (a genuinely exhausted reader, such as an
// --answers file that ran out) as a refusal that wrote nothing. A --scope
// repo is misuse (exit 2): the wizard sets personal keys only.
func runConfigureWizard(deps configure.Deps, in io.Reader, stdout, stderr io.Writer, dir string) int {
	_, err := configure.RunWizard(deps, in, stdout)
	switch {
	case errors.Is(err, configure.ErrPersonalInRepo):
		fmt.Fprintf(stderr, "nerv-release configure: %v\n", err)
		return 2
	case errors.Is(err, configure.ErrNotInitialized):
		fmt.Fprintf(stderr, "nerv-release configure: %s is not initialized for nerv-release: run nerv-release init\n", dir)
		return 1
	case err != nil:
		fmt.Fprintf(stderr, "nerv-release configure: %v\n", err)
		return 1
	}
	return 0
}

// openAnswersFile reads path's whole content up front (small text
// files, one answer per line). A missing file is treated as an empty
// answers file -- never an error.
func openAnswersFile(path string) (io.Reader, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return strings.NewReader(""), nil
		}
		return nil, err
	}
	return bytes.NewReader(data), nil
}

func printConfigure(deps configure.Deps, stdout, stderr io.Writer, asJSON bool) int {
	out, err := configure.Print(deps)
	if err != nil {
		fmt.Fprintf(stderr, "nerv-release configure: %v\n", err)
		return 1
	}
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(out); err != nil {
			fmt.Fprintf(stderr, "nerv-release configure: %v\n", err)
			return 1
		}
		return 0
	}
	printConfigureText(stdout, out)
	return 0
}

func configureDeps(home string) configure.Deps {
	settingsPath := filepath.Join(home, ".claude", "settings.json")
	return configure.Deps{
		GlobalPath:   aiworkflow.UserConfigPath(home, runtime.GOOS, workflowconfig.Tool),
		ExtensionsFS: nervrelease.ExtensionsFS(),
		Now:          time.Now,
		ActiveProviders: func() []string {
			optional, _ := install.OptionalProviders(nervrelease.ProvidersFS())
			return slices.DeleteFunc(optional, func(name string) bool { return !install.Enabled(settingsPath, name) })
		},
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func printConfigureText(stdout io.Writer, out configure.PrintOutput) {
	fmt.Fprintf(stdout, "config_path: %s\n", out.ConfigPath)
	fmt.Fprintln(stdout, "values:")
	for _, kv := range out.Values {
		state := "default"
		if kv.Set {
			state = "set"
		}
		fmt.Fprintf(stdout, "  %s: %s (%s)\n", kv.Path, orDash(kv.Value), state)
	}
	fmt.Fprintln(stdout, "providers:")
	for _, p := range out.Providers {
		fmt.Fprintf(stdout, "  - %s (slot %s)\n", p.Name, p.Slot)
		for _, c := range p.Config {
			fmt.Fprintf(stdout, "      %s.%s  scope=%s type=%s\n", p.Name, c.Key, c.Scope, c.Type)
		}
	}
}
