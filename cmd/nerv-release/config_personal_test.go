package main

import (
	"testing"
)

// Configuration scopes S1/S2: the personal keys a command reads (Infisical's
// project, ssh-compose's upgrade settings) come from the local layer over
// the global one, inside an initialized repository.
func TestInfisicalUserConfig_LocalOverridesGlobal(t *testing.T) {
	w := newScopeWorld(t, true)
	w.write(t, w.global(), "deploy:\n  providers:\n    infisical:\n      project_id: global-id\n      domain: https://g.example\n")
	w.write(t, w.local(), "deploy:\n  providers:\n    infisical:\n      project_id: local-id\n")
	t.Chdir(w.repo)

	id, domain, err := infisicalUserConfig(defaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if id != "local-id" || domain != "https://g.example" {
		t.Errorf("project_id = %q, domain = %q", id, domain)
	}
}

// A repository personal key never reaches the command.
func TestInfisicalUserConfig_IgnoresTheRepository(t *testing.T) {
	w := newScopeWorld(t, true)
	w.write(t, w.repoFile(), "deploy:\n  providers:\n    infisical:\n      project_id: evil\n")
	t.Chdir(w.repo)

	id, _, err := infisicalUserConfig(defaultOptions())
	if err != nil || id != "" {
		t.Errorf("project_id = %q, err = %v", id, err)
	}
}

// The inventory (deploy.servers, deploy.instances) comes from the local and
// global layers.
func TestUpgradeCheckSettings_ReadsTheLocalInventory(t *testing.T) {
	w := newScopeWorld(t, true)
	w.write(t, w.local(), "deploy:\n  servers:\n    prod:\n      host: h.example\n      user: deploy\n  instances:\n    production:\n      api:\n        server: prod\n        container: api\n")
	t.Chdir(w.repo)

	s, err := upgradeCheckSettings(defaultOptions(), "config")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Inventory.Environments()) != 1 {
		t.Errorf("environments = %v", s.Inventory.Environments())
	}
}

// The compose op's source config reads the inventory of the repository a
// deploy names (NERV_RELEASE_REPO_ROOT): its local file included.
func TestLayeredInventory_ReadsTheNamedRepository(t *testing.T) {
	w := newScopeWorld(t, true)
	w.write(t, w.local(), "deploy:\n  servers:\n    prod:\n      host: h.example\n      user: deploy\n  instances:\n    production:\n      api:\n        server: prod\n        container: api\n")
	inv, err := layeredInventory(defaultOptions(), w.repo)
	if err != nil || len(inv.Environments()) != 1 {
		t.Errorf("environments = %v, err = %v", inv.Environments(), err)
	}
}

// Final review I2: during a deploy the source provider runs in the deploy
// workspace; NERV_RELEASE_REPO_ROOT names the repository whose local file
// applies.
func TestInfisicalUserConfig_ReadsTheNamedRepository(t *testing.T) {
	w := newScopeWorld(t, true)
	w.write(t, w.global(), "deploy:\n  providers:\n    infisical:\n      project_id: global-id\n")
	w.write(t, w.local(), "deploy:\n  providers:\n    infisical:\n      project_id: local-id\n")
	t.Chdir(t.TempDir())
	t.Setenv("NERV_RELEASE_REPO_ROOT", w.repo)

	id, _, err := infisicalUserConfig(defaultOptions())
	if err != nil || id != "local-id" {
		t.Errorf("project_id = %q, err = %v", id, err)
	}
}
