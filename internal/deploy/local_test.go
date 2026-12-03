package deploy

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestNewTarget_LocalNeedsNoUserNorPassword(t *testing.T) {
	d := dataFor("alpha")
	delete(d, "DOCKER_SSH_USER")
	delete(d, "DOCKER_SSH_PASS")
	tg, err := NewTarget("development", d, AuthLocal)
	if err != nil || !tg.Local {
		t.Fatalf("target %+v, %v", tg, err)
	}
	delete(d, "DOCKER_COMPOSE_PATH")
	if _, err := NewTarget("development", d, AuthLocal); err == nil || !strings.Contains(err.Error(), "DOCKER_COMPOSE_PATH") {
		t.Errorf("err = %v, want DOCKER_COMPOSE_PATH named", err)
	}
}

func TestSSH_LocalTargetRunsBashHere(t *testing.T) {
	f := &fakeProc{}
	tg := target("staging")
	tg.Local = true
	if _, err := passwordSSH(f).Run(context.Background(), tg, "docker ps", nil); err != nil {
		t.Fatal(err)
	}
	c := f.cmds[0]
	if c.Name != "bash" || !slices.Equal(c.Args, []string{"-c", "docker ps"}) {
		t.Errorf("command %s %q, want bash -c", c.Name, c.Args)
	}
	for _, e := range c.Env {
		if strings.HasPrefix(e, "SSHPASS=") {
			t.Error("a local command carries the password")
		}
	}
}

func TestIsLocalHost(t *testing.T) {
	for _, h := range []string{"127.0.0.1", "::1", "localhost", "LOCALHOST"} {
		if !IsLocalHost(h) {
			t.Errorf("IsLocalHost(%q) = false", h)
		}
	}
	for _, h := range []string{"", "10.255.254.253", "example.invalid"} {
		if IsLocalHost(h) {
			t.Errorf("IsLocalHost(%q) = true", h)
		}
	}
}

func TestRunComposeOp_LocalServerDeploysWithoutSSH(t *testing.T) {
	h := &host{statuses: []string{"Up 40 seconds (healthy)"}, label: "1.4.0"}
	f := &fakeProc{answer: h.answer}
	// No user nor password: a local server needs neither.
	env := stagingEnv(map[string]string{"NERV_DEPLOY_STAGING_DOCKER_IMAGE_VERSION": "1.4.0",
		"NERV_DEPLOY_STAGING_DOCKER_SSH_USER": "", "NERV_DEPLOY_STAGING_DOCKER_SSH_PASS": ""})
	var out, errOut bytes.Buffer
	code := RunComposeOp(context.Background(), "deploy", strings.NewReader(requestFor("deploy", nil)), &out, ComposeDeps{
		Proc: f, Getenv: env, Home: "/home/u", Output: &errOut,
		Sleep:   func(context.Context, time.Duration) error { return nil },
		IsLocal: func(h string) bool { return h == "10.0.0.1" },
	})
	var resp map[string]string
	_ = json.Unmarshal(out.Bytes(), &resp)
	if code != 0 || resp["status"] != "ok" || len(h.updates) != 1 {
		t.Fatalf("deploy: %s code %d (stderr %s)", out.String(), code, errOut.String())
	}
	if f.cmds[0].Name != "bash" {
		t.Errorf("ran %s, want bash", f.cmds[0].Name)
	}
	if !strings.Contains(resp["message"], "local") {
		t.Errorf("message %q does not say the server is local", resp["message"])
	}
}
