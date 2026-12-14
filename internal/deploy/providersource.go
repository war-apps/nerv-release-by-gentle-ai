package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/deployprovider"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/proc"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/provider"
)

// ProviderSource reads the deploy data from a source provider (the source
// slot, such as release-infisical) by running its native operation
// `<Exe> provider <Plugin> <read|listApps>` with the common request on
// stdin. Its stdout is never quoted in an error: it holds the secrets.
type ProviderSource struct {
	Proc proc.Runner
	// Exe is the nerv-release executable.
	Exe    string
	Plugin string
	// AppPath is the application's folder (Read).
	AppPath string
	// RequireServer refuses an application without DOCKER_DEPLOY_HOST.
	RequireServer bool
	// Env is the provider's environment.
	Env []string
}

// Read reads the environment's deploy data at AppPath.
func (s ProviderSource) Read(ctx context.Context, environment string) (Data, error) {
	var d Data
	payload := map[string]any{"environment": environment, "app_path": s.AppPath, "require_server": s.RequireServer}
	if err := s.call(ctx, deployprovider.OpRead, payload, &d); err != nil {
		return nil, err
	}
	return d, nil
}

// ReadApp reads one application's deploy data (/<app>), its server
// required (upgrade-check's rule).
func (s ProviderSource) ReadApp(ctx context.Context, environment, app string) (Data, error) {
	s.AppPath, s.RequireServer = "/"+app, true
	return s.Read(ctx, environment)
}

// ListApps lists the environment's applications.
func (s ProviderSource) ListApps(ctx context.Context, environment string) ([]string, error) {
	var out struct {
		Apps []string `json:"apps"`
	}
	if err := s.call(ctx, deployprovider.OpListApps, map[string]any{"environment": environment}, &out); err != nil {
		return nil, err
	}
	return out.Apps, nil
}

// SourceName is the source the provider is (release-infisical: infisical).
func (s ProviderSource) SourceName() string {
	return strings.TrimPrefix(s.Plugin, deployprovider.Extension+"-")
}

func (s ProviderSource) call(ctx context.Context, op string, payload any, out any) error {
	prefix := "reading deploy data from source " + s.SourceName()
	stdin, err := json.Marshal(provider.Request{Operation: op, Config: map[string]any{}, Payload: payload})
	if err != nil {
		return fmt.Errorf("%s: %w", prefix, err)
	}
	res, runErr := s.Proc.Run(ctx, proc.Command{Name: s.Exe, Args: []string{"provider", s.Plugin, op}, Env: s.Env, Stdin: stdin})
	var resp provider.Response
	if json.Unmarshal(res.Stdout, &resp) != nil || resp.Status == "" {
		return fmt.Errorf("%s: the provider did not answer a response (%v%s)", prefix, runErr, lastStderr(res.Stderr))
	}
	if resp.Failure() || resp.Status != provider.StatusOK {
		return fmt.Errorf("%s: %s", prefix, resp.Message)
	}
	if err := resp.DecodeData(out); err != nil {
		return fmt.Errorf("%s: %w", prefix, err)
	}
	return nil
}

// lastStderr is "; <the last line of stderr>", or empty.
func lastStderr(stderr []byte) string {
	s := strings.TrimSpace(string(stderr))
	if s == "" {
		return ""
	}
	return "; " + lastLine(s)
}
