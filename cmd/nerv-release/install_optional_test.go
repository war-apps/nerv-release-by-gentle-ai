package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/war-apps/nerv-kit-by-gentle-ai/aiworkflow"
)

const infisicalID = "release-infisical@nerv-release"

// installRun runs nerv-release install with args and returns its output;
// it fails unless install exits want.
func installRun(t *testing.T, opts options, want int, args ...string) (string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if code := runInstall(args, &stdout, &stderr, opts); code != want {
		t.Fatalf("install %v: code %d, want %d\nstdout %s\nstderr %s", args, code, want, stdout.String(), stderr.String())
	}
	return stdout.String(), stderr.String()
}

func pluginEnabled(t *testing.T, home, id string) bool {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil {
		return false
	}
	var m struct {
		EnabledPlugins map[string]bool `json:"enabledPlugins"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m.EnabledPlugins[id]
}

func writeGlobal(t *testing.T, home, content string) string {
	t.Helper()
	path := aiworkflow.UserConfigPath(home, runtime.GOOS, "release")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// infisical-source-provider S2: on a terminal, install asks whether to
// activate the optional Infisical provider; the default is no.
func TestInstallOffersInfisicalOnTerminal(t *testing.T) {
	opts := fakeInstallOptions(t, true, "y\n")
	stdout, _ := installRun(t, opts, 0, "--no-configure")
	if !strings.Contains(stdout, "Activate the Infisical source provider? [y/N]: ") {
		t.Errorf("stdout = %q, want the activation prompt", stdout)
	}
	if !pluginEnabled(t, opts.Home, infisicalID) {
		t.Error("y did not activate release-infisical")
	}
}

func TestInstallInfisicalDefaultIsNo(t *testing.T) {
	opts := fakeInstallOptions(t, true, "\n")
	installRun(t, opts, 0, "--no-configure")
	if pluginEnabled(t, opts.Home, infisicalID) {
		t.Error("the default answer activated release-infisical")
	}
	if !pluginEnabled(t, opts.Home, "release-ssh-compose@nerv-release") {
		t.Error("the bundled providers must still be installed")
	}
}

func TestInstallNonTerminalHintsTheFlag(t *testing.T) {
	opts := fakeInstallOptions(t, false, "")
	stdout, _ := installRun(t, opts, 0, "--no-configure")
	if !strings.Contains(stdout, "nerv-release install --with-provider infisical") {
		t.Errorf("stdout = %q, want the --with-provider hint", stdout)
	}
	if strings.Contains(stdout, "Activate the Infisical source provider?") || pluginEnabled(t, opts.Home, infisicalID) {
		t.Error("a non-terminal run must neither prompt nor activate")
	}
}

func TestInstallWithAndWithoutProvider(t *testing.T) {
	opts := fakeInstallOptions(t, false, "")
	stdout, _ := installRun(t, opts, 0, "--no-configure", "--with-provider", "infisical")
	if !pluginEnabled(t, opts.Home, infisicalID) {
		t.Fatal("--with-provider infisical did not activate it")
	}
	if !strings.Contains(stdout, "Activated release-infisical@nerv-release.") {
		t.Errorf("stdout = %q", stdout)
	}
	stdout, _ = installRun(t, opts, 0, "--no-configure", "--without-provider", "infisical")
	if pluginEnabled(t, opts.Home, infisicalID) {
		t.Fatal("--without-provider infisical did not deactivate it")
	}
	if !strings.Contains(stdout, "Deactivated release-infisical@nerv-release.") {
		t.Errorf("stdout = %q", stdout)
	}
}

// Already active: no prompt, kept on a reinstall.
func TestInstallKeepsAnActiveInfisicalWithoutAsking(t *testing.T) {
	opts := fakeInstallOptions(t, false, "")
	installRun(t, opts, 0, "--no-configure", "--with-provider", "infisical")
	opts.IsTerminal = func() bool { return true }
	opts.Stdin = strings.NewReader("")
	stdout, _ := installRun(t, opts, 0, "--no-configure")
	if strings.Contains(stdout, "Activate the Infisical source provider?") || !pluginEnabled(t, opts.Home, infisicalID) {
		t.Errorf("stdout = %q, enabled = %v", stdout, pluginEnabled(t, opts.Home, infisicalID))
	}
}

func TestInstallRefusesAnUnknownOptionalProvider(t *testing.T) {
	opts := fakeInstallOptions(t, false, "")
	_, stderr := installRun(t, opts, 2, "--with-provider", "vault")
	if !strings.Contains(stderr, `"vault" is not an optional provider (infisical)`) {
		t.Errorf("stderr = %q", stderr)
	}
}

// A global release.yaml already using Infisical activates the provider
// without asking: the deploy would otherwise fail.
func TestInstallAutoActivatesWhenInfisicalIsInUse(t *testing.T) {
	for name, global := range map[string]string{
		"new keys":       "deploy:\n  providers:\n    infisical:\n      project_id: p1\n",
		"upgrade_source": "deploy:\n  providers:\n    ssh-compose:\n      upgrade_source: infisical\n",
	} {
		t.Run(name, func(t *testing.T) {
			opts := fakeInstallOptions(t, false, "")
			writeGlobal(t, opts.Home, global)
			stdout, _ := installRun(t, opts, 0, "--no-configure")
			if !strings.Contains(stdout, "Infisical is in use in your release.yaml: activating the infisical provider.") || !pluginEnabled(t, opts.Home, infisicalID) {
				t.Errorf("stdout = %q", stdout)
			}
		})
	}
}

// Old keys: activated, and on a terminal the migration is offered (yes
// by default).
func TestInstallOffersTheMigrationOfOldInfisicalKeys(t *testing.T) {
	opts := fakeInstallOptions(t, true, "\n")
	path := writeGlobal(t, opts.Home, "deploy:\n  providers:\n    ssh-compose:\n      infisical_project_id: p1\n")
	stdout, _ := installRun(t, opts, 0, "--no-configure")
	if !strings.Contains(stdout, "Old Infisical keys found in "+path+". Migrate them now? [Y/n]: ") {
		t.Errorf("stdout = %q, want the migration offer", stdout)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "infisical_project_id") || !strings.Contains(string(data), "project_id: p1") {
		t.Errorf("global release.yaml =\n%s", data)
	}
	if !pluginEnabled(t, opts.Home, infisicalID) {
		t.Error("old keys must activate the provider")
	}
}

func TestInstallOldInfisicalKeysDeclinedOrNonTerminal(t *testing.T) {
	for name, answers := range map[string]string{"declined": "n\n", "non-terminal": ""} {
		t.Run(name, func(t *testing.T) {
			opts := fakeInstallOptions(t, answers != "", answers)
			global := "deploy:\n  providers:\n    ssh-compose:\n      infisical_project_id: p1\n"
			path := writeGlobal(t, opts.Home, global)
			stdout, _ := installRun(t, opts, 0, "--no-configure")
			if data, _ := os.ReadFile(path); string(data) != global {
				t.Errorf("the global file changed:\n%s", data)
			}
			if !strings.Contains(stdout, "run nerv-release migrate --user") {
				t.Errorf("stdout = %q, want the migrate hint", stdout)
			}
		})
	}
}

// configure lists and asks the infisical provider only once install
// activated it.
func TestConfigureSeesTheActiveInfisicalProvider(t *testing.T) {
	opts := fakeInstallOptions(t, false, "")
	installRun(t, opts, 0, "--no-configure")
	if got := configureDeps(opts.Home).ActiveProviders(); len(got) != 0 {
		t.Errorf("inactive: ActiveProviders = %v", got)
	}
	installRun(t, opts, 0, "--no-configure", "--with-provider", "infisical")
	if got := configureDeps(opts.Home).ActiveProviders(); len(got) != 1 || got[0] != infisicalPlugin {
		t.Errorf("active: ActiveProviders = %v", got)
	}
}

// The top-level help names install's optional-provider flags.
func TestHelpNamesInstallProviderFlags(t *testing.T) {
	var stdout, stderr bytes.Buffer
	run([]string{"help"}, &stdout, &stderr, testOptions(t.TempDir()))
	if !strings.Contains(stdout.String()+stderr.String(), "install [--no-configure] [--with-provider <name>] [--without-provider <name>]") {
		t.Errorf("help = %s%s", stdout.String(), stderr.String())
	}
}
