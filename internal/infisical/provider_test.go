package infisical

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/proc"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/provider"
)

func userConfig(project, domain string) func() (string, string, error) {
	return func() (string, string, error) { return project, domain, nil }
}

func TestRunOpRead(t *testing.T) {
	f := folders(map[string]string{
		"/api":             `[{"key":"DOCKER_CONTAINER_NAME","value":"api"},{"key":"DOCKER_DEPLOY_HOST","value":"srv_01"}]`,
		"/_servers/srv_01": `[{"key":"DOCKER_SSH_HOST","value":"10.0.0.1"}]`,
	})
	req := provider.Request{Payload: ReadPayload{Environment: "staging", AppPath: "/api", RequireServer: true}}
	resp := RunOp(context.Background(), OpRead, req, Deps{Proc: f, UserConfig: userConfig("p1", "")})
	if resp.Status != provider.StatusOK {
		t.Fatalf("response %+v", resp)
	}
	var data map[string]string
	if err := json.Unmarshal(resp.Data, &data); err != nil {
		t.Fatal(err)
	}
	if data["DOCKER_DEPLOY_HOST"] != "srv_01" || data["DOCKER_SSH_HOST"] != "10.0.0.1" {
		t.Errorf("data %v", data)
	}
	if !slices.Contains(f.cmds[0].Args, "p1") {
		t.Errorf("project id not passed: %v", f.cmds[0].Args)
	}
}

func TestRunOpReadMissingProjectID(t *testing.T) {
	req := provider.Request{Payload: ReadPayload{Environment: "staging", AppPath: "/api"}}
	resp := RunOp(context.Background(), OpRead, req, Deps{Proc: &fakeProc{}, UserConfig: userConfig("", "")})
	if resp.Status != provider.StatusFailed || !strings.Contains(resp.Message, "nerv-release configure --set infisical.project_id=<id>") {
		t.Errorf("response %+v", resp)
	}
}

func TestRunOpListApps(t *testing.T) {
	f := &fakeProc{answer: func(proc.Command) (proc.Result, error) {
		return proc.Result{Stdout: []byte(`[{"folderName":"_servers"},{"folderName":"web"},{"folderName":"api"}]`)}, nil
	}}
	req := provider.Request{Payload: ListPayload{Environment: "staging"}}
	resp := RunOp(context.Background(), OpListApps, req, Deps{Proc: f, UserConfig: userConfig("p1", "")})
	var data struct {
		Apps []string `json:"apps"`
	}
	if resp.Status != provider.StatusOK || json.Unmarshal(resp.Data, &data) != nil || !slices.Equal(data.Apps, []string{"api", "web"}) {
		t.Errorf("response %+v (%s)", resp, resp.Data)
	}
}

func TestRunOpUnknown(t *testing.T) {
	resp := RunOp(context.Background(), "deploy", provider.Request{}, Deps{Proc: &fakeProc{}, UserConfig: userConfig("p1", "")})
	if resp.Status != provider.StatusFailed || !strings.Contains(resp.Message, "read, listApps") {
		t.Errorf("response %+v", resp)
	}
}

func TestRunOpReadFailureNeverLeaksStdout(t *testing.T) {
	f := &fakeProc{answer: func(proc.Command) (proc.Result, error) {
		return proc.Result{Stdout: []byte(`[{"key":"DOCKER_SSH_PASS","value":"leak"}]`)}, context.DeadlineExceeded
	}}
	req := provider.Request{Payload: ReadPayload{Environment: "staging", AppPath: "/api"}}
	resp := RunOp(context.Background(), OpRead, req, Deps{Proc: f, UserConfig: userConfig("p1", "")})
	if resp.Status != provider.StatusFailed || strings.Contains(resp.Message, "leak") {
		t.Errorf("response %+v", resp)
	}
}
