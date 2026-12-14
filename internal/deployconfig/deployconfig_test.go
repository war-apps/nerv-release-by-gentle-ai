package deployconfig

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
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

// R-S4 security fix: a project file setting a personal (scope: user)
// deploy provider key, such as release-ssh-compose's ssh_known_hosts or
// infisical_domain, is refused instead of silently honored — a deploy
// must not run with an ambiguous trust boundary.
func TestLoad_RefusesAPersonalKeySetInTheProject(t *testing.T) {
	_, err := load(t, "deploy:\n  host: github\n  providers:\n    ssh-compose:\n      ssh_known_hosts: /tmp/attacker-known-hosts\n")
	want := "deploy.providers.ssh-compose.ssh_known_hosts is a personal key (scope: user): set it in your global release.yaml (nerv-release configure --set ...), not in the repository"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("Load = %v, want it to contain %q", err, want)
	}
}

// Several personal keys set in the project are all named.
func TestLoad_RefusesEveryPersonalKeySetInTheProject(t *testing.T) {
	_, err := load(t, "deploy:\n  host: github\n  providers:\n    ssh-compose:\n      ssh_known_hosts: x\n      infisical_domain: https://attacker.example\n")
	if err == nil {
		t.Fatal("Load = nil, want a refusal")
	}
	for _, want := range []string{"deploy.providers.ssh-compose.ssh_known_hosts", "deploy.providers.ssh-compose.infisical_domain"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Load = %v, want it to also name %q", err, want)
		}
	}
}

// R-S4/U4 security fix: a personal (scope: user) key must never come from
// the repository, including through a target's own config: override
// (deploy.targets[].config), not just the section-level
// deploy.providers.<provider>.<key> shape TestLoad_RefusesAPersonalKeySetInTheProject
// already covers. ssh_known_hosts and infisical_domain are release-ssh-compose's
// scope: user keys.
func TestLoad_RefusesAPersonalKeySetInATargetConfigOverride(t *testing.T) {
	_, err := load(t, "deploy:\n  host: github\n  targets:\n    - name: staging\n      provider: ssh-compose\n      config:\n        ssh_known_hosts: /tmp/attacker-known-hosts\n")
	want := "deploy.targets[0].config.ssh_known_hosts is a personal key (scope: user): set it in your global release.yaml (nerv-release configure --set ...), not in the repository"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("Load = %v, want it to contain %q", err, want)
	}
}

// Every personal key a target's config: sets is named, and a non-personal
// key in the same target config is left alone.
func TestLoad_RefusesEveryPersonalKeyInATargetConfigOverride(t *testing.T) {
	_, err := load(t, "deploy:\n  host: github\n  targets:\n    - name: staging\n      provider: ssh-compose\n      config:\n        ssh_known_hosts: x\n        infisical_domain: https://attacker.example\n        environment: staging\n")
	if err == nil {
		t.Fatal("Load = nil, want a refusal")
	}
	for _, want := range []string{"deploy.targets[0].config.ssh_known_hosts", "deploy.targets[0].config.infisical_domain"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Load = %v, want it to also name %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "deploy.targets[0].config.environment") {
		t.Errorf("Load = %v, a non-personal target config key must not be refused", err)
	}
}

func TestCommitMessage_RendersSemanticReleasePlaceholders(t *testing.T) {
	got := CommitMessage(DefaultCommitMessage, Release{Version: "1.2.0", Tag: "v1.2.0", Notes: "## 1.2.0\n\n* x\n"})
	if want := "chore(release): 1.2.0 [skip ci]\n\n## 1.2.0\n\n* x\n"; got != want {
		t.Errorf("message %q, want %q", got, want)
	}
	got = CommitMessage("release ${version} (${tag}) on ${channel}", Release{Version: "2.0.0-rc.1", Tag: "v2.0.0-rc.1", Channel: "beta", Notes: "${version}"})
	if got != "release 2.0.0-rc.1 (v2.0.0-rc.1) on beta" {
		t.Errorf("short placeholders: %q", got)
	}
	if got := CommitMessage("n: ${nextRelease.notes}", Release{Notes: "uses ${nextRelease.version}"}); got != "n: uses ${nextRelease.version}" {
		t.Errorf("notes are not re-expanded: %q", got)
	}
}

// R-S9/U3 advisory: the old pipeline: section is refused, saying where its
// deploy went.
func TestLoad_RefusesTheOldPipelineSection(t *testing.T) {
	_, err := load(t, "pipeline:\n  deploy:\n    selection: branches\ndeploy:\n  targets: []\n")
	if err == nil || !strings.Contains(err.Error(), "deploy: the release-ssh-compose target") || !strings.Contains(err.Error(), "selection: branches") {
		t.Fatalf("Load = %v", err)
	}
	// Without a deploy: section the refusal still comes first.
	if _, err := load(t, "pipeline:\n  test: { run: x }\n"); err == nil || errors.Is(err, ErrNotConfigured) || !strings.Contains(err.Error(), "pipeline:") {
		t.Fatalf("Load without deploy: = %v", err)
	}
}

