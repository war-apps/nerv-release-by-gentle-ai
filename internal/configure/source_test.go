package configure_test

import (
	"os"
	"strings"
	"testing"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/config"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/configure"
)

const sourceQuestion = "Deploy data source for upgrade-check (config|infisical)"

func activeInfisical(deps configure.Deps) configure.Deps {
	deps.ActiveProviders = func() []string { return []string{"release-infisical"} }
	return deps
}

func readDoc(t *testing.T, path string) *config.Document {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return config.Parse(string(data))
}

// infisical-source-provider S2: without the provider active, configure
// never asks for the source (the wizard is unchanged).
func TestWizardNoSourceQuestionWhenInactive(t *testing.T) {
	deps := newDeps(t)
	var out strings.Builder
	if _, err := configure.RunWizard(deps, strings.NewReader("n\n"), &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "Deploy data source") || strings.Contains(out.String(), "infisical") {
		t.Errorf("out = %q", out.String())
	}
}

func TestWizardAsksSourceWhenActive(t *testing.T) {
	deps := activeInfisical(newDeps(t))
	var out strings.Builder
	// source infisical, project_id p1, domain kept, "Configure
	// ssh-compose?" no, write yes.
	in := strings.NewReader("infisical\np1\n\nn\ny\n")
	if _, err := configure.RunWizard(deps, in, &out); err != nil {
		t.Fatalf("RunWizard: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), sourceQuestion+" [config]: ") {
		t.Errorf("out = %q, want the source question", out.String())
	}
	doc := readDoc(t, deps.GlobalPath)
	for path, want := range map[string]string{
		"deploy.providers.ssh-compose.upgrade_source": "infisical",
		"deploy.providers.infisical.project_id":       "p1",
	} {
		if v, _ := doc.Scalar(path); v != want {
			t.Errorf("%s = %q, want %q", path, v, want)
		}
	}
}

func TestWizardSkipsInfisicalKeysOnConfig(t *testing.T) {
	deps := activeInfisical(newDeps(t))
	var out strings.Builder
	if _, err := configure.RunWizard(deps, strings.NewReader("\nn\n"), &out); err != nil {
		t.Fatalf("RunWizard: %v\n%s", err, out.String())
	}
	if strings.Contains(out.String(), "Infisical project") {
		t.Errorf("out = %q: source config must not prompt the infisical keys", out.String())
	}
}

// ssh-compose's own upgrade_source is not asked twice once the source
// question owns it.
func TestWizardDoesNotAskUpgradeSourceTwice(t *testing.T) {
	deps := activeInfisical(newDeps(t))
	var out strings.Builder
	in := strings.NewReader("\ny\n" + strings.Repeat("\n", 20))
	_, _ = configure.RunWizard(deps, in, &out)
	if strings.Count(out.String(), "upgrade-check reads the instances") != 0 {
		t.Errorf("out = %q: ssh-compose's upgrade_source prompt asked again", out.String())
	}
}

func TestSetInfisicalKey(t *testing.T) {
	deps := newDeps(t)
	if _, err := configure.Set(deps, "infisical.project_id=p1"); err != nil {
		t.Fatal(err)
	}
	if v, _ := readDoc(t, deps.GlobalPath).Scalar("deploy.providers.infisical.project_id"); v != "p1" {
		t.Errorf("project_id = %q", v)
	}
}

func TestPrintListsInfisicalOnlyWhenActive(t *testing.T) {
	has := func(out configure.PrintOutput) bool {
		for _, p := range out.Providers {
			if p.Name == "infisical" {
				return true
			}
		}
		return false
	}
	deps := newDeps(t)
	out, err := configure.Print(deps)
	if err != nil || has(out) {
		t.Errorf("inactive: %v %v", has(out), err)
	}
	out, err = configure.Print(activeInfisical(deps))
	if err != nil || !has(out) {
		t.Errorf("active: %v %v", has(out), err)
	}
}
