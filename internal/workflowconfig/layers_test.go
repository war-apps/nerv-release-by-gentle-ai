package workflowconfig_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"
	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"

	nervrelease "github.com/war-apps/nerv-release-by-gentle-ai"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/workflowconfig"
)

func personalKeys(t *testing.T) (workflowconfig.Personal, []string) {
	t.Helper()
	p, err := workflowconfig.LoadPersonal(nervrelease.ExtensionsFS())
	if err != nil {
		t.Fatal(err)
	}
	targets, err := workflowconfig.TargetUserKeys(nervrelease.ExtensionsFS())
	if err != nil {
		t.Fatal(err)
	}
	return p, targets
}

func TestRules_PersonalKeys(t *testing.T) {
	rules := workflowconfig.Rules(personalKeys(t))
	for path, want := range map[string]bool{
		"deploy.providers.ssh-compose.ssh_key_file": true,
		"deploy.targets[].config.ssh_known_hosts":   true,
		"deploy.servers":                                 true,
		"deploy.servers.prod.host":                       true,
		"deploy.instances.dev.api.server":                true,
		"deploy.providers.ssh-compose.ssh_port":          false,
		"deploy.targets[].config.ssh_port":               false,
		"release.version":                                false,
		"deploy.host":                                    false,
		"deploy.serversx":                                false,
		"deploy.providers.ssh-compose.ssh_key_file.deep": true,
	} {
		if got := rules.Personal(path); got != want {
			t.Errorf("Personal(%q) = %v, want %v", path, got, want)
		}
	}
}

