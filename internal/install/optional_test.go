package install_test

import (
	"slices"
	"testing"
	"testing/fstest"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/install"
)

// withOptional adds an optional provider (provider.yaml optional: true).
func withOptional(deps install.Deps) install.Deps {
	fsys := deps.ExtensionsFS.(fstest.MapFS)
	fsys["release-infisical/.claude-plugin/plugin.json"] = &fstest.MapFile{Data: []byte(`{"name":"release-infisical","version":"1.0.0"}`)}
	fsys["release-infisical/provider.yaml"] = &fstest.MapFile{Data: []byte("name: infisical\noptional: true\n")}
	return deps
}

func enabledIDs(t *testing.T, path string) map[string]any {
	t.Helper()
	return readSettings(t, path)["enabledPlugins"].(map[string]any)
}

func TestOptionalProviders(t *testing.T) {
	deps, _ := newDeps(t)
	deps = withOptional(deps)
	got, err := install.OptionalProviders(deps.ExtensionsFS)
	if err != nil || !slices.Equal(got, []string{"release-infisical"}) {
		t.Errorf("OptionalProviders = %v, %v", got, err)
	}
}

func TestInstallFreshMachineSkipsOptional(t *testing.T) {
	deps, settingsPath := newDeps(t)
	deps = withOptional(deps)
	result, err := install.Install(deps)
	if err != nil {
		t.Fatal(err)
	}
	enabled := enabledIDs(t, settingsPath)
	if _, ok := enabled["release-infisical@nerv-release"]; ok {
		t.Errorf("enabledPlugins = %v: an optional provider is never bundled", enabled)
	}
	if enabled["release-bash@nerv-release"] != true || slices.Contains(result.BundledProviders, "release-infisical") {
		t.Errorf("enabled %v, bundled %v", enabled, result.BundledProviders)
	}
}

// Activating the optional provider on a fresh machine still bundles the
// others: the activation is not a provider the user "already had".
func TestInstallActivateOptional(t *testing.T) {
	deps, settingsPath := newDeps(t)
	deps = withOptional(deps)
	deps.Activate = []string{"release-infisical"}
	result, err := install.Install(deps)
	if err != nil {
		t.Fatal(err)
	}
	enabled := enabledIDs(t, settingsPath)
	if enabled["release-infisical@nerv-release"] != true || enabled["release-bash@nerv-release"] != true {
		t.Errorf("enabledPlugins = %v", enabled)
	}
	if !slices.Equal(result.ActivatedOptional, []string{"release-infisical"}) {
		t.Errorf("ActivatedOptional = %v", result.ActivatedOptional)
	}
}

func TestInstallCarriesOverEnabledOptional(t *testing.T) {
	deps, settingsPath := newDeps(t)
	deps = withOptional(deps)
	writeSettings(t, settingsPath, `{"enabledPlugins":{"release-bash@nerv-release":true,"release-infisical@nerv-release":true}}`)
	if _, err := install.Install(deps); err != nil {
		t.Fatal(err)
	}
	if enabled := enabledIDs(t, settingsPath); enabled["release-infisical@nerv-release"] != true {
		t.Errorf("enabledPlugins = %v", enabled)
	}
}

func TestInstallDeactivateOptional(t *testing.T) {
	deps, settingsPath := newDeps(t)
	deps = withOptional(deps)
	deps.Deactivate = []string{"release-infisical"}
	writeSettings(t, settingsPath, `{"enabledPlugins":{"release-bash@nerv-release":true,"release-infisical@nerv-release":true}}`)
	result, err := install.Install(deps)
	if err != nil {
		t.Fatal(err)
	}
	enabled := enabledIDs(t, settingsPath)
	if _, ok := enabled["release-infisical@nerv-release"]; ok {
		t.Errorf("enabledPlugins = %v, want release-infisical removed", enabled)
	}
	if enabled["release-bash@nerv-release"] != true || !slices.Equal(result.DeactivatedOptional, []string{"release-infisical"}) {
		t.Errorf("enabled %v, deactivated %v", enabled, result.DeactivatedOptional)
	}
}

func TestEnabled(t *testing.T) {
	deps, settingsPath := newDeps(t)
	if install.Enabled(settingsPath, "release-infisical") {
		t.Error("no settings file: not enabled")
	}
	writeSettings(t, settingsPath, `{"enabledPlugins":{"release-infisical@nerv-release":true}}`)
	if !install.Enabled(settingsPath, "release-infisical") || install.Enabled(settingsPath, "release-bash") {
		t.Error("Enabled mismatch")
	}
	_ = deps
}
