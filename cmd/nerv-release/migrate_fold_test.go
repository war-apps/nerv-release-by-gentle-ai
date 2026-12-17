package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"
)

// writeGlobalRelease writes the world's global release.yaml.
func (w migrateWorld) writeGlobalRelease(content string) string {
	w.t.Helper()
	path := w.globalPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		w.t.Fatal(err)
	}
	return path
}

// migrateAtTerminal runs migrate as at a terminal answering answers.
func (w migrateWorld) migrateAtTerminal(answers string, args ...string) (int, string, string) {
	w.t.Helper()
	var stdout, stderr bytes.Buffer
	opts := testOptions(w.home)
	opts.Runner = runner.ExecRunner{}
	opts.Home = w.home
	opts.IsTerminal = func() bool { return true }
	opts.Stdin = strings.NewReader(answers)
	code := run(append([]string{"migrate", "--cwd", w.root}, args...), &stdout, &stderr, opts)
	return code, stdout.String(), stderr.String()
}

func TestMigrateUser_FoldsDefaults(t *testing.T) {
	w := newMigrateWorld(t, "", nil)
	path := w.writeGlobalRelease("defaults:\n  deploy:\n    git:\n      remote: up\n")

	out := w.mustMigrate("--user")
	containsAll(t, "stdout", out, "  move deploy: defaults.deploy -> deploy")
	got := yamlMap(t, w.read(path))
	if _, ok := got["defaults"]; ok {
		t.Errorf("defaults: is still there:\n%s", w.read(path))
	}
	deploy, _ := got["deploy"].(map[string]any)
	git, _ := deploy["git"].(map[string]any)
	if git["remote"] != "up" {
		t.Errorf("deploy.git.remote = %v:\n%s", git["remote"], w.read(path))
	}
	if b := backups(t, path); len(b) != 1 {
		t.Errorf("backups = %v, want one", b)
	}
}

func TestMigrateUser_FoldAsksOnConflict(t *testing.T) {
	w := newMigrateWorld(t, "", nil)
	path := w.writeGlobalRelease("deploy:\n  git:\n    remote: origin\ndefaults:\n  deploy:\n    git:\n      remote: up\n")

	code, out, stderr := w.migrateAtTerminal("d\n", "--user")
	if code != 0 {
		t.Fatalf("exit %d, stderr %s", code, stderr)
	}
	containsAll(t, "stdout", out, "defaults.deploy.git.remote is up, the top level has origin: keep [t]op-level or use [d]efaults? [t]: ")
	if got := w.read(path); got != "deploy:\n  git:\n    remote: up\n" {
		t.Errorf("global = %q", got)
	}
}

func TestMigrateUser_DryRunFoldsNothing(t *testing.T) {
	w := newMigrateWorld(t, "", nil)
	original := "defaults:\n  deploy:\n    git:\n      remote: up\n"
	path := w.writeGlobalRelease(original)

	out := w.mustMigrate("--user", "--dry-run")
	containsAll(t, "stdout", out, "  move deploy: defaults.deploy -> deploy")
	if w.read(path) != original {
		t.Error("a dry run changed the global file")
	}
	if b := backups(t, path); len(b) != 0 {
		t.Errorf("backups = %v", b)
	}
}

func TestMigrateUser_FoldsDefaultsAfterTheInfisicalKeysMove(t *testing.T) {
	w := newMigrateWorld(t, "", nil)
	path := w.writeGlobalRelease("deploy:\n  providers:\n    ssh-compose:\n      infisical_project_id: p1\ndefaults:\n  deploy:\n    git:\n      remote: up\n")

	w.mustMigrate("--user")
	text := w.read(path)
	containsNone(t, "global", text, "infisical_project_id", "defaults:")
	containsAll(t, "global", text, "project_id: p1", "remote: up")
}

func TestMigrateUser_NoDefaultsSaysNothingToMigrate(t *testing.T) {
	w := newMigrateWorld(t, "", nil)
	w.writeGlobalRelease("deploy:\n  git:\n    remote: up\n")

	out := w.mustMigrate("--user")
	containsAll(t, "stdout", out, "nerv-release migrate: nothing to migrate")
	containsNone(t, "stdout", out, "defaults")
}

// The fold runs after the conversion: a key the fold brings up to the top
// level (here an old ssh-compose Infisical key under defaults:) is
// converted too, in the same run, not left for deploy to refuse.
func TestMigrateUser_ConvertsWhatTheFoldBringsUp(t *testing.T) {
	w := newMigrateWorld(t, "", nil)
	path := w.writeGlobalRelease("defaults:\n  deploy:\n    providers:\n      ssh-compose:\n        infisical_project_id: p-1\n")

	w.mustMigrate("--user")
	got := w.read(path)
	if strings.Contains(got, "infisical_project_id") || strings.Contains(got, "defaults") {
		t.Errorf("global release.yaml still holds an old key:\n%s", got)
	}
	containsAll(t, "global release.yaml", got, "project_id: p-1")
	if code, out, stderr := w.migrate("--user", "--json"); code != 0 || !strings.Contains(out, `"pending": false`) {
		t.Errorf("a second run still has work: exit %d\n%s%s", code, out, stderr)
	}
}
