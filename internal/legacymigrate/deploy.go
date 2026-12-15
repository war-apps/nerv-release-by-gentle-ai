package legacymigrate

import (
	"bytes"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/deployprovider"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/releaseconfig/yamlsection"
	"gopkg.in/yaml.v3"
)

// The deploy providers nerv-release migrate writes.
const (
	sshComposeProvider = "ssh-compose"
	githubHost         = "github"
)

// oldEnvironments are 4.2.0's default deploy environments.
var oldEnvironments = []string{"production-green", "production-blue", "staging", "development"}

// targetNameRe is deployconfig's target name rule.
var targetNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// deployTarget is one release-ssh-compose target.
type deployTarget struct {
	name   string
	config map[string]string
}

// deployTranslation is the deploy: section's content.
type deployTranslation struct {
	host    string
	targets []deployTarget
}

// oldDeploySource maps each 4.2.0 pipeline.deploy key (a dotted path below
// pipeline.deploy) to its release-ssh-compose config key.
var oldDeploySource = []struct{ from, to string }{
	{"source", "source"},
	{"infisical.app_path", "infisical_app_path"},
	{"update_timeout", "update_timeout"},
	{"ssh.auth", "ssh_auth"},
	{"ssh.key_file", "ssh_key_file"},
	{"ssh.known_hosts", "ssh_known_hosts"},
	{"ssh.port", "ssh_port"},
	{"ssh.connect_timeout", "ssh_connect_timeout"},
	{"verify.healthy", "verify_healthy"},
	{"verify.version_label", "version_label"},
	{"verify.timeout", "verify_timeout"},
}

// oldInfisicalPersonal maps the 4.2.0 pipeline.deploy Infisical keys that
// are personal now to their release-infisical key: never written to a
// repository, dropped with the command that sets them.
var oldInfisicalPersonal = []struct{ from, to string }{
	{"infisical.project_id", "project_id"},
	{"infisical.domain", "domain"},
}

// sshComposeManifest is the release-ssh-compose provider's manifest.
func sshComposeManifest(fsys fs.FS) (*deployprovider.Manifest, error) {
	return deployprovider.Load(fsys, deployprovider.Extension+"-"+sshComposeProvider)
}

