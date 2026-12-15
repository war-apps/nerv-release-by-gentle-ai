# Infisical as an installable deploy-data source provider

Date: 2026-12-14 · Repository: nerv-release · Status: draft for approval

## Intent

Infisical is today hard-wired inside the `ssh-compose` deploy target
(`source: infisical` plus the `infisical_*` keys) and inside
`upgrade-check`. Walter wants it separated into its own provider so that:

- it is installed (activated) only when wanted, offered when nerv or
  nerv-release is installed or upgraded;
- when it is active, the configuration flows (nerv-release configure,
  repository init / deploy-setup) ask which source a phase uses: the
  default one or Infisical (or any other source provider added later);
- the CLI reads secrets with `--expand=true`;
- old configuration (the `infisical_*` keys of `ssh-compose`) is migrated
  to the new provider and removed afterwards.

nerv-release is the only consumer today, so the provider lives in
nerv-release (approach A, chosen by Walter).

## Goals

- G1. New provider folder `plugin/extensions/release-infisical`
  (`name: infisical`, `extension: release`, `slot: source`).
- G2. New `source` slot in `plugin/release/extension.yaml`
  (`cardinality: one`, built-in default `config`) and in the deploy
  contract (`internal/deployprovider/contract.go`), with one operation
  `read` (deploy data for an environment and an application path) and
  one `list-apps` (application folders of an environment, for
  upgrade-check). ssh-compose and upgrade-check call a source provider
  as a subprocess with the common `provider.Request`/`provider.Response`
  JSON envelope (`nerv-release provider release-infisical read`), so a
  future source provider plugs in without touching them; `config` and
  `env` stay in-process. The nerv core does not parse slots (verified:
  no slot/cardinality handling in nerv-gentle-ai), so the new slot is
  safe with an unchanged core.
- G3. The built-in sources `config` and `env` stay native and are the
  default; they are not providers and need no activation.
- G4. Infisical code moves out of `internal/deploy/source.go` and
  `internal/upgradecheck` into the provider's native implementation
  (`nerv-release provider release-infisical <op>`), dispatched through
  the existing `nativeProviders` table.
- G5. `infisical export` runs with `--expand=true`
  (`internal/deploy/source.go:119` today has `--expand=false`).
- G6. Activation = the plugin `infisical@nerv-release` enabled in Claude
  Code settings. Activation gates only the configuration flows: the
  Infisical choice is offered by configure / deploy-setup / init only
  when the provider is active. Run time (`deploy`, `upgrade-check`, also
  from CI without Claude Code) does NOT check the plugin: a configured
  `source: infisical` runs whenever the `infisical` CLI is present
  (existing preflight `requires`). This keeps CI working and makes an
  upgrade unable to break an existing deploy.
- G7. Install and upgrade offer the provider instead of bundling it:
  `Activate the Infisical source provider? [y/N]` on a terminal; a flag
  pair `--with-provider infisical` / `--without-provider infisical` for
  non-interactive runs; carried over when already enabled; auto-activated
  (with a printed note) when the global `release.yaml` already holds
  Infisical keys or `upgrade_source: infisical`. Mechanism: the provider
  manifest carries `optional: true` (declared under `provider_fields`
  in `extension.yaml`); optional providers are materialized in the
  marketplace but excluded from the bundled fresh-machine set and from
  the auto-enable list. `upgrade` already re-runs `install`, so both
  share the code path. nerv's `offerEcosystemTools` runs
  `nerv-release install` interactively on a terminal, so the prompt
  surfaces there; no flag forwarding from nerv is added.
- G8. Configure asks the source only when at least one source provider
  is active: `Deploy data source for upgrade-check: config (default) /
  env / infisical`; the Infisical user keys (`project_id`, `domain`) are
  prompted only if Infisical is chosen.
- G9. Repository setup (`/release:deploy-setup` prose and the
  `nerv-release init` seed) asks, per ssh-compose target, the source with
  the same rule, and the repo key `infisical_app_path` when Infisical is
  chosen.
- G10. Migration (`nerv-release migrate`, user and repo): moves the old
  keys to the new layout and deletes them, with the existing backup and
  idempotency guarantees. Install/upgrade offer to run it when old keys
  are detected (`Old Infisical keys found. Migrate them now? [Y/n]`).
- G11. Old keys left in a file after the upgrade are refused at load
  (the `releaseconfig/moved.go` pattern) with the exact migrate command.

## Non-goals

