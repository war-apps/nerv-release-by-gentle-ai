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
| T1 kit v0.2.0, rules, layered paths, merged Config | S1, S2, S4 | inline | pending | |
| T2 `config show` | S3 | inline | pending | |
| T3 run-time readers through the layers | S1, S2 | inline | pending | |
| T4 `configure --scope`, `--cwd`, wizard | S4 | inline | pending | |
| T5 prose and docs | S5 | inline | pending | |
| T6 gate, manual check, record | S1-S5 | inline | pending | |

Route evidence: no Writer trigger (tasks depend on each other; one session), so inline.

## Log

- L1 (2026-12-15): "continua" — after nerv-task step 3 (PR #25), continue with step 4, nerv-release.
- L2 (2026-12-15): mapped by a read-only explorer: no layering today; loaders read the repository file only; personal provider keys from global only and refused in the repository; inventory global-only; manifests already declare scope: user|repo.
