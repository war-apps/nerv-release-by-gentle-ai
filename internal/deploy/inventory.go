package deploy

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strconv"

	"gopkg.in/yaml.v3"
)

// Server is one entry of deploy.servers in the user's global release.yaml:
// where an instance's container runs. The SSH password is never stored:
// PasswordEnv names the environment variable that holds it.
type Server struct {
	Host          string
	User          string
	PasswordEnv   string
	ComposePath   string
	ComposeScript string
}

// Instance is one entry of deploy.instances.<environment>.<app>: an
// application's container on a server.
type Instance struct {
	Server    string
	Container string
	Variant   string
	Image     string
	Version   string
	Strategy  string
	// Enabled is nil when not set (enabled).
	Enabled *bool
}

// Inventory is the deploy data of source config: the servers and the
// instances of the user's global release.yaml (deploy.servers and
// deploy.instances), the same contract source infisical reads from
// Infisical folders.
type Inventory struct {
	Servers   map[string]Server
	Instances map[string]map[string]Instance
}

var serverFields = map[string]func(*Server, string){
	"host":           func(s *Server, v string) { s.Host = v },
	"user":           func(s *Server, v string) { s.User = v },
	"password_env":   func(s *Server, v string) { s.PasswordEnv = v },
	"compose_path":   func(s *Server, v string) { s.ComposePath = v },
	"compose_script": func(s *Server, v string) { s.ComposeScript = v },
}

var instanceFields = map[string]func(*Instance, string){
	"server":    func(i *Instance, v string) { i.Server = v },
	"container": func(i *Instance, v string) { i.Container = v },
	"variant":   func(i *Instance, v string) { i.Variant = v },
	"image":     func(i *Instance, v string) { i.Image = v },
	"version":   func(i *Instance, v string) { i.Version = v },
	"strategy":  func(i *Instance, v string) { i.Strategy = v },
}

// LoadInventory reads path's inventory; a missing file is an empty one.
func LoadInventory(path string) (Inventory, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Inventory{}, nil
	}
	if err != nil {
		return Inventory{}, err
	}
	inv, err := ParseInventory(data)
	if err != nil {
		return Inventory{}, fmt.Errorf("%s: %w", path, err)
	}
	return inv, nil
}

// ParseInventory reads deploy.servers and deploy.instances of a
// release.yaml (the rest of the document is ignored), strictly: an unknown
// key, an unsafe name or an instance on an undeclared server is refused.
func ParseInventory(data []byte) (Inventory, error) {
	inv := Inventory{Servers: map[string]Server{}, Instances: map[string]map[string]Instance{}}
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return Inventory{}, err
	}
	if len(root.Content) == 0 {
		return inv, nil
	}
	deploy := mapChild(root.Content[0], "deploy")
	if deploy == nil {
		return inv, nil
	}
	var problems []error
	add := func(format string, args ...any) { problems = append(problems, fmt.Errorf(format, args...)) }

	eachEntry(mapChild(deploy, "servers"), "deploy.servers", add, func(alias string, n *yaml.Node) {
		var s Server
		eachEntry(n, "deploy.servers."+alias, add, func(key string, v *yaml.Node) {
			path := "deploy.servers." + alias + "." + key
			switch set, ok := serverFields[key]; {
			case key == "password":
				add("%s: a password is never stored in release.yaml; name its environment variable with password_env", path)
			case !ok:
				add("%s: unknown key", path)
			case v.Kind != yaml.ScalarNode:
				add("%s: not a value", path)
			default:
				set(&s, v.Value)
			}
		}, false)
		inv.Servers[alias] = s
	}, true)

	eachEntry(mapChild(deploy, "instances"), "deploy.instances", add, func(env string, n *yaml.Node) {
		apps := map[string]Instance{}
		eachEntry(n, "deploy.instances."+env, add, func(app string, n *yaml.Node) {
			var in Instance
			eachEntry(n, "deploy.instances."+env+"."+app, add, func(key string, v *yaml.Node) {
				path := "deploy.instances." + env + "." + app + "." + key
				set, ok := instanceFields[key]
				switch {
				case key == "enabled":
					b, err := strconv.ParseBool(v.Value)
					if err != nil {
						add("%s: %q is not true or false", path, v.Value)
					}
					in.Enabled = &b
				case !ok:
					add("%s: unknown key", path)
				case v.Kind != yaml.ScalarNode:
					add("%s: not a value", path)
				default:
					set(&in, v.Value)
				}
			}, false)
			if _, ok := inv.Servers[in.Server]; !ok {
				add("deploy.instances.%s.%s.server: %q is not in deploy.servers", env, app, in.Server)
			}
			apps[app] = in
		}, true)
		inv.Instances[env] = apps
	}, true)

	if len(problems) > 0 {
		return Inventory{}, errors.Join(problems...)
	}
	return inv, nil
}

