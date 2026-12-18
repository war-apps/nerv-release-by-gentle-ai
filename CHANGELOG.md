# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [3.2.0] - 2026-12-18

### Changed

- `nerv-release upgrade-check` with source `infisical` walks production,
  staging, development, prod and dev when `upgrade_environments` is not
  set (3.1.0 walked production only), and orders the report in that
  order. An environment the Infisical project lacks is listed as skipped.

## [3.1.0] - 2026-12-17

### Changed

- `nerv-release upgrade-check` with source `infisical` walks only the
  `production` environment when `upgrade_environments` is not set
  (before: development, staging, production-blue and production-green).
  `upgrade_environments` or `--env` still choose other environments.

## [3.0.1] - 2026-12-17

### Fixed

- nerv-kit 0.3.1: a command cancelled by its deadline returns within
  500ms even when a process it started still holds its output open, and
  `nerv-release migrate --user` refuses a `defaults:` that is a scalar or
  a list instead of deleting it.
- `nerv-release migrate --user` converts what the `defaults:` fold brings
  up to the top level in the same run: an old
  `defaults.deploy.providers.ssh-compose.infisical_project_id` (or
  `infisical_domain`) ends as `deploy.providers.infisical.project_id`
  instead of staying under its old name, which deploy refuses.
- `nerv-release migrate` plans the personal-key and fold steps again on
  what the conversion wrote, and a step that fails names the steps
  already written (`...; already written: the conversion of the legacy
  sections`); a closed input says what it left undone instead of
  "nothing written".

### Security

- `nerv-release migrate` prints the conversion's notes and warnings
  quoted when they hold control characters: they carry the repository's
  own strings (a registry host, environment names), which could reach the
  terminal with a raw escape sequence.

## [3.0.0] - 2026-12-16

### Breaking changes

- The Infisical keys moved from `ssh-compose` to the new `infisical`
  provider: `deploy.providers.ssh-compose.infisical_project_id` and
  `infisical_domain` are now `deploy.providers.infisical.project_id` and
  `domain`, personal keys. A global `release.yaml` still holding the old
  keys is refused with the migrate command (`nerv-release migrate
  --user`); a repository setting them is refused as a moved personal key,
  and `infisical_app_path` on a target whose source is not `infisical` is
  refused as dead configuration.

### Added

- The optional `release-infisical` source provider reads the Infisical
  layout (`source: infisical` targets and `upgrade_source: infisical`).
  `nerv-release install` asks for it on a terminal (`Activate the
  Infisical source provider? [y/N]`), sets it with `--with-provider
  infisical` / `--without-provider infisical`, and activates it without
  asking when the global `release.yaml` already uses Infisical.
  `upgrade-check` and the deploy read Infisical through it.

- Configuration scopes: `release.yaml` resolves key by key from the local
  `.ai-workflow/release.local.yaml` (one user's own, ignored by git
  through `.ai-workflow/*.local.yaml*`), the repository's
  `.ai-workflow/release.yaml` and the global `release.yaml`, the base of
  every initialized repository.
- `nerv-release config show [--json] [--cwd <dir>]` prints the resolved
  configuration: values, each key's source and the warnings, secrets
  redacted.
- `nerv-release configure --scope global|repo|local` and `--cwd <dir>`
  save a key to one file; on a terminal in an initialized repository the
  wizard asks where to save.
- `nerv-release migrate` moves the personal keys out of an initialized
  repository's `release.yaml` (copying each to `release.local.yaml` only
  on a yes at a terminal); `--user` also folds the global `defaults:`
  block into the top level; `--json` reports whether anything is pending.
- `nerv-release migrate --skip-personal` leaves the repository's personal
  keys where they are; nerv migrate passes it when it hands its old
  release and deploy sections over, then offers the personal keys on a
  terminal.

### Changed

- `nerv-release install` offers `nerv-release migrate --user` whenever the
  global `release.yaml` needs it (legacy keys or a `defaults:` block), not
  only for the old Infisical keys, and the offer now defaults to no
  (`Migrate <path> now? [y/N]`). `nerv-release upgrade` makes the same
  offer after upgrading, and a global file the offer cannot read is a
  warning, never a failed install.
