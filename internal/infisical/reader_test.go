package infisical

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/proc"
)

// fakeProc answers each command and records them.
type fakeProc struct {
	cmds   []proc.Command
	answer func(proc.Command) (proc.Result, error)
}

func (f *fakeProc) Run(_ context.Context, c proc.Command) (proc.Result, error) {
	f.cmds = append(f.cmds, c)
	if f.answer == nil {
		return proc.Result{}, nil
	}
	return f.answer(c)
}

func TestReader_ReadsTheRootAndTheAppFolder(t *testing.T) {
	f := &fakeProc{answer: func(c proc.Command) (proc.Result, error) {
		path := c.Args[slices.Index(c.Args, "--path")+1]
		switch path {
		case "/":
			return proc.Result{Stdout: []byte(`[{"key":"DOCKER_SSH_HOST","value":"10.0.0.126"},{"key":"DOCKER_SSH_PASS","value":"pw"},{"key":"DOCKER_IMAGE","value":"ignored at the root"}]`)}, nil
		case "/acme-api":
			return proc.Result{Stdout: []byte(`[{"key":"DOCKER_CONTAINER_NAME","value":"acme-api"},{"key":"DOCKER_IMAGE_VERSION","value":"alpha"},{"key":"DOCKER_SSH_HOST","value":"ignored in the app"}]`)}, nil
		}
		return proc.Result{}, errors.New("unexpected path")
	}}
	src := Reader{Proc: f, ProjectID: "p-1", AppPath: "/acme-api", Domain: "https://infisical.example", Env: []string{"HOME=/h"}}
	d, err := src.Read(context.Background(), "development")
	if err != nil {
		t.Fatal(err)
	}
	if d["DOCKER_SSH_HOST"] != "10.0.0.126" || d["DOCKER_SSH_PASS"] != "pw" || d["DOCKER_CONTAINER_NAME"] != "acme-api" || d["DOCKER_IMAGE_VERSION"] != "alpha" || d["DOCKER_IMAGE"] != "" {
		t.Errorf("data %v", d)
	}
	want := []string{"export", "--silent", "--env", "development", "--path", "/", "--projectId", "p-1", "--format", "json",
		"--include-imports=false", "--expand=true", "--secret-overriding=false", "--domain", "https://infisical.example"}
	// The app folder is read first (its DOCKER_DEPLOY_HOST picks the host
	// folder), then the root.
	if len(f.cmds) != 2 || f.cmds[1].Name != "infisical" || !slices.Equal(f.cmds[1].Args, want) || !slices.Equal(f.cmds[1].Env, []string{"HOME=/h"}) {
		t.Errorf("commands %+v", f.cmds)
	}
}

func TestReader_FailureNamesTheFolderWithoutOutput(t *testing.T) {
	f := &fakeProc{answer: func(c proc.Command) (proc.Result, error) {
		return proc.Result{Stdout: []byte(`[{"key":"DOCKER_SSH_PASS","value":"leak"}]`), Stderr: []byte("error: environment not found")}, errors.New("exit status 1")
	}}
	_, err := Reader{Proc: f, ProjectID: "p", AppPath: "/app"}.Read(context.Background(), "staging")
	if err == nil || !strings.Contains(err.Error(), "staging") || !strings.Contains(err.Error(), "environment not found") || strings.Contains(err.Error(), "leak") {
		t.Errorf("err = %v", err)
	}
	if slices.Contains(f.cmds[0].Args, "--domain") {
		t.Error("no --domain without infisical.domain: the CLI session's own")
	}
}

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

