package deploy

import (
	"context"
	"strings"
	"testing"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/proc"
)

// fakeProc answers each command by its first argument (the subcommand or,
// for ssh, the remote command) and records them.
type fakeProc struct {
	cmds   []proc.Command
	answer func(proc.Command) (proc.Result, error)
	// answerCtx, when set, answers instead with the command's context.
	answerCtx func(context.Context, proc.Command) (proc.Result, error)
}

func (f *fakeProc) Run(ctx context.Context, c proc.Command) (proc.Result, error) {
	f.cmds = append(f.cmds, c)
	if f.answerCtx != nil {
		return f.answerCtx(ctx, c)
	}
	if f.answer == nil {
		return proc.Result{}, nil
	}
	return f.answer(c)
}

func TestEnvSource_ReadsTheNamespacedVariables(t *testing.T) {
	vars := map[string]string{
		"NERV_DEPLOY_PRODUCTION_BLUE_DOCKER_SSH_HOST":          "10.0.0.10",
		"NERV_DEPLOY_PRODUCTION_BLUE_DOCKER_SSH_PASS":          "s3cr3t",
		"NERV_DEPLOY_PRODUCTION_BLUE_DOCKER_CONTAINER_VARIANT": "blue",
		"NERV_DEPLOY_STAGING_DOCKER_SSH_HOST":                  "10.0.0.20",
		"NERV_DEPLOY_PRODUCTION_BLUE_UNRELATED":                "x",
	}
	d, err := EnvSource{Getenv: func(k string) string { return vars[k] }}.Read(context.Background(), "production-blue")
	if err != nil {
		t.Fatal(err)
	}
	if d["DOCKER_SSH_HOST"] != "10.0.0.10" || d["DOCKER_SSH_PASS"] != "s3cr3t" || d["DOCKER_CONTAINER_VARIANT"] != "blue" || len(d) != 3 {
		t.Errorf("data %v", d)
	}
}

func dataFor(env string) Data {
	return Data{
		"DOCKER_SSH_HOST": "10.0.0.1", "DOCKER_SSH_USER": "deploy", "DOCKER_SSH_PASS": "pw",
		"DOCKER_COMPOSE_PATH": "/srv/apps", "DOCKER_COMPOSE_SCRIPT": "./manage.sh",
		"DOCKER_CONTAINER_NAME": "api", "DOCKER_CONTAINER_VARIANT": env, "DOCKER_IMAGE_VERSION": "alpha",
		"DOCKER_DEPLOY_STRATEGY": "rolling",
	}
}

func TestNewTarget(t *testing.T) {
	tg, err := NewTarget("development", dataFor("alpha"), "password")
	if err != nil || tg.Container != "api-alpha" || tg.Host != "10.0.0.1" || tg.Password != "pw" || !tg.Enabled || tg.ImageVersion != "alpha" {
		t.Fatalf("target %+v, %v", tg, err)
	}
	for _, off := range []string{"false", "0", "No", "OFF"} {
		d := dataFor("alpha")
		d["DOCKER_DEPLOY_ENABLED"] = off
		if tg, _ := NewTarget("development", d, "password"); tg.Enabled {
			t.Errorf("DOCKER_DEPLOY_ENABLED=%s enabled", off)
		}
	}
	d := dataFor("alpha")
	delete(d, "DOCKER_SSH_HOST")
	delete(d, "DOCKER_CONTAINER_NAME")
	delete(d, "DOCKER_SSH_PASS")
	_, err = NewTarget("staging", d, "password")
	for _, want := range []string{"staging", "DOCKER_SSH_HOST", "DOCKER_CONTAINER_NAME", "DOCKER_SSH_PASS"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err %v lacks %s", err, want)
		}
	}
	if _, err := NewTarget("staging", d, "key"); err == nil || strings.Contains(err.Error(), "DOCKER_SSH_PASS") {
		t.Errorf("auth key needs no password: %v", err)
	}
	if strings.Contains(fmtTarget(tg), "pw") {
		t.Error("the password is printed")
	}
}

func fmtTarget(t Target) string { return strings.Join([]string{t.String()}, "") }

func rel(version, branch string) Release {
	return Release{Version: version, Branch: branch, GitTag: "v" + version}
}

func TestSelect_Target(t *testing.T) {
	for _, tt := range []struct {
		imageVersion, version string
		want                  bool
	}{
		{"1.4.0", "1.4.0", true},
		{"v1.4.0", "1.4.0", true},
		{"1.4.0-rc.1", "1.4.0-rc.1", true},
		{"1.3.0", "1.4.0", false},
		{"latest", "1.4.0", true},
		{"latest", "1.4.0-alpha.3", false},
		{"alpha", "1.4.0-alpha.3", true},
		{"alpha", "1.4.0", false},
		{"beta", "1.4.0-rc.2", true},
		{"beta", "1.4.0-beta.1", true},
		{"beta", "1.4.0-alpha.1", false},
		{"next", "2.0.0-next.1", true},
		{"next", "1.4.0", false},
	} {
		tg := Target{Environment: "e", Enabled: true, ImageVersion: tt.imageVersion}
		d, err := Select(tg, rel(tt.version, "x"))
		if err != nil || d.Deploy != tt.want || (!d.Deploy && !strings.Contains(d.Reason, tt.imageVersion)) {
			t.Errorf("%s vs %s: %+v %v, want deploy %v", tt.imageVersion, tt.version, d, err, tt.want)
		}
	}
	if _, err := Select(Target{Environment: "staging", Enabled: true}, rel("1.4.0", "main")); err == nil || !strings.Contains(err.Error(), "staging: DOCKER_IMAGE_VERSION is not set") {
		t.Errorf("missing DOCKER_IMAGE_VERSION: err = %v", err)
	}
	if d, err := Select(Target{Environment: "e", Enabled: false, ImageVersion: "1.4.0"}, rel("1.4.0", "main")); err != nil || d.Deploy || !strings.Contains(d.Reason, "DOCKER_DEPLOY_ENABLED") {
		t.Errorf("disabled: %+v %v", d, err)
	}
}