- A personal key (`scope: user` provider keys, `deploy.servers`,
  `deploy.instances`) set in the repository file is now ignored with a
  warning instead of refusing the configuration; it is read from the
  local and global files only.
- `nerv-release configure --set` accepts `scope: repo` keys for the
  global file and the repository file too.
- A dry run's build is reused only when every layer of the configuration
  is unchanged.

### Fixed

- Infisical secrets are read with `--expand=true`: a secret holding a
  `${...}` reference is returned expanded, not raw.
- `nerv-release deploy` refuses a `source: infisical` target without a
  project id before anything is written, not in the deploy step after
  the release was pushed.

## [2.1.0] - 2026-12-04

### Added

- `nerv-release build` reuses the dry run's build instead of running the
  pipeline again. A dry run keeps its build under
  `.nerv/candidates/<project>/<version>/` (never among the artifacts), and
  the real `build --yes` promotes it to `.nerv/artifacts/` when the origin
  commit, version, tag, channel, branch and `release.yaml` are the same, it
  is less than 24h old and it still verifies; otherwise it says why and
  builds as before. The summary marks it `reused` (`"reused": true` in
  `--json`).
- `nerv-release build --rebuild` (and `/release:build --rebuild`) always runs
  the pipeline. A project with `prepare` hooks, or with a stage command whose
  `run` or `env` mentions `NERV_RELEASE_DRY_RUN`, always builds again.

## [2.0.0] - 2026-12-04

### Breaking changes

- `release-ssh-compose`'s `source` now defaults to `config`: the target's
  instance (`environment` and the new `app` key) is read from
  `deploy.instances` and its server from `deploy.servers` of your global
  `release.yaml`. A target that relied on the previous default must set
  `source: env`; `source: infisical` is unchanged.
- `ssh-compose.infisical_project_id` is now a personal key: a repository
  `release.yaml` that sets it is refused. Move it with
  `nerv-release configure --set ssh-compose.infisical_project_id=<id>`.

### Added

- `nerv-release upgrade-check` reports, read-only, the version each
  instance's container runs against its target (a semver
  `DOCKER_IMAGE_VERSION`, or a rolling tag resolved through the image's
  version label or the GitHub releases). `plan <env>/<app>` shows the exact
  update command and `apply <env>/<app> --yes` runs it with the
  `release-ssh-compose` core and verifies it. It reads the global
  inventory by default, or Infisical with `--source infisical`
  (`upgrade_source`, `upgrade_environments`).
- `/release:upgrade-check` drives it: the report, a choice of instances,
  then each instance's plan and an explicit yes before it is updated, one
  at a time, stopping at the first failure.
- `/release:ship` names every server update of its ssh-compose targets
  (environment, app, server, exact command) before the deploy's yes.
- Source `config`: servers and instances live in the global
  `release.yaml`; a server's SSH password is read from the environment
  variable its `password_env` names, never from the file.
- With `source: infisical`, an application folder's `DOCKER_DEPLOY_HOST`
  points at its server's keys in `/_servers/<alias>/`; `PENDIENTE` counts
  as missing.
- On Windows, `ssh_auth: password` runs through PuTTY's plink
  (`plink_path`), with the host key pinned from `ssh_known_hosts`.
- With the personal opt-in `allow_local`, a server that is this machine
  runs its commands locally with `bash`, with a minimal environment.
- `nerv-release install` asks whether to change the configuration when the
  installed plugin is already this version.

### Security

- A repository can set none of the new personal keys (`plink_path`,
  `allow_local`, `upgrade_source`, `upgrade_environments`) nor
  `deploy.servers` or `deploy.instances`; a `password` key is refused.

## [1.1.0] - 2026-11-25

### Added

