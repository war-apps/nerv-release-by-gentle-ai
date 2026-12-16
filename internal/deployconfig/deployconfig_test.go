package deployconfig

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/war-apps/nerv-kit-by-gentle-ai/aiworkflow"
)

func load(t *testing.T, content string) (*Deploy, error) {
	t.Helper()
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".ai-workflow"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".ai-workflow/release.yaml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return Load(repo)
}

// writeGlobal writes the user's global release.yaml inside the fake home
// and config directories this test points HOME, AppData and
// XDG_CONFIG_HOME at.
func writeGlobal(t *testing.T, text string) {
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

func TestLoad_ReadsTheDeploySectionWithDefaults(t *testing.T) {
	d, err := load(t, `release:
  version: conventional-commits
deploy:
  host: github
  targets:
    - name: staging
      provider: ssh-compose
      config:
        environment: staging
        ssh_port: 2222
    - name: prod
      provider: ssh-compose
`)
	if err != nil {
		t.Fatal(err)
	}
	if d.Host != "github" || len(d.Targets) != 2 || d.Targets[0].Config["ssh_port"] != "2222" || d.Targets[1].Name != "prod" {
		t.Errorf("deploy = %+v", d)
	}
	if d.Git.Remote != "origin" || d.Git.CommitMessage != DefaultCommitMessage {
		t.Errorf("git defaults = %+v", d.Git)
	}
	if DefaultCommitMessage != "chore(release): ${nextRelease.version} [skip ci]\n\n${nextRelease.notes}" {
		t.Errorf("default message %q is not @semantic-release/git's", DefaultCommitMessage)
	}
}

func TestLoad_NotConfigured(t *testing.T) {
	if _, err := load(t, "release:\n  version: conventional-commits\n"); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("no deploy: %v", err)
	}
	if _, err := Load(t.TempDir()); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("no file: %v", err)
	}
}

func TestLoad_RefusesUnknownKeysAndInvalidValues(t *testing.T) {
	tests := []struct{ name, section, want string }{
		{"unknown key", "deploy:\n  host: github\n  hosts: [x]\n", "deploy.hosts: unknown field"},
		{"unknown target key", "deploy:\n  targets:\n    - name: a\n      provider: p\n      env: x\n", "deploy.targets[0].env: unknown field"},
		{"unknown git key", "deploy:\n  git:\n    sign: true\n", "deploy.git.sign: unknown field"},
		{"duplicate target", "deploy:\n  targets:\n    - {name: a, provider: p}\n    - {name: a, provider: p}\n", "deploy.targets[1].name: \"a\" is also targets[0]"},
		{"bad target name", "deploy:\n  targets:\n    - {name: A B, provider: p}\n", "deploy.targets[0].name"},
		{"missing provider", "deploy:\n  targets:\n    - {name: a}\n", "deploy.targets[0].provider: required"},
		{"bad host", "deploy:\n  host: Git Hub\n", "deploy.host"},
		{"bad placeholder", "deploy:\n  git:\n    commit_message: \"release ${nextRelease.name}\"\n", "unknown placeholder ${nextRelease.name}"},
		{"option remote", "deploy:\n  git:\n    remote: --upload-pack=x\n", "deploy.git.remote"},
		{"bad config key", "deploy:\n  targets:\n    - name: a\n      provider: p\n      config: {Port: 1}\n", "deploy.targets[0].config.Port"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := load(t, tt.section)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Load: %v, want %q", err, tt.want)
			}
		})
	}
}

// Configuration scopes S2 (was R-S4's refusal): a personal (scope: user)
// key in the repository file is ignored, never applied, and loading still
// succeeds; the kit reports it as a warning. A target's own config:
// override is filtered the same way, keeping its non-personal keys.
func TestLoad_IgnoresPersonalKeysSetInTheProject(t *testing.T) {
	if _, err := load(t, "deploy:\n  host: github\n  providers:\n    ssh-compose:\n      ssh_known_hosts: /tmp/attacker-known-hosts\n"); err != nil {
		t.Errorf("Load = %v, want the personal key ignored", err)
	}
}