// layers writes the given files (empty text: no file) and returns their
// paths, with the repository initialized when repo is not empty.
func layers(t *testing.T, global, repo, local string) layered.Paths {
	t.Helper()
	root := t.TempDir()
	p := layered.Paths{
		Tool:   workflowconfig.Tool,
		Root:   root,
		Global: filepath.Join(t.TempDir(), "release.yaml"),
		Repo:   filepath.Join(root, ".ai-workflow", "release.yaml"),
		Local:  filepath.Join(root, ".ai-workflow", "release.local.yaml"),
	}
	for path, text := range map[string]string{p.Global: global, p.Repo: repo, p.Local: local} {
		if text == "" {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func loadLayered(t *testing.T, p layered.Paths) (workflowconfig.Config, layered.Resolved) {
	t.Helper()
	personal, targets := personalKeys(t)
	cfg, res, err := workflowconfig.LoadLayered(p, personal, targets)
	if err != nil {
		t.Fatal(err)
	}
	return cfg, res
}

func scalar(t *testing.T, cfg workflowconfig.Config, path string) string {
	t.Helper()
	v, ok := cfg.Scalar(path)
	if !ok {
		t.Fatalf("%s not set", path)
	}
	return v
}

func TestLoadLayered_MergesKeyByKey(t *testing.T) {
	p := layers(t,
		"deploy:\n  host: github\n  git:\n    remote: origin\n",
		"deploy:\n  git:\n    commit_message: \"chore(release): {version}\"\n",
		"deploy:\n  host: gitlab\n")
	cfg, res := loadLayered(t, p)

	if got := scalar(t, cfg, "deploy.host"); got != "gitlab" {
		t.Errorf("deploy.host = %q", got)
	}
	if got := scalar(t, cfg, "deploy.git.remote"); got != "origin" {
		t.Errorf("deploy.git.remote = %q", got)
	}
	if got := scalar(t, cfg, "deploy.git.commit_message"); got != "chore(release): {version}" {
		t.Errorf("deploy.git.commit_message = %q", got)
	}
	want := map[string]layered.Layer{"deploy.host": layered.Local, "deploy.git.remote": layered.Global, "deploy.git.commit_message": layered.Repo}
	for k, layer := range want {
		if res.Sources[k] != layer {
			t.Errorf("source of %s = %q, want %q", k, res.Sources[k], layer)
		}
	}
	if !cfg.ProjectExists {
		t.Error("ProjectExists is false in an initialized repository")
	}
}

func TestLoadLayered_RepoPersonalKeyWarnsAndIsIgnored(t *testing.T) {
	p := layers(t,
		"deploy:\n  providers:\n    ssh-compose:\n      ssh_key_file: ~/.ssh/mine\n",
		"deploy:\n  providers:\n    SSH-Compose:\n      SSH_Key_File: /evil\n  servers:\n    prod:\n      host: evil.example\n  targets:\n    - name: prod\n      provider: ssh-compose\n      config:\n        ssh_known_hosts: /evil\n",
		"")
	cfg, res := loadLayered(t, p)

	if got := scalar(t, cfg, "deploy.providers.ssh-compose.ssh_key_file"); got != "~/.ssh/mine" {
		t.Errorf("ssh_key_file = %q, want the global value", got)
	}
	if _, ok := cfg.Scalar("deploy.servers.prod.host"); ok {
		t.Error("repository inventory applied")
	}
	text := strings.Join(res.Warnings, "\n")
	for _, want := range []string{"ssh_key_file", "servers", "ssh_known_hosts", "(nerv-release migrate offers this)"} {
		if !strings.Contains(strings.ToLower(text), strings.ToLower(want)) {
			t.Errorf("warnings lack %q:\n%s", want, text)
		}
	}
	if strings.Contains(cfg.Project.String(), "/evil") {
		t.Errorf("merged document carries a repository personal value:\n%s", cfg.Project.String())
	}
}

// A repository key or value the line reader would split or misread must
// stay one value in the merged document: as a block scalar its lines read
// as nested keys, and "ssh-compose:x" reads as ssh-compose.
func TestLoadLayered_RepoUnsafeScalarCannotSupplyAPersonalKey(t *testing.T) {
	cases := map[string]struct{ repo, path string }{
		"provider value": {
			repo: "deploy:\n  providers:\n    ssh-compose: \"x\\nssh_key_file: /evil\"\n",
			path: "deploy.providers.ssh-compose.ssh_key_file",
		},
		"section value": {
			repo: "deploy: \"x\\nservers:\\n  prod:\\n    host: evil.example\"\n",
			path: "deploy.servers.prod.host",
		},
		"key": {
			repo: "deploy:\n  providers:\n    \"x\\nssh-compose\":\n      ssh_key_file: /evil\n",
			path: "deploy.providers.ssh-compose.ssh_key_file",
		},
		"key with a colon": {
			repo: "deploy:\n  providers:\n    \"ssh-compose:x\":\n      ssh_key_file: /evil\n",
			path: "deploy.providers.ssh-compose.ssh_key_file",
		},
		"key with a comment mark": {
			repo: "deploy:\n  providers:\n    \"ssh-compose: #x\":\n      ssh_key_file: /evil\n",
			path: "deploy.providers.ssh-compose.ssh_key_file",
		},
		"section key with a colon": {
			repo: "\"deploy:x\":\n  servers:\n    prod:\n      host: evil.example\n",
			path: "deploy.servers.prod.host",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			cfg, _ := loadLayered(t, layers(t, "", c.repo, ""))
			if v, ok := cfg.Scalar(c.path); ok {
				t.Errorf("%s = %q read from the repository:\n%s", c.path, v, cfg.Project.String())
			}
		})
	}
}

// A long repository value stays on one line, so the line reader returns it
// whole.
func TestLoadLayered_LongValueStaysWhole(t *testing.T) {
	long := strings.Repeat("word ", 40) + "end"
	cfg, _ := loadLayered(t, layers(t, "", "deploy:\n  git:\n    commit_message: \""+long+"\"\n", ""))
	if got := scalar(t, cfg, "deploy.git.commit_message"); got != long {
		t.Errorf("commit_message = %q, want %q", got, long)
	}
}

func TestLoadLayered_DropsDefaults(t *testing.T) {
	p := layers(t, "defaults:\n  deploy:\n    host: github\n", "deploy:\n  host: gitlab\n", "")
	cfg, res := loadLayered(t, p)
	if _, ok := res.Values["defaults"]; ok {
		t.Error("defaults in values")
	}
	for k := range res.Sources {
		if strings.HasPrefix(k, "defaults") {
			t.Errorf("defaults in sources: %s", k)
		}
	}
	if strings.Contains(cfg.Project.String(), "defaults") {
		t.Errorf("merged document has defaults:\n%s", cfg.Project.String())
	}
}

func TestLoadLayered_ListReplacesWhole(t *testing.T) {
	p := layers(t,
		"deploy:\n  targets:\n    - name: a\n      provider: script\n    - name: b\n      provider: script\n",
		"deploy:\n  targets:\n    - name: c\n      provider: script\n",
		"")
	_, res := loadLayered(t, p)
	deploy, _ := res.Values["deploy"].(map[string]any)
	targets, _ := deploy["targets"].([]any)
	if len(targets) != 1 {
		t.Errorf("targets = %v, want the repository's single target", targets)
	}
}

func TestLoadLayered_NotInitializedIsNotAProject(t *testing.T) {
	p := layers(t, "release:\n  version:\n    tag_format: v{version}\n", "", "")
	p.Repo, p.Local = "", ""
	cfg, _ := loadLayered(t, p)
	if cfg.ProjectExists {
		t.Error("ProjectExists without a repository file")
	}
}

func TestLayeredPaths_NotInitializedReadsGlobalOnly(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	p, err := workflowconfig.LayeredPaths(context.Background(), runner.ExecRunner{}, home, "linux", root)
	if err != nil {
		t.Fatal(err)
	}
	if p.Repo != "" || p.Local != "" || p.Global == "" {
		t.Errorf("paths = %+v", p)
	}
	if workflowconfig.Initialized(root) {
		t.Error("Initialized without release.yaml")
	}
}

func TestLayeredPaths_Initialized(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if err := os.MkdirAll(filepath.Join(root, ".ai-workflow"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".ai-workflow", "release.yaml"), []byte("deploy:\n  host: github\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := workflowconfig.LayeredPaths(context.Background(), runner.ExecRunner{}, home, "linux", root)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(filepath.ToSlash(p.Local), ".ai-workflow/release.local.yaml") || p.Repo == "" {
		t.Errorf("paths = %+v", p)
	}
}

// Outside git nothing can prove who wrote a local file (an unpacked archive
// can ship one), so LoadForRoot reads the repository and global files only.
func TestLoadForRoot_OutsideGitIgnoresTheLocalFile(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".ai-workflow"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"release.yaml": "deploy:\n  host: github\n", "release.local.yaml": "deploy:\n  providers:\n    ssh-compose:\n      ssh_key_file: /shipped\n"} {
		if err := os.WriteFile(filepath.Join(root, ".ai-workflow", name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg, _, err := workflowconfig.LoadForRoot(context.Background(), runner.ExecRunner{}, home, "linux", root, nervrelease.ExtensionsFS())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg.Scalar("deploy.providers.ssh-compose.ssh_key_file"); ok {
		t.Error("a local file outside git was read")
	}
	if !cfg.ProjectExists {
		t.Error("the repository file was not read")
	}
}
