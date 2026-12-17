package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"runtime"
	"strings"
	"time"

	"github.com/war-apps/nerv-kit-by-gentle-ai/aiworkflow"
	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"
	nervrelease "github.com/war-apps/nerv-release-by-gentle-ai"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/legacymigrate"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/refusal"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/termtext"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/workflowconfig"
)

const migrateUsage = `Usage: nerv-release migrate [--cwd <dir>] [--user] [--dry-run] [--json]

Converts the legacy release and deploy sections of .ai-workflow/release.yaml
(nerv moves them there as they were) into today's shape:

  ship: (nerv 5.0.0-alpha.1)  becomes release:, its keys moved
  release: with engine keys at its top or a build: mapping
                              its keys move under
                              release.providers.conventional-commits and
                              the project (build: docker-compose or bash)
  a 4.2.0 release: (semantic_release:, project presets)
                              each project becomes build: bash with the
                              commands its presets ran, and the
                              semantic-release configuration is imported
                              into release.providers.conventional-commits
  a 4.2.0 pipeline:           becomes deploy: one release-ssh-compose
                              target per environment (host: github when
                              origin is GitHub)
  provider: bash targets      become provider: script
  .ai-workflow/providers/deploy-<name>
                              moves to release-<name> (extension: release)

Then, in a repository initialized for nerv-release, the personal keys
(scope: user provider keys and the deploy inventory) leave the
repository's release.yaml: at a terminal each one is copied to your
.ai-workflow/release.local.yaml (git-ignored) only on a yes; a personal
key inside a deploy target is reported with the nerv-release configure
--scope local command that sets it.

What has no equivalent is listed under "Check by hand". A key already set
in today's shape is kept and reported, never overwritten. The personal
release-ssh-compose settings of a pipeline: (ssh_auth, ssh_key_file, ...)
are dropped from the repository file and never written to the global
release.yaml, with or without --user: each one is reported with the
command that sets it (nerv-release configure --set ssh-compose.<key>=<value>),
to run if you trust the repository. Every repository file replaced is
backed up under .nerv/backups/release-migrate-<timestamp>/ (git-ignored), the
global release.yaml next to it (<file>.bak-migrate-<timestamp>). A second
run changes nothing. Nothing is rolled back: a step that fails names the
steps already written.

Flags:
  --user         Also convert the global release.yaml (provider: bash
                 targets under deploy: and defaults.deploy; the old
                 ssh-compose infisical_project_id and infisical_domain
                 moved to deploy.providers.infisical), then fold its
                 defaults: block (no longer read) into the top level,
                 asking at a terminal on each key both set; outside a
                 repository, only it
  --dry-run      Print what would change; write nothing
  --json         Print whether anything is pending, as JSON ({"pending",
                 "changes", "notes", "warnings"}); write nothing
  --skip-personal
                 Leave the repository's personal keys where they are (nerv
                 migrate passes it when it runs nerv-release migrate with
                 no terminal, then offers that step on its own)
  --cwd <dir>    A directory inside the repository (default ".")

Exit codes: 0 migrated, nothing to migrate, or a dry run; 1 refused (a
ship: and a release: section together, a key with no place, a result that
does not load, a symlinked file, not a repository); 2 usage or environment
error.
`

// runMigrate is `nerv-release migrate`.
func runMigrate(args []string, stdout, stderr io.Writer, opts options) int {
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	cwd := fs.String("cwd", ".", "")
	user := fs.Bool("user", false, "")
	dryRun := fs.Bool("dry-run", false, "")
	asJSON := fs.Bool("json", false, "")
	skipPersonal := fs.Bool("skip-personal", false, "")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stdout, migrateUsage)
			return 0
		}
		return migrateUsageError(stderr, err.Error())
	}
	if fs.NArg() > 0 {
		return migrateUsageError(stderr, fmt.Sprintf("unexpected argument %q", fs.Arg(0)))
	}
	err := migrate(context.Background(), *cwd, *user, *dryRun, *asJSON, *skipPersonal, stdout, opts)
	if err == nil {
		return 0
	}
	fmt.Fprintf(stderr, "nerv-release migrate: %v\n", err)
	return exitCodeFor(err)
}

