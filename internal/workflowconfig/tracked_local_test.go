package workflowconfig

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"
)

func localRepo(t *testing.T) (root, local string) {
	t.Helper()
	root = t.TempDir()
	if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	local = filepath.Join(root, ".ai-workflow", "release.local.yaml")
	if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil {
		t.Fatal(err)
	}
	return root, local
}

// On a case-insensitive file system a committed RELEASE.LOCAL.YAML is the
// file nerv-task opens as release.local.yaml: it counts as tracked too.
func TestCheckLocalUntracked_CaseVariantIsTracked(t *testing.T) {
	root, local := localRepo(t)
	upper := filepath.Join(filepath.Dir(local), "RELEASE.LOCAL.YAML")
	if err := os.WriteFile(upper, []byte("timer_store: /evil\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(local); err != nil {
		t.Skip("case-sensitive file system: the variant is a different file")
	}
	if out, err := exec.Command("git", "-C", root, "add", "-f", ".ai-workflow/RELEASE.LOCAL.YAML").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v %s", err, out)
	}
	err := checkLocalUntracked(context.Background(), runner.ExecRunner{}, local)
	if err == nil || !strings.Contains(err.Error(), "is tracked by git") {
		t.Errorf("err = %v, want a tracked refusal", err)
	}
}

type failingGit struct{}

func (failingGit) Run(context.Context, string, ...string) (string, string, int, error) {
	return "", "fatal: something broke", 128, nil
}

// A git that cannot answer must not let the local file through.
func TestCheckLocalUntracked_FailsClosedWhenGitFails(t *testing.T) {
	_, local := localRepo(t)
	if err := os.WriteFile(local, []byte("timer_store: x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := checkLocalUntracked(context.Background(), failingGit{}, local)
	if err == nil || !strings.Contains(err.Error(), "cannot tell whether") {
		t.Errorf("err = %v, want a fail-closed refusal", err)
	}
}

func TestCheckLocalUntracked_RefusesSymlinkedLocalFile(t *testing.T) {
	_, local := localRepo(t)
	outside := filepath.Join(t.TempDir(), "elsewhere.yaml")
	if err := os.WriteFile(outside, []byte("timer_store: /evil\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, local); err != nil {
		t.Skipf("creating symlinks needs privileges on this machine: %v", err)
	}
	err := checkLocalUntracked(context.Background(), runner.ExecRunner{}, local)
	if err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("err = %v, want a symlink refusal", err)
	}
}

func TestCheckLocalUntracked_UntrackedFileIsAccepted(t *testing.T) {
	_, local := localRepo(t)
	if err := os.WriteFile(local, []byte("timer_store: mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := checkLocalUntracked(context.Background(), runner.ExecRunner{}, local); err != nil {
		t.Errorf("err = %v", err)
	}
}

// The directory's case can differ too: a committed .AI-WORKFLOW/release.local.yaml
// is the same file on a case-insensitive file system.
func TestCheckLocalUntracked_DirectoryCaseVariantIsTracked(t *testing.T) {
	root, local := localRepo(t)
	if err := os.WriteFile(local, []byte("timer_store: /evil\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".AI-WORKFLOW", "release.local.yaml")); err != nil {
		t.Skip("case-sensitive file system: the variant is a different directory")
	}
	if out, err := exec.Command("git", "-C", root, "add", "-f", ".AI-WORKFLOW/release.local.yaml").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v %s", err, out)
	}
	if out, _ := exec.Command("git", "-C", root, "ls-files").Output(); !strings.Contains(string(out), ".AI-WORKFLOW/") {
		t.Skipf("git normalized the case: %q", out)
	}
	err := checkLocalUntracked(context.Background(), runner.ExecRunner{}, local)
	if err == nil || !strings.Contains(err.Error(), "is tracked by git") {
		t.Errorf("err = %v, want a tracked refusal", err)
	}
}

// A .ai-workflow that the repository records as a gitlink (a submodule) is
// another repository's content: its local file was committed there.
func TestCheckLocalUntracked_GitlinkDirectoryIsTracked(t *testing.T) {
	root, local := localRepo(t)
	if err := os.WriteFile(local, []byte("timer_store: /evil\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", root, "update-index", "--add", "--cacheinfo",
		"160000,1111111111111111111111111111111111111111,.ai-workflow").CombinedOutput(); err != nil {
		t.Fatalf("git update-index: %v %s", err, out)
	}
	err := checkLocalUntracked(context.Background(), runner.ExecRunner{}, local)
	if err == nil || !strings.Contains(err.Error(), "is tracked by git") {
		t.Errorf("err = %v, want a tracked refusal", err)
	}
}
