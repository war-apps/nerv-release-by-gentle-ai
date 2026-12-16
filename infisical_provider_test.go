package nervrelease

import (
	"testing"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/deployprovider"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/provider"
)

func TestExtensionManifestSourceSlot(t *testing.T) {
	_, ext, err := provider.LoadProvider(ExtensionsFS(), "release-ssh-compose")
	if err != nil {
		t.Fatal(err)
	}
	slot, ok := ext.Slot("source")
	if !ok {
		t.Fatal("extension.yaml has no source slot")
	}
	if slot.Cardinality != "one" || slot.Default != "config" {
		t.Errorf("source slot = %+v, want cardinality one, default config", slot)
	}
	if slot.Operations["read"] != provider.Required || slot.Operations["listApps"] != provider.Optional {
		t.Errorf("source operations = %v", slot.Operations)
	}
}

func TestInfisicalManifestLoads(t *testing.T) {
	m, err := deployprovider.Load(ExtensionsFS(), "release-infisical")
	if err != nil {
		t.Fatal(err)
	}
	if m.Name != "infisical" || m.Slot != deployprovider.SlotSource {
		t.Errorf("manifest %s slot %s", m.Name, m.Slot)
	}
	for _, key := range []string{"project_id", "domain"} {
		k, ok := m.Key(key)
		if !ok || k.Scope != "user" {
			t.Errorf("key %s = %+v, %v; want scope user", key, k, ok)
		}
	}
	p, _, err := provider.LoadProvider(ExtensionsFS(), "release-infisical")
	if err != nil {
		t.Fatal(err)
	}
	var optional bool
	if err := p.DecodeField("optional", &optional); err != nil || !optional {
		t.Errorf("optional = %v, %v; want true", optional, err)
	}
}
