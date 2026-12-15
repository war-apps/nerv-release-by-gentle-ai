package nervrelease

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// assertContainsAll fails t for every want not found in text.
func assertContainsAll(t *testing.T, path, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("%s does not contain %q", path, want)
		}
	}
}

// agentNamePattern reads an agent file's frontmatter name.
var agentNamePattern = regexp.MustCompile(`(?m)^name: (\S+)$`)

// The release plugin ships its own agents, commands and contract skills
// from CoreFS (U5, R-S5): there is no separate deploy plugin, and no flat
// plugins/ layout.
func TestReleasePlugin_HasAgentsCommandsAndSkills(t *testing.T) {
	agents := []string{"versioner", "builder", "deployer"}
	commands := []string{"version", "setup", "build", "deploy", "deploy-setup", "ship", "upgrade-check"}
	skills := []string{"release", "deploy"}

	for _, agent := range agents {
		path := "agents/" + agent + ".md"
		data, err := fs.ReadFile(CoreFS(), path)
		if err != nil {
			t.Errorf("CoreFS()/%s is missing: %v", path, err)
			continue
		}
		m := agentNamePattern.FindSubmatch(data)
		if m == nil || string(m[1]) != agent {
			t.Errorf("CoreFS()/%s frontmatter name = %q, want %q", path, m, agent)
		}
	}
	for _, cmd := range commands {
		path := "commands/" + cmd + ".md"
		data, err := fs.ReadFile(CoreFS(), path)
		if err != nil {
			t.Errorf("CoreFS()/%s is missing: %v", path, err)
			continue
		}
		if !strings.HasPrefix(string(data), "---\ndescription: ") {
			t.Errorf("CoreFS()/%s has no description frontmatter", path)
		}
	}
	for _, s := range skills {
		skill := "skills/" + s + "/SKILL.md"
		if _, err := fs.Stat(CoreFS(), skill); err != nil {
			t.Errorf("CoreFS()/%s is missing: %v", skill, err)
		}
	}
}

// The setup commands tell the user how to import and where things are, in
// nerv-release's own vocabulary (R-S3): nerv-release build/deploy/version,
// nerv-release setup --import, and .ai-workflow/release.yaml, never nerv's.
func TestReleasePlugin_SetupNamesImportAndProviders(t *testing.T) {
	read := func(path string) string {
		data, err := fs.ReadFile(CoreFS(), path)
		if err != nil {
			t.Fatalf("reading %s: %v", path, err)
		}
		return string(data)
	}
	assertContainsAll(t, "commands/setup.md", read("commands/setup.md"),
		"nerv-release setup --import", "build provider", "docker-compose", "bash",
		"nerv-release version next", ".ai-workflow/release.yaml")
	assertContainsAll(t, "commands/deploy-setup.md", read("commands/deploy-setup.md"),
		"release-github", "release-ssh-compose", "release-script", ".ai-workflow/release.yaml")
	assertContainsAll(t, "commands/deploy.md", read("commands/deploy.md"),
		"nerv-release deploy --artifact", "--dry-run", "--yes")
	assertContainsAll(t, "commands/build.md", read("commands/build.md"),
		"nerv-release build --dry-run", "--expect", ".nerv/artifacts/")
	assertContainsAll(t, "commands/ship.md", read("commands/ship.md"),
		"nerv-release build --dry-run", "--expect", "nerv-release deploy --artifact", "--dry-run", "--yes")
	// L1 of merge-deploy-into-release (ported from nerv): version, build
	// (lint and tests from the configured build provider) and deploy, the
	// deploy skipped when no deploy provider is configured.
	assertContainsAll(t, "commands/ship.md", read("commands/ship.md"),
		"`deploy.host`", "`deploy.targets`", "deploy is skipped", "/release:deploy-setup",
		"`lint`", "`test`", "nerv-release adds no stage of its own", "the artifacts stay local")
}

