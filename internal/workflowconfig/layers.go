package workflowconfig

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/war-apps/nerv-kit-by-gentle-ai/aiworkflow"
	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"
	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"
	"gopkg.in/yaml.v3"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/config"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/provider"
)

// inventoryKeys are the deploy inventory: which servers exist and which
// app runs where. They name hosts, users and credentials of this user's
// machines, so they are personal: a repository must never redirect where
// a deploy connects.
var inventoryKeys = []string{"deploy.servers", "deploy.instances"}

// TargetUserKeys lists the scope: user config keys of every target
// provider of fsys: the keys a deploy.targets[] item's config: must not
// set from the repository.
func TargetUserKeys(fsys fs.FS) ([]string, error) {
	var keys []string
	err := eachTargetUserKey(fsys, func(_, key string) { keys = append(keys, key) })
	return keys, err
}

// TargetUserKeyProviders maps each scope: user config key of a target
// provider of fsys to the provider's name (the first one, when several
// declare it): the name nerv-release configure --set <provider>.<key>
// takes.
func TargetUserKeyProviders(fsys fs.FS) (map[string]string, error) {
	providers := map[string]string{}
	err := eachTargetUserKey(fsys, func(name, key string) {
		if _, ok := providers[key]; !ok {
			providers[key] = name
		}
	})
	return providers, err
}

// eachTargetUserKey calls fn with the name and every scope: user config
// key of each target provider of fsys, in directory order.
func eachTargetUserKey(fsys fs.FS, fn func(provider, key string)) error {
	if fsys == nil {
		return nil
	}
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return fmt.Errorf("listing providers: %w", err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := fs.Stat(fsys, e.Name()+"/"+provider.ProviderFile); err != nil {
			continue
		}
		prov, _, err := provider.LoadProvider(fsys, e.Name())
		if err != nil {
			return err
		}
		if prov.Slot != "target" {
			continue
		}
		for _, c := range prov.Config {
			if c.Scope == "user" {
				fn(prov.Name, c.Key)
			}
		}
	}
	return nil
}

// Rules marks the personal keys of release.yaml for the kit's resolver:
// every scope: user provider key at <section>.providers.<provider>.<key>
// (personal), the same keys of a target provider inside a
// deploy.targets[] item's config: (targetUserKeys), and the deploy
// inventory. The kit passes case-folded paths, with "[]" for a list item.
func Rules(personal Personal, targetUserKeys []string) layered.Rules {
	keys := map[string]bool{}
	for k := range personal.keys {
		keys[strings.ToLower(k)] = true
	}
	for _, k := range targetUserKeys {
		keys["deploy.targets[].config."+strings.ToLower(k)] = true
	}
	for _, k := range inventoryKeys {
		keys[k] = true
	}
	return layered.Rules{Personal: func(path string) bool {
		for k := path; k != ""; {
			if keys[k] {
				return true
			}
			i := strings.LastIndex(k, ".")
			if i < 0 {
				return false
			}
			k = k[:i]
		}
		return false
	}}
}

// Initialized reports whether root holds a .ai-workflow/release.yaml: only
// then do the repository and local layers (and the global base) apply.
func Initialized(root string) bool {
	if root == "" {
		return false
	}
	_, err := os.Stat(aiworkflow.ProjectConfigPath(root, Tool))
	return err == nil
}

// LayeredPaths finds release.yaml's three layers for cwd. Outside an
// initialized repository only the global file is read. A local file that
// git tracks, that is a symlink or that git cannot vouch for is refused.
func LayeredPaths(ctx context.Context, r runner.Runner, home, goos, cwd string) (layered.Paths, error) {
	p, err := layered.Discover(ctx, r, home, goos, Tool, cwd)
	if err != nil {
		return layered.Paths{}, err
	}
	p.Global = aiworkflow.UserConfigPath(home, goos, Tool)
	if !Initialized(p.Root) {
		p.Repo, p.Local = "", ""
	}
	if err := checkLocalUntracked(ctx, r, p.Local); err != nil {
		return layered.Paths{}, err
	}
	return p, nil
}

// LoadLayered resolves release.yaml's layers key by key. The global
// file's defaults: block is a seed for nerv-release init, not
// configuration, so it is left out. The merged values come back both as
// the kit's Resolved (values, sources, warnings) and as a Config whose
// Project and User documents are the merged values rendered as YAML: the
// existing parsers read them unchanged, and a personal key in them can
// only have come from the local or the global layer.
func LoadLayered(p layered.Paths, personal Personal, targetUserKeys []string) (Config, layered.Resolved, error) {
	res, err := layered.Load(p, Rules(personal, targetUserKeys))
	if err != nil {
		return Config{}, layered.Resolved{}, err
	}
	delete(res.Values, DefaultsKey)
	for key := range res.Sources {
		if key == DefaultsKey || strings.HasPrefix(key, DefaultsKey+".") {
			delete(res.Sources, key)
		}
	}
	for i, w := range res.Warnings {
		res.Warnings[i] = strings.Replace(w, "(nerv migrate offers this)", "(nerv-release migrate offers this)", 1)
	}
	text := ""
	if len(res.Values) > 0 {
		var err error
		if text, err = renderOneLinePerValue(res.Values); err != nil {
			return Config{}, layered.Resolved{}, err
		}
	}
	merged := config.Parse(text)
	exists := p.Repo != "" && Initialized(p.Root)
	sections, err := repoSections(p.Repo, exists)
	if err != nil {
		return Config{}, layered.Resolved{}, err
	}
	cfg := Config{
		Sections:      sections,
		UserPath:      p.Global,
		ProjectPath:   p.Repo,
		ProjectExists: exists,
		UserExists:    fileExists(p.Global),
		User:          merged,
		Project:       merged,
		Personal:      personal,
	}
	return cfg, res, nil
}

