package deploy

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const inventoryYAML = `release:
  branches: [main]
deploy:
  providers:
    ssh-compose:
      ssh_auth: password
  servers:
    srv_01:
      host: 10.0.0.1
      user: deploy
      password_env: NERV_SRV_01_PASS
      compose_path: /srv/apps
      compose_script: ./manage.sh
  instances:
    staging:
      api:
        server: srv_01
        container: api
        variant: beta
        image: ghcr.io/acme/api
        version: beta
        strategy: blue-green
    development:
      web:
        server: srv_01
        container: web
        variant: alpha
        version: 1.2.0
        enabled: false
`

func mustInventory(t *testing.T, text string) Inventory {
	t.Helper()
	inv, err := ParseInventory([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return inv
}

func TestInventory_DataIsTheDeployContract(t *testing.T) {
	inv := mustInventory(t, inventoryYAML)
	getenv := func(k string) string {
		if k == "NERV_SRV_01_PASS" {
			return "s3cr3t"
		}
		return ""
	}
	d, err := inv.Data("staging", "api", getenv)
	if err != nil {
		t.Fatal(err)
	}
	want := Data{
		"DOCKER_SSH_HOST": "10.0.0.1", "DOCKER_SSH_USER": "deploy", "DOCKER_SSH_PASS": "s3cr3t",
		"DOCKER_COMPOSE_PATH": "/srv/apps", "DOCKER_COMPOSE_SCRIPT": "./manage.sh", "DOCKER_DEPLOY_HOST": "srv_01",
		"DOCKER_CONTAINER_NAME": "api", "DOCKER_CONTAINER_VARIANT": "beta", "DOCKER_IMAGE": "ghcr.io/acme/api",
		"DOCKER_IMAGE_VERSION": "beta", "DOCKER_DEPLOY_STRATEGY": "blue-green",
	}
	for k, v := range want {
		if d[k] != v {
			t.Errorf("%s = %q, want %q", k, d[k], v)
		}
	}
	if _, ok := d["DOCKER_DEPLOY_ENABLED"]; ok {
		t.Errorf("an instance without enabled is enabled: %q", d["DOCKER_DEPLOY_ENABLED"])
	}
	d, _ = inv.Data("development", "web", getenv)
	if d["DOCKER_DEPLOY_ENABLED"] != "false" {
		t.Errorf("enabled: false gave %q", d["DOCKER_DEPLOY_ENABLED"])
	}
}

func TestInventory_UnsetPasswordVariableLeavesThePasswordOut(t *testing.T) {
	d, err := mustInventory(t, inventoryYAML).Data("staging", "api", func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := d["DOCKER_SSH_PASS"]; ok {
		t.Error("DOCKER_SSH_PASS set from an unset variable")
	}
}

func TestInventory_ListsEnvironmentsAndApps(t *testing.T) {
	inv := mustInventory(t, inventoryYAML)
	if got := inv.Environments(); !slices.Equal(got, []string{"development", "staging"}) {
		t.Errorf("environments %v", got)
	}
	if got := inv.Apps("staging"); !slices.Equal(got, []string{"api"}) {
		t.Errorf("apps %v", got)
	}
}

func TestInventory_Refusals(t *testing.T) {
	cases := map[string]struct{ text, want string }{
		"a password in the file": {
			"deploy:\n  servers:\n    s1:\n      host: h\n      password: x\n",
			"deploy.servers.s1.password: a password is never stored in release.yaml; name its environment variable with password_env"},
		"an unknown instance key": {
			"deploy:\n  servers:\n    s1:\n      host: h\n  instances:\n    staging:\n      api:\n        server: s1\n        port: 1\n",
			"deploy.instances.staging.api.port"},
		"an unsafe server alias": {
			"deploy:\n  servers:\n    ../x:\n      host: h\n",
			`deploy.servers: "../x" is not a valid name`},
		"an instance on an unknown server": {
			"deploy:\n  instances:\n    staging:\n      api:\n        server: nope\n        container: api\n        variant: beta\n",
			`deploy.instances.staging.api.server: "nope" is not in deploy.servers`},
	}
	for name, c := range cases {
		if _, err := ParseInventory([]byte(c.text)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want %q", name, err, c.want)
		}
	}
}

func TestInventory_NoSuchInstance(t *testing.T) {
	_, err := mustInventory(t, inventoryYAML).Data("production", "api", func(string) string { return "" })
	if err == nil || !strings.Contains(err.Error(), "no instance production/api in deploy.instances") {
		t.Errorf("err %v", err)
	}
}

func TestConfigSource_ReadsTheGlobalFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "release.yaml")
	if err := os.WriteFile(path, []byte(inventoryYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := ConfigSource{Path: path, App: "api", Getenv: func(string) string { return "" }}.Read(context.Background(), "staging")
	if err != nil || d["DOCKER_CONTAINER_NAME"] != "api" {
		t.Fatalf("data %v, err %v", d, err)
	}
	_, err = ConfigSource{Path: filepath.Join(t.TempDir(), "none.yaml"), App: "api", Getenv: func(string) string { return "" }}.Read(context.Background(), "staging")
	if err == nil || !strings.Contains(err.Error(), "no instance staging/api") {
		t.Errorf("missing file: %v", err)
	}
}
