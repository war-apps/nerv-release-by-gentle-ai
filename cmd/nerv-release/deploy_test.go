package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"
	nervrelease "github.com/war-apps/nerv-release-by-gentle-ai"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/config"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/workflowconfig"
)

// A deploy provider key comes from the user file only when its manifest
// declares scope: user; a repository key there no longer applies.
func TestUserProviderValue_OnlyPersonalKeys(t *testing.T) {
	personal, err := workflowconfig.LoadPersonal(nervrelease.ExtensionsFS())
	if err != nil {
		t.Fatal(err)
	}
	wc := workflowconfig.Config{
		User:     config.Parse("deploy:\n  providers:\n    ssh-compose:\n      ssh_auth: key\n      ssh_port: 2222\n"),
		Personal: personal,
	}
	value := userProviderValue(wc)
	if v, ok := value("ssh-compose", "ssh_auth"); !ok || v != "key" {
		t.Errorf("ssh_auth = %q, %v; want key (scope: user)", v, ok)
	}
	if v, ok := value("ssh-compose", "ssh_port"); ok {
		t.Errorf("ssh_port = %q from the user file; a scope: repo key comes from the project only", v)
	}
	if _, ok := userProviderValue(workflowconfig.Config{Personal: personal})("ssh-compose", "ssh_auth"); ok {
		t.Error("a value without a user file")
	}
}

func TestRunDeploy_RequiresTheArtifact(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"deploy"}, &stdout, &stderr, testOptions(t.TempDir())); code != 2 || !strings.Contains(stderr.String(), "--artifact is required") {
		t.Errorf("exit %d, stderr %s", code, stderr.String())
	}
	stdout.Reset()
	if code := run([]string{"deploy", "--help"}, &stdout, &stderr, testOptions(t.TempDir())); code != 0 || !strings.Contains(stdout.String(), "Usage: nerv-release deploy --artifact") {
		t.Errorf("help: exit %d\n%s", code, stdout.String())
	}
}

// The help says plainly what is checked before anything is written: the
// publish step's docker and registry logins, and a target's preflight.
func TestRunDeploy_HelpExplainsThePreflight(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"deploy", "--help"}, &stdout, &stderr, testOptions(t.TempDir())); code != 0 {
		t.Fatalf("help: exit %d", code)
	}
	help := strings.Join(strings.Fields(stdout.String()), " ")
	want := "Before anything is cloned or pushed, docker and each image registry's credentials in the docker config are checked (when there are images to publish), and each target's preflight checks the target's config and that the tools its provider needs are installed (release-ssh-compose: sshpass for password authentication, infisical for source infisical)."
	if !strings.Contains(help, want) {
		t.Errorf("help lacks %q:\n%s", want, stdout.String())
	}
}

// A repository without a deploy: section is refused (exit 1) before
// anything runs.
func TestRunDeploy_RefusesAnUnconfiguredRepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	opts := testOptions(t.TempDir())
	opts.Runner = runner.ExecRunner{}
	opts.ExtensionsFS = nervrelease.ExtensionsFS()
	var stdout, stderr bytes.Buffer
	code := run([]string{"deploy", "--cwd", repo, "--artifact", filepath.Join(repo, "x"), "--json"}, &stdout, &stderr, opts)
	if code != 1 || !strings.Contains(stderr.String(), "no deploy: section") {
		t.Fatalf("exit %d, stderr %s", code, stderr.String())
	}
	var out map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil || !strings.Contains(out["error"].(string), "deploy:") {
		t.Errorf("json report %q: %v", stdout.String(), err)
	}
}

