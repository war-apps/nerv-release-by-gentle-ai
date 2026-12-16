package configure

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/war-apps/nerv-kit-by-gentle-ai/atomicfile"
	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/config"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/workflowconfig"
)

// ErrPersonalInRepo refuses a personal key for the repository file: a
// committed file must never set anyone's personal settings.
var ErrPersonalInRepo = errors.New("personal key in the repository file")

// ErrNotInitialized refuses a repository or local save outside a
// repository initialized for nerv-release.
var ErrNotInitialized = errors.New("repository not initialized for nerv-release")

type personalError struct{ key string }

func (e personalError) Error() string {
	return e.key + " is personal: save it with --scope local or --scope global"
}

func (e personalError) Is(target error) bool { return target == ErrPersonalInRepo }

// ParseScope reads a --scope value.
func ParseScope(s string) (layered.Layer, error) {
	switch layered.Layer(s) {
	case layered.Global, layered.Repo, layered.Local:
		return layered.Layer(s), nil
	}
	return "", fmt.Errorf("unknown scope %q: use global, repo or local", s)
}

// setItem is one validated key: its user-facing name
// (<provider>.<key>), its dotted path in release.yaml, its value as
// written and whether it is personal (scope: user).
type setItem struct {
	key, path, value string
	personal         bool
}

// paths is deps.Paths, or the global file alone when none were resolved.
func (d Deps) paths() layered.Paths {
	if d.Paths.Global != "" {
		return d.Paths
	}
	return layered.Paths{Tool: workflowconfig.Tool, Global: d.GlobalPath}
}

// targetPath is the file scope writes.
func targetPath(paths layered.Paths, scope layered.Layer) string {
	switch scope {
	case layered.Repo:
		return paths.Repo
	case layered.Local:
		return paths.Local
	}
	return paths.Global
}

// checkScope refuses what scope cannot hold: a personal key in the
// repository file (ErrPersonalInRepo), and a repository or local save
// outside an initialized repository (ErrNotInitialized).
func checkScope(paths layered.Paths, scope layered.Layer, items []setItem) error {
	switch scope {
	case layered.Global:
		return nil
	case layered.Repo, layered.Local:
	default:
		return fmt.Errorf("unknown scope %q", scope)
	}
	if paths.Repo == "" {
		return ErrNotInitialized
	}
	if scope == layered.Repo {
		for _, it := range items {
			if it.personal {
				return personalError{it.key}
			}
		}
	}
	return nil
}

// saveItems writes items to the file of scope in one write, keeping the
// rest of the file, and reports each key's previous value in that file.
func saveItems(deps Deps, paths layered.Paths, scope layered.Layer, items []setItem) ([]SetResult, error) {
	if err := checkScope(paths, scope, items); err != nil {
		return nil, err
	}
	target := targetPath(paths, scope)
	doc, previous, err := loadDocument(target)
	if err != nil {
		return nil, err
	}
	var results []SetResult
	for _, it := range items {
		old, _ := doc.Scalar(it.path)
		results = append(results, SetResult{Key: it.key, Old: old, New: it.value})
		doc.SetScalar(it.path, it.value)
	}
	if _, err := writeScoped(deps, paths, scope, doc, previous); err != nil {
		return nil, err
	}
	return results, nil
}

// writeScoped writes doc to the file of scope when it changed. A
// repository or local write is first checked against symlinks
// (config.CheckRepoWrite); a local write makes git ignore local files. An
// existing file is backed up once, except the repository file: git
// history is its backup. The global and local files, which hold personal
// keys, are written mode 0600, the repository file 0644.
func writeScoped(deps Deps, paths layered.Paths, scope layered.Layer, doc *config.Document, previous []byte) (backup string, err error) {
	target, mode := targetPath(paths, scope), fs.FileMode(0o600)
	if scope == layered.Repo {
		mode = 0o644
	}
	updated := doc.String()
	if previous == nil {
		// The editor separates an appended block from what precedes it;
		// a new file has nothing before it.
		updated = strings.TrimLeft(updated, "\r\n")
	}
	if updated == string(previous) {
		return "", nil
	}
	if scope != layered.Global {
		if err := config.CheckRepoWrite(paths.Root, paths.Global, target); err != nil {
			return "", err
		}
	}
	if scope == layered.Local {
		if _, err := layered.EnsureIgnored(context.Background(), deps.Runner, paths.Root); err != nil {
			return "", err
		}
	}
	if previous == nil {
		return "", atomicfile.Write(target, []byte(updated), mode)
	}
	backup, err = atomicfile.Save(target, []byte(updated), atomicfile.Options{Now: deps.now(), BackupSuffix: "bak-configure-"})
	if err != nil {
		return "", err
	}
	if err := os.Chmod(target, mode); err != nil {
		return "", err
	}
	if scope == layered.Repo && backup != "" {
		if err := os.Remove(backup); err != nil {
			return "", err
		}
		backup = ""
	}
	return backup, nil
}
