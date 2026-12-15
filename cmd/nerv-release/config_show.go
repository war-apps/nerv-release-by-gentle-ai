package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"

	"github.com/war-apps/nerv-kit-by-gentle-ai/aiworkflow"
	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"

	nervrelease "github.com/war-apps/nerv-release-by-gentle-ai"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/deploy"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/deployrun"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/workflowconfig"
)

const configShowUsage = "usage: nerv-release config show [--json] [--cwd <dir>]\n"

// runConfig dispatches nerv-release config's subcommands; only show today.
func runConfig(args []string, stdout, stderr io.Writer, opts options) int {
	if len(args) == 0 || args[0] != "show" {
		fmt.Fprint(stderr, configShowUsage)
		return 2
	}
	fs := flag.NewFlagSet("config show", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Bool("json", false, "")
	cwd := fs.String("cwd", "", "")
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() > 0 {
		fmt.Fprint(stderr, configShowUsage)
		return 2
	}
	_, res, _, err := resolveConfig(context.Background(), opts, *cwd)
	if err != nil {
		fmt.Fprintf(stderr, "nerv-release config show: %v\n", err)
		return 1
	}
	data, err := res.JSON()
	if err != nil {
		fmt.Fprintf(stderr, "nerv-release config show: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, string(data))
	return 0
}

// resolveConfig resolves release.yaml's layers for dir (the working
// directory when empty): the merged Config the loaders parse, the kit's
// Resolved (values, sources, warnings) and the layer paths.
func resolveConfig(ctx context.Context, opts options, dir string) (workflowconfig.Config, layered.Resolved, layered.Paths, error) {
	if dir == "" {
		var err error
		if dir, err = os.Getwd(); err != nil {
			return workflowconfig.Config{}, layered.Resolved{}, layered.Paths{}, err
		}
	}
	home, err := resolveHome(opts.Home)
	if err != nil {
		return workflowconfig.Config{}, layered.Resolved{}, layered.Paths{}, err
	}
	r := opts.Runner
	if r == nil {
		r = defaultOptions().Runner
	}
	paths, err := workflowconfig.LayeredPaths(ctx, r, home, runtime.GOOS, dir)
	if err != nil {
		return workflowconfig.Config{}, layered.Resolved{}, layered.Paths{}, err
	}
	cfg, res, err := loadLayers(opts, paths)
	return cfg, res, paths, err
}

// loadLayers resolves the layers of paths with the personal keys the
// extensions' manifests declare.
func loadLayers(opts options, paths layered.Paths) (workflowconfig.Config, layered.Resolved, error) {
	fsys := opts.ExtensionsFS
	if fsys == nil {
		fsys = nervrelease.ExtensionsFS()
	}
	personal, err := workflowconfig.LoadPersonal(fsys)
	if err != nil {
		return workflowconfig.Config{}, layered.Resolved{}, err
	}
	targets, err := workflowconfig.TargetUserKeys(fsys)
	if err != nil {
		return workflowconfig.Config{}, layered.Resolved{}, err
	}
	return workflowconfig.LoadLayered(paths, personal, targets)
}

// warnLayers prints each warning of the layer resolution to stderr.
func warnLayers(stderr io.Writer, warnings []string) {
	for _, w := range warnings {
		fmt.Fprintf(stderr, "nerv-release: warning: %s\n", w)
	}
}

// configDigest is the sha256 of top's resolved configuration (the merged
// layers, rendered, and their warnings), printing the warnings to stderr:
// a build is reused only when it was made with the same configuration.
// When the layers cannot be resolved it hashes the repository file alone,
// as before the layers.
func configDigest(ctx context.Context, opts options, top string, stderr io.Writer) string {
	h := sha256.New()
	cfg, res, _, err := resolveConfig(ctx, opts, top)
	if err != nil {
		data, _ := os.ReadFile(aiworkflow.ProjectConfigPath(top, workflowconfig.Tool))
		h.Write(data)
		return hex.EncodeToString(h.Sum(nil))
	}
	warnLayers(stderr, res.Warnings)
	io.WriteString(h, cfg.Project.String())
	for _, w := range res.Warnings {
		io.WriteString(h, "\x00"+w)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// personalConfig resolves the layers for dir (the working directory when
// empty) for a command that reads personal keys: they can only come from
// the local or the global layer. A key still set where it moved from is
// refused, naming its new place. The warnings go to stderr when it is not
// nil.
func personalConfig(opts options, dir string, stderr io.Writer) (workflowconfig.Config, layered.Paths, error) {
	cfg, res, paths, err := resolveConfig(context.Background(), opts, dir)
	if err != nil {
		return workflowconfig.Config{}, layered.Paths{}, err
	}
	if stderr != nil {
		warnLayers(stderr, res.Warnings)
	}
	if err := workflowconfig.RefuseMovedUserKeys(cfg.User, personalPlaces(paths)); err != nil {
		return workflowconfig.Config{}, layered.Paths{}, err
	}
	return cfg, paths, nil
}

// personalPlaces names where personal keys are read from: the local file
// (when the repository is initialized) and the global one.
func personalPlaces(p layered.Paths) string {
	if p.Local != "" {
		return p.Local + " or " + p.Global
	}
	return p.Global
}

// layeredInventory is the deploy inventory (deploy.servers and
// deploy.instances) of the user's own layers for dir: the repository's
// local release.local.yaml over the global release.yaml. A deploy passes
// its repository as dir (deployrun.RepoRootEnv); empty means the working
// directory.
func layeredInventory(opts options, dir string) (deploy.Inventory, error) {
	wc, paths, err := personalConfig(opts, dir, nil)
	if err != nil {
		return deploy.Inventory{}, err
	}
	inv, err := deploy.ParseInventory([]byte(wc.User.String()))
	if err != nil {
		return deploy.Inventory{}, fmt.Errorf("%s: %w", personalPlaces(paths), err)
	}
	return inv, nil
}

// namedRepoRoot is the repository a deploy names to the providers it runs
// in its workspace (deployrun.RepoRootEnv), read from the real environment
// unless a test injects Getenv; empty means the working directory.
func namedRepoRoot(opts options) string {
	if opts.Getenv != nil {
		return opts.Getenv(deployrun.RepoRootEnv)
	}
	return os.Getenv(deployrun.RepoRootEnv)
}
