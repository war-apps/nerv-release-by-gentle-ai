package workflowconfig

import (
	"errors"
	"fmt"
	"strings"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/config"
)

// MovedUserKey is a personal key of the user file that moved to another
// provider: From is no longer read, To is.
type MovedUserKey struct {
	From, To string
}

// MovedUserKeys are the personal keys nerv-release migrate --user moves
// (the Infisical keys release-ssh-compose held before the release-infisical
// source provider), in report order.
var MovedUserKeys = []MovedUserKey{
	{"deploy.providers.ssh-compose.infisical_project_id", "deploy.providers.infisical.project_id"},
	{"deploy.providers.ssh-compose.infisical_domain", "deploy.providers.infisical.domain"},
}

// RefuseMovedUserKeys reports every moved key the user file (at path)
// still sets, with the command that moves them: a deploy or upgrade-check
// must not run while a setting it would silently ignore is still there.
// A nil document (no user file) has none.
func RefuseMovedUserKeys(user *config.Document, path string) error {
	if user == nil {
		return nil
	}
	var msgs []string
	for _, m := range MovedUserKeys {
		if _, found := user.Scalar(m.From); found {
			msgs = append(msgs, fmt.Sprintf("%s moved to %s", m.From, m.To))
		}
	}
	if len(msgs) == 0 {
		return nil
	}
	return errors.New(path + ": " + strings.Join(msgs, "; ") + ": run nerv-release migrate --user")
}
