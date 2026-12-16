# Configuration scopes for nerv-release Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `release.yaml` resolves key by key from the global, repository and local (`.ai-workflow/release.local.yaml`) layers at run time, with personal keys read only from local and global, a `config show` command, and `configure --scope`.

**Architecture:** Bump nerv-kit to v0.2.0 and build every run-time read on `layered.Discover` + `layered.Load`. `workflowconfig` gains the rules (which keys are personal), the layered paths (with the tracked-local guard ported from nerv-task) and a merged `Config` whose documents are the merged values rendered back to YAML, so `releaseconfig`, `deployconfig` and the personal-key readers keep their parsers and only change where the text comes from. A personal key found in the repository becomes a warning (printed to stderr) instead of an error.

**Tech Stack:** Go 1.27, nerv-kit v0.2.0 (`layered`, `yamldoc`, `atomicfile`, `runner`), gopkg.in/yaml.v3.

**Spec:** `D:\projectsSync\.future\nerv-gentle-ai\docs\superpowers\specs\2026-12-15-config-scopes-design.md` (step 4: loaders, `configure --scope`, `config show`, prose). Sibling reference implementation: `D:\projectsSync\.future\nerv-task-by-gentle-ai` branch `feature/config-scopes` (PR #25).

## Global Constraints

- Layers, highest first: local `.ai-workflow/release.local.yaml`, repository `.ai-workflow/release.yaml`, global `<UserConfigDir>/ai-workflow/release.yaml`, then built-in defaults.
- Mappings merge key by key; a scalar or list in a higher layer replaces the lower one whole.
- Initialized = `<root>/.ai-workflow/release.yaml` exists. Outside an initialized repository the repository and local layers are not read; `repo` and `local` scopes exit 1 with "`<dir>` is not initialized for nerv-release: run nerv-release init".
- Warning text (kit): `<key> is personal and is ignored in <file>: move it to .ai-workflow/release.local.yaml or your global release.yaml (nerv-release migrate offers this)`.
- A local file that git tracks (any case of the file or the `.ai-workflow` directory, or a gitlink at `.ai-workflow`), a symlinked local file or directory, or a git that cannot answer: refused, exit 1, message `<path> is tracked by git: ...` / `cannot tell whether ...`.
- `config show --json` prints `{"values", "sources", "warnings"}`; keys whose last segment contains `password`, `token` or `secret` print `<redacted>` (kit `Resolved.JSON`).
- Saving to local adds `.ai-workflow/*.local.yaml*` to `.gitignore` (kit `EnsureIgnored`).
- Every test fakes `AppData` and `XDG_CONFIG_HOME` (`internal/testenv.Run` in TestMain); no test reaches the real `%AppData%\ai-workflow\release.yaml`.
- Artifacts in English; semantic commits; no AI attribution.

## Review Focus

1. A repository `release.yaml` that sets `deploy.providers.ssh-compose.ssh_key_file` or `deploy.targets[].config.ssh_known_hosts`: ignored with a warning, never applied, and the deploy still runs (it used to refuse).
2. A repository that declares `deploy.servers` / `deploy.instances` (inventory): ignored with a warning; the inventory comes from local or global only.
3. `nerv-release build` reusing a dry run's build after a change in the local or global layer: the reuse digest must change.
4. `releaseclone` (build from origin): the clone's `release.yaml` is the repository layer; the local layer is the originating checkout's, never the clone's.
5. A global `release:` section in a repository that is not initialized: no build, no version, same refusal as today.

---

### Task 1: kit v0.2.0, rules, layered paths, merged Config

**Files:**
- Modify: `go.mod`, `go.sum`
- Create: `internal/workflowconfig/layers.go`, `internal/workflowconfig/layers_test.go`, `internal/workflowconfig/tracked_local_test.go`
- Modify: TestMain of `internal/legacymigrate`, `internal/install`, `internal/upgradecheck`, `internal/deploy` (add `testenv.Run`)

**Interfaces:**
- Produces:
  - `func Rules(personal Personal, targetUserKeys []string) layered.Rules`: personal = `Personal.Has(path)` (case-folded), `deploy.targets[].config.<k>` for every `k` in `targetUserKeys`, and `deploy.servers`, `deploy.instances` with everything under them. `RepoOnly` nil.
  - `func TargetUserKeys(fsys fs.FS) ([]string, error)`: scope:user keys of target-slot providers.
  - `func LayeredPaths(ctx, r runner.Runner, home, goos, cwd string) (layered.Paths, error)`: `layered.Discover`, `Global = aiworkflow.UserConfigPath(home, goos, Tool)`, Repo/Local cleared when not initialized, then `checkLocalUntracked` (port from nerv-task `internal/config/scope.go`, same tests).
  - `func Initialized(root string) bool`.
  - `func LoadLayered(p layered.Paths, rules layered.Rules) (Config, layered.Resolved, error)`: `layered.Load`, drops `defaults` from Values/Sources, rewrites the warning suffix to "(nerv-release migrate offers this)", renders Values to YAML; `Config{Project: merged, User: merged, ProjectExists: Initialized(p.Root), ProjectPath: p.Repo, UserPath: p.Global, Personal: personal}`.

- [ ] Step 1: tests: `TestRules_*` (provider user key personal, target config user key personal, servers/instances personal, mixed case folded, repo key not personal); `TestLayeredPaths_NotInitializedReadsGlobalOnly`; `TestLoadLayered_MergesKeyByKey`, `_RepoPersonalKeyWarnsAndIsIgnored`, `_DropsDefaults`, `_ListReplacesWhole`; the six `TestCheckLocalUntracked_*` from nerv-task. Run, see FAIL (undefined).
- [ ] Step 2: implement; bump kit (`go get github.com/war-apps/nerv-kit-by-gentle-ai@v0.2.0`, `go mod tidy`).
- [ ] Step 3: `go test ./internal/workflowconfig/` PASS; `go build ./...` PASS.
- [ ] Step 4: commit `feat(config): resolve release.yaml from global, repository and local layers`.

### Task 2: `config show`

**Files:** Create `cmd/nerv-release/config_show.go`, `cmd/nerv-release/config_show_test.go`; Modify `cmd/nerv-release/main.go` (dispatch + usage).

**Interfaces:** Consumes Task 1. Produces `runConfig(args, stdout, stderr) int`; `nerv-release config show [--json] [--cwd <dir>]`, usage `usage: nerv-release config show [--json] [--cwd <dir>]`, exit 2 on misuse, exit 1 on a refused local file.

- [ ] Step 1: tests with a `newScopeWorld(t, initialized)` (fake HOME/USERPROFILE/AppData/XDG, real `git init`): merges three layers with sources; repo personal key warns; outside initialized repo global only (stray local ignored); redaction; bad flag exits 2; tracked local exits 1. FAIL.
- [ ] Step 2: implement; PASS.
- [ ] Step 3: commit `feat(config): print the resolved release configuration`.

### Task 3: run-time readers through the layers

**Files:** Modify `internal/releaseconfig/releaseconfig.go`, `internal/deployconfig/deployconfig.go`, `internal/releaseclone/*.go`, `cmd/nerv-release/{build.go,version_next.go,deploy.go,upgrade_check.go,provider_infisical.go,main.go,release_setup.go}`, `internal/deploy/inventory.go`, their tests.

**Interfaces:**
- `releaseconfig.LoadFrom(cfg workflowconfig.Config) (*Release, []string, error)` and `deployconfig.LoadFrom(cfg) (*Deploy, []string, error)`: parse `cfg.Project` (merged); the second return is the warnings; the personal-key refusals (`ProjectPersonalKeys`, `refuseTargetPersonalKeys`) are removed (the kit already dropped those keys). `Load(repoRoot)` stays as a wrapper for existing callers that only have a root (resolves paths with `ExecRunner`).
- Personal readers (`userProviderValue`, upgrade-check, infisical, inventory) read the merged `Config` (local over global).
- `build.go` reuse digest hashes the rendered merged YAML plus the warnings, not the raw repository file.
- `releaseclone`: `Paths{Repo: <clone>/.ai-workflow/release.yaml, Local: <origin checkout's local>, Global: user's}`.
- Warnings print once to stderr: `nerv-release: warning: <text>`.

- [ ] Step 1: tests: repo personal provider key → deploy proceeds with the local/global value and warns (replaces the old refusal tests, which are rewritten, not deleted silently: ledger each); global `release:` keys apply in an initialized repo; global `release:` in a non-initialized repo → `ErrNotConfigured`; inventory from local overrides global; repo inventory ignored with warning; digest changes when the local file changes; releaseclone uses origin local. FAIL.
- [ ] Step 2: implement; PASS; full `go test ./...`.
- [ ] Step 3: commit `feat(release): read every command's configuration through the layers`.

### Task 4: `configure --scope`, `--cwd`, wizard scope

**Files:** Modify `internal/configure/{configure.go,wizard.go,session.go}`, `cmd/nerv-release/configure.go`, tests; Create `internal/configure/save.go`.

**Interfaces:** mirror nerv-task: `Deps{Runner, Paths, Scope, AskScope}`; `Set` = global shorthand; `SetScoped(deps, paths, scope, kv)`; one `saveItems` write per run (yamldoc edit + `atomicfile.Save` with `bak-configure-`; 0600 global/local, 0644 repo, no repo backup); `config.CheckRepoWrite` (port the symlink guards from `initrepo` into `internal/config`, exported) before repo/local writes; `EnsureIgnored` on local writes. `--set` accepts scope:user keys for global|local and scope:repo keys for global|repo|local (`--scope repo` with a scope:user key exits 2: `<key> is personal: save it with --scope local or --scope global`). Keys keep the `<provider>.<key>` form, written under `<section>.providers.<provider>.<key>`. Terminal wizard asks `Save to: [g]lobal, [l]ocal (only me) [g]: ` in an initialized repo; `--answers` never asks; install never asks.

- [ ] Step 1: tests (scope local writes local + ignore rule; repo refuses personal; not initialized exit 1; unknown scope exit 2; `--scope` with `--print` exit 2; symlinked repo file refused; wizard asks scope; repo-scope wizard exits 2). FAIL.
- [ ] Step 2: implement; PASS.
- [ ] Step 3: commit `feat(configure): save a key globally, in the repository or locally`.

### Task 5: prose and docs

**Files:** `plugin/release/skills/{release,deploy}/SKILL.md`, `plugin/release/commands/{setup,deploy-setup,upgrade-check,ship}.md`, `plugin/release/agents/*.md`, `plugin/extensions/*/provider.yaml` comments, `README.md` Configuration, `docs/release-commands.md`, `CHANGELOG.md` (new `[Unreleased]`); Create `config_scopes_prose_test.go`.

- [ ] Step 1: prose tests: skill names `nerv-release config show --json`, `release.local.yaml`, `sources`, `warnings`, personal; setup commands offer `[g]lobal`, `[r]epository (shared)`, `[l]ocal (only me)` and validate with `config show --json`; README documents the three layers, `--scope`, `config show`, `.ai-workflow/*.local.yaml*`; no prose still says a repository personal key is refused or that the repository wins for personal keys. FAIL.
- [ ] Step 2: rewrite; keep `release_deploy_plugins_prose_test.go` substrings; PASS.
- [ ] Step 3: commit `docs(config): read the resolved release configuration and offer the save scope`.

### Task 6: gate, manual check, record

- [ ] `gofmt -l .` empty, `go vet ./...`, `go test -count=1 ./...` (slow on this machine: run in background), real global `release.yaml` hash unchanged.
- [ ] Manual check with the built binary in `D:\projectsSync\.assets\temp\nerv-release-by-gentle-ai\2026-12-15\scopes\` (isolated home): config show, `--set --scope local`, repo personal key warning, `version next` with a global `release:` base.
- [ ] Update `odd/tasks/config-scopes.md` (tasks, commits, log) and its Engram mirror; commit `docs(odd): record configuration scopes for nerv-release`.