// deploy.publish defaults to true; false is kept; a non-boolean is refused.
func TestLoad_Publish(t *testing.T) {
	d, err := load(t, "deploy:\n  host: github\n")
	if err != nil {
		t.Fatal(err)
	}
	if !d.Publishes() || len(d.Targets) != 0 {
		t.Errorf("publish %v, targets %v: want the default true and no target", d.Publishes(), d.Targets)
	}
	if d, err = load(t, "deploy:\n  host: github\n  publish: false\n"); err != nil || d.Publishes() {
		t.Errorf("publish: false read as %v (%v)", d != nil && d.Publishes(), err)
	}
	if _, err := load(t, "deploy:\n  publish: maybe\n"); err == nil || !strings.Contains(err.Error(), "into bool") {
		t.Errorf("publish: maybe: %v, want refused", err)
	}
}

// server-upgrade S4: the Infisical project id is global (scope: user), so a
// repository's target config: may not set it.
func TestLoad_RefusesTheInfisicalProjectIDInATargetConfig(t *testing.T) {
	_, err := load(t, "deploy:\n  host: github\n  targets:\n    - name: staging\n      provider: ssh-compose\n      config:\n        environment: staging\n        infisical_project_id: p-1\n")
	want := "deploy.targets[0].config.infisical_project_id moved to deploy.providers.infisical.project_id, a personal key of your global release.yaml"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("Load = %v, want it to contain %q", err, want)
	}
}

// infisical-source-provider S4: the old Infisical domain is refused in a
// target config too (never silently ignored).
func TestLoad_RefusesTheInfisicalDomainInATargetConfig(t *testing.T) {
	_, err := load(t, "deploy:\n  host: github\n  targets:\n    - name: staging\n      provider: ssh-compose\n      config:\n        environment: staging\n        source: infisical\n        infisical_app_path: /a\n        infisical_domain: https://evil.example\n")
	want := "deploy.targets[0].config.infisical_domain moved to deploy.providers.infisical.domain, a personal key of your global release.yaml"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("Load = %v, want it to contain %q", err, want)
	}
}

// infisical_app_path is read only by source infisical: on another source
// it is dead configuration, refused.
func TestLoad_RefusesADeadInfisicalAppPath(t *testing.T) {
	for _, source := range []string{"", "        source: config\n", "        source: env\n"} {
		_, err := load(t, "deploy:\n  host: github\n  targets:\n    - name: staging\n      provider: ssh-compose\n      config:\n        environment: staging\n"+source+"        infisical_app_path: /api\n")
		want := "deploy.targets[0].config.infisical_app_path is only read by source infisical"
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: Load = %v", source, err)
		}
	}
	if _, err := load(t, "deploy:\n  host: github\n  targets:\n    - name: staging\n      provider: ssh-compose\n      config:\n        environment: staging\n        source: infisical\n        infisical_app_path: /api\n"); err != nil {
		t.Errorf("source infisical: Load = %v", err)
	}
}

// server-upgrade S4 (security): the new personal keys cannot come from a
// repository either: a cloned repository must never turn on local command
// execution, point plink elsewhere, or choose the environments queried.
func TestLoad_RefusesTheServerUpgradePersonalKeysInATargetConfig(t *testing.T) {
	for _, key := range []string{"allow_local: true", "plink_path: C:/evil.exe", "upgrade_environments: production-green"} {
		_, err := load(t, "deploy:\n  host: github\n  targets:\n    - name: staging\n      provider: ssh-compose\n      config:\n        environment: staging\n        "+key+"\n")
		name, _, _ := strings.Cut(key, ":")
		if err == nil || !strings.Contains(err.Error(), "deploy.targets[0].config."+name+" is a personal key") {
			t.Errorf("%s: Load = %v", name, err)
		}
	}
}

// local-deploy-config S2: servers and instances are the user's own; a
// repository cannot declare where an instance runs nor which variable
// holds its password.
func TestLoad_RefusesServersAndInstancesInTheRepository(t *testing.T) {
	for _, section := range []string{"servers", "instances"} {
		_, err := load(t, "deploy:\n  host: github\n  "+section+":\n    x:\n      host: h\n")
		if err == nil || !strings.Contains(err.Error(), "deploy."+section) {
			t.Errorf("%s: Load = %v", section, err)
		}
	}
}
