package main

import (
	"strings"
	"testing"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/config"
)

// infisical-source-provider S4: --user moves the old ssh-compose Infisical
// keys to the release-infisical provider and removes them, with a backup;
// a second run has nothing left to do.
func TestMigrateUserMovesInfisicalKeys(t *testing.T) {
	w := newMigrateWorld(t, "", map[string]string{"README.md": "x\n"})
	global := "deploy:\n  providers:\n    ssh-compose:\n      upgrade_source: infisical\n      infisical_project_id: p1\n      infisical_domain: https://i.example\n      ssh_auth: key\n"
	w.write(w.globalPath(), global)

	stdout := w.mustMigrate("--user")
	got := w.read(w.globalPath())
	doc := config.Parse(got)
	for path, want := range map[string]string{
		"deploy.providers.infisical.project_id":       "p1",
		"deploy.providers.infisical.domain":           "https://i.example",
		"deploy.providers.ssh-compose.upgrade_source": "infisical",
		"deploy.providers.ssh-compose.ssh_auth":       "key",
	} {
		if v, _ := doc.Scalar(path); v != want {
			t.Errorf("%s = %q, want %q:\n%s", path, v, want, got)
		}
	}
	if strings.Contains(got, "infisical_project_id") || strings.Contains(got, "infisical_domain") {
		t.Errorf("old keys left:\n%s", got)
	}
	containsAll(t, "stdout", stdout,
		"the global release.yaml: deploy.providers.ssh-compose.infisical_project_id moved to deploy.providers.infisical.project_id",
		"the global release.yaml: deploy.providers.ssh-compose.infisical_domain moved to deploy.providers.infisical.domain")
	if bak := backups(t, w.globalPath()); len(bak) != 1 || mustReadFile(t, bak[0]) != global {
		t.Errorf("global backups = %v, want one holding the old file", bak)
	}
}

func TestMigrateUserInfisicalIdempotent(t *testing.T) {
	w := newMigrateWorld(t, "", map[string]string{"README.md": "x\n"})
	w.write(w.globalPath(), "deploy:\n  providers:\n    ssh-compose:\n      infisical_project_id: p1\n")
	w.mustMigrate("--user")
	after := w.read(w.globalPath())
	w.assertNoop("--user")
	if got := w.read(w.globalPath()); got != after {
		t.Errorf("second run changed the file:\n%s", got)
	}
}

// A user who already set the new key keeps it; the old one is removed
// all the same, with a note.
func TestMigrateUserInfisicalKeepsExistingNewKey(t *testing.T) {
	w := newMigrateWorld(t, "", map[string]string{"README.md": "x\n"})
	w.write(w.globalPath(), "deploy:\n  providers:\n    infisical:\n      project_id: p-new\n    ssh-compose:\n      infisical_project_id: p-old\n")
	stdout := w.mustMigrate("--user")
	got := w.read(w.globalPath())
	if !strings.Contains(got, "project_id: p-new") || strings.Contains(got, "p-old") {
		t.Errorf("global release.yaml:\n%s", got)
	}
	containsAll(t, "stdout", stdout, "the global release.yaml: kept deploy.providers.infisical.project_id (p-new); removed the old deploy.providers.ssh-compose.infisical_project_id")
}

func TestMigrateDryRunInfisical(t *testing.T) {
	w := newMigrateWorld(t, "", map[string]string{"README.md": "x\n"})
	global := "deploy:\n  providers:\n    ssh-compose:\n      infisical_project_id: p1\n"
	w.write(w.globalPath(), global)
	stdout := w.mustMigrate("--user", "--dry-run")
	if got := w.read(w.globalPath()); got != global {
		t.Errorf("--dry-run wrote the file:\n%s", got)
	}
	containsAll(t, "stdout", stdout, "deploy.providers.ssh-compose.infisical_project_id moved to deploy.providers.infisical.project_id")
}