- No generic "configuration store" in Infisical: only deploy data.
- No change to nerv-task, nerv-kit or the nerv core repository in this
  project (nerv's `offerEcosystemTools` already delegates to
  `nerv-release install`, so the offer surfaces from there).
- No global-vs-repo scope chooser and no general cleanup of other old
  configuration: that is project 2 (items 5 and 6 of the original
  request), brainstormed separately.
- No other source providers now (Vault, etc.); the slot only makes them
  possible.

## Anti-goals

- An upgrade that silently breaks a working `source: infisical` deploy.
- Bundling Infisical on machines that never asked for it.
- Leaving both the old and the new keys accepted side by side.

## Constraints

- KISS/YAGNI: one slot, two operations, no plugin loader beyond the
  existing manifest machinery.
- Existing personal-key rules hold: `project_id` and `domain` are
  `scope: user` (global file only, refused in a repo file); `app_path`
  is `scope: repo`.
- Tests mock processes (`proc` / `runnertest`); no real Infisical.
- CI: `gofmt -l`, `go vet ./...`, `go build`, `go test ./...`, Linux and
  Windows. Prose tests pin provider lists (`embed_test.go`,
  `release_deploy_plugins_prose_test.go`) and must be updated.
- Gitflow: work on `feature/infisical-source-provider` off `develop`.

## Approaches considered

- **A. Source provider inside nerv-release (chosen).** Follows the
  existing provider pattern, one repository, smallest change. Trade-off:
  if nerv-task ever needs Infisical it must be lifted to nerv-kit.
- B. Separate ecosystem tool `nerv-infisical` in nerv's catalogue.
  Rejected: a repository, installer and CLI contract for one consumer.
- C. Contract and implementation in nerv-kit. Rejected: prepares a
  consumer nobody asked for and does not give an activatable install.

## Configuration layout (new)

Global `release.yaml` (personal):

```yaml
deploy:
  providers:
    infisical:
      project_id: <id>
      domain: https://infisical.example   # optional, empty = CLI session
    ssh-compose:
      upgrade_source: infisical          # config | env | infisical
```

Repository `release.yaml`, per ssh-compose target:

```yaml
deploy:
  targets:
    - provider: ssh-compose
      config:
        source: infisical                # config (default) | env | infisical
        infisical_app_path: /my-app      # name unchanged; read by the infisical provider
```

The repository key keeps its name, so repository files need no
migration; `infisical_app_path` on a target whose source is not
`infisical` is refused at load (it would be dead config).

`workflowconfig.SectionOf` maps slot `source` to `deploy`.

Old → new (migration):

| Old key | New key |
|---|---|
| user `deploy.providers.ssh-compose.infisical_project_id` | `deploy.providers.infisical.project_id` |
| user `deploy.providers.ssh-compose.infisical_domain` | `deploy.providers.infisical.domain` |
| repo `infisical_app_path`, `source: infisical`, `upgrade_source: infisical` | unchanged |

Only the global file is migrated (`nerv-release migrate --user`), so
"one repo or many" does not arise. `legacymigrate/deploy.go:44-46` (4.x
`pipeline.deploy.infisical.*`) is retargeted to the new user keys and
writes them regardless of activation (run time does not gate).

`--expand=true` is a behaviour change: a secret holding a `${...}`
reference was returned raw and is now expanded. It is requested; the
CHANGELOG entry calls it out.

## Decided with Walter

- Approach A; the provider belongs to nerv-release, installed by nerv
  (through nerv-release install) or by nerv-release itself.
- The source is chosen only in configuration flows (configure, extension
  configure, repository init), never per run.
- `--expand=true`.
- Old configuration is removed once migrated.

## Calls made by Claude (check these)

- Activation is the Claude plugin enablement and gates only the
  configuration flows, never run time (G6).
- Source providers run as subprocesses through the provider envelope
  (G2), not as in-process Go calls.
- `optional: true` manifest field to keep Infisical out of the bundle.
- Auto-activation on upgrade when the global file already uses
  Infisical (G7), instead of refusing.
- User key renames `infisical_project_id` → `infisical.project_id`,
  `infisical_domain` → `infisical.domain`; the repo key keeps its name.
- `upgrade_source` stays on ssh-compose (it is the upgrade-check setting,
  not the provider's).
- Leftover old keys are refused at load rather than silently accepted.

## Left to the builder

- Request/response JSON shape of `read` and `list-apps`.
- Exact wording of prompts and refusal messages (English, matching the
  existing CLI voice).
- Splitting into work-unit commits and the order of the test changes.
