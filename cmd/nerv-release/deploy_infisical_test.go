package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"

	nervrelease "github.com/war-apps/nerv-release-by-gentle-ai"
)

const infisicalTargetRelease = "deploy:\n  targets:\n    - name: staging\n      provider: ssh-compose\n      config:\n        environment: staging\n        source: infisical\n        infisical_app_path: /a\n"

// deployWithGlobal runs `nerv-release deploy` on a repository with one
// source infisical target and the given global release.yaml; the
// artifact does not exist, so only a refusal made before the run can
// name anything but the artifact.
func deployWithGlobal(t *testing.T, global string) (int, string) {
	t.Helper()
	repo := setupRepo(t, map[string]string{".ai-workflow/release.yaml": infisicalTargetRelease})
	home := t.TempDir()
	t.Setenv("AppData", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	if global != "" {
		writeGlobal(t, home, global)
	}
	opts := testOptions(home)
	opts.Runner = runner.ExecRunner{}
	opts.ExtensionsFS = nervrelease.ExtensionsFS()
	var stdout, stderr bytes.Buffer
	code := run([]string{"deploy", "--cwd", repo, "--artifact", filepath.Join(repo, "missing"), "--dry-run"}, &stdout, &stderr, opts)
	return code, stderr.String()
}

// Review: a missing project id is refused before anything is pushed,
// never discovered by the deploy step after the release went out.
func TestDeployRefusesInfisicalWithoutProjectIDBeforeTheRun(t *testing.T) {
	code, stderr := deployWithGlobal(t, "")
	if code != 1 || !strings.Contains(stderr, "target staging: source infisical needs deploy.providers.infisical.project_id: nerv-release configure --set infisical.project_id=<id>") {
		t.Errorf("exit %d, stderr %s", code, stderr)
	}
}

// Review Focus 1, at the command: old keys are refused with the migrate
// command, before the project id check.
func TestDeployRefusesMovedInfisicalUserKeys(t *testing.T) {
	code, stderr := deployWithGlobal(t, "deploy:\n  providers:\n    ssh-compose:\n      infisical_project_id: p-1\n")
	if code == 0 || !strings.Contains(stderr, "run nerv-release migrate --user") {
		t.Errorf("exit %d, stderr %s", code, stderr)
	}
}

func TestDeployWithInfisicalProjectIDPassesTheCheck(t *testing.T) {
	_, stderr := deployWithGlobal(t, "deploy:\n  providers:\n    infisical:\n      project_id: p-1\n")
	if strings.Contains(stderr, "needs deploy.providers.infisical.project_id") {
		t.Errorf("stderr %s", stderr)
	}
}

// Configuration scopes S1: the project id may come from the repository's
// local release.local.yaml instead of the global file.
func TestDeployReadsTheProjectIDFromTheLocalFile(t *testing.T) {
	repo := setupRepo(t, map[string]string{
		".ai-workflow/release.yaml":       infisicalTargetRelease,
		".ai-workflow/release.local.yaml": "deploy:\n  providers:\n    infisical:\n      project_id: p-local\n",
	})
	home := t.TempDir()
	t.Setenv("AppData", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	opts := testOptions(home)
	opts.Runner = runner.ExecRunner{}
	opts.ExtensionsFS = nervrelease.ExtensionsFS()
	var stdout, stderr bytes.Buffer
	run([]string{"deploy", "--cwd", repo, "--artifact", filepath.Join(repo, "missing"), "--dry-run"}, &stdout, &stderr, opts)
	if strings.Contains(stderr.String(), "needs deploy.providers.infisical.project_id") {
		t.Errorf("stderr %s", stderr.String())
	}
}
