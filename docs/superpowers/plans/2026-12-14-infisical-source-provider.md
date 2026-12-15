# Infisical Source Provider Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Move Infisical out of the `ssh-compose` target and `upgrade-check` into an optional, activatable `release-infisical` provider of a new `source` slot, reading with `--expand=true`, with migration of the old user keys.

**Architecture:** A new slot `source` (operations `read`, `listApps`) in the release extension. `release-infisical` is a native provider (`nerv-release provider release-infisical <op>`, common JSON envelope). `ssh-compose` and `upgrade-check` call it through a generic `deploy.ProviderSource`; `config` and `env` stay in-process. Activation (Claude plugin `infisical@nerv-release` enabled) gates only install/configure offers, never run time.

**Tech Stack:** Go (module `github.com/war-apps/nerv-release-by-gentle-ai`), nerv-kit (`claudeplugin`, `atomicfile`), YAML manifests, Markdown command prose.

**Spec:** `docs/superpowers/specs/2026-12-14-infisical-source-provider-design.md`

## Global Constraints

- Branch `feature/infisical-source-provider` (off `develop`); conventional commits; no AI attribution lines.
- `infisical export` args: `--include-imports=false --expand=true --secret-overriding=false`.
- Provider folder `plugin/extensions/release-infisical` with `.claude-plugin/plugin.json`, `README.md`, `provider.yaml` (`name: infisical`, `extension: release`, `slot: source`, `runtime: exec`, `requires: [infisical]`, `optional: true`).
- Infisical keys: `project_id` (scope user), `domain` (scope user). Repo key `infisical_app_path` keeps its name and stays declared by ssh-compose.
- `source` values: `config` (default), `env`, `infisical`. `upgrade_source` values: `config`, `infisical`.
- New user paths: `deploy.providers.infisical.project_id`, `deploy.providers.infisical.domain` (`SectionOf("source") == "deploy"`).
- Never print Infisical CLI stdout in errors (it holds secrets) — keep the existing rule.
- Tests mock processes (`proc` fakes / `runnertest`); `testenv.Run(m)` isolation. CI gate: `gofmt -l .` empty, `go vet ./...`, `go build ./...`, `go test ./...`.
- User-facing strings in English, matching the existing CLI voice.

## Review Focus

1. A user upgrading with `upgrade_source: infisical` and old `ssh-compose.infisical_*` keys, who never runs migrate: deploy/upgrade-check must refuse with the exact `nerv-release migrate --user` command, not a confusing "project id is not set" (Task 5 test `TestLoadRefusesMovedInfisicalUserKeys`).
2. Running in CI with no `~/.claude/settings.json`: a target with `source: infisical` still deploys (Task 3 test `TestComposeInfisicalRunsWithoutPluginActivation`).
3. The provider subprocess fails or prints non-JSON: ssh-compose reports `reading deploy data from source infisical: …` without leaking stdout (Task 3 test `TestProviderSourceNeverLeaksStdout`).
4. Re-running install on a machine where infisical was declined: it stays off, no prompt with `--without-provider infisical`, prompt default is No (Task 7 tests).
5. Migration run twice: second run prints "nothing to migrate" and keeps the new keys untouched; a user who already set the new key keeps it and the old one is still removed with a note (Task 6 tests).

---

### Task 1: `--expand=true`

**Files:**
- Modify: `internal/deploy/source.go:119` (moves in Task 2; do this first as its own commit)
- Test: `internal/deploy/source_test.go:70`

- [ ] **Step 1:** Change the expected args in `source_test.go:70` to `"--expand=true"`.
- [ ] **Step 2:** `go test ./internal/deploy/ -run Infisical` → FAIL on the argv mismatch.
- [ ] **Step 3:** Change `--expand=false` to `--expand=true` in `export`; update the `InfisicalSource` doc comment ("no expansion" → "secret references expanded").
- [ ] **Step 4:** `go test ./internal/deploy/` → PASS.
- [ ] **Step 5:** Add a CHANGELOG `Unreleased` line: Infisical values are now read with `--expand=true`; a secret holding a `${...}` reference is returned expanded, not raw.
- [ ] **Step 6:** Commit `fix(deploy): read Infisical secrets with --expand=true`.

### Task 2: `source` slot and the `release-infisical` native provider

