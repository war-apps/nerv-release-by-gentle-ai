package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/proc"
)

func TestProviderSourceRead(t *testing.T) {
	f := &fakeProc{answer: func(proc.Command) (proc.Result, error) {
		return proc.Result{Stdout: []byte(`{"status":"ok","data":{"DOCKER_SSH_HOST":"10.0.0.1","DOCKER_CONTAINER_NAME":"api"}}`)}, nil
	}}
	src := ProviderSource{Proc: f, Exe: "/bin/nerv-release", Plugin: "release-infisical", AppPath: "/api", Env: []string{"HOME=/h"}}
	d, err := src.Read(context.Background(), "staging")
	if err != nil {
		t.Fatal(err)
	}
	if d["DOCKER_SSH_HOST"] != "10.0.0.1" || d["DOCKER_CONTAINER_NAME"] != "api" {
		t.Errorf("data %v", d)
	}
	c := f.cmds[0]
	if c.Name != "/bin/nerv-release" || !slices.Equal(c.Args, []string{"provider", "release-infisical", "read"}) || !slices.Equal(c.Env, []string{"HOME=/h"}) {
		t.Errorf("command %+v", c)
	}
	var req struct {
		Operation string
		Payload   struct {
			Environment   string `json:"environment"`
			AppPath       string `json:"app_path"`
			RequireServer bool   `json:"require_server"`
		}
	}
	if err := json.Unmarshal(c.Stdin, &req); err != nil || req.Operation != "read" || req.Payload.Environment != "staging" || req.Payload.AppPath != "/api" || req.Payload.RequireServer {
		t.Errorf("request %s (%v)", c.Stdin, err)
	}
}

func TestProviderSourceListAppsAndReadApp(t *testing.T) {
	f := &fakeProc{answer: func(c proc.Command) (proc.Result, error) {
		if c.Args[2] == "listApps" {
			return proc.Result{Stdout: []byte(`{"status":"ok","data":{"apps":["api","web"]}}`)}, nil
		}
		return proc.Result{Stdout: []byte(`{"status":"ok","data":{"DOCKER_SSH_HOST":"h"}}`)}, nil
	}}
	src := ProviderSource{Proc: f, Exe: "nr", Plugin: "release-infisical"}
	apps, err := src.ListApps(context.Background(), "staging")
	if err != nil || !slices.Equal(apps, []string{"api", "web"}) {
		t.Fatalf("apps %v, err %v", apps, err)
	}
	if _, err := src.ReadApp(context.Background(), "staging", "web"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(f.cmds[1].Stdin), `"app_path":"/web"`) || !strings.Contains(string(f.cmds[1].Stdin), `"require_server":true`) {
		t.Errorf("readApp request %s", f.cmds[1].Stdin)
	}
}

func TestProviderSourceErrorStatus(t *testing.T) {
	f := &fakeProc{answer: func(proc.Command) (proc.Result, error) {
		return proc.Result{Stdout: []byte(`{"status":"failed","message":"boom"}`)}, errors.New("exit status 1")
	}}
	_, err := ProviderSource{Proc: f, Exe: "nr", Plugin: "release-infisical", AppPath: "/api"}.Read(context.Background(), "staging")
	if err == nil || err.Error() != "reading deploy data from source infisical: boom" {
		t.Errorf("err = %v", err)
	}
}

func TestProviderSourceNeverLeaksStdout(t *testing.T) {
	f := &fakeProc{answer: func(proc.Command) (proc.Result, error) {
		return proc.Result{Stdout: []byte("SECRET=x"), Stderr: []byte("panic: bad")}, errors.New("exit status 2")
	}}
	_, err := ProviderSource{Proc: f, Exe: "nr", Plugin: "release-infisical", AppPath: "/api"}.Read(context.Background(), "staging")
	if err == nil || strings.Contains(err.Error(), "SECRET") || !strings.Contains(err.Error(), "source infisical") {
		t.Errorf("err = %v", err)
	}
}

// A target with source infisical reads through the release-infisical
// provider, whatever Claude Code's settings say: run time never checks
// the provider's activation (CI has no settings.json).
func TestComposeInfisicalRunsWithoutPluginActivation(t *testing.T) {
	cfg, err := composeConfig(map[string]string{"environment": "staging", "source": "infisical", "infisical_app_path": "/api",
		"ssh_auth": "key", "ssh_key_file": "/k", "ssh_known_hosts": "/kh", "ssh_port": "22", "ssh_connect_timeout": "10s",
		"update_timeout": "15m", "verify_healthy": "true", "version_label": "l", "verify_timeout": "120s"}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeProc{}
	src := newSource(cfg, ComposeDeps{Proc: f, Exe: "/bin/nerv-release"}, []string{"HOME=/h"})
	ps, ok := src.(ProviderSource)
	if !ok || ps.Exe != "/bin/nerv-release" || ps.Plugin != "release-infisical" || ps.AppPath != "/api" || ps.RequireServer {
		t.Errorf("source %#v", src)
	}
}

func TestComposeInfisicalNeedsOnlyTheAppPath(t *testing.T) {
	_, err := composeConfig(map[string]string{"environment": "staging", "source": "infisical", "ssh_auth": "key", "ssh_key_file": "/k"}, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "config.infisical_app_path is required by source infisical") {
		t.Errorf("err = %v", err)
	}
}
