package legacymigrate

import (
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/config"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/workflowconfig"
)

// moveInfisicalUserKeys moves the global file's old ssh-compose Infisical
// keys (workflowconfig.MovedUserKeys) to the release-infisical provider and
// removes them. A new key the user already set wins: the old one is
// removed all the same, with a note. It reports whether doc changed.
func moveInfisicalUserKeys(p *Plan, doc *config.Document) bool {
	changed := false
	for _, m := range workflowconfig.MovedUserKeys {
		old, found := doc.Scalar(m.From)
		if !found {
			continue
		}
		if current, set := doc.Scalar(m.To); set && current != "" {
			p.note("%s: kept %s (%s); removed the old %s", globalFile, m.To, current, m.From)
		} else {
			doc.SetScalar(m.To, old)
			p.note("%s: %s moved to %s", globalFile, m.From, m.To)
		}
		doc.Remove(m.From)
		changed = true
	}
	return changed
}