func TestReader_ServerFolderFromDeployHost(t *testing.T) {
	f := folders(map[string]string{
		"/":         `[{"key":"DOCKER_SSH_HOST","value":"legacy-root"}]`,
		"/acme-api": `[{"key":"DOCKER_CONTAINER_NAME","value":"acme-api"},{"key":"DOCKER_DEPLOY_HOST","value":"srv_01"},{"key":"DOCKER_SSH_HOST","value":"ignored in the app"}]`,
		"/_servers/srv_01": `[{"key":"DOCKER_SSH_HOST","value":"10.2.0.126"},{"key":"DOCKER_SSH_USER","value":"deploy"},{"key":"DOCKER_SSH_PASS","value":"pw"},` +
			`{"key":"DOCKER_COMPOSE_PATH","value":"/srv/apps"},{"key":"DOCKER_COMPOSE_SCRIPT","value":"./manage.sh"},{"key":"DOCKER_IMAGE","value":"ignored in the server"}]`,
	})
	d, err := Reader{Proc: f, ProjectID: "p", AppPath: "/acme-api"}.Read(context.Background(), "development")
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

func TestReader_NoDeployHostKeepsTheRoot(t *testing.T) {
	f := folders(map[string]string{
		"/":         `[{"key":"DOCKER_SSH_HOST","value":"10.0.0.1"}]`,
		"/acme-api": `[{"key":"DOCKER_CONTAINER_NAME","value":"acme-api"}]`,
	})
	d, err := Reader{Proc: f, ProjectID: "p", AppPath: "/acme-api"}.Read(context.Background(), "staging")
	if err != nil || d["DOCKER_SSH_HOST"] != "10.0.0.1" {
		t.Fatalf("data %v, err %v", d, err)
	}
}

func TestReader_PendingCountsAsMissing(t *testing.T) {
	f := folders(map[string]string{
		"/acme-api":        `[{"key":"DOCKER_DEPLOY_HOST","value":"srv_02"},{"key":"DOCKER_IMAGE_VERSION","value":"PENDIENTE"}]`,
		"/_servers/srv_02": `[{"key":"DOCKER_SSH_HOST","value":"10.0.0.2"},{"key":"DOCKER_SSH_PASS","value":"PENDIENTE"}]`,
	})
	d, err := Reader{Proc: f, ProjectID: "p", AppPath: "/acme-api"}.Read(context.Background(), "staging")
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

func TestReader_PendingDeployHostKeepsTheRoot(t *testing.T) {
	f := folders(map[string]string{
		"/":         `[{"key":"DOCKER_SSH_HOST","value":"10.0.0.1"}]`,
		"/acme-api": `[{"key":"DOCKER_DEPLOY_HOST","value":"PENDIENTE"}]`,
	})
	if _, err := (Reader{Proc: f, ProjectID: "p", AppPath: "/acme-api"}).Read(context.Background(), "staging"); err != nil {
		t.Fatal(err)
	}
	if got := paths(f); !slices.Equal(got, []string{"/acme-api", "/"}) {
		t.Errorf("read folders %v", got)
	}
}

func TestReader_MissingServerFolderNamesTheAlias(t *testing.T) {
	f := folders(map[string]string{
		"/acme-api": `[{"key":"DOCKER_DEPLOY_HOST","value":"srv_09"}]`,
	})
	_, err := Reader{Proc: f, ProjectID: "p", AppPath: "/acme-api"}.Read(context.Background(), "staging")
	if err == nil || !strings.Contains(err.Error(), "srv_09") || !strings.Contains(err.Error(), "/_servers/srv_09") {
		t.Errorf("err = %v", err)
	}
}

func TestReader_UnsafeDeployHostIsRefused(t *testing.T) {
	for _, alias := range []string{"../prod", "a/b", "..", ".", "srv 1"} {
		f := folders(map[string]string{
			"/acme-api": `[{"key":"DOCKER_DEPLOY_HOST","value":"` + alias + `"}]`,
		})
		_, err := Reader{Proc: f, ProjectID: "p", AppPath: "/acme-api"}.Read(context.Background(), "staging")
		if err == nil || !strings.Contains(err.Error(), "DOCKER_DEPLOY_HOST") {
			t.Errorf("alias %q: err = %v", alias, err)
		}
		if len(f.cmds) != 1 {
			t.Errorf("alias %q: read %v after the app folder", alias, paths(f))
		}
	}
}

func TestListApps_SkipsUnderscoreFoldersAndSorts(t *testing.T) {
	f := &fakeProc{answer: func(proc.Command) (proc.Result, error) {
		return proc.Result{Stdout: []byte(`[{"folderName":"web"},{"folderName":"_servers"},{"folderName":"api"}]`)}, nil
	}}
	apps, err := ListApps(context.Background(), f, "p-1", "https://infisical.example", nil, "staging")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(apps, []string{"api", "web"}) {
		t.Errorf("apps %v", apps)
	}
	want := []string{"secrets", "folders", "get", "--silent", "--env", "staging", "--path", "/", "--projectId", "p-1", "-o", "json", "--domain", "https://infisical.example"}
	if !slices.Equal(f.cmds[0].Args, want) {
		t.Errorf("args %v", f.cmds[0].Args)
	}
}

func TestListApps_FailureNamesTheEnvironmentWithoutOutput(t *testing.T) {
	f := &fakeProc{answer: func(proc.Command) (proc.Result, error) {
		return proc.Result{Stdout: []byte("leak"), Stderr: []byte("error: no access")}, errors.New("exit status 1")
	}}
	_, err := ListApps(context.Background(), f, "p", "", nil, "staging")
	if err == nil || !strings.Contains(err.Error(), "staging") || !strings.Contains(err.Error(), "no access") || strings.Contains(err.Error(), "leak") {
		t.Errorf("err = %v", err)
	}
}