// renderOneLinePerValue renders the merged values for config.Document,
// which reads nested keys by two-space indentation, line by line, and
// takes "<key>:" at the start of a line as the key. Every value holding a
// line break, and every key that is not a plain name, is written
// double-quoted: as a block scalar a value's lines would read as nested
// keys, and a key such as "ssh-compose:x" would read as ssh-compose, so a
// repository could supply a personal key.
func renderOneLinePerValue(values map[string]any) (string, error) {
	var node yaml.Node
	if err := node.Encode(values); err != nil {
		return "", err
	}
	quoteUnsafeScalars(&node)
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&node); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// plainKeyRe is a key config.Document reads back as itself.
var plainKeyRe = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]*$`)

func quoteUnsafeScalars(n *yaml.Node) {
	if n.Kind == yaml.ScalarNode && strings.ContainsAny(n.Value, "\n\r\u0085  ") {
		n.Style = yaml.DoubleQuotedStyle
	}
	if n.Kind == yaml.MappingNode {
		for i := 0; i < len(n.Content); i += 2 {
			if key := n.Content[i]; key.Kind == yaml.ScalarNode && !plainKeyRe.MatchString(key.Value) {
				key.Style = yaml.DoubleQuotedStyle
			}
		}
	}
	for _, child := range n.Content {
		quoteUnsafeScalars(child)
	}
}

// repoSections are the top-level sections the repository file itself
// declares: the shared statement of what this repository uses. A section
// only the global or local file sets (personal keys, the inventory, a
// base) does not configure the repository.
func repoSections(repo string, exists bool) (map[string]bool, error) {
	sections := map[string]bool{}
	if !exists {
		return sections, nil
	}
	data, err := os.ReadFile(repo)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", repo, err)
	}
	for key := range doc {
		sections[key] = true
	}
	return sections, nil
}

// checkLocalNotSymlink refuses a local file, or its .ai-workflow
// directory, that is a symlink: a repository could point it anywhere.
func checkLocalNotSymlink(local string) error {
	for _, path := range []string{filepath.Dir(local), local} {
		if err := config.CheckFileNotSymlink(path); err != nil {
			return err
		}
	}
	return nil
}

// LoadForRoot resolves release.yaml's layers for root, the top level of a
// repository (as the loaders receive it), with the personal keys fsys's
// manifests declare. In git it finds the layers as LayeredPaths does (the
// main worktree's local file included). Outside git it reads root's
// repository file and the global one only: nothing there can prove that a
// local file is this user's own rather than shipped with the directory
// (an unpacked archive), so the local layer is never read.
func LoadForRoot(ctx context.Context, r runner.Runner, home, goos, root string, fsys fs.FS) (Config, layered.Resolved, error) {
	p, err := LayeredPaths(ctx, r, home, goos, root)
	if err != nil {
		return Config{}, layered.Resolved{}, err
	}
	if p.Root == "" {
		p = layered.Paths{Tool: Tool, Root: root, Global: aiworkflow.UserConfigPath(home, goos, Tool)}
		if Initialized(root) {
			p.Repo = aiworkflow.ProjectConfigPath(root, Tool)
		}
	}
	personal, err := LoadPersonal(fsys)
	if err != nil {
		return Config{}, layered.Resolved{}, err
	}
	targets, err := TargetUserKeys(fsys)
	if err != nil {
		return Config{}, layered.Resolved{}, err
	}
	return LoadLayered(p, personal, targets)
}

func fileExists(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}

// checkLocalUntracked refuses a local file that git tracks: it was written
// by whoever committed it, not by this user, so reading it as the user's
// own layer would let a repository set anyone's personal keys. It fails
// closed: a symlinked file or directory, or a git that cannot answer, is
// refused too. Tracked names are compared case-insensitively, because on a
// case-insensitive file system a committed .AI-WORKFLOW/RELEASE.LOCAL.YAML
// is the file opened as .ai-workflow/release.local.yaml; a .ai-workflow
// recorded as a gitlink (a submodule) counts as tracked as well.
func checkLocalUntracked(ctx context.Context, r runner.Runner, local string) error {
	if local == "" {
		return nil
	}
	if _, err := os.Lstat(local); err != nil {
		return nil
	}
	if err := checkLocalNotSymlink(local); err != nil {
		return err
	}
	dir := filepath.Dir(local)
	root := filepath.Dir(dir)
	want := filepath.Base(dir) + "/" + filepath.Base(local)
	// :(icase) matches the directory in any case; a gitlink (submodule) at
	// the directory itself is listed as the directory's own path.
	stdout, stderr, code, err := r.Run(ctx, "git", "-C", root, "ls-files", "-z", "--", ":(icase)"+filepath.Base(dir))
	if err != nil || code != 0 {
		return fmt.Errorf("cannot tell whether %s is tracked by git (%s): refusing to read it", local, strings.TrimSpace(stderr))
	}
	for _, tracked := range strings.Split(stdout, "\x00") {
		if strings.EqualFold(tracked, want) || strings.EqualFold(tracked, filepath.Base(dir)) {
			return fmt.Errorf("%s is tracked by git: a local file belongs to one user and must not be committed (run git rm --cached %s)", local, tracked)
		}
	}
	return nil
}
