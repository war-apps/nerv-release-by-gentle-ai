package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/infisical"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/proc"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/provider"
)

// runSourceInfisical runs one operation of the release-infisical source
// provider: the request on stdin, the response on stdout (exit 1 when it
// reports a failure). Its personal keys (project_id, domain) are read
// from the user's global release.yaml, never from the request.
func runSourceInfisical(op string, stdout, stderr io.Writer, opts options) int {
	answer := func(resp provider.Response) int {
		data, _ := json.Marshal(resp)
		fmt.Fprintf(stdout, "%s\n", data)
		if resp.Failure() {
			return 1
		}
		return 0
	}
	stdin := opts.Stdin
	if stdin == nil {
		stdin = strings.NewReader("")
	}
	var req provider.Request
	if err := json.NewDecoder(stdin).Decode(&req); err != nil {
		return answer(provider.Response{Status: provider.StatusFailed, Message: fmt.Sprintf("reading the request on stdin: %v", err)})
	}
	var runner proc.Runner = proc.ExecRunner{}
	if opts.DeployProc != nil {
		runner = opts.DeployProc
	}
	signalCtx := opts.SignalContext
	if signalCtx == nil {
		signalCtx = signalContext
	}
	ctx, stop, _ := signalCtx(context.Background())
	defer stop()
	return answer(infisical.RunOp(ctx, op, req, infisical.Deps{
		Proc: runner, Env: os.Environ(),
		UserConfig: func() (string, string, error) { return infisicalUserConfig(opts) },
	}))
}

// infisicalUserConfig reads deploy.providers.infisical.project_id and
// domain from the user's own layers: the local release.local.yaml of the
// working directory's repository over the global release.yaml.
func infisicalUserConfig(opts options) (projectID, domain string, err error) {
	wc, _, err := personalConfig(opts, namedRepoRoot(opts), nil)
	if err != nil {
		return "", "", err
	}
	value := userProviderValue(wc)
	projectID, _ = value("infisical", "project_id")
	domain, _ = value("infisical", "domain")
	return projectID, domain, nil
}
