package main

import (
	"testing"
)

const (
	releaseLocalRel = ".ai-workflow/release.local.yaml"
	personalRepo    = "deploy:\n  host: github\n  providers:\n    ssh-compose:\n      ssh_key_file: id_lab\n  servers:\n    lab:\n      host: lab.example\n"
)

func TestMigrateRepo_CopiesPersonalKeyOnYes(t *testing.T) {
	w := newMigrateWorld(t, "", map[string]string{releaseYAMLRel: personalRepo})

	code, out, stderr := w.migrateAtTerminal("y\ny\n")
	if code != 0 {
		t.Fatalf("exit %d, stderr %s, stdout %s", code, stderr, out)
	}
	containsAll(t, "stdout", out,
		"deploy.providers.ssh-compose.ssh_key_file is personal and the repository sets it to id_lab: copy it to your release.local.yaml? [y/N]: ",
		"  move deploy.providers.ssh-compose.ssh_key_file: id_lab -> .ai-workflow/release.local.yaml",
		"  move deploy.servers: ")
	repo := w.read(releaseYAMLRel)
	containsNone(t, "repository file", repo, "ssh_key_file", "servers")
	containsAll(t, "repository file", repo, "host: github")
	containsAll(t, "local file", w.read(releaseLocalRel), "ssh_key_file: id_lab", "lab.example")
	containsAll(t, ".gitignore", w.read(".gitignore"), ".ai-workflow/*.local.yaml")
}

func TestMigrateRepo_NonTerminalDrops(t *testing.T) {
	w := newMigrateWorld(t, "", map[string]string{releaseYAMLRel: personalRepo})

	out := w.mustMigrate()
	containsAll(t, "stdout", out,
		"  drop deploy.providers.ssh-compose.ssh_key_file: id_lab",
		"  drop deploy.servers: ")
	containsNone(t, "repository file", w.read(releaseYAMLRel), "ssh_key_file", "servers")
	if w.exists(releaseLocalRel) {
		t.Error("a local file was written without a yes")
	}
}

func TestMigrateRepo_DryRunWritesNothing(t *testing.T) {
	w := newMigrateWorld(t, "", map[string]string{releaseYAMLRel: personalRepo})

	out := w.mustMigrate("--dry-run")
	containsAll(t, "stdout", out, "  drop deploy.providers.ssh-compose.ssh_key_file: id_lab")
	if w.read(releaseYAMLRel) != personalRepo {
		t.Error("a dry run changed the repository file")
	}
}

func TestMigrateRepo_TargetItemKeyReported(t *testing.T) {
	repo := "deploy:\n  host: github\n  targets:\n    - name: lab\n      provider: ssh-compose\n      config:\n        environment: lab\n        ssh_key_file: id_lab\n"
	w := newMigrateWorld(t, "", map[string]string{releaseYAMLRel: repo})

	out := w.mustMigrate()
	containsAll(t, "stdout", out,
		"  report deploy.targets[].config.ssh_key_file: id_lab",
		"nerv-release configure --scope local --set ssh-compose.ssh_key_file=id_lab")
	text := w.read(releaseYAMLRel)
	containsNone(t, "repository file", text, "ssh_key_file")
	containsAll(t, "repository file", text, "environment: lab")
}

func TestMigrateRepo_UninitializedSkips(t *testing.T) {
	w := newMigrateWorld(t, "", map[string]string{"README.md": "x\n"})

	out := w.mustMigrate()
	containsAll(t, "stdout", out, "nerv-release migrate: nothing to migrate")
	if w.exists(releaseLocalRel) {
		t.Error("a local file was written in an uninitialized repository")
	}
}