- `nerv-release migrate [--cwd <dir>] [--user] [--dry-run]` converts the
  release and deploy configuration of nerv 4.2.0 to 5.x that `nerv migrate`
  (7.1 and later) moves into `release.yaml` as it was: the 5.0.0-alpha.1
  `ship:` section and moved engine keys, a 4.2.0 `release:` (its presets
  become `build: bash` stages, its semantic-release configuration is
  imported), a 4.2.0 `pipeline:` (one `release-ssh-compose` target per
  environment, `host: github` when origin is GitHub), deploy targets named
  `bash` (now `script`) and project providers `deploy-<name>` (now
  `release-<name>`), with the results nerv 6.6 produced. It never
  overwrites a key, backs every repository file up under the git-ignored
  `.nerv/backups/release-migrate-<time>/`, and a second run changes
  nothing.

### Security

- The personal ssh-compose keys of a converted `pipeline:` never reach the
  global `release.yaml`: a repository never sets your personal settings.
  Each is reported with the `nerv-release configure --set` command that
  sets it by hand.

### Changed

- The refusals of an older nerv's section point to `nerv-release migrate`.

## [1.0.2] - 2026-11-24

### Fixed

- `nerv-release build -h` ends with its exit codes; a leftover
  `setup --import` usage block is gone.

### Documentation

- The README covers the requirements per provider, the configuration
  paths per OS, the key flags and the typical build and deploy flow, the
  `/release:*` commands, agents and skills, the providers, an annotated
  `release.yaml`, the build, artifact and deploy flow, uninstalling,
  upgrading, migrating, exit codes and CI use, and the license; technology
  badges added. `docs/release-commands.md` is the configuration reference
  and no longer says deploy is not implemented.

## [1.0.1] - 2026-11-20

### Fixed

- The tests no longer read or write the developer's real user config:
  a test that faked only the home directory still reached
  `%AppData%\ai-workflow\release.yaml` on Windows (and
  `$XDG_CONFIG_HOME` elsewhere) through nerv-kit's user config
  directory, so `go test` left a test value in the real file. Every test
  binary that can reach that directory now points it at a temporary one.

## [1.0.0] - 2026-11-20

First release: nerv's release extension as an independent tool of the
NERV ecosystem. It installs with `scripts/install.sh` or
`scripts/install.ps1` and works without nerv, Windows included; on a
machine with nerv's own `release@nerv` plugin or its providers,
`nerv-release install` disables them after a successful install so
`/release:*` is not duplicated.

### Added

- `nerv-release version next`, `build`, `deploy` and `setup --import`:
  the version engine (conventional commits, channels per branch), builds
  that package what origin has into a local artifact without writing to
  git, and deploys that make the release commit, the tag, the git host
  release, the image publish and the targets.
- `nerv-release install`, `upgrade`, `configure`, `init` and `version`.
- The `nerv-release` plugin marketplace: the `release` plugin
  (`/release:*` commands and the `release` skill) and its six providers
  (`release-conventional-commits`, `release-bash`,
  `release-docker-compose`, `release-github`, `release-script`,
  `release-ssh-compose`).
- Generic `version_files`: an entry is a path, its format inferred from
  the file name (`package.json`, `package-lock.json`, `composer.json`,
  `Cargo.toml`, `pyproject.toml`, `Chart.yaml`, `pubspec.yaml`, `pom.xml`,
  `gradle.properties`, `VERSION`, `VERSION.txt`, MSBuild project files), or
  a mapping `{path, key | keys, pattern, format, style}` for the msbuild,
  json, toml, yaml, xml, properties, text and regex formats; `style: pep440`
  for Python versions; `{command, files}` runs a command and captures the
  files it changes. Edits replace only the old value's bytes. Entries are
  validated when the section loads; backslashes, absolute paths, `..`,
  symlinks and junctions are refused.
- `nerv-release setup --import` adds `@semantic-release/npm`'s
  `package.json` (and an existing `package-lock.json`) and the
  `@semantic-release/git` assets in a known format to the only project's
  `version_files`, or names them in a warning when there is no project or
  several; `/release:setup` detects version files and proposes them.