// eachEntry calls f for each key of the mapping m (nil: none); names
// checks every key is a safe name.
func eachEntry(m *yaml.Node, path string, add func(string, ...any), f func(string, *yaml.Node), names bool) {
	if m == nil || m.Kind == yaml.ScalarNode && m.Tag == "!!null" {
		return
	}
	if m.Kind != yaml.MappingNode {
		add("%s: not a mapping", path)
		return
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		key := m.Content[i].Value
		if names && (!aliasRe.MatchString(key) || key == "." || key == "..") {
			add("%s: %q is not a valid name", path, key)
			continue
		}
		f(key, m.Content[i+1])
	}
}

func mapChild(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// Environments lists the inventory's environments, sorted.
func (inv Inventory) Environments() []string {
	var envs []string
	for env := range inv.Instances {
		envs = append(envs, env)
	}
	slices.Sort(envs)
	return envs
}

// Apps lists the applications of env, sorted.
func (inv Inventory) Apps(env string) []string {
	var apps []string
	for app := range inv.Instances[env] {
		apps = append(apps, app)
	}
	slices.Sort(apps)
	return apps
}

// Data is env/app's deploy data: its instance's keys and its server's,
// with the password read from the server's password_env variable (left
// out when unset).
func (inv Inventory) Data(env, app string, getenv func(string) string) (Data, error) {
	in, ok := inv.Instances[env][app]
	if !ok {
		return nil, fmt.Errorf("no instance %s/%s in deploy.instances", env, app)
	}
	s := inv.Servers[in.Server]
	d := Data{}
	set := func(key, v string) {
		if v != "" {
			d[key] = v
		}
	}
	set("DOCKER_SSH_HOST", s.Host)
	set("DOCKER_SSH_USER", s.User)
	if s.PasswordEnv != "" {
		set("DOCKER_SSH_PASS", getenv(s.PasswordEnv))
	}
	set("DOCKER_COMPOSE_PATH", s.ComposePath)
	set("DOCKER_COMPOSE_SCRIPT", s.ComposeScript)
	set("DOCKER_DEPLOY_HOST", in.Server)
	set("DOCKER_CONTAINER_NAME", in.Container)
	set("DOCKER_CONTAINER_VARIANT", in.Variant)
	set("DOCKER_IMAGE", in.Image)
	set("DOCKER_IMAGE_VERSION", in.Version)
	set("DOCKER_DEPLOY_STRATEGY", in.Strategy)
	if in.Enabled != nil {
		set("DOCKER_DEPLOY_ENABLED", strconv.FormatBool(*in.Enabled))
	}
	return d, nil
}

// ConfigSource reads source config's deploy data: App's instance in the
// environment, from the user's global release.yaml at Path.
type ConfigSource struct {
	Path string
	// Load, when set, loads the inventory instead of reading Path.
	Load   func() (Inventory, error)
	App    string
	Getenv func(string) string
}

// Read returns the instance's data.
func (s ConfigSource) Read(_ context.Context, environment string) (Data, error) {
	load := s.Load
	if load == nil {
		load = func() (Inventory, error) { return LoadInventory(s.Path) }
	}
	inv, err := load()
	if err != nil {
		return nil, err
	}
	d, err := inv.Data(environment, s.App, s.Getenv)
	if err != nil {
		return nil, fmt.Errorf("%v of %s", err, s.Path)
	}
	return d, nil
}