// translatePipeline turns the 4.2.0 pipeline: section into deploy targets:
// one release-ssh-compose target per environment of pipeline.deploy, with
// the settings written there. The user-scope settings are dropped and
// reported, never written anywhere. What has no equivalent is reported.
func translatePipeline(p *Plan, data []byte, fsys fs.FS) (*deployTranslation, error) {
	node, err := yamlsection.Locate(data, "pipeline")
	if err != nil {
		return nil, refuse("pipeline: cannot be read: %v", err)
	}
	out := &deployTranslation{}
	if node.Kind != yaml.MappingNode {
		p.warn("pipeline: not a mapping, dropped")
		return out, nil
	}
	if value(node, "dotnet") != nil {
		p.warn("pipeline.dotnet (the validate and test steps): already covered by nerv-release build, the stages of each release: project; dropped")
	}
	if b := value(node, "branches"); b != nil {
		p.warn("pipeline.branches: the release branches are the release: section's branches (imported from the semantic-release configuration); check them with nerv-release version next")
	}
	if r := value(node, "registry"); r != nil {
		p.warn("pipeline.registry: release-ssh-compose pushes with your docker login: run docker login %s before nerv-release deploy (username_env and token_env have no equivalent)", orDefault(scalarValue(value(r, "host")), "ghcr.io"))
	}
	if imgs := value(node, "images"); imgs != nil && imgs.Kind == yaml.SequenceNode {
		var names []string
		for _, img := range imgs.Content {
			names = append(names, scalarValue(value(img, "name")))
		}
		p.warn("pipeline.images (%s): nerv-release build builds the images now: give the release: project build: docker-compose with its images (or a package stage that docker saves them into $NERV_RELEASE_OUTPUTS_DIR), and release-ssh-compose pushes them", strings.Join(names, ", "))
	}
	if sync := value(node, "sync"); scalarValue(value(sync, "enabled")) != "false" {
		p.warn("pipeline.sync (on unless sync.enabled: false): not ported: nerv-release deploy does no back-merge after a release; merge the released branch back into develop by hand")
	}
	if rel := value(node, "release"); rel != nil && value(rel, "version_files") != nil {
		p.warn("pipeline.release.version_files: write them as the version_files of the release: project")
	}
	dep := value(node, "deploy")
	if dep == nil {
		return out, nil
	}
	m, err := sshComposeManifest(fsys)
	if err != nil {
		return nil, err
	}
	if sel := scalarValue(value(dep, "selection")); sel == "branches" {
		p.warn("pipeline.deploy.selection: branches has no equivalent: a release-ssh-compose target deploys its environment when the environment's DOCKER_IMAGE_VERSION points at the release; one target is written per environment: choose them with nerv-release deploy --target")
	}
	shared := map[string]string{}
	for _, k := range oldDeploySource {
		n := dep
		for _, seg := range strings.Split(k.from, ".") {
			n = value(n, seg)
		}
		if n == nil || n.Kind != yaml.ScalarNode || n.Value == "" {
			continue
		}
		shared[k.to] = n.Value
	}
	for _, key := range slices.Sorted(maps.Keys(shared)) {
		c, ok := m.Key(key)
		if !ok || c.Scope != "user" {
			continue
		}
		// A personal (scope: user) key never leaves the repository for
		// the global release.yaml, --user or not: a cloned repository
		// must not set a known_hosts file, a key file or an Infisical
		// domain for every repository of the user (personal settings
		// never move repository -> global). Nor may it land in a target's
		// config: a project setting one is refused at load time
		// (deployconfig.Load). It is dropped, with the command the user
		// runs to set it when they trust the repository.
		p.warn("pipeline.deploy: %s (%s) is a personal setting (scope user) and was dropped: a repository never sets your personal settings; if you trust this repository, set it yourself: nerv-release configure --set %s",
			key, shared[key], shellQuote(sshComposeProvider+"."+key+"="+shared[key]))
		delete(shared, key)
	}
	for _, k := range oldInfisicalPersonal {
		n := value(value(dep, "infisical"), strings.TrimPrefix(k.from, "infisical."))
		if n == nil || n.Kind != yaml.ScalarNode || n.Value == "" {
			continue
		}
		p.warn("pipeline.deploy: %s (%s) is a personal setting (scope user) and was dropped: a repository never sets your personal settings; if you trust this repository, set it yourself: nerv-release configure --set %s",
			k.from, n.Value, shellQuote("infisical."+k.to+"="+n.Value))
	}
	envs := oldEnvironments
	if e := value(dep, "environments"); e != nil && e.Kind == yaml.SequenceNode {
		envs = nil
		for _, item := range e.Content {
			if item.Kind == yaml.ScalarNode {
				envs = append(envs, item.Value)
			} else {
				envs = append(envs, scalarValue(value(item, "name")))
			}
		}
	}
	for _, env := range envs {
		name := env
		if !targetNameRe.MatchString(name) {
			name = strings.Trim(regexp.MustCompile(`[^a-z0-9._-]+`).ReplaceAllString(strings.ToLower(env), "-"), "-.")
			p.warn("pipeline.deploy.environments: %q is not a target name; the target is %q", env, name)
		}
		cfg := maps.Clone(shared)
		cfg["environment"] = env
		out.targets = append(out.targets, deployTarget{name: name, config: cfg})
	}
	p.note("pipeline.deploy: one release-ssh-compose target per environment (%s)", strings.Join(envs, ", "))
	return out, nil
}

// shellSafe is what a POSIX shell and PowerShell pass through as one
// word unchanged (no "~", which a shell expands after "=").
var shellSafe = regexp.MustCompile(`^[A-Za-z0-9_./:@%+=,-]+$`)

// shellQuote is s as one shell word: as it is when nothing in it is
// special, single-quoted otherwise.
func shellQuote(s string) string {
	if shellSafe.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

func orDefault(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

// isGitHub reports whether an origin URL is a GitHub repository.
func isGitHub(origin string) bool {
	o := strings.ToLower(origin)
	return strings.Contains(o, "github.com/") || strings.Contains(o, "github.com:")
}

// deployBlock is the "deploy:" block text of d.
func deployBlock(d *deployTranslation) (string, error) {
	m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	if d.host != "" {
		addKV(m, "host", scalar(d.host))
	}
	if len(d.targets) > 0 {
		seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, t := range d.targets {
			tn := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			addKV(tn, "name", scalar(t.name))
			addKV(tn, "provider", scalar(sshComposeProvider))
			cfg := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			for _, k := range slices.Sorted(maps.Keys(t.config)) {
				addKV(cfg, k, scalar(t.config[k]))
			}
			addKV(tn, "config", cfg)
			seq.Content = append(seq.Content, tn)
		}
		addKV(m, "targets", seq)
	}
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	root := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{scalar("deploy"), m}}
	if err := enc.Encode(root); err != nil {
		return "", err
	}
	if err := enc.Close(); err != nil {
		return "", err
	}
	return strings.TrimRight(b.String(), "\n"), nil
}
