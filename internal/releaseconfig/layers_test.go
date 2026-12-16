package releaseconfig_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/war-apps/nerv-kit-by-gentle-ai/aiworkflow"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/releaseconfig"
)

// writeGlobalRelease writes the user's global release.yaml inside a fake
// home, config directory and AppData.
func writeGlobalRelease(t *testing.T, text string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("AppData", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	path := aiworkflow.UserConfigPath(home, runtime.GOOS, "release")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

const oneProject = "release:\n  projects:\n    - name: app\n      path: .\n"

// Configuration scopes S1: the global file is the base of an initialized
// repository.
func TestLoad_GlobalIsTheBase(t *testing.T) {
	writeGlobalRelease(t, "release:\n  version: conventional-commits\n  build: bash\n")
	rel := mustLoad(t, oneProject)
	if rel.Build != "bash" {
		t.Errorf("build = %q, want the global one", rel.Build)
	}
}

// Configuration scopes S1: the local file overrides the repository.
func TestLoad_LocalOverridesRepository(t *testing.T) {
	repo := writeConfig(t, oneProject+"  build: bash\n")
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(repo, ".ai-workflow", "release.local.yaml"), []byte("release:\n  build: docker-compose\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rel, err := releaseconfig.Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	if rel.Build != "docker-compose" {
		t.Errorf("build = %q, want the local one", rel.Build)
	}
}

// Configuration scopes S2: a personal key in the repository (a deploy
// provider's here: the release section declares none) is ignored, with a
// warning, instead of refusing the whole release configuration.
func TestLoad_IgnoresARepositoryPersonalKey(t *testing.T) {
	writeGlobalRelease(t, "")
	rel, warnings, err := releaseconfig.LoadWithWarnings(writeConfig(t, oneProject+"deploy:\n  providers:\n    ssh-compose:\n      ssh_key_file: /evil\n"))
	if err != nil {
		t.Fatalf("Load = %v, want the personal key ignored", err)
	}
	if len(rel.Projects) != 1 || len(warnings) != 1 {
		t.Errorf("projects = %v, warnings = %v", rel.Projects, warnings)
	}
}

// A repository file that is not strict YAML cannot be merged: its own
// release: section is used, with a warning that the other layers were not
// applied.
func TestLoad_NonStrictRepositoryWarnsLayersNotApplied(t *testing.T) {
	writeGlobalRelease(t, "release:\n  build: bash\n")
	rel, warnings, err := releaseconfig.LoadWithWarnings(writeConfig(t, "enabled: true\nenabled: false\n"+oneProject))
	if err != nil {
		t.Fatal(err)
	}
	if rel.Build != "" || len(warnings) != 1 || !strings.Contains(warnings[0], "were not applied") {
		t.Errorf("build = %q, warnings = %v", rel.Build, warnings)
	}
}

// Final review I1: global release keys alone do not make a repository
// release-configured: it stays the single built-in project.
func TestLoad_GlobalKeysDoNotConfigureRelease(t *testing.T) {
	writeGlobalRelease(t, "release:\n  providers:\n    conventional-commits:\n      tag_format: \"rel-${version}\"\n")
	if _, err := releaseconfig.Load(writeConfig(t, "deploy:\n  host: github\n")); !errors.Is(err, releaseconfig.ErrNotConfigured) {
		t.Errorf("Load = %v, want ErrNotConfigured", err)
	}
}
