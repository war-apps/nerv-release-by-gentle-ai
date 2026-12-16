package nervrelease

import (
	"io/fs"
	"os"
	"strings"
	"testing"
)

func readCoreFile(t *testing.T, path string) string {
	t.Helper()
	data, err := fs.ReadFile(CoreFS(), path)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return string(data)
}

func readRepoFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return string(data)
}

// Configuration scopes S5: the contract skills read the merged
// configuration from the CLI and name the three layers.
func TestReleaseSkills_ReadResolvedConfiguration(t *testing.T) {
	for _, path := range []string{"skills/release/SKILL.md", "skills/deploy/SKILL.md"} {
		assertContainsAll(t, path, readCoreFile(t, path),
			"nerv-release config show --json", "release.local.yaml", "`sources`", "`warnings`", "personal")
	}
}

// The setup commands ask where to save and validate through the merged
// view.
func TestReleaseSetupCommands_OfferTheSaveScope(t *testing.T) {
	for _, path := range []string{"commands/setup.md", "commands/deploy-setup.md"} {
		assertContainsAll(t, path, readCoreFile(t, path),
			"[g]lobal", "[r]epository (shared)", "[l]ocal (only me)",
			"config show --json", "release.local.yaml", ".ai-workflow/*.local.yaml*")
	}
}

func TestReleaseCommandsAndAgents_NameTheLocalLayer(t *testing.T) {
	assertContainsAll(t, "commands/upgrade-check.md", readCoreFile(t, "commands/upgrade-check.md"), "release.local.yaml")
	assertContainsAll(t, "agents/deployer.md", readCoreFile(t, "agents/deployer.md"), "nerv-release config show --json")
}

func TestReleaseDocs_DocumentScopes(t *testing.T) {
	for _, path := range []string{"README.md", "docs/release-commands.md"} {
		assertContainsAll(t, path, readRepoFile(t, path),
			"release.local.yaml", "nerv-release config show --json", "--scope", ".ai-workflow/*.local.yaml*")
	}
	assertContainsAll(t, "CHANGELOG.md", readRepoFile(t, "CHANGELOG.md"), "## [Unreleased]", "release.local.yaml")
	assertContainsAll(t, "release-ssh-compose/provider.yaml", readRepoFile(t, "plugin/extensions/release-ssh-compose/provider.yaml"),
		"never from the repository file")
}

// No prose still says a personal key lives only in the global file, or
// that the global deploy: keys never apply at run time.
func TestReleaseProse_NoGlobalOnlyClaims(t *testing.T) {
	gone := []string{
		"belongs only in the global\nfile",
		"in the global `release.yaml` only",
		"Its other `deploy:` keys no\n   longer apply either",
	}
	files := map[string]string{
		"docs/release-commands.md":  readRepoFile(t, "docs/release-commands.md"),
		"commands/deploy-setup.md":  readCoreFile(t, "commands/deploy-setup.md"),
		"skills/deploy/SKILL.md":    readCoreFile(t, "skills/deploy/SKILL.md"),
		"commands/upgrade-check.md": readCoreFile(t, "commands/upgrade-check.md"),
	}
	for path, text := range files {
		for _, g := range gone {
			if strings.Contains(text, g) {
				t.Errorf("%s still says %q", path, g)
			}
		}
	}
}
