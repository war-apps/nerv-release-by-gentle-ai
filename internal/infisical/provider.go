package infisical

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/deployprovider"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/proc"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/provider"
)

// The source slot's operations release-infisical implements.
const (
	OpRead     = deployprovider.OpRead
	OpListApps = deployprovider.OpListApps
)

// ReadPayload is the read operation's input: the environment and the
// application's folder (/<app>).
type ReadPayload struct {
	Environment   string `json:"environment"`
	AppPath       string `json:"app_path"`
	RequireServer bool   `json:"require_server,omitempty"`
}

// ListPayload is the listApps operation's input.
type ListPayload struct {
	Environment string `json:"environment"`
}

// Deps are the provider's effects.
type Deps struct {
	Proc proc.Runner
	// Env is the infisical CLI's environment.
	Env []string
	// UserConfig resolves the provider's personal keys (project_id and
	// domain) from the user's global release.yaml.
	UserConfig func() (projectID, domain string, err error)
}

// RunOp runs one operation and answers the common response: read's Data
// is the environment's deploy keys, listApps' is {"apps": [...]}.
func RunOp(ctx context.Context, op string, req provider.Request, d Deps) provider.Response {
	if op != OpRead && op != OpListApps {
		return failed("unknown operation %q (read, listApps)", op)
	}
	projectID, domain, err := d.UserConfig()
	if err != nil {
		return failed("%v", err)
	}
	if projectID == "" {
		return failed("the Infisical project id is not set: nerv-release configure --set infisical.project_id=<id>")
	}
	if op == OpListApps {
		var p ListPayload
		if err := decodePayload(req.Payload, &p); err != nil {
			return failed("%v", err)
		}
		apps, err := ListApps(ctx, d.Proc, projectID, domain, d.Env, p.Environment)
		if err != nil {
			return failed("%v", err)
		}
		return ok(map[string][]string{"apps": apps})
	}
	var p ReadPayload
	if err := decodePayload(req.Payload, &p); err != nil {
		return failed("%v", err)
	}
	if p.Environment == "" || p.AppPath == "" {
		return failed("read needs payload.environment and payload.app_path")
	}
	data, err := Reader{Proc: d.Proc, ProjectID: projectID, AppPath: p.AppPath, Domain: domain, Env: d.Env, RequireServer: p.RequireServer}.Read(ctx, p.Environment)
	if err != nil {
		return failed("%v", err)
	}
	return ok(data)
}

// decodePayload converts a request payload (typed, or a JSON object as
// decoded from stdin) into v.
func decodePayload(payload any, v any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("payload: %w", err)
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("payload: %w", err)
	}
	return nil
}

func ok(data any) provider.Response {
	raw, err := json.Marshal(data)
	if err != nil {
		return failed("encoding the answer: %v", err)
	}
	return provider.Response{Status: provider.StatusOK, Data: raw}
}

func failed(format string, args ...any) provider.Response {
	return provider.Response{Status: provider.StatusFailed, Message: fmt.Sprintf(format, args...)}
}
