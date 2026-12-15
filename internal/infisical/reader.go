// Package infisical is the release-infisical source provider: it reads an
// environment's deploy data from update-deploy's single-folder Infisical
// layout with the infisical CLI and the user's `infisical login` session,
// and lists the environment's application folders for upgrade-check.
// nerv-release runs it as the native provider
// `nerv-release provider release-infisical <read|listApps>`.
package infisical

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/deploy"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/proc"
)

// Reader reads the application's keys under AppPath, then the host keys
// from the server folder its DOCKER_DEPLOY_HOST names (/_servers/<alias>/
// of the same environment), or from the environment's root when it names
// none. Values are read as update-deploy reads them (no imports, no
// personal overrides) with secret references expanded (--expand=true);
// Pending counts as missing.
type Reader struct {
	Proc      proc.Runner
	ProjectID string
	AppPath   string
	// Domain is passed as --domain when set (otherwise the CLI session's).
	Domain string
	// Env is the CLI's environment (it needs HOME for the session).
	Env []string
	// RequireServer refuses an application without DOCKER_DEPLOY_HOST
	// instead of reading the environment's root (upgrade-check's rule).
	RequireServer bool
}

// ServersFolder is the Infisical folder holding one folder per server.
const ServersFolder = "/_servers"

// aliasRe is a server alias that is a single safe folder name.
var aliasRe = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]*$`)

// Read reads the application folder of the environment, then its server
// folder (or the root).
func (r Reader) Read(ctx context.Context, environment string) (deploy.Data, error) {
	d := deploy.Data{}
	if err := r.readInto(ctx, d, environment, r.AppPath, deploy.AppKeys()); err != nil {
		return nil, err
	}
	hostPath := "/"
	if d["DOCKER_DEPLOY_HOST"] == "" && r.RequireServer {
		return nil, fmt.Errorf("%s:%s: no DOCKER_DEPLOY_HOST", environment, r.AppPath)
	}
	if alias := d["DOCKER_DEPLOY_HOST"]; alias != "" {
		if !aliasRe.MatchString(alias) || alias == "." || alias == ".." {
			return nil, fmt.Errorf("%s:%s: DOCKER_DEPLOY_HOST %q is not a server folder name", environment, r.AppPath, alias)
		}
		hostPath = ServersFolder + "/" + alias
	}
	if err := r.readInto(ctx, d, environment, hostPath, deploy.HostKeys()); err != nil {
		if hostPath != "/" {
			return nil, fmt.Errorf("server '%s' has no readable %s/ (%w)", d["DOCKER_DEPLOY_HOST"], hostPath, err)
		}
		return nil, err
	}
	return d, nil
}

// readInto copies keys that are present in the folder at path into d.
func (r Reader) readInto(ctx context.Context, d deploy.Data, environment, path string, keys []string) error {
	values, err := r.export(ctx, environment, path)
	if err != nil {
		return err
	}
	for _, key := range keys {
		if v := values[key]; v != "" && v != deploy.Pending {
			d[key] = v
		}
	}
	return nil
}

func (r Reader) export(ctx context.Context, environment, path string) (map[string]string, error) {
	args := []string{"export", "--silent", "--env", environment, "--path", path, "--projectId", r.ProjectID, "--format", "json",
		"--include-imports=false", "--expand=true", "--secret-overriding=false"}
	if r.Domain != "" {
		args = append(args, "--domain", r.Domain)
	}
	res, err := r.Proc.Run(ctx, proc.Command{Name: "infisical", Args: args, Env: r.Env})
	if err != nil {
		// Never the output: it holds the secrets.
		return nil, fmt.Errorf("reading Infisical %s:%s (infisical export: %v%s; check `infisical login`)", environment, path, err, stderrDetail(res.Stderr))
	}
	var secrets []struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	if err := json.Unmarshal(res.Stdout, &secrets); err != nil {
		return nil, fmt.Errorf("reading Infisical %s:%s: the CLI did not print a JSON list of secrets", environment, path)
	}
	values := map[string]string{}
	for _, sc := range secrets {
		values[sc.Key] = sc.Value
	}
	return values, nil
}

// ListApps lists the environment's application folders (a root folder
// whose name starts with _ is not an application), sorted.
func ListApps(ctx context.Context, p proc.Runner, projectID, domain string, env []string, environment string) ([]string, error) {
	args := []string{"secrets", "folders", "get", "--silent", "--env", environment, "--path", "/", "--projectId", projectID, "-o", "json"}
	if domain != "" {
		args = append(args, "--domain", domain)
	}
	res, err := p.Run(ctx, proc.Command{Name: "infisical", Args: args, Env: env})
	if err != nil {
		return nil, fmt.Errorf("listing Infisical %s (infisical secrets folders get: %v%s; check `infisical login`)", environment, err, stderrDetail(res.Stderr))
	}
	var folders []struct {
		FolderName string `json:"folderName"`
	}
	if err := json.Unmarshal(res.Stdout, &folders); err != nil {
		return nil, fmt.Errorf("listing Infisical %s: the CLI did not print a JSON list of folders", environment)
	}
	apps := []string{}
	for _, f := range folders {
		if f.FolderName != "" && !strings.HasPrefix(f.FolderName, "_") {
			apps = append(apps, f.FolderName)
		}
	}
	slices.Sort(apps)
	return apps, nil
}

// stderrDetail is ": <the last line of stderr>", or empty.
func stderrDetail(stderr []byte) string {
	s := strings.TrimSpace(string(stderr))
	if s == "" {
		return ""
	}
	lines := strings.Split(s, "\n")
	return ": " + strings.TrimSpace(lines[len(lines)-1])
}