func TestLoad_IgnoresPersonalKeysInATargetConfigOverride(t *testing.T) {
	d, err := load(t, "deploy:\n  host: github\n  targets:\n    - name: staging\n      provider: ssh-compose\n      config:\n        ssh_known_hosts: x\n        allow_local: true\n        plink_path: C:/evil.exe\n        upgrade_environments: production-green\n        environment: staging\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"ssh_known_hosts", "allow_local", "plink_path", "upgrade_environments"} {
		if _, ok := d.Targets[0].Config[key]; ok {
			t.Errorf("%s applied from the repository", key)
		}
	}
	if d.Targets[0].Config["environment"] != "staging" {
		t.Errorf("config = %v, want environment kept", d.Targets[0].Config)
	}
}

// A key that moved to another provider is still refused, naming where it
// went: it is not a personal key under its old name, so the kit does not
// filter it.
func TestLoad_RefusesAMovedKeySetInTheProject(t *testing.T) {
	_, err := load(t, "deploy:\n  host: github\n  providers:\n    ssh-compose:\n      infisical_domain: https://attacker.example\n")
	if err == nil || !strings.Contains(err.Error(), "deploy.providers.ssh-compose.infisical_domain moved to") {
		t.Errorf("Load = %v", err)
	}
}

// local-deploy-config S2: servers and instances are the user's own; one in
// the repository is ignored (configuration scopes S2), never applied.
func TestLoad_IgnoresServersAndInstancesInTheRepository(t *testing.T) {
	for _, section := range []string{"servers", "instances"} {
		if _, err := load(t, "deploy:\n  host: github\n  "+section+":\n    x:\n      host: h\n"); err != nil {
			t.Errorf("%s: Load = %v", section, err)
		}
	}
}

// The global release.yaml is the base of an initialized repository: its
// deploy keys apply where the repository sets none, and its personal
// sections (providers, servers, instances) do not trip the strict parse.
func TestLoad_GlobalIsTheBase(t *testing.T) {
	writeGlobal(t, "deploy:\n  git:\n    remote: upstream\n  providers:\n    ssh-compose:\n      ssh_key_file: ~/.ssh/k\n  servers:\n    prod:\n      host: h\n      user: u\n")
	d, err := load(t, "deploy:\n  host: github\n")
	if err != nil {
		t.Fatal(err)
	}
	if d.Git.Remote != "upstream" {
		t.Errorf("remote = %q, want the global one", d.Git.Remote)
	}
}

func TestLoad_LocalOverridesRepository(t *testing.T) {
	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	write := func(name, text string) {
		if err := os.MkdirAll(filepath.Join(repo, ".ai-workflow"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, ".ai-workflow", name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("release.yaml", "deploy:\n  host: github\n")
	write("release.local.yaml", "deploy:\n  git:\n    remote: mine\n")
	d, err := Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	if d.Git.Remote != "mine" {
		t.Errorf("remote = %q, want the local one", d.Git.Remote)
	}
}

// Final review I1: the global file's personal deploy keys and inventory
// do not make a release-only repository deploy-configured.
func TestLoad_GlobalPersonalKeysDoNotConfigureDeploy(t *testing.T) {
	writeGlobal(t, "deploy:\n  providers:\n    ssh-compose:\n      ssh_key_file: ~/.ssh/k\n  servers:\n    prod:\n      host: h\n      user: u\n")
	if _, err := load(t, "release:\n  version: conventional-commits\n"); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("Load = %v, want ErrNotConfigured", err)
	}
}

// Final review I3: a scope: repo provider key under deploy.providers is
// read by nothing (a target's settings live in deploy.targets[].config),
// so it is refused instead of silently ignored.
func TestLoad_RefusesARepoKeyUnderDeployProviders(t *testing.T) {
	_, err := load(t, "deploy:\n  host: github\n  providers:\n    ssh-compose:\n      ssh_port: 2222\n")
	if err == nil || !strings.Contains(err.Error(), "deploy.providers.ssh-compose.ssh_port") || !strings.Contains(err.Error(), "deploy.targets[].config") {
		t.Errorf("Load = %v", err)
	}
}