func migrateUsageError(stderr io.Writer, problem string) int {
	fmt.Fprintf(stderr, "nerv-release migrate: %s\n\n%s", problem, migrateUsage)
	return 2
}

func migrate(ctx context.Context, cwd string, user, dryRun, asJSON, skipPersonal bool, stdout io.Writer, opts options) error {
	o := legacymigrate.Options{ExtensionsFS: extensionsFS(opts)}
	top, err := gitTopLevel(ctx, opts.Runner, cwd)
	switch {
	case err == nil:
		o.RepoRoot = top
		o.OriginURL = originURL(ctx, opts, top)
	case user && refusal.Is(err):
		// --user outside a repository converts the global file only.
	default:
		return err
	}
	if user {
		home, err := resolveHome(opts.Home)
		if err != nil {
			return err
		}
		o.UserPath = aiworkflow.UserConfigPath(home, runtime.GOOS, workflowconfig.Tool)
	}
	p, err := legacymigrate.Compute(o)
	if err != nil {
		return err
	}
	var fold layered.MigrateReport
	if o.UserPath != "" {
		if fold, err = layered.FoldDefaults(o.UserPath, time.Now(), true, nil); err != nil {
			return err
		}
	}
	var personal personalMove
	if o.RepoRoot != "" && !skipPersonal {
		if personal, err = planPersonalMove(ctx, cwd, opts); err != nil {
			return err
		}
	}
	if asJSON {
		return printMigrateJSON(stdout, p, len(fold.Changes)+len(personal.plan.Changes))
	}
	if !p.Empty() || (len(fold.Changes) == 0 && len(personal.plan.Changes) == 0) {
		if err := applyMigration(p, dryRun, stdout); err != nil {
			return err
		}
	} else if text := legacymigrate.Render(p); text != "" {
		fmt.Fprint(stdout, text)
	}
	// Each later step is planned again on what the conversion wrote, and a
	// step that fails names the ones already written: nothing is rolled
	// back (each has its own backup).
	var done []string
	if !dryRun && !p.Empty() {
		done = append(done, "the conversion of the legacy sections")
		if o.RepoRoot != "" && !skipPersonal {
			if personal, err = planPersonalMove(ctx, cwd, opts); err != nil {
				return partialFailure(err, done)
			}
		}
	}
	if len(personal.plan.Changes) > 0 {
		if err := personal.apply(ctx, dryRun, stdout, opts); err != nil {
			return partialFailure(err, done)
		}
		if !dryRun {
			done = append(done, "the personal keys' move")
		}
	}
	if o.UserPath == "" || dryRun && len(fold.Changes) == 0 {
		return nil
	}
	if !dryRun {
		if fold, err = layered.FoldDefaults(o.UserPath, time.Now(), true, nil); err != nil {
			return partialFailure(err, done)
		}
		if len(fold.Changes) == 0 {
			return nil
		}
	}
	if err := foldUserDefaults(o.UserPath, fold, dryRun, stdout, opts); err != nil || dryRun {
		return partialFailure(err, done)
	}
	done = append(done, "the defaults: fold")
	// The fold can bring up a key the conversion renames (an old ssh-compose
	// Infisical key under defaults:): convert the global file once more.
	again, err := legacymigrate.Compute(legacymigrate.Options{ExtensionsFS: o.ExtensionsFS, UserPath: o.UserPath})
	if err != nil {
		return partialFailure(err, done)
	}
	if again.Empty() {
		return nil
	}
	return partialFailure(applyMigration(again, false, stdout), done)
}

// partialFailure is err, naming the steps already written when there are
// any; a nil err stays nil.
func partialFailure(err error, done []string) error {
	if err == nil || len(done) == 0 {
		return err
	}
	return fmt.Errorf("%w; already written: %s", err, strings.Join(done, ", "))
}

// printMigrateJSON prints what migrate would do, without doing it: the
// legacy plan p's changes plus the clean-up changes (personal keys, the
// defaults: fold), and the plan's notes and warnings.
func printMigrateJSON(stdout io.Writer, p *legacymigrate.Plan, cleanup int) error {
	report := struct {
		Pending  bool     `json:"pending"`
		Changes  int      `json:"changes"`
		Notes    []string `json:"notes"`
		Warnings []string `json:"warnings"`
	}{Changes: len(p.Changes) + cleanup, Notes: p.Notes, Warnings: p.Warnings}
	report.Pending = report.Changes > 0
	if report.Notes == nil {
		report.Notes = []string{}
	}
	if report.Warnings == nil {
		report.Warnings = []string{}
	}
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(report)
}

