package configure

import (
	"fmt"
	"io"
	"slices"

	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/config"
	"github.com/war-apps/nerv-release-by-gentle-ai/internal/provider"
)

// The source provider the wizard asks about, and the target provider
// whose upgrade_source (at upgradeSourcePath) its answer writes.
const (
	infisicalProvider  = "infisical"
	sshComposeProvider = "ssh-compose"
	upgradeSourcePath  = "deploy.providers.ssh-compose.upgrade_source"
)

// WizardResult reports what RunWizard did.
type WizardResult struct {
	Changed   bool
	Backup    string
	ChangeLog []string
}

// RunWizard drives nerv-release configure's interactive wizard: for
// every known provider that owns at least one scope: user key, asks
// whether to configure it now, and for each of its scope: user keys,
// prompts with the manifest's prompt and current value or default
// (Enter keeps it). A provider with no scope: user key at all (most of
// them) is never even asked about. When the optional infisical source
// provider is active (Deps.ActiveProviders), it first asks the deploy
// data source of upgrade-check (config or infisical), writing
// ssh-compose's upgrade_source, and asks infisical's keys only when it
// is chosen. It then shows a diff of every changed key and writes only on
// confirmation, in one write: to the global release.yaml, or, when
// deps.Scope or the answer to the scope question says so, to this
// repository's release.local.yaml.
//
// in is read one line at a time: a real terminal, or an --answers file
// (one answer per line). A genuinely exhausted reader before the wizard
// finishes returns ErrInputClosed and writes nothing -- a blank line is
// always "keep current", never treated the same as EOF.
func RunWizard(deps Deps, in io.Reader, out io.Writer) (WizardResult, error) {
	s := newSession(in, out)

	providers, err := deps.providers()
	if err != nil {
		return WizardResult{}, err
	}
	paths := deps.paths()
	scope := deps.Scope
	switch scope {
	case "":
		scope = layered.Global
		if deps.AskScope && paths.Repo != "" {
			if scope, err = s.scope(); err != nil {
				return WizardResult{}, err
			}
		}
	case layered.Repo:
		return WizardResult{}, fmt.Errorf("the wizard sets personal keys only: use --scope local or --scope global: %w", ErrPersonalInRepo)
	}
	if err := checkScope(paths, scope, nil); err != nil {
		return WizardResult{}, err
	}
	target := targetPath(paths, scope)
	doc, previous, err := loadDocument(target)
	if err != nil {
		return WizardResult{}, err
	}

	fmt.Fprintln(out, "--- nerv-release configuration ---")
	fmt.Fprintf(out, "File: %s\n\n", target)

	var changeLog []string
	record := func(label, oldValue, newValue string) {
		if newValue != oldValue {
			changeLog = append(changeLog, fmt.Sprintf("%s: %s -> %s", label, dashIfEmpty(oldValue), dashIfEmpty(newValue)))
		}
	}

	promptKeys := func(p *provider.Provider, keys []provider.ConfigKey) error {
		for _, c := range keys {
			if !c.Scalar() {
				continue
			}
			path := userKeyPath(p, c.Key)
			old, found := doc.Scalar(path)
			if !found {
				old = ""
			}
			def := old
			if def == "" {
				def = c.Default
			}
			answer, err := askTyped(s, c.Prompt, c.Type, def)
			if err != nil {
				return err
			}
			if answer == def {
				continue
			}
			doc.SetScalar(path, answer)
			record(p.Name+"."+c.Key, old, answer)
		}
		return nil
	}

	// An active source provider (release-infisical) owns the deploy data
	// source question; its keys are asked only when it is chosen.
	source := findProvider(providers, infisicalProvider)
	if source != nil {
		fmt.Fprintln(out, "--- Deploy data source ---")
		old, _ := doc.Scalar(upgradeSourcePath)
		current := old
		if current == "" {
			current = "config"
		}
		answer, err := s.choose("Deploy data source for upgrade-check", []string{"config", infisicalProvider}, current)
		if err != nil {
			return WizardResult{}, err
		}
		if answer != current {
			doc.SetScalar(upgradeSourcePath, answer)
			record(sshComposeProvider+".upgrade_source", old, answer)
		}
		if answer == infisicalProvider {
			if err := promptKeys(source, userScopeKeys(source)); err != nil {
				return WizardResult{}, err
			}
		}
		fmt.Fprintln(out)
	}

	fmt.Fprintln(out, "--- Providers ---")
	anyConfigurable := false
	for _, p := range providers {
		if p == source {
			continue
		}
		keys := userScopeKeys(p)
		if source != nil && p.Name == sshComposeProvider {
			keys = slices.DeleteFunc(slices.Clone(keys), func(c provider.ConfigKey) bool { return c.Key == "upgrade_source" })
		}
		if len(keys) == 0 {
			continue
		}
		anyConfigurable = true
		defaultConfigure := anyAlreadySet(doc, p, keys)
		configureIt, err := s.yesNo(fmt.Sprintf("Configure %s?", p.Name), defaultConfigure)
		if err != nil {
			return WizardResult{}, err
		}
		if !configureIt {
			continue
		}
		fmt.Fprintln(out)
		fmt.Fprintf(out, "-- %s --\n", p.Name)
		if err := promptKeys(p, keys); err != nil {
			return WizardResult{}, err
		}
	}
	if !anyConfigurable {
		fmt.Fprintln(out, "No provider has a user-scope setting; nothing to configure.")
	}

	fmt.Fprintln(out)
	if len(changeLog) == 0 {
		fmt.Fprintf(out, "No changes; %s left untouched.\n", target)
		return WizardResult{}, nil
	}
	fmt.Fprintln(out, "--- Summary ---")
	for _, c := range changeLog {
		fmt.Fprintf(out, "  %s\n", c)
	}
	write, err := s.yesNo(fmt.Sprintf("Write to %s?", target), true)
	if err != nil {
		return WizardResult{}, err
	}
	if !write {
		fmt.Fprintln(out, "Aborted; nothing written.")
		return WizardResult{ChangeLog: changeLog}, nil
	}

	backup, err := writeScoped(deps, paths, scope, doc, previous)
	if err != nil {
		return WizardResult{}, err
	}
	fmt.Fprintf(out, "Written: %s\n", target)
	return WizardResult{Changed: true, Backup: backup, ChangeLog: changeLog}, nil
}

// anyAlreadySet reports whether any of provider p's keys already holds
// a value in doc, so the wizard's "Configure <name>?" defaults to yes
// once the user has configured it before.
func anyAlreadySet(doc *config.Document, p *provider.Provider, keys []provider.ConfigKey) bool {
	for _, c := range keys {
		if _, found := doc.Scalar(userKeyPath(p, c.Key)); found {
			return true
		}
	}
	return false
}

func dashIfEmpty(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
