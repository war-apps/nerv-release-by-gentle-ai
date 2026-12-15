package install

import (
	"io/fs"
	"slices"

	"github.com/war-apps/nerv-kit-by-gentle-ai/claudeplugin"
	"gopkg.in/yaml.v3"
)

// OptionalProviders lists, sorted, the provider plugins of fsys whose
// provider.yaml declares optional: true (such as release-infisical): never
// bundled, offered by nerv-release install instead. A manifest that does
// not parse is not optional.
func OptionalProviders(fsys fs.FS) ([]string, error) {
	names, err := providerNames(fsys)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, name := range names {
		data, err := fs.ReadFile(fsys, name+"/provider.yaml")
		if err != nil {
			continue
		}
		var m struct {
			Optional bool `yaml:"optional"`
		}
		if yaml.Unmarshal(data, &m) == nil && m.Optional {
			out = append(out, name)
		}
	}
	return out, nil
}

// Enabled reports whether the provider plugin name is enabled as
// <name>@nerv-release in the settings at path (false when the file is
// missing or unreadable).
func Enabled(settingsPath, name string) bool {
	settings, err := claudeplugin.LoadSettings(settingsPath)
	if err != nil {
		return false
	}
	return settings.PluginEnabled(name + "@" + MarketplaceName)
}

// isOptional reports whether name is one of optional.
func isOptional(optional []string, name string) bool { return slices.Contains(optional, name) }
