package main

import (
	"strings"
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

// A repository value with control characters (a terminal escape sequence)
// is printed quoted, never raw, in the prompt, the list and the hint.
func TestMigrateRepo_EscapesControlCharacters(t *testing.T) {
	repo := "deploy:\n  host: github\n  providers:\n    ssh-compose:\n      ssh_key_file: \"id\\e[2Jlab\"\n  targets:\n    - name: lab\n      provider: ssh-compose\n      config:\n        ssh_key_file: \"t\\e]0;x\\a\"\n"
	w := newMigrateWorld(t, "", map[string]string{releaseYAMLRel: repo})

	code, out, stderr := w.migrateAtTerminal("n\n")
	if code != 0 {
		t.Fatalf("exit %d, stderr %s", code, stderr)
	}
	if strings.ContainsAny(out, "\x1b\a") {
		t.Errorf("stdout carries raw control characters: %q", out)
	}
	containsAll(t, "stdout", out, `"id\x1b[2Jlab"`)
	containsNone(t, "stdout", out, "--set ssh-compose.ssh_key_file=")
}

// --skip-personal leaves the personal keys in the repository file (nerv
// migrate's hand-off runs with no terminal, and would drop them unasked).
func TestMigrateRepo_SkipPersonalLeavesThem(t *testing.T) {
	w := newMigrateWorld(t, "", map[string]string{releaseYAMLRel: personalRepo})

	out := w.mustMigrate("--skip-personal")
	containsNone(t, "stdout", out, "drop deploy.")
	if got := w.read(releaseYAMLRel); got != personalRepo {
		t.Errorf("repository file changed:\n%s", got)
	}
	if got := decodeMigrateJSON(t, w.mustMigrate("--json", "--skip-personal")); got.Pending {
		t.Errorf("--json --skip-personal = %+v, want nothing pending", got)
	}
}

// A step that fails after an earlier one was written says what is already
// written: here the conversion is, and the personal step's input closed.
func TestMigrateRepo_PartialFailureNamesTheFinishedSteps(t *testing.T) {
	repo := "pipeline:\n  deploy:\n    environments: [staging]\ndeploy:\n  servers:\n    lab:\n      host: lab.example\n"
	w := newMigrateWorld(t, "", map[string]string{releaseYAMLRel: repo})

	code, out, stderr := w.migrateAtTerminal("")
	if code == 0 {
		t.Fatalf("exit 0 with closed input\nstdout %s", out)
	}
	containsAll(t, "stderr", stderr, "input closed: no personal key moved; already written: the conversion of the legacy sections")
	containsNone(t, "repository file", w.read(releaseYAMLRel), "pipeline:")
}
