package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type migrateJSON struct {
	Pending  bool     `json:"pending"`
	Changes  int      `json:"changes"`
	Notes    []string `json:"notes"`
	Warnings []string `json:"warnings"`
}

func decodeMigrateJSON(t *testing.T, out string) migrateJSON {
	t.Helper()
	var got migrateJSON
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if got.Notes == nil || got.Warnings == nil {
		t.Errorf("notes and warnings must be arrays: %s", out)
	}
	return got
}

func TestMigrate_JSONReportsPending(t *testing.T) {
	w := newMigrateWorld(t, "", map[string]string{releaseYAMLRel: personalRepo})
	path := w.writeGlobalRelease("defaults:\n  deploy:\n    git:\n      remote: up\n")
	before := w.hash()

	got := decodeMigrateJSON(t, w.mustMigrate("--user", "--json"))
	// The two personal keys and the defaults: fold.
	if !got.Pending || got.Changes != 3 {
		t.Errorf("got %+v, want pending with 3 changes", got)
	}
	if w.hash() != before {
		t.Error("--json wrote something")
	}
	if b := backups(t, path); len(b) != 0 {
		t.Errorf("backups = %v", b)
	}
}

func TestMigrate_JSONNothingPending(t *testing.T) {
	w := newMigrateWorld(t, "", map[string]string{"README.md": "x\n"})

	got := decodeMigrateJSON(t, w.mustMigrate("--user", "--json"))
	if got.Pending || got.Changes != 0 {
		t.Errorf("got %+v, want nothing pending", got)
	}
}

func TestInstall_OffersGlobalMigrationForDefaults(t *testing.T) {
	// The Infisical provider offer comes first: n; then the migration: y.
	opts := fakeInstallOptions(t, true, "n\ny\n")
	path := writeGlobal(t, opts.Home, "defaults:\n  deploy:\n    git:\n      remote: up\n")
	stdout, _ := installRun(t, opts, 0, "--no-configure")
	if !strings.Contains(stdout, "Migrate "+path+" now? [y/N]: ") {
		t.Errorf("stdout = %q, want the migration offer", stdout)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "defaults:") || !strings.Contains(string(data), "remote: up") {
		t.Errorf("global release.yaml =\n%s", data)
	}
}

func TestInstall_GlobalMigrationDefaultIsNo(t *testing.T) {
	opts := fakeInstallOptions(t, true, "\n")
	global := "defaults:\n  deploy:\n    git:\n      remote: up\n"
	path := writeGlobal(t, opts.Home, global)
	stdout, _ := installRun(t, opts, 0, "--no-configure")
	if data, _ := os.ReadFile(path); string(data) != global {
		t.Errorf("the global file changed on an empty answer:\n%s", data)
	}
	if !strings.Contains(stdout, "run nerv-release migrate --user --dry-run to see the steps, then nerv-release migrate --user") {
		t.Errorf("stdout = %q, want the migrate hint", stdout)
	}
}

func TestInstall_NoTerminalHint(t *testing.T) {
	opts := fakeInstallOptions(t, false, "")
	global := "defaults:\n  deploy:\n    git:\n      remote: up\n"
	path := writeGlobal(t, opts.Home, global)
	stdout, _ := installRun(t, opts, 0, "--no-configure")
	if data, _ := os.ReadFile(path); string(data) != global {
		t.Errorf("the global file changed without a terminal:\n%s", data)
	}
	want := path + " needs migrating: run nerv-release migrate --user --dry-run to see the steps, then nerv-release migrate --user"
	if !strings.Contains(stdout, want) {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

func TestInstall_NothingToMigrateSaysNothing(t *testing.T) {
	opts := fakeInstallOptions(t, true, "")
	writeGlobal(t, opts.Home, "deploy:\n  git:\n    remote: up\n")
	stdout, _ := installRun(t, opts, 0, "--no-configure")
	if strings.Contains(stdout, "migrat") {
		t.Errorf("stdout = %q, mentions a migration with nothing to migrate", stdout)
	}
}

// A global release.yaml install cannot read is a warning, never a failed
// install: upgrade re-runs install and would fail after replacing the
// binary.
func TestInstall_UnreadableGlobalIsAWarning(t *testing.T) {
	opts := fakeInstallOptions(t, true, "n\n")
	path := writeGlobal(t, opts.Home, "deploy: [unclosed\n")
	stdout, _ := installRun(t, opts, 0, "--no-configure")
	if want := "Warning: cannot read " + path + " for the migration offer: "; !strings.Contains(stdout, want) {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}