// R-S7: /release:setup detects the version files the repository has and
// proposes them for version_files, asking before it writes; it explains
// the mapping form and the command escape hatch. The release skill
// documents every format, not only MSBuild.
func TestReleasePlugin_SetupProposesVersionFiles(t *testing.T) {
	read := func(path string) string {
		data, err := fs.ReadFile(CoreFS(), path)
		if err != nil {
			t.Fatalf("reading %s: %v", path, err)
		}
		return string(data)
	}
	assertContainsAll(t, "commands/setup.md", read("commands/setup.md"),
		"## 4. Detect version files",
		"`package.json`", "`package-lock.json`", "`composer.json`", "`Cargo.toml`", "`pyproject.toml`",
		"`Chart.yaml`", "`pubspec.yaml`", "`pom.xml`", "`gradle.properties`", "`VERSION`", "`VERSION.txt`",
		"`.csproj`", "`.props`",
		"`key`", "`keys`", "`pattern`", "`format`", "`style: pep440`", "`{command, files}`",
		"ask whether to add them")
	assertContainsAll(t, "skills/release/SKILL.md", read("skills/release/SKILL.md"),
		"msbuild", "json", "toml", "yaml", "xml", "properties", "text", "regex",
		"`packages[\"\"].version`", "(?P<version>", "pep440", "command:", "files:",
		"symlink", "backslash")
}

// semanticReleaseRun matches a command line that runs semantic-release.
var semanticReleaseRun = regexp.MustCompile(`(?im)(^\s*(\$\s*)?|\b(npx|npm\s+exec|pnpm\s+(dlx|exec)|yarn(\s+dlx)?|bunx)\s+)semantic-release(\s|$)`)

// Neither the release plugin nor its 6 providers ever run semantic-release:
// the version engine is native, and an existing semantic-release config is
// only ever imported.
func TestReleasePluginAndProviders_NeverRunSemanticRelease(t *testing.T) {
	check := func(label string, fsys fs.FS) {
		err := fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".md") {
				return err
			}
			data, err := fs.ReadFile(fsys, path)
			if err != nil {
				return err
			}
			if loc := semanticReleaseRun.FindIndex(data); loc != nil {
				t.Errorf("%s/%s runs semantic-release: %q", label, path, strings.TrimSpace(string(data[loc[0]:loc[1]])))
			}
			return nil
		})
		if err != nil {
			t.Errorf("walking %s: %v", label, err)
		}
	}
	check("release (core)", CoreFS())
	for _, root := range []string{
		"release-conventional-commits", "release-docker-compose", "release-bash",
		"release-github", "release-ssh-compose", "release-script",
	} {
		sub, err := fs.Sub(ExtensionsFS(), root)
		if err != nil {
			t.Fatalf("fs.Sub(%s): %v", root, err)
		}
		check(root, sub)
	}
}

// server-upgrade S6/S4: /release:upgrade-check drives the read-only query,
// shows each plan and asks before every apply, and holds no server,
// credential or Infisical data of its own (all of it is the user's
// global configuration).
func TestReleasePlugin_UpgradeCheckDrivesTheCLIWithoutData(t *testing.T) {
	data, err := fs.ReadFile(CoreFS(), "commands/upgrade-check.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	assertContainsAll(t, "commands/upgrade-check.md", text,
		"nerv-release upgrade-check --json", "nerv-release upgrade-check plan", "nerv-release upgrade-check apply", "--yes",
		"one at a time", "stop", "nerv-release configure", "DOCKER_SSH_PASS")
	for _, data := range []string{"10.2.0.", "10.21.0.", "infisical.dim.com.ar", "5d9af001", "srv_0", "dirm-s-a", "update-deploy.ps1"} {
		if strings.Contains(text, data) {
			t.Errorf("commands/upgrade-check.md holds %q: server and Infisical data belong in the global configuration", data)
		}
	}
}