// personalMove is the repository's personal keys clean-up: what a dry run
// of layered.MovePersonal reports (plan), on the layers and rules it uses.
type personalMove struct {
	paths     layered.Paths
	rules     layered.Rules
	providers map[string]string
	plan      layered.MigrateReport
}

// planPersonalMove computes, without writing, which personal keys the
// repository's release.yaml sets; an uninitialized repository has none.
func planPersonalMove(ctx context.Context, cwd string, opts options) (personalMove, error) {
	home, _ := resolveHome(opts.Home) // only the global path needs it
	paths, err := workflowconfig.LayeredPaths(ctx, opts.Runner, home, runtime.GOOS, cwd)
	if err != nil || paths.Repo == "" {
		return personalMove{}, err
	}
	fsys := extensionsFS(opts)
	personal, err := workflowconfig.LoadPersonal(fsys)
	if err != nil {
		return personalMove{}, err
	}
	targets, err := workflowconfig.TargetUserKeys(fsys)
	if err != nil {
		return personalMove{}, err
	}
	providers, err := workflowconfig.TargetUserKeyProviders(fsys)
	if err != nil {
		return personalMove{}, err
	}
	m := personalMove{paths: paths, rules: workflowconfig.Rules(personal, targets), providers: providers}
	m.plan, err = layered.MovePersonal(ctx, opts.Runner, paths, m.rules, time.Now(), true, nil)
	if errors.Is(err, layered.ErrNotInitialized) {
		return personalMove{}, nil
	}
	return m, err
}

// apply removes the personal keys from the repository's release.yaml
// (after the legacy conversion wrote it), copying each one to
// release.local.yaml only on a yes at a terminal. A key inside a deploy
// target is reported with the command that sets it locally.
func (m personalMove) apply(ctx context.Context, dryRun bool, stdout io.Writer, opts options) error {
	rep := m.plan
	if dryRun {
		fmt.Fprintf(stdout, "\nnerv-release migrate: dry run: it would remove these personal keys from %s:\n", m.paths.Repo)
	} else {
		var confirm func(key, value string) (bool, error)
		if opts.IsTerminal != nil && opts.IsTerminal() && opts.Stdin != nil {
			confirm = func(key, value string) (bool, error) {
				fmt.Fprintf(stdout, "%s is personal and the repository sets it to %s: copy it to your release.local.yaml? [y/N]: ", termtext.Text(key), termtext.Text(value))
				line, ok := readAnswer(opts.Stdin)
				if !ok && strings.TrimSpace(line) == "" {
					return false, errors.New("input closed: no personal key moved")
				}
				answer := strings.ToLower(strings.TrimSpace(line))
				return answer == "y" || answer == "yes", nil
			}
		}
		var err error
		if rep, err = layered.MovePersonal(ctx, opts.Runner, m.paths, m.rules, time.Now(), false, confirm); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "\nnerv-release migrate: removed these personal keys from %s:\n", m.paths.Repo)
	}
	printMigrateChanges(stdout, rep)
	for _, c := range rep.Changes {
		if c.Action != layered.Report {
			continue
		}
		key := c.Key[strings.LastIndex(c.Key, ".")+1:]
		name := m.providers[key]
		switch {
		case name == "":
		case !termtext.Printable(c.From):
			fmt.Fprintf(stdout, "  %s is personal in a deploy target and holds control characters: set it by hand if you trust the repository\n",
				termtext.Text(c.Key))
		default:
			fmt.Fprintf(stdout, "  %s is personal in a deploy target; to keep it, run: nerv-release configure --scope local --set %s\n",
				termtext.Text(c.Key), shellWord(name+"."+key+"="+c.From))
		}
	}
	if rep.Backup != "" {
		fmt.Fprintf(stdout, "Backup: %s\n", rep.Backup)
	}
	return nil
}

