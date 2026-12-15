# Configuration scopes for nerv-release

Objective: release.yaml resolves from global, repository and local layers key by key (step 4 of the configuration-scopes project). Branch: feature/config-scopes (off develop). Delivery: single PR. Runner: `go test ./...`. Plan: docs/superpowers/plans/2026-12-15-config-scopes-release.md.

## Specs

- S1 Three layers, highest first: local `.ai-workflow/release.local.yaml`, repository `.ai-workflow/release.yaml`, global `<UserConfigDir>/ai-workflow/release.yaml`; mappings merge key by key, scalars and lists replace whole. The global file is the base of every initialized repository only ("vamos por la segunda").
- S2 Personal keys (scope: user provider keys at `<section>.providers.<p>.<k>` and in `deploy.targets[].config`, plus the `deploy.servers` / `deploy.instances` inventory) are read from local and global only; one in the repository is ignored with a warning (the old refusal becomes this warning, per the design).
- S3 `nerv-release config show [--json] [--cwd <dir>]` prints values, sources and warnings, secrets redacted.
- S4 `configure --set ... --scope global|repo|local` and `--cwd`; the terminal wizard asks where to save; the local file is kept out of git (`.ai-workflow/*.local.yaml*`), and a tracked, symlinked or unverifiable local file is refused.
- S5 Prose and docs read `config show --json` and offer the save scope.

## Tasks

| Task | Specs | Route | Status | Commit |
|---|---|---|---|---|
| T1 kit v0.2.0, rules, layered paths, merged Config | S1, S2, S4 | inline | done | 4262423 |
| T2 `config show` | S3 | inline | done | 053f540 |
| T3 run-time readers through the layers | S1, S2 | inline | done | c9f7827 |
| T4 `configure --scope`, `--cwd`, wizard | S4 | inline | done | 3e11bc2 |
| T5 prose and docs | S5 | inline | done | d5064d3 |
| T6 gate, manual check, record | S1-S5 | inline | done | this commit |

Route evidence: no Writer trigger (tasks depend on each other; one session), so inline.

## Log

- L1 (2026-12-15): "continua" — after nerv-task step 3 (PR #25), continue with step 4, nerv-release.
- L2 (2026-12-15): mapped by a read-only explorer: no layering today; loaders read the repository file only; personal provider keys from global only and refused in the repository; inventory global-only; manifests already declare scope: user|repo.
- L3 (2026-12-15): T1-T5 done inline (commits 4262423, 053f540, c9f7827, 3e11bc2, d5064d3). Rulings: releaseconfig parses the repository file alone first (tolerant per-block parse, line numbers and anchor errors kept), then merges the layers, falling back to the repository section with a warning when the repository file is not strict YAML; deployconfig takes the kit's strict parse; deploy resolves the layers once (moved keys refused first, naming migrate); target providers run in the deploy workspace, so deployrun passes NERV_RELEASE_REPO_ROOT and the compose op reads the inventory layers from it; the build reuse digest covers every layer; configure --set accepts scope: repo keys for global and repo, personal keys for global and local only; the wizard edits the target file's own values.
- L4 (2026-12-15): finding, pre-existing and not fixed: defaultOptions sets no Getenv, so the compose op reads no environment variable in production (password_env, NERV_DEPLOY_*).
- L4b (2026-12-15): security finding fixed in 9465b0b: outside git LoadForRoot read a local release.local.yaml nothing could vouch for (an unpacked archive could ship one); it now never reads the local layer outside git (TestLoadForRoot_OutsideGitIgnoresTheLocalFile RED to GREEN).
- L5 (2026-12-15): T6 gate on 9465b0b: gofmt clean, go vet clean, go test ./... green (log D:\projectsSync\.assets\temp\nerv-release-by-gentle-ai\2026-12-15\t6-gate.log). Manual check with the built binary in an isolated home (D:\projectsSync\.assets\temp\nerv-release-by-gentle-ai\2026-12-15\scopes): config show merges global tag_format with the repository projects and warns about a repository ssh_key_file; configure --scope local writes release.local.yaml and adds .ai-workflow/*.local.yaml* to .gitignore; --scope repo with a personal key exits 2; version next tags rel-1.0.0 from the global base. The real global release.yaml was not touched (sha256 0b0a95fa91a8..., last written 08:52 before the session's tests).
- L6 (2026-12-15): final whole-branch review on opus: no critical, 4 important fixed in 9cb5211, each RED to GREEN: (I1) a section is configured only when the repository file declares it, so a global deploy: or release: no longer configures a repository (TestLoad_GlobalPersonalKeysDoNotConfigureDeploy, TestLoad_GlobalKeysDoNotConfigureRelease); (I2) the Infisical source reads the repository NERV_RELEASE_REPO_ROOT names (TestInfisicalUserConfig_ReadsTheNamedRepository); (I3) deploy.providers holds personal keys only: configure refuses a deploy provider's scope: repo key and Load refuses one (TestConfigureScope_RefusesATargetRepoKey, TestLoad_RefusesARepoKeyUnderDeployProviders); (I4) configure resolves the repository layers only for --scope repo|local or the terminal wizard (TestConfigureScope_PrintAndGlobalSetIgnoreTheRepository). Gate green (log D:\projectsSync\.assets\temp\nerv-release-by-gentle-ai\2026-12-15\final-fix-gate.log).
- L7 (2026-12-15): deferred minors: writeScoped checks after reading; moved-key refusal names local/global for a repository key; upgrade-check prints no layer warnings; inventory error names the global file; NERV_RELEASE_REPO_ROOT has two meanings; migrate validation merges the real global; a broken global in an uninitialized repo gives a YAML error; Load drops warnings in version next. Next: push and PR only on the user's yes.