// server-upgrade S7: a full /release:ship names every server update of
// its ssh-compose targets (environment, app, server) with the core's exact
// command before the deploy's yes, and that yes covers them explicitly.
func TestReleasePlugin_ShipNamesTheServerUpdatesBeforeItsYes(t *testing.T) {
	data, err := fs.ReadFile(CoreFS(), "commands/ship.md")
	if err != nil {
		t.Fatal(err)
	}
	assertContainsAll(t, "commands/ship.md", string(data),
		"nerv-release upgrade-check plan <environment>/<app>", "`release-ssh-compose`", "server alias",
		"names every server update")
}

// local-deploy-config S5: the commands and the provider's README describe
// the local configuration first and Infisical as the option.
func TestReleasePlugin_LocalConfigurationIsTheDefault(t *testing.T) {
	read := func(fsys fs.FS, path string) string {
		data, err := fs.ReadFile(fsys, path)
		if err != nil {
			t.Fatalf("reading %s: %v", path, err)
		}
		return string(data)
	}
	assertContainsAll(t, "commands/upgrade-check.md", read(CoreFS(), "commands/upgrade-check.md"),
		"deploy.instances", "deploy.servers", "--source infisical", "password_env")
	assertContainsAll(t, "commands/deploy-setup.md", read(CoreFS(), "commands/deploy-setup.md"),
		"`source` (`config`, the default", "`app`", "deploy.instances")
	assertContainsAll(t, "commands/ship.md", read(CoreFS(), "commands/ship.md"),
		"--source <source>")
	assertContainsAll(t, "release-ssh-compose/README.md", read(ExtensionsFS(), "release-ssh-compose/README.md"),
		"`source: config` (the default)", "deploy.servers", "deploy.instances", "password_env", "source: env")
}

// infisical-source-provider S1/S2: the setup offers infisical only when
// its provider is active, the ssh-compose README no longer documents the
// moved keys, and the provider's README documents --expand=true and how
// to activate it.
func TestReleasePlugin_InfisicalIsAnOptionalSourceProvider(t *testing.T) {
	read := func(fsys fs.FS, path string) string {
		data, err := fs.ReadFile(fsys, path)
		if err != nil {
			t.Fatalf("reading %s: %v", path, err)
		}
		return string(data)
	}
	assertContainsAll(t, "commands/deploy-setup.md", read(CoreFS(), "commands/deploy-setup.md"),
		"infisical@nerv-release", "infisical_app_path", "nerv-release init")
	assertContainsAll(t, "commands/upgrade-check.md", read(CoreFS(), "commands/upgrade-check.md"),
		"nerv-release configure --set infisical.project_id=<id>", "nerv-release install --with-provider infisical")
	assertContainsAll(t, "release-infisical/README.md", read(ExtensionsFS(), "release-infisical/README.md"),
		"--expand=true", "nerv-release install --with-provider infisical", "nerv-release migrate --user")
	for _, path := range []string{"release-ssh-compose/README.md"} {
		text := read(ExtensionsFS(), path)
		for _, old := range []string{"infisical_project_id", "infisical_domain"} {
			if strings.Contains(text, old) {
				t.Errorf("%s still documents %s (moved to deploy.providers.infisical)", path, old)
			}
		}
	}
	for _, path := range []string{"commands/deploy-setup.md", "commands/upgrade-check.md"} {
		if strings.Contains(read(CoreFS(), path), "ssh-compose.infisical_project_id") {
			t.Errorf("%s still names ssh-compose.infisical_project_id", path)
		}
	}
}

// reuse-dry-run-build: the commands and the release skill say that the
// real build reuses the dry run's build and how to force a rebuild.
func TestReleasePlugin_BuildSaysItReusesTheDryRun(t *testing.T) {
	for _, path := range []string{"commands/build.md", "skills/release/SKILL.md"} {
		data, err := fs.ReadFile(CoreFS(), path)
		if err != nil {
			t.Fatal(err)
		}
		assertContainsAll(t, path, string(data), "reused", "--rebuild", ".nerv/candidates/")
	}
}
