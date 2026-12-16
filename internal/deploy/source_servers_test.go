package deploy

import (
	"context"
	"testing"
)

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
