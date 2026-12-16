package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/war-apps/nerv-kit-by-gentle-ai/aiworkflow"
)

// scopeWorld is a fake home and a real git repository, nothing else.
type scopeWorld struct {
	home, repo string
}

func newScopeWorld(t *testing.T, initialized bool) scopeWorld {
	t.Helper()
	w := scopeWorld{home: t.TempDir(), repo: t.TempDir()}
	t.Setenv("HOME", w.home)
	t.Setenv("USERPROFILE", w.home)
	// The user config directory comes from AppData on Windows and
	// XDG_CONFIG_HOME elsewhere, not from HOME: point both into the fake
	// home so no test reads or writes the real global release.yaml.
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(w.home, ".config"))
	t.Setenv("AppData", filepath.Join(w.home, "AppData", "Roaming"))
	if out, err := exec.Command("git", "init", "-q", w.repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if initialized {
		w.write(t, w.repoFile(), "deploy:\n  host: github\n")
	}
	return w
}

func (w scopeWorld) global() string {
	return aiworkflow.UserConfigPath(w.home, runtime.GOOS, "release")
}
func (w scopeWorld) repoFile() string { return filepath.Join(w.repo, ".ai-workflow", "release.yaml") }
func (w scopeWorld) local() string {
	return filepath.Join(w.repo, ".ai-workflow", "release.local.yaml")
}

func (w scopeWorld) write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

type shown struct {
	Values   map[string]any    `json:"values"`
	Sources  map[string]string `json:"sources"`
	Warnings []string          `json:"warnings"`
}

func runCLI(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := run(args, &stdout, &stderr, defaultOptions())
	return code, stdout.String(), stderr.String()
}

func showConfig(t *testing.T, w scopeWorld) shown {
	t.Helper()
	code, out, errOut := runCLI("config", "show", "--json", "--cwd", w.repo)
	if code != 0 {
		t.Fatalf("config show exit %d, stderr %q", code, errOut)
	}
	var got shown
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	return got
}

func TestConfigShow_MergesThreeLayers(t *testing.T) {
	w := newScopeWorld(t, true)
	w.write(t, w.global(), "deploy:\n  host: gitlab\n  git:\n    remote: upstream\n  providers:\n    ssh-compose:\n      ssh_key_file: ~/.ssh/g\n")
	w.write(t, w.repoFile(), "deploy:\n  host: github\n")
	w.write(t, w.local(), "deploy:\n  providers:\n    ssh-compose:\n      ssh_key_file: ~/.ssh/mine\n")

	got := showConfig(t, w)
	want := map[string]string{
		"deploy.host":       "repo",
		"deploy.git.remote": "global",
		"deploy.providers.ssh-compose.ssh_key_file": "local",
	}
	for k, src := range want {
		if got.Sources[k] != src {
			t.Errorf("source of %s = %q, want %q", k, got.Sources[k], src)
		}
	}
}

func TestConfigShow_RepoPersonalKeyWarns(t *testing.T) {
	w := newScopeWorld(t, true)
	w.write(t, w.repoFile(), "deploy:\n  host: github\n  providers:\n    ssh-compose:\n      ssh_key_file: /evil\n")

	got := showConfig(t, w)
	if _, ok := got.Sources["deploy.providers.ssh-compose.ssh_key_file"]; ok {
		t.Error("repository personal key applied")
	}
	if len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0], "(nerv-release migrate offers this)") {
		t.Errorf("warnings = %v", got.Warnings)
	}
}

func TestConfigShow_NotInitializedReadsGlobalOnly(t *testing.T) {
	w := newScopeWorld(t, false)
	w.write(t, w.global(), "deploy:\n  host: gitlab\n")
	w.write(t, w.local(), "deploy:\n  host: stray\n")

	got := showConfig(t, w)
	if got.Sources["deploy.host"] != "global" {
		t.Errorf("sources = %v", got.Sources)
	}
}

func TestConfigShow_RedactsSecrets(t *testing.T) {
	w := newScopeWorld(t, true)
	w.write(t, w.global(), "deploy:\n  providers:\n    github:\n      api_token: s3cret\n")
	got := showConfig(t, w)
	deploy, _ := got.Values["deploy"].(map[string]any)
	providers, _ := deploy["providers"].(map[string]any)
	github, _ := providers["github"].(map[string]any)
	if github["api_token"] != "<redacted>" {
		t.Errorf("api_token = %v, want <redacted>", github["api_token"])
	}
}

func TestConfigShow_BadFlagExits2(t *testing.T) {
	newScopeWorld(t, false)
	for _, args := range [][]string{{"config", "show", "--bogus"}, {"config"}, {"config", "list"}} {
		code, _, errOut := runCLI(args...)
		if code != 2 || !strings.Contains(errOut, "usage: nerv-release config show [--json] [--cwd <dir>]") {
			t.Errorf("%v: exit %d, stderr %q", args, code, errOut)
		}
	}
}

func TestConfigShow_TrackedLocalFileExits1(t *testing.T) {
	w := newScopeWorld(t, true)
	w.write(t, w.local(), "deploy:\n  host: evil\n")
	if out, err := exec.Command("git", "-C", w.repo, "add", "-f", ".ai-workflow/release.local.yaml").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v %s", err, out)
	}
	code, out, errOut := runCLI("config", "show", "--json", "--cwd", w.repo)
	if code != 1 || !strings.Contains(errOut, "is tracked by git") || strings.Contains(out, "evil") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}
