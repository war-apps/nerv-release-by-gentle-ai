// Package deploy is the release-ssh-compose provider of nerv-release deploy: an
// /update-deploy for one environment. It reads the environment's deploy data
// (environment variables, the global inventory, or a source provider such
// as release-infisical), decides
// whether the release deploys it, updates its container over SSH with the
// host's compose script and verifies that the container is healthy and runs
// the released version.
package deploy

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// ErrIncompleteData is wrapped when an environment's deploy data lacks a
// key the deploy needs or holds an invalid one (an unsafe user or host): a
// configuration problem, nothing is deployed.
var ErrIncompleteData = errors.New("incomplete deploy data")

// Data is an environment's deploy keys (HostKeys and AppKeys) as a source
// gives them.
type Data map[string]string

// Source reads an environment's deploy data.
type Source interface {
	Read(ctx context.Context, environment string) (Data, error)
}

// EnvSource reads NERV_DEPLOY_<ENVIRONMENT>_<KEY> (EnvVar).
type EnvSource struct {
	Getenv func(string) string
}

// Read returns the environment's keys that are set.
func (s EnvSource) Read(_ context.Context, environment string) (Data, error) {
	d := Data{}
	for _, key := range append(HostKeys(), AppKeys()...) {
		if v := s.Getenv(EnvVar(environment, key)); present(v) {
			d[key] = v
		}
	}
	return d, nil
}

// aliasRe is a server alias that is a single safe folder name.
var aliasRe = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]*$`)

func lastLine(s string) string {
	lines := strings.Split(s, "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// Target is one environment's container, built from its Data.
type Target struct {
	Environment string
	// Server is the server alias (DOCKER_DEPLOY_HOST), empty when the
	// coordinates come from the environment's root.
	Server        string
	Host          string
	User          string
	Password      string // never printed or recorded
	ComposePath   string
	ComposeScript string
	// Container is <DOCKER_CONTAINER_NAME>-<DOCKER_CONTAINER_VARIANT>.
	Container    string
	Variant      string
	Image        string
	ImageVersion string
	Strategy     string
	// Enabled is false for DOCKER_DEPLOY_ENABLED false, 0, no or off.
	Enabled bool
	// Local is true when Host is this machine: its commands run here with
	// bash -c, without ssh, user or password.
	Local bool
}

// AuthLocal is the auth NewTarget takes for a target whose host is this
// machine (see IsLocalHost).
const AuthLocal = "local"

// String describes the target without its password.
func (t Target) String() string {
	return fmt.Sprintf("%s %s %s", t.Environment, t.Where(), t.Container)
}

// Where is user@host, or "<host> (local)" for a local target.
func (t Target) Where() string {
	if t.Local {
		return t.Host + " (local)"
	}
	return t.User + "@" + t.Host
}

// NewTarget builds the environment's target; a missing required key is an
// error naming every missing one (DOCKER_SSH_PASS only with auth password;
// neither DOCKER_SSH_USER nor DOCKER_SSH_PASS with AuthLocal).
func NewTarget(environment string, d Data, auth string) (Target, error) {
	required := []string{"DOCKER_SSH_HOST", "DOCKER_COMPOSE_PATH", "DOCKER_COMPOSE_SCRIPT", "DOCKER_CONTAINER_NAME", "DOCKER_CONTAINER_VARIANT"}
	switch auth {
	case AuthLocal:
	case "password":
		required = append(required, "DOCKER_SSH_USER", "DOCKER_SSH_PASS")
	default:
		required = append(required, "DOCKER_SSH_USER")
	}
	var missing []string
	for _, k := range required {
		if d[k] == "" {
			missing = append(missing, k)
		}
	}
	t := Target{Environment: environment, Server: d["DOCKER_DEPLOY_HOST"], Host: d["DOCKER_SSH_HOST"], User: d["DOCKER_SSH_USER"], Password: d["DOCKER_SSH_PASS"],
		ComposePath: d["DOCKER_COMPOSE_PATH"], ComposeScript: d["DOCKER_COMPOSE_SCRIPT"], Variant: d["DOCKER_CONTAINER_VARIANT"],
		Image: d["DOCKER_IMAGE"], ImageVersion: d["DOCKER_IMAGE_VERSION"], Strategy: d["DOCKER_DEPLOY_STRATEGY"],
		Enabled: !slices.Contains([]string{"false", "0", "no", "off"}, strings.ToLower(d["DOCKER_DEPLOY_ENABLED"])),
		Local:   auth == AuthLocal}
	if t.Local {
		t.User, t.Password = "", ""
	}
	if d["DOCKER_CONTAINER_NAME"] != "" && t.Variant != "" {
		t.Container = d["DOCKER_CONTAINER_NAME"] + "-" + t.Variant
	}
	if len(missing) > 0 {
		return t, fmt.Errorf("%s: missing %s: %w", environment, strings.Join(missing, ", "), ErrIncompleteData)
	}
	check := checkDestination
	if t.Local {
		check = func(_, host string) error { return checkHost(host) }
	}
	if err := check(t.User, t.Host); err != nil {
		return t, fmt.Errorf("%s: %v: %w", environment, err, ErrIncompleteData)
	}
	return t, nil
}
