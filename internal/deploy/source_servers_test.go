package deploy

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/proc"
)

// folders answers infisical export by --path from a map of folder -> JSON.
func folders(m map[string]string) *fakeProc {
	return &fakeProc{answer: func(c proc.Command) (proc.Result, error) {
		path := c.Args[slices.Index(c.Args, "--path")+1]
		if out, ok := m[path]; ok {
			return proc.Result{Stdout: []byte(out)}, nil
		}
		return proc.Result{Stderr: []byte("error: folder not found")}, errors.New("exit status 1")
	}}
}

func paths(f *fakeProc) []string {
	var out []string
	for _, c := range f.cmds {
		out = append(out, c.Args[slices.Index(c.Args, "--path")+1])
	}
	return out
}

func TestInfisicalSource_ServerFolderFromDeployHost(t *testing.T) {
	f := folders(map[string]string{
		"/":         `[{"key":"DOCKER_SSH_HOST","value":"legacy-root"}]`,
		"/acme-api": `[{"key":"DOCKER_CONTAINER_NAME","value":"acme-api"},{"key":"DOCKER_DEPLOY_HOST","value":"srv_01"},{"key":"DOCKER_SSH_HOST","value":"ignored in the app"}]`,
		"/_servers/srv_01": `[{"key":"DOCKER_SSH_HOST","value":"10.2.0.126"},{"key":"DOCKER_SSH_USER","value":"deploy"},{"key":"DOCKER_SSH_PASS","value":"pw"},` +
			`{"key":"DOCKER_COMPOSE_PATH","value":"/srv/apps"},{"key":"DOCKER_COMPOSE_SCRIPT","value":"./manage.sh"},{"key":"DOCKER_IMAGE","value":"ignored in the server"}]`,
	})
	d, err := InfisicalSource{Proc: f, ProjectID: "p", AppPath: "/acme-api"}.Read(context.Background(), "development")
	if err != nil {
		t.Fatal(err)
	}
	if d["DOCKER_SSH_HOST"] != "10.2.0.126" || d["DOCKER_SSH_USER"] != "deploy" || d["DOCKER_CONTAINER_NAME"] != "acme-api" ||
		d["DOCKER_DEPLOY_HOST"] != "srv_01" || d["DOCKER_IMAGE"] != "" {
		t.Errorf("data %v", d)
	}
	if got := paths(f); !slices.Equal(got, []string{"/acme-api", "/_servers/srv_01"}) {
		t.Errorf("read folders %v, want the app then its server (never the root)", got)
	}
}

func TestInfisicalSource_NoDeployHostKeepsTheRoot(t *testing.T) {
	f := folders(map[string]string{
		"/":         `[{"key":"DOCKER_SSH_HOST","value":"10.0.0.1"}]`,
		"/acme-api": `[{"key":"DOCKER_CONTAINER_NAME","value":"acme-api"}]`,
	})
	d, err := InfisicalSource{Proc: f, ProjectID: "p", AppPath: "/acme-api"}.Read(context.Background(), "staging")
	if err != nil || d["DOCKER_SSH_HOST"] != "10.0.0.1" {
		t.Fatalf("data %v, err %v", d, err)
	}
}

func TestInfisicalSource_PendingCountsAsMissing(t *testing.T) {
	f := folders(map[string]string{
		"/acme-api":        `[{"key":"DOCKER_DEPLOY_HOST","value":"srv_02"},{"key":"DOCKER_IMAGE_VERSION","value":"PENDIENTE"}]`,
		"/_servers/srv_02": `[{"key":"DOCKER_SSH_HOST","value":"10.0.0.2"},{"key":"DOCKER_SSH_PASS","value":"PENDIENTE"}]`,
	})
	d, err := InfisicalSource{Proc: f, ProjectID: "p", AppPath: "/acme-api"}.Read(context.Background(), "staging")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := d["DOCKER_SSH_PASS"]; ok {
		t.Errorf("PENDIENTE kept as a value: %v", d)
	}
	if _, ok := d["DOCKER_IMAGE_VERSION"]; ok {
		t.Errorf("PENDIENTE kept as a value: %v", d)
	}
}

func TestInfisicalSource_PendingDeployHostKeepsTheRoot(t *testing.T) {
	f := folders(map[string]string{
		"/":         `[{"key":"DOCKER_SSH_HOST","value":"10.0.0.1"}]`,
		"/acme-api": `[{"key":"DOCKER_DEPLOY_HOST","value":"PENDIENTE"}]`,
	})
	if _, err := (InfisicalSource{Proc: f, ProjectID: "p", AppPath: "/acme-api"}).Read(context.Background(), "staging"); err != nil {
		t.Fatal(err)
	}
	if got := paths(f); !slices.Equal(got, []string{"/acme-api", "/"}) {
		t.Errorf("read folders %v", got)
	}
}

func TestInfisicalSource_MissingServerFolderNamesTheAlias(t *testing.T) {
	f := folders(map[string]string{
		"/acme-api": `[{"key":"DOCKER_DEPLOY_HOST","value":"srv_09"}]`,
	})
	_, err := InfisicalSource{Proc: f, ProjectID: "p", AppPath: "/acme-api"}.Read(context.Background(), "staging")
	if err == nil || !strings.Contains(err.Error(), "srv_09") || !strings.Contains(err.Error(), "/_servers/srv_09") {
		t.Errorf("err = %v", err)
	}
}

func TestInfisicalSource_UnsafeDeployHostIsRefused(t *testing.T) {
	for _, alias := range []string{"../prod", "a/b", "..", ".", "srv 1"} {
		f := folders(map[string]string{
			"/acme-api": `[{"key":"DOCKER_DEPLOY_HOST","value":"` + alias + `"}]`,
		})
		_, err := InfisicalSource{Proc: f, ProjectID: "p", AppPath: "/acme-api"}.Read(context.Background(), "staging")
		if err == nil || !strings.Contains(err.Error(), "DOCKER_DEPLOY_HOST") {
			t.Errorf("alias %q: err = %v", alias, err)
		}
		if len(f.cmds) != 1 {
			t.Errorf("alias %q: read %v after the app folder", alias, paths(f))
		}
	}
}

func TestEnvSource_PendingCountsAsMissing(t *testing.T) {
	vars := map[string]string{"NERV_DEPLOY_STAGING_DOCKER_SSH_PASS": "PENDIENTE", "NERV_DEPLOY_STAGING_DOCKER_SSH_HOST": "10.0.0.1"}
	d, _ := EnvSource{Getenv: func(k string) string { return vars[k] }}.Read(context.Background(), "staging")
	if _, ok := d["DOCKER_SSH_PASS"]; ok || d["DOCKER_SSH_HOST"] != "10.0.0.1" {
		t.Errorf("data %v", d)
	}
}

func TestNewTarget_RecordsTheServerAlias(t *testing.T) {
	d := dataFor("alpha")
	d["DOCKER_DEPLOY_HOST"] = "srv_01"
	tg, err := NewTarget("development", d, "password")
	if err != nil || tg.Server != "srv_01" {
		t.Fatalf("target %+v, %v", tg, err)
	}
}
