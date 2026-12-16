package main

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func configureIn(t *testing.T, w scopeWorld, terminal bool, answers string, args ...string) (int, string, string) {
	t.Helper()
	opts := defaultOptions()
	opts.Home = w.home
	opts.IsTerminal = func() bool { return terminal }
	opts.Stdin = strings.NewReader(answers)
	var stdout, stderr bytes.Buffer
	code := run(append([]string{"configure"}, args...), &stdout, &stderr, opts)
	return code, stdout.String(), stderr.String()
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestConfigureScope_LocalWritesTheLocalFileAndIgnoresIt(t *testing.T) {
	w := newScopeWorld(t, true)
	code, out, errOut := configureIn(t, w, false, "", "--set", "ssh-compose.ssh_key_file=~/.ssh/mine", "--scope", "local", "--cwd", w.repo)
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if !strings.Contains(readFile(t, w.local()), "ssh_key_file: ~/.ssh/mine") || !strings.Contains(out, "[local: ") {
		t.Errorf("local file %q, stdout %q", readFile(t, w.local()), out)
	}
	if err := exec.Command("git", "-C", w.repo, "check-ignore", "-q", ".ai-workflow/release.local.yaml").Run(); err != nil {
		t.Errorf("the local file is not ignored: %v", err)
	}
	if _, err := os.Stat(w.global()); !os.IsNotExist(err) {
		t.Errorf("the global file was written: %v", err)
	}
}

func TestConfigureScope_RepoSavesARepoKey(t *testing.T) {
	w := newScopeWorld(t, true)
	if code, _, errOut := configureIn(t, w, false, "", "--set", "bash.shared_host=true", "--scope", "repo", "--cwd", w.repo); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if !strings.Contains(readFile(t, w.repoFile()), "shared_host: true") {
		t.Errorf("repo file %q", readFile(t, w.repoFile()))
	}
}

// Final review I3: a target provider's scope: repo key is read from
// deploy.targets[].config only, so configure refuses it rather than write
// a key nothing reads.
func TestConfigureScope_RefusesATargetRepoKey(t *testing.T) {
	w := newScopeWorld(t, true)
	code, _, errOut := configureIn(t, w, false, "", "--set", "ssh-compose.ssh_port=2222", "--scope", "repo", "--cwd", w.repo)
	if code != 1 || !strings.Contains(errOut, "deploy.targets[].config") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

// Final review I4: printing and a global save never resolve the
// repository's layers, so a local file git tracks does not stop them.
func TestConfigureScope_PrintAndGlobalSetIgnoreTheRepository(t *testing.T) {
	w := newScopeWorld(t, true)
	w.write(t, w.local(), "deploy:\n  host: x\n")
	if out, err := exec.Command("git", "-C", w.repo, "add", "-f", ".ai-workflow/release.local.yaml").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v %s", err, out)
	}
	for _, args := range [][]string{{"--print", "--cwd", w.repo}, {"--set", "ssh-compose.ssh_key_file=/k", "--cwd", w.repo}} {
		if code, _, errOut := configureIn(t, w, false, "", args...); code != 0 {
			t.Errorf("%v: exit %d, stderr %q", args, code, errOut)
		}
	}
}

func TestConfigureScope_RepoRefusesAPersonalKey(t *testing.T) {
	w := newScopeWorld(t, true)
	code, _, errOut := configureIn(t, w, false, "", "--set", "ssh-compose.ssh_key_file=/x", "--scope", "repo", "--cwd", w.repo)
	if code != 2 || !strings.Contains(errOut, "ssh-compose.ssh_key_file is personal: save it with --scope local or --scope global") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
	if strings.Contains(readFile(t, w.repoFile()), "/x") {
		t.Error("written to the repository")
	}
}

func TestConfigureScope_NotInitializedExits1(t *testing.T) {
	w := newScopeWorld(t, false)
	code, _, errOut := configureIn(t, w, false, "", "--set", "ssh-compose.ssh_key_file=/x", "--scope", "local", "--cwd", w.repo)
	if code != 1 || !strings.Contains(errOut, "is not initialized for nerv-release: run nerv-release init") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

func TestConfigureScope_Misuse(t *testing.T) {
	w := newScopeWorld(t, true)
	for _, args := range [][]string{
		{"--set", "ssh-compose.ssh_key_file=/x", "--scope", "team", "--cwd", w.repo},
		{"--print", "--scope", "local", "--cwd", w.repo},
	} {
		if code, _, errOut := configureIn(t, w, false, "", args...); code != 2 {
			t.Errorf("%v: exit %d, stderr %q", args, code, errOut)
		}
	}
}

func TestConfigureScope_SymlinkedRepositoryFileRefused(t *testing.T) {
	w := newScopeWorld(t, true)
	target := w.repoFile() + ".real"
	if err := os.Rename(w.repoFile(), target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, w.repoFile()); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	code, _, errOut := configureIn(t, w, false, "", "--set", "bash.shared_host=true", "--scope", "repo", "--cwd", w.repo)
	if code != 1 || !strings.Contains(errOut, "symlink") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

// On a terminal in an initialized repository the wizard asks where to save.
func TestConfigureScope_WizardAsksTheScope(t *testing.T) {
	w := newScopeWorld(t, true)
	answers := "l\n" + "y\n" + "/etc/nerv/key\n" + strings.Repeat("\n", 10) + "y\n"
	code, out, errOut := configureIn(t, w, true, answers, "--cwd", w.repo)
	if code != 0 || !strings.Contains(out, "Save to: [g]lobal, [l]ocal (only me) [g]: ") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	if !strings.Contains(readFile(t, w.local()), "/etc/nerv/key") {
		t.Errorf("local file %q", readFile(t, w.local()))
	}
}

// --answers never asks the scope; the wizard with --scope repo is refused.
func TestConfigureScope_WizardRepoScopeExits2(t *testing.T) {
	w := newScopeWorld(t, true)
	code, _, errOut := configureIn(t, w, true, "", "--scope", "repo", "--cwd", w.repo)
	if code != 2 || !strings.Contains(errOut, "--scope local or --scope global") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}
