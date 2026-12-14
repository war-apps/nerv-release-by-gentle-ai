package main

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

const infisicalGlobal = "deploy:\n  providers:\n    infisical:\n      project_id: p-9\n"

func TestProviderCommandInfisicalRead(t *testing.T) {
	opts, p := upgradeCheckOptions(t, infisicalGlobal)
	opts.Stdin = strings.NewReader(`{"operation":"read","config":{},"payload":{"environment":"staging","app_path":"/api","require_server":true}}`)
	var stdout, stderr bytes.Buffer
	code := run([]string{"provider", "release-infisical", "read"}, &stdout, &stderr, opts)
	var resp struct {
		Status string            `json:"status"`
		Data   map[string]string `json:"data"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil || code != 0 || resp.Status != "ok" {
		t.Fatalf("exit %d, stdout %s, stderr %s, err %v", code, stdout.String(), stderr.String(), err)
	}
	if resp.Data["DOCKER_SSH_HOST"] != "10.0.0.1" || resp.Data["DOCKER_IMAGE_VERSION"] != "1.4.0" {
		t.Errorf("data %v", resp.Data)
	}
	if !slices.Contains(p.cmds[0].Args, "p-9") || !slices.Contains(p.cmds[0].Args, "--expand=true") {
		t.Errorf("args %v", p.cmds[0].Args)
	}
}

func TestProviderCommandInfisicalListApps(t *testing.T) {
	opts, _ := upgradeCheckOptions(t, infisicalGlobal)
	opts.Stdin = strings.NewReader(`{"operation":"listApps","config":{},"payload":{"environment":"staging"}}`)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"provider", "release-infisical", "listApps"}, &stdout, &stderr, opts); code != 0 ||
		!strings.Contains(stdout.String(), `"data":{"apps":["api"]}`) {
		t.Errorf("exit %d, stdout %s, stderr %s", code, stdout.String(), stderr.String())
	}
}

func TestProviderCommandInfisicalNoProjectID(t *testing.T) {
	opts, _ := upgradeCheckOptions(t, "")
	opts.Stdin = strings.NewReader(`{"operation":"read","config":{},"payload":{"environment":"staging","app_path":"/api"}}`)
	var stdout, stderr bytes.Buffer
	code := run([]string{"provider", "release-infisical", "read"}, &stdout, &stderr, opts)
	var resp struct{ Status, Message string }
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil || code != 1 || resp.Status != "failed" ||
		!strings.Contains(resp.Message, "nerv-release configure --set infisical.project_id=<id>") {
		t.Errorf("exit %d, stdout %s", code, stdout.String())
	}
}