// The hidden native provider command answers with a JSON response, for
// every operation of the release-ssh-compose provider.
func TestRunProvider_DeploySSHComposeAnswersJSON(t *testing.T) {
	for _, op := range []string{"preflight", "deploy", "verify"} {
		opts := testOptions(t.TempDir())
		opts.Stdin = strings.NewReader(`{"contract":1,"extension":"deploy","operation":"` + op + `","config":{}}`)
		var stdout, stderr bytes.Buffer
		code := run([]string{"provider", "release-ssh-compose", op}, &stdout, &stderr, opts)
		var resp map[string]any
		if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
			t.Fatalf("%s: stdout %q: %v", op, stdout.String(), err)
		}
		if msg, _ := resp["message"].(string); code != 1 || resp["status"] != "failed" || !strings.Contains(msg, "config.environment is required") {
			t.Errorf("%s: exit %d, response %v", op, code, resp)
		}
	}
	opts := testOptions(t.TempDir())
	// nerv-release deploy sends the config with the manifest's defaults applied.
	opts.Stdin = strings.NewReader(`{"operation":"preflight","config":{"environment":"staging","ssh_auth":"password","source":"infisical",` +
		`"infisical_project_id":"p","infisical_app_path":"/a","ssh_known_hosts":"~/.ssh/known_hosts","ssh_port":"22","ssh_connect_timeout":"10s",` +
		`"update_timeout":"15m","verify_healthy":"true","version_label":"org.opencontainers.image.version","verify_timeout":"120s"}}`)
	var stdout, stderr bytes.Buffer
	// On Windows, ssh_auth password runs through plink (checked at
	// plink_path by the preflight itself), not sshpass.
	wantRequires := `"data":{"requires":["sshpass","infisical"]}`
	if runtime.GOOS == "windows" {
		wantRequires = `"data":{"requires":["infisical"]}`
		opts.Stdin = strings.NewReader(strings.Replace(readAll(t, opts.Stdin), `"ssh_auth":"password"`, `"ssh_auth":"password","plink_path":"`+jsonPath(os.Args[0])+`"`, 1))
	}
	if code := run([]string{"provider", "release-ssh-compose", "preflight"}, &stdout, &stderr, opts); code != 0 ||
		!strings.Contains(stdout.String(), wantRequires) {
		t.Errorf("preflight: exit %d, stdout %s", code, stdout.String())
	}
	if strings.Contains(usage, "provider release-ssh-compose") || strings.Contains(usage, "release-ssh-compose <") || !strings.Contains(usage, "deploy --artifact") {
		t.Errorf("usage must list deploy and hide the provider command:\n%s", usage)
	}
}

// Only nerv-release's native providers run under nerv-release provider; a
// top-level release-ssh-compose command does not exist.
func TestRunProvider_RefusesAnUnknownProvider(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"provider", "release-github", "createRelease"}, &stdout, &stderr, testOptions(t.TempDir())); code != 2 ||
		!strings.Contains(stderr.String(), `"release-github" is not a native provider (release-bash, release-conventional-commits, release-docker-compose, release-infisical, release-script, release-ssh-compose)`) {
		t.Errorf("exit %d, stderr %s", code, stderr.String())
	}
	stderr.Reset()
	if code := run([]string{"provider", "release-ssh-compose"}, &stdout, &stderr, testOptions(t.TempDir())); code != 2 || !strings.Contains(stderr.String(), "usage: nerv-release provider") {
		t.Errorf("exit %d, stderr %s", code, stderr.String())
	}
	stderr.Reset()
	if code := run([]string{"release-ssh-compose", "deploy"}, &stdout, &stderr, testOptions(t.TempDir())); code == 0 {
		t.Errorf("the removed release-ssh-compose command still runs: exit %d", code)
	}
}

// R-S2, R-S3: the release providers are native exec providers: the hidden
// nerv-release provider release-<name> <operation> reads the common
// request on stdin and prints the common response on stdout.
func TestRunProvider_RunsTheNativeReleaseProviders(t *testing.T) {
	call := func(plugin, op, request string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		opts := testOptions(t.TempDir())
		opts.Stdin = strings.NewReader(request)
		code := run([]string{"provider", plugin, op}, &stdout, &stderr, opts)
		return code, stdout.String(), stderr.String()
	}
	code, out, _ := call("release-docker-compose", "plan", `{"contract":1,"extension":"release","operation":"plan","config":{"file":"docker-compose.yml"},"payload":{"project":"api","at":"release.projects[0]","stages":[]}}`)
	if code != 0 || !strings.Contains(out, `"status":"ok"`) || !strings.Contains(out, `"exec":["docker","compose","-f","docker-compose.yml","build"]`) {
		t.Errorf("plan: exit %d, stdout %s", code, out)
	}
	code, out, _ = call("release-conventional-commits", "validate", `{"contract":1,"extension":"release","operation":"validate","config":{"tag_format":"v1"},"payload":{"projects":[]}}`)
	if code != 1 || !strings.Contains(out, `"status":"failed"`) || !strings.Contains(out, `release.providers.conventional-commits.tag_format`) {
		t.Errorf("validate: exit %d, stdout %s", code, out)
	}
	if code, _, stderr := call("release-bash", "plan", "not json"); code != 2 || !strings.Contains(stderr, "not the JSON envelope") {
		t.Errorf("bad request: exit %d, stderr %s", code, stderr)
	}
}

func readAll(t *testing.T, r io.Reader) string {
	t.Helper()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// jsonPath escapes a file path for a JSON string.
func jsonPath(p string) string {
	b, _ := json.Marshal(p)
	return string(b[1 : len(b)-1])
}