**Files:**
- Create: `internal/infisical/infisical.go` (moved `InfisicalSource` → `infisical.Reader`, `listApps` → `infisical.ListApps`, `lastLine` helper copy), `internal/infisical/infisical_test.go` (moved tests from `internal/deploy/source_test.go`, `source_servers_test.go`, the listApps part of `internal/upgradecheck/upgradecheck_test.go`)
- Create: `internal/infisical/provider.go` — `RunOp(ctx, op string, req provider.Request, deps Deps) provider.Response`
- Create: `plugin/extensions/release-infisical/{provider.yaml,README.md,.claude-plugin/plugin.json}` (plugin.json version = the other providers' current version)
- Modify: `plugin/release/extension.yaml` (slot `source`, `cardinality: one`, `default: config`, operations `read: required`, `listApps: optional`; `provider_fields: [{name: optional, type: bool}]` — follow the existing `Field` shape in `internal/provider/manifest.go:43`)
- Modify: `internal/deployprovider/contract.go` (`SlotSource = "source"`, `OpRead = "read"`, `OpListApps = "listApps"`, `Slots` and `Operations` extended)
- Modify: `internal/workflowconfig` `SectionOf`: `source` → `deploy`
- Modify: `cmd/nerv-release/main.go:186` — `"release-infisical": runSourceInfisical`
- Modify: `embed.go` prose ("6 providers"), `embed_test.go` want list
- Test: `internal/infisical/provider_test.go`, `cmd/nerv-release/provider_infisical_test.go`

**Interfaces:**
- Produces: `deployprovider.SlotSource`, `OpRead`, `OpListApps`.
- Produces: request payload `infisical.ReadPayload{Environment string \`json:"environment"\`; AppPath string \`json:"app_path"\`; RequireServer bool \`json:"require_server"\`}`; `infisical.ListPayload{Environment string \`json:"environment"\`}`.
- Produces: response `provider.Response{Status: ok, Data: map[string]string}` for `read`; `Data: {"apps": []string}` for `listApps`.
- Produces: `infisical.Deps{Proc proc.Runner; Env []string; UserConfig func() (project, domain string, err error)}` — the native op resolves its own `scope: user` keys from the global `release.yaml` (`deploy.providers.infisical.*`); the request carries only payload.
- `infisical.Reader{Proc, ProjectID, AppPath, Domain, Env, RequireServer}.Read(ctx, env) (map[string]string, error)` — same behaviour as today's `InfisicalSource.Read`; keys filtered by `deploy.AppKeys()`/`deploy.HostKeys()`.

- [ ] **Step 1:** Move the Infisical tests into `internal/infisical/infisical_test.go` against `infisical.Reader` / `infisical.ListApps` (same assertions, `--expand=true`).
- [ ] **Step 2:** Write `TestRunOpRead` (fake proc returns app + server folders → `Status ok`, `Data` has `DOCKER_DEPLOY_HOST`, `DOCKER_SSH_HOST`), `TestRunOpReadMissingProjectID` (`UserConfig` returns empty project → `Status error`, message contains `nerv-release configure --set infisical.project_id=<id>`), `TestRunOpListApps` (folders `_servers`, `api`, `web` → `apps == ["api","web"]`), `TestRunOpUnknown` (op `deploy` → error naming `read, listApps`).
- [ ] **Step 3:** Write `TestProviderCommandInfisicalRead` in `cmd/nerv-release`: `run([]string{"provider","release-infisical","read"}, …)` with the request on `opts.Stdin`, `opts.DeployProc` fake, `opts.Home` holding a global `release.yaml` with `deploy.providers.infisical.project_id: p1` → exit 0, stdout JSON `status: ok`.
- [ ] **Step 4:** Write `TestExtensionManifestSourceSlot` (parsing `plugin/release/extension.yaml` yields a `source` slot, `cardinality one`, default `config`) and `TestInfisicalManifestLoads` (`deployprovider.Load` accepts `release-infisical/provider.yaml`, slot `source`, `optional: true` decodes via `DecodeField`).
- [ ] **Step 5:** `go test ./internal/infisical/ ./internal/deployprovider/ ./cmd/nerv-release/ -run 'RunOp|ProviderCommandInfisical|SourceSlot|InfisicalManifest'` → FAIL.
- [ ] **Step 6:** Implement the package, manifest, slot, contract constants, `SectionOf`, `runSourceInfisical(op, stdout, stderr, opts) int` (mirrors `runDeploySSHCompose`: resolve home, pick `DeployProc`, load user keys with `workflowconfig`, call `infisical.RunOp`, print JSON response). If `deployprovider.Load` or slot parsing rejects a `default` that is not a provider (`config`), relax that check for the `source` slot only and pin it in the test.
- [ ] **Step 7:** Leave `deploy.InfisicalSource` in place for now (removed in Task 3). `go test ./...` → PASS; update `embed_test.go` / `embed.go` provider count.
- [ ] **Step 8:** Commit `feat(infisical): add the release-infisical source provider`.

### Task 3: ssh-compose reads through a source provider

**Files:**
- Create: `internal/deploy/providersource.go` — `ProviderSource`
- Modify: `internal/deploy/compose.go:144-150` (selection), `:226` (`toolsOn` unchanged: `infisical` still required for `source: infisical`), `:233-250` (`composeConfig`: drop `infisical_project_id`/`infisical_domain`; keep `infisical_app_path` required for source infisical)
- Modify: `internal/deploy/types.go:88` (remove `Infisical.ProjectID/Domain`, keep what remains used or delete the struct)
- Delete: `deploy.InfisicalSource` and its tests (now in `internal/infisical`)
- Modify: `cmd/nerv-release/main.go` `runDeploySSHCompose` — pass `Exe` (`os.Executable()`, overridable via a new `options.SelfExe string` for tests)
- Test: `internal/deploy/providersource_test.go`, `internal/deploy/compose_test.go`, `internal/deploy/local_test.go`, `cmd/nerv-release/deploy_test.go:110-118`

**Interfaces:**
- Consumes: Task 2 payload/response shapes, `OpRead`.
- Produces: `deploy.ProviderSource{Proc proc.Runner; Exe string; Plugin string; AppPath string; RequireServer bool; Env []string}` implementing `Source`; runs `proc.Command{Name: Exe, Args: ["provider", Plugin, "read"], Stdin: <request JSON>, Env}`; also `ListApps(ctx, env) ([]string, error)` (op `listApps`).

- [ ] **Step 1:** Write `TestProviderSourceRead` (fake proc asserts argv `provider release-infisical read`, stdin JSON has `environment: staging`, `app_path: /api`; returns `{"status":"ok","data":{...}}` → `Data` equals it), `TestProviderSourceErrorStatus` (response `status: error, message: boom` → error `reading deploy data from source infisical: boom`), `TestProviderSourceNeverLeaksStdout` (exit 1 with stdout `SECRET=x` → error does not contain `SECRET`).
- [ ] **Step 2:** Write `TestComposeInfisicalRunsWithoutPluginActivation` (`composeConfig` with `source: infisical`, `infisical_app_path: /api`, no settings.json in home → deploy uses `ProviderSource`, no activation check) and update `compose_test` cases that set `infisical_project_id` (now an unknown ssh-compose key → see Task 5).
- [ ] **Step 3:** Run → FAIL.
- [ ] **Step 4:** Implement `ProviderSource`; in `compose.go` `case "infisical": src = ProviderSource{Proc: deps.Proc, Exe: deps.Exe, Plugin: "release-infisical", AppPath: cfg.appPath, Env: env}`; add `Exe string` to the compose deps struct.
- [ ] **Step 5:** `go test ./internal/deploy/ ./internal/deployrun/ ./cmd/nerv-release/` → PASS.
- [ ] **Step 6:** Commit `refactor(deploy): read Infisical deploy data through the source provider`.

### Task 4: upgrade-check reads through the source provider

**Files:**
- Modify: `internal/upgradecheck/upgradecheck.go` (`Settings` drops `ProjectID`/`Domain`, gains `Source deploy.ProviderSource`-like field `Provider SourceProvider`; `apps` and `readTarget` call it; delete `listApps`; `Check` no longer checks the project id — the provider answers that)
- Modify: `cmd/nerv-release/upgrade_check.go:174-231` (`upgradeCheckSettings`: drop `infisical_project_id`/`infisical_domain` reads; hint text; usage text `:21-49` → `deploy.providers.infisical` keys)
- Test: `internal/upgradecheck/upgradecheck_test.go`, `cmd/nerv-release/upgrade_check_test.go`

**Interfaces:**
- Consumes: `deploy.ProviderSource` (Task 3).
- Produces: `upgradecheck.SourceProvider interface { ListApps(ctx, env string) ([]string, error); ReadApp(ctx, env, app string) (deploy.Data, error) }`; `ProviderSource` gets `ReadApp` (sets `AppPath: "/"+app`, `RequireServer: true`).

- [ ] **Step 1:** Rewrite the infisical cases of `upgradecheck_test.go` against a fake `SourceProvider` (apps `api`,`web` in `staging` → two rows); `TestCheckInfisicalProviderError` (ListApps error → error contains `nerv-release configure --set infisical.project_id`, propagated verbatim from the provider).
- [ ] **Step 2:** In `upgrade_check_test.go` assert the usage text names `deploy.providers.infisical (project_id, domain)`.
- [ ] **Step 3:** Run → FAIL. **Step 4:** Implement. **Step 5:** `go test ./internal/upgradecheck/ ./cmd/nerv-release/` → PASS.
- [ ] **Step 6:** Commit `refactor(upgrade-check): read Infisical through the source provider`.

### Task 5: ssh-compose manifest cleanup and refusal of old keys

**Files:**
- Modify: `plugin/extensions/release-ssh-compose/provider.yaml` (remove `infisical_project_id`, `infisical_domain`; keep `source`, `infisical_app_path`, `upgrade_source`; header comment)
- Modify: `internal/releaseconfig/moved.go` (or `deployconfig` refusal, whichever loads the global `release.yaml` for deploy and upgrade-check — follow the existing `moved.go` pattern)
- Modify: `internal/deployconfig/deployconfig.go` — refuse `infisical_app_path` on a target whose `source` is not `infisical`
- Test: `internal/releaseconfig/moved_test.go`, `internal/deployconfig/deployconfig_test.go:85-190`, `internal/workflowconfig/scope_test.go:24-94`

- [ ] **Step 1:** `TestLoadRefusesMovedInfisicalUserKeys`: global file with `deploy.providers.ssh-compose.infisical_project_id: p` → error exactly naming `deploy.providers.ssh-compose.infisical_project_id moved to deploy.providers.infisical.project_id: run nerv-release migrate --user`. Same for `infisical_domain`.
- [ ] **Step 2:** `TestTargetRefusesDeadInfisicalAppPath`: target `source: config`, `infisical_app_path: /api` → error `config.infisical_app_path is only read by source infisical`.
- [ ] **Step 3:** Update `scope_test.go` personal-key expectations: `deploy.providers.infisical.project_id`, `deploy.providers.infisical.domain` present; old ssh-compose ones absent.
- [ ] **Step 4:** Run → FAIL. **Step 5:** Implement. **Step 6:** `go test ./...` → PASS.
- [ ] **Step 7:** Commit `feat(deploy)!: move the Infisical user keys to the infisical provider` with a `BREAKING CHANGE:` footer naming the migrate command.

### Task 6: migration of the old user keys

**Files:**
- Modify: `internal/legacymigrate/migrate.go` (`Compute`: with `o.User`, a new step `moveInfisicalUserKeys(p *Plan, doc *config.Document) bool`), `internal/legacymigrate/deploy.go:44-46,104-121` (4.x mapping retargeted: `pipeline.deploy.infisical.project_id`/`domain` → `deploy.providers.infisical.*` in the user doc; `app_path` → target `infisical_app_path` unchanged)
- Test: `cmd/nerv-release/migrate_deploy_test.go`, new `cmd/nerv-release/migrate_infisical_test.go`, `testdata/migrate/legacy-full`

- [ ] **Step 1:** `TestMigrateUserMovesInfisicalKeys`: global file with `ssh-compose.infisical_project_id: p1`, `infisical_domain: https://i.example` → after `migrate --user`: `deploy.providers.infisical.project_id: p1`, `.domain: https://i.example`, old keys absent, backup `bak-migrate-*` exists, stdout lists both moves.
- [ ] **Step 2:** `TestMigrateUserInfisicalIdempotent`: second run → stdout `nothing to migrate`, file byte-identical.
- [ ] **Step 3:** `TestMigrateUserInfisicalKeepsExistingNewKey`: both old `p-old` and new `p-new` set → new stays `p-new`, old removed, note `kept deploy.providers.infisical.project_id (p-new); removed the old key`.
- [ ] **Step 4:** `TestMigrateDryRunInfisical`: `--dry-run` → file untouched, plan printed.
- [ ] **Step 5:** Update the 4.x legacy-full expectations for the new user paths.
- [ ] **Step 6:** Run → FAIL. **Step 7:** Implement. **Step 8:** `go test ./internal/legacymigrate/ ./cmd/nerv-release/` → PASS.
- [ ] **Step 9:** Commit `feat(migrate): move the old Infisical keys to the infisical provider`.

### Task 7: install offers the optional provider

**Files:**
- Modify: `internal/install/install.go` (`Deps.OptionalProviders []string` — names whose manifest has `optional: true`; `Deps.Activate []string`, `Deps.Deactivate []string`; the fresh-machine bundle and the auto-enable list skip optional providers unless in `Activate`; an optional provider already enabled is carried over unless in `Deactivate`, which disables it; `Result.ActivatedOptional []string`)
- Modify: `cmd/nerv-release/install.go` (flags `--with-provider <name>` / `--without-provider <name>`, repeatable; on a terminal, for each optional provider not enabled and not named by a flag: prompt `Activate the Infisical source provider? [y/N]`; without a terminal: not activated, hint `nerv-release install --with-provider infisical`; auto-activate with note `Infisical is in use in your release.yaml: activating the infisical provider.` when the global file has `deploy.providers.infisical.*`, old `ssh-compose.infisical_*` or `upgrade_source: infisical`; after install, when old keys are found: `Old Infisical keys found in <path>. Migrate them now? [Y/n]` → runs the Task 6 migration)
- Modify: `cmd/nerv-release/upgrade.go` only if it bypasses `runInstall`'s flag parsing (it re-runs install: forward `--with-provider`/`--without-provider`)
- Helper: `optionalProviders(fsys fs.FS) ([]string, error)` reading `optional` via `provider.DecodeField`
- Test: `internal/install/install_test.go`, `cmd/nerv-release/install_test.go`

- [ ] **Step 1:** `TestInstallFreshMachineSkipsOptional` (fresh settings → every provider enabled except `release-infisical`), `TestInstallActivateOptional` (`Activate: ["release-infisical"]` → enabled, in `ActivatedOptional`), `TestInstallCarriesOverEnabledOptional`, `TestInstallDeactivateOptional`.
- [ ] **Step 2:** `cmd` tests: terminal answer `n`/empty → not enabled; `y` → enabled; `--without-provider infisical` → no prompt text in stdout; non-terminal → hint printed; global file with `upgrade_source: infisical` → activated without prompt and note printed; old keys present + answer `Y` → keys migrated.
- [ ] **Step 3:** Run → FAIL. **Step 4:** Implement. **Step 5:** `go test ./internal/install/ ./cmd/nerv-release/` → PASS.
- [ ] **Step 6:** Commit `feat(install): offer the optional Infisical source provider`.

### Task 8: configure asks the source when a source provider is active

**Files:**
- Modify: `internal/configure/configure.go` (`Deps.ActiveProviders func() []string` from settings.json `enabledPlugins` `*@nerv-release`; `Providers` result filtered: optional providers listed only when active), `internal/configure/wizard.go` (when `release-infisical` is active: question `Deploy data source for upgrade-check (config, infisical) [<current or config>]:` writing `deploy.providers.ssh-compose.upgrade_source`; the infisical keys prompted only when the answer is `infisical`)
- Modify: `cmd/nerv-release/configure.go` (wire `ActiveProviders`)
- Test: `internal/configure/configure_test.go:175` and wizard tests

- [ ] **Step 1:** `TestWizardNoSourceQuestionWhenInactive` (answers count unchanged, output has no `Deploy data source`), `TestWizardAsksSourceWhenActive` (answers `infisical`, `p1`, empty domain, `y` → file has `upgrade_source: infisical`, `deploy.providers.infisical.project_id: p1`), `TestWizardSkipsInfisicalKeysOnConfig` (answer `config` → no `project_id` prompt), `TestSetInfisicalKey` (`--set infisical.project_id=p1` writes `deploy.providers.infisical.project_id`).
- [ ] **Step 2:** Run → FAIL. **Step 3:** Implement. **Step 4:** `go test ./internal/configure/ ./cmd/nerv-release/` → PASS.
- [ ] **Step 5:** Commit `feat(configure): ask the deploy data source when Infisical is active`.

### Task 9: command prose and docs

**Files:**
- Modify: `plugin/release/commands/deploy-setup.md` (per ssh-compose target: ask the source — `config` (default), `env`, and `infisical` only when `infisical@nerv-release` is enabled; ask `infisical_app_path` only for infisical; if the repo is not initialized, offer `nerv-release init` first), `plugin/release/commands/upgrade-check.md`, `plugin/release/commands/ship.md`, `plugin/release/skills/deploy/SKILL.md:82`, `plugin/extensions/release-ssh-compose/README.md`, `plugin/extensions/release-infisical/README.md`, `docs/release-commands.md`, `README.md`, `CHANGELOG.md`
- Test: `release_deploy_plugins_prose_test.go:157-199`, `release_plugins_no_nerv_mentions_test.go`

- [ ] **Step 1:** Prose tests: `deploy-setup.md` contains `infisical@nerv-release` and `infisical_app_path`; ssh-compose README no longer contains `infisical_project_id`; release-infisical README contains `--expand=true` and `nerv-release install --with-provider infisical`.
- [ ] **Step 2:** Run → FAIL. **Step 3:** Edit prose. **Step 4:** Full gate: `gofmt -l .` (empty), `go vet ./...`, `go build ./...`, `go test ./...` → all PASS.
- [ ] **Step 5:** Commit `docs(release): document the Infisical source provider`.