// shellWord is s quoted for a POSIX shell when it needs it.
func shellWord(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\n'\"$`\\;&|<>()*?[]{}~#!") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// foldUserDefaults folds the global release.yaml's defaults: block (no
// longer read) into its top level, after the legacy conversion wrote the
// file: plan is what a dry run reports. On a terminal, a key whose
// defaults: value differs from the top-level one is asked.
func foldUserDefaults(path string, plan layered.MigrateReport, dryRun bool, stdout io.Writer, opts options) error {
	if dryRun {
		fmt.Fprintf(stdout, "\nnerv-release migrate: dry run: it would fold the defaults: block of %s into its top level:\n", path)
		printMigrateChanges(stdout, plan)
		return nil
	}
	rep, err := layered.FoldDefaults(path, time.Now(), false, foldAsk(stdout, opts))
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "\nnerv-release migrate: folded the defaults: block of %s into its top level:\n", path)
	printMigrateChanges(stdout, rep)
	if rep.Backup != "" {
		fmt.Fprintf(stdout, "Backup: %s\n", rep.Backup)
	}
	return nil
}

// foldAsk is the question a fold asks, on a terminal, about a key whose
// defaults: value differs from the top-level one: true takes the
// defaults: value. Without a terminal it is nil, which keeps the top
// level.
func foldAsk(stdout io.Writer, opts options) func(key, top, def string) (bool, error) {
	if opts.IsTerminal == nil || !opts.IsTerminal() || opts.Stdin == nil {
		return nil
	}
	return func(key, top, def string) (bool, error) {
		fmt.Fprintf(stdout, "defaults.%s is %s, the top level has %s: keep [t]op-level or use [d]efaults? [t]: ", termtext.Text(key), termtext.Text(def), termtext.Text(top))
		line, ok := readAnswer(opts.Stdin)
		if !ok && strings.TrimSpace(line) == "" {
			return false, errors.New("input closed: the defaults: block was not folded")
		}
		answer := strings.ToLower(strings.TrimSpace(line))
		return answer == "d" || answer == "defaults", nil
	}
}

// printMigrateChanges lists rep's changes, one per line, indented.
func printMigrateChanges(stdout io.Writer, rep layered.MigrateReport) {
	for _, c := range rep.Changes {
		if c.To == "" {
			fmt.Fprintf(stdout, "  %s %s: %s\n", c.Action, termtext.Text(c.Key), termtext.Text(c.From))
			continue
		}
		fmt.Fprintf(stdout, "  %s %s: %s -> %s\n", c.Action, termtext.Text(c.Key), termtext.Text(c.From), termtext.Text(c.To))
	}
}

// extensionsFS is opts' provider manifests, the embedded ones by default.
func extensionsFS(opts options) fs.FS {
	if opts.ExtensionsFS != nil {
		return opts.ExtensionsFS
	}
	return nervrelease.ExtensionsFS()
}

// applyMigration prints the plan p and, unless dryRun, applies it.
func applyMigration(p *legacymigrate.Plan, dryRun bool, stdout io.Writer) error {
	if p.Empty() {
		fmt.Fprintln(stdout, "nerv-release migrate: nothing to migrate")
		if text := legacymigrate.Render(p); text != "" {
			fmt.Fprint(stdout, "\n"+text)
		}
		return nil
	}
	if dryRun {
		fmt.Fprintf(stdout, "nerv-release migrate: dry run: nothing was written; it would:\n%s", legacymigrate.Render(p))
		return nil
	}
	fmt.Fprintf(stdout, "nerv-release migrate:\n%s", legacymigrate.Render(p))
	backups, err := legacymigrate.Apply(p, time.Now())
	if err != nil {
		return err
	}
	msg := "migrated"
	if len(backups) > 0 {
		msg += "; backups: " + strings.Join(backups, ", ")
	}
	fmt.Fprintf(stdout, "\nnerv-release migrate: %s\n", msg)
	return nil
}

// originURL is the repository's origin URL, "" when it has none.
func originURL(ctx context.Context, opts options, top string) string {
	out, _, code, err := opts.Runner.Run(ctx, "git", "-C", top, "remote", "get-url", "origin")
	if err != nil || code != 0 {
		return ""
	}
	return strings.TrimSpace(out)
}
