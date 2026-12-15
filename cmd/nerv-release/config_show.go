package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"

	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"

	nervrelease "github.com/war-apps/nerv-release-by-gentle-ai"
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
