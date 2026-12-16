# Release configuration reference

This page documents the configuration (`<repo>/.ai-workflow/release.yaml`)
behind `nerv-release version next`, `nerv-release build`,
`nerv-release deploy`, `nerv-release setup --import` and
`nerv-release migrate`: the `release:`
section (version engine, build providers, projects, version files, stage
environment) and the `deploy:` section (git host, targets, git).

The configuration resolves key by key from three files, highest first:
the local `.ai-workflow/release.local.yaml` (one user's own; git ignores
`.ai-workflow/*.local.yaml*`), the repository's `.ai-workflow/release.yaml`
and the user's global `release.yaml`, the base of every initialized
repository. Personal keys (`scope: user` provider keys, inside
`deploy.targets[].config` too, and `deploy.servers` / `deploy.instances`)
come from the local and global files only; one the repository sets is
ignored with a warning. `nerv-release config show --json` prints the
merged values, each key's source and the warnings; `nerv-release configure
--set <provider>.<key>=<value> --scope global|repo|local` saves one key.

The version engine is native: it gives the version, the tag, the release
notes and the CHANGELOG section that semantic-release with the
`conventionalcommits` preset gives, without semantic-release, node or npm.

A repository without a `release:` section is one project with the
default branches. A monorepo declares one project per releasable unit:

```yaml
release:
  version: conventional-commits
  projects:
    - name: api
      path: src/api
      build: bash
```

The `release:` section has two provider slots: the **version engine**
(`release.version`, by default `conventional-commits`, the native
engine) and the **build** (`release.build` for every project, overridden
by `release.projects[].build`: `bash` or `docker-compose`). A provider's
keys live under `release.providers.<provider>`, and a project overrides a
build provider's keys under `release.projects[].providers.<provider>`.
A dependency's bump defaults to `patch`; a stage command without a shell
defaults to `bash`. Unknown keys are refused, with a path-qualified
message per problem.

The full key-by-key shape (branches, release rules, tag format,
changelog, stages, hooks, coverage, images) is the `release` skill's
[configuration section](../plugin/release/skills/release/SKILL.md#2-configuration);
each provider's keys are in its README under
[plugin/extensions/](../plugin/extensions/).

## Version files

`release.projects[].version_files` lists the files `nerv-release build`
writes the new version into, in the release clone, in order, before the
first stage. Each file's new content is captured once into the
artifact's `release-files/`, for deploy's release commit. Paths are
relative to the repository root, with forward slashes.

An entry is a path, whose format is inferred from the file name, or a
mapping `{path, key | keys, pattern, format, style}`:

```yaml
release:
  projects:
    - name: api
      path: .
      build: bash
      version_files:
        - src/Api/Api.csproj                      # msbuild
        - package.json                            # json: version
        - package-lock.json                       # json: version, packages[""].version
        - { path: deploy/values.yaml, format: yaml, key: image.tag }
        - { path: src/app/__init__.py, format: regex, pattern: '__version__ = "(?P<version>[^"]+)"', style: pep440 }
        - command: npm version {version} --no-git-tag-version --allow-same-version
          files: [package.json, package-lock.json]
```

| Format | Inferred for | Default keys |
|---|---|---|
| `msbuild` | `*.csproj`, `*.fsproj`, `*.vbproj`, `*.props`, `*.targets` | `<Version>`, inserted when missing; `<PackageReleaseNotes>` gets the release link when origin has a public address |
| `json` | `package.json`, `composer.json` / `package-lock.json` | `version` / `version` and `packages[""].version` |
| `toml` | `Cargo.toml` / `pyproject.toml` | `package.version` / the first of `project.version`, `tool.poetry.version` the file has |
| `yaml` | `Chart.yaml` / `pubspec.yaml` | `version` and `appVersion` / `version` |
| `xml` | `pom.xml` | `project/version` |
| `properties` | `gradle.properties` | `version` |
| `text` | `VERSION`, `VERSION.txt` | the whole file, which holds only the version (trailing line breaks kept) |
| `regex` | never inferred | `pattern`, with a named group `(?P<version>...)`: every match's group is replaced |

- **Keys.** `key` is one key and `keys` several (not both). json, toml
  and yaml keys are dotted paths, a segment bracket-quoted when it has a
  dot or is empty (`packages[""].version`, `["a.b"].version`); an xml key
  is a slash path of element names (`project/version`); a properties key
  is the property name (`app.version`). msbuild, text and regex take no
  keys. A file the table does not name needs `format`, plus `keys` for
  json, toml, yaml, xml and properties, or `pattern` for regex.
- **Edits.** Only the old value's bytes are replaced: BOM, line endings,
  comments, indentation and key order stay byte for byte. A missing key,
  or a pattern with no match, fails the build; only msbuild inserts.
- **`style: pep440`** writes the version the Python way: `1.2.0-alpha.3`
  → `1.2.0a3`, `beta.N` → `bN`, `rc.N` → `rcN`; a release is unchanged.
  Any other prerelease identifier, or build metadata, fails the build.
- **`{command, files, style}`** is the escape hatch: the command runs in
  the release clone through `bash`, with `{version}` replaced by the
  version (in `style`) and the variables below, and each of `files` is
  captured after it ran. It takes no `key`, `keys`, `pattern` or `format`.
- **Paths.** Every entry is validated when the section loads: an
  unknown format, keys a format does not take, a pattern without its
  group, a path with a backslash, an absolute path, or one that leaves
  the repository (`..`) is a configuration error. At build time a
  version file, a command's file or the CHANGELOG reached through a
  symlink or a junction, or that is not a regular file, is refused, so a
  committed symlink can never make the release write outside the clone.

`nerv-release setup --import` adds the files semantic-release writes:
`@semantic-release/npm`'s `package.json` (under `pkgRoot`, with
`package-lock.json` when it exists) and each `@semantic-release/git` asset
that is a plain path in a known format, to the only project's
`version_files`; with no project or several it prints them in a warning.
Globs and other assets are warnings too; the changelog asset is the
`changelog` key's. `/release:setup` detects the known files of each
project and proposes them.

## Migrate

`nerv-release migrate [--cwd <dir>] [--user] [--dry-run] [--json] [--skip-personal]` converts the
legacy sections nerv moved into `release.yaml`, as nerv 6.6's `nerv
migrate` converted them in nerv's own file:

| Legacy | Becomes |
|---|---|
| `ship:` (5.0.0-alpha.1) | `release:`, its keys moved as below; refused next to a `release:` section |
| engine keys at the top of `release:`, a project's `build:` mapping | `release.providers.conventional-commits.<key>`; `build: docker-compose` or `bash`, `file`/`test_service`/`shared_host` under the project's `providers.<provider>`, `images`/`version_files`/`coverage` on the project |
| 4.2.0 `release:` (`semantic_release:`, project presets) | each project `build: bash` with the commands its presets ran (its own stages win), `version_files` and `coverage` from the dotnet preset, `images` from the docker preset; `semantic_release:`, the publish stage and hooks dropped; the semantic-release configuration imported into `release.providers.conventional-commits` |
| 4.2.0 `pipeline:` | `deploy:` with one `release-ssh-compose` target per `pipeline.deploy` environment (shared settings in each), and `host: github` when origin is GitHub; an existing `deploy:` is kept |
| `provider: bash` deploy targets | `provider: script` (also in the global file's `deploy:` and `defaults.deploy` with `--user`) |
| `.ai-workflow/providers/deploy-<name>` | `release-<name>`, `extension: release` |

What has no equivalent (npm and NuGet pushes, `pipeline.sync`,
`selection: branches`, ...) is printed under "Check by hand", and the
file gets a `TODO(nerv-release migrate):` comment where it applies. The
personal `release-ssh-compose` keys of a `pipeline:` (`ssh_auth`,
`ssh_key_file`, `ssh_known_hosts`, `ssh_connect_timeout`, `plink_path`,
`allow_local`, and `pipeline.deploy.infisical`'s `project_id` and
`domain`, now the `release-infisical` provider's) are dropped from the repository file and never
written to the global `release.yaml`, with or without `--user`: a cloned
repository must not set a key file, a known_hosts file or an Infisical
domain for every repository of the user. Each one is printed under
"Check by hand" with its value and the command that sets it, to run if
you trust the repository:
`nerv-release configure --set ssh-compose.<key>=<value>` (or
`infisical.<key>=<value>`). `--user`
converts only the global file's own `provider: bash` targets.

The result must load with today's loaders, or nothing is written.
Every replaced repository file is backed up under
`.nerv/backups/release-migrate-<timestamp>/<its repository path>`, never next to
it in the committed `.ai-workflow/` (the `release.yaml` backup can hold
personal keys); `.nerv/` gets a `.gitignore` of `*` when it has none.
The global `release.yaml` is backed up next to it
(`<file>.bak-migrate-<timestamp>`). The backup paths are printed.
After the conversion, in a repository initialized for nerv-release, the
personal keys (`scope: user` provider keys, `deploy.servers`,
`deploy.instances`) leave the repository's `release.yaml`: at a terminal
each one is copied to `.ai-workflow/release.local.yaml` (git-ignored)
only on a yes, otherwise dropped; one inside a `deploy.targets[]` item is
reported with the `nerv-release configure --scope local --set` command
that sets it. With `--user`, the global `release.yaml`'s `defaults:`
block (no longer read) is folded into its top level, asking at a
terminal on each key both set (the top level wins otherwise).
`--dry-run` prints the plan and writes nothing; `--json` prints
`{"pending", "changes", "notes", "warnings"}` and writes nothing;
`--skip-personal` leaves the repository's personal keys where they are
(nerv migrate passes it when it runs nerv-release migrate with no
terminal); a
second run prints `nothing to migrate`. A symlinked `release.yaml`, `.ai-workflow` or
`.nerv` folder is refused. Exit codes: 0
migrated, nothing to migrate or a dry run; 1 refused; 2 usage or
environment error.

## Environment variables

`nerv-release build` runs each stage's and hook's command (and script
file) with the inherited environment, the command's own `env`, and these
`NERV_RELEASE_*` variables (empty when the value does not apply):

| Variable | Meaning |
|---|---|
| `NERV_RELEASE_PROJECT` | Project name. |
| `NERV_RELEASE_PROJECT_PATH` | Project `path`, repository-relative with forward slashes (`.` for the root). |
| `NERV_RELEASE_REPO_ROOT` | Absolute repository root (the release clone). |
| `NERV_RELEASE_STAGE` | The stage or hook key: `test`, `before_test`, `prepare`, ... |
| `NERV_RELEASE_VERSION` | Next version, e.g. `1.2.0-alpha.2`. |
| `NERV_RELEASE_CHANNEL` | Release channel (`alpha`, `rc`, ...); empty for the default channel. |
| `NERV_RELEASE_TAG` | Next tag, e.g. `api-v1.2.0`. |
| `NERV_RELEASE_GIT_HEAD` | The origin commit being built. |
| `NERV_RELEASE_LAST_VERSION` | Last release on the channel; empty when none. |
| `NERV_RELEASE_NOTES_FILE` | File holding the release notes (Markdown). |
| `NERV_RELEASE_BRANCH` | Branch being built. |
| `NERV_RELEASE_DRY_RUN` | `true` under `nerv-release build --dry-run`, else `false`. |
| `NERV_RELEASE_ARTIFACTS_DIR` | Per-project directory for build outputs, outside the repository. |
| `NERV_RELEASE_OUTPUTS_DIR` | `$NERV_RELEASE_ARTIFACTS_DIR/outputs`, emptied before the run: what the package stage writes there becomes the artifact's `outputs/`. |
| `NERV_RELEASE_COVERAGE_DIR` | With `coverage`, the directory the coverage check searches for `*.cobertura.xml` reports (`coverage.dir` in the clone, or `$NERV_RELEASE_ARTIFACTS_DIR/coverage`); not set otherwise. |

## Deploy section

`nerv-release deploy --artifact <dir>` reads the `deploy:` section:

```yaml
deploy:
  host: github                    # git host provider (release-github); empty creates no host release
  publish: true                   # push the artifact's images in the publish step (default)
  targets:                        # optional; deployed in this order
    - name: staging
      provider: ssh-compose       # target provider: ssh-compose or script
      config:
        environment: staging
  git:
    commit_message: "chore(release): ${nextRelease.version} [skip ci]

${nextRelease.notes}"
    remote: origin                # cloned and pushed to (default)
```

`git.commit_message` takes `${nextRelease.version}`, `${nextRelease.gitTag}`,
`${nextRelease.channel}`, `${nextRelease.notes}` and the short forms
`${version}`, `${tag}`, `${channel}`, `${notes}`. A target's provider key
comes from its `config`; when unset, from `deploy.providers.<provider>.<key>`
in the global `release.yaml`; otherwise from the provider's default. A
`scope: user` key (credentials, local paths: `release-ssh-compose`'s
`ssh_auth`, `ssh_key_file`, `ssh_known_hosts`, `ssh_connect_timeout`,
`plink_path`, `allow_local`, `upgrade_source`, `upgrade_environments`;
`release-infisical`'s `project_id` and `domain`) is personal: it belongs in
the global file or the local `release.local.yaml`, set with `nerv-release
configure --scope global|local`, and so do `deploy.servers` and
`deploy.instances`, the data of `release-ssh-compose`'s default
`source: config` (a repository target names its instance with
`environment` and `app`; one that relied on the previous default must
set `source: env`). The full contract is the `deploy` skill's
[configuration section](../plugin/release/skills/deploy/SKILL.md#2-configuration).

## Upgrade check

`nerv-release upgrade-check` answers "what should be updated on the
servers?" without changing anything. It reads only the global
`release.yaml`. By default (`upgrade_source: config`) the instances are
`deploy.instances` and their servers `deploy.servers`, the same data
`release-ssh-compose` deploys with `source: config`:

```yaml
deploy:
  servers:
    srv_01:
      host: 10.0.0.1
      user: deploy
      password_env: NERV_SRV_01_PASS       # the variable holding the SSH password
      compose_path: /srv/apps
      compose_script: ./manage.sh
  instances:
    staging:
      api: {server: srv_01, container: api, variant: beta, image: ghcr.io/acme/api, version: beta}
  providers:
    ssh-compose:
      upgrade_source: config               # or infisical
      upgrade_environments: ""             # empty: every environment of the source
      ssh_auth: password                   # or key (with ssh_key_file)
      ssh_known_hosts: ~/.ssh/known_hosts  # every remote host pinned here
      plink_path: C:\Program Files\PuTTY\plink.exe   # Windows, ssh_auth password
      allow_local: false                   # true: a server that is this machine runs locally
    infisical:                             # source infisical only (release-infisical)
      project_id: 5d9af001-...
      domain: https://infisical.example.com
```

`source: infisical` and `upgrade_source: infisical` read through the
optional Infisical source provider, `release-infisical`: `nerv-release
install` asks whether to activate it (or `--with-provider infisical`),
and it runs the `infisical` CLI with `--expand=true`, so `${...}`
references come back expanded. The old
`deploy.providers.ssh-compose.infisical_project_id` and
`infisical_domain` are refused until `nerv-release migrate --user` moves
them to `deploy.providers.infisical`.

With `upgrade_source: infisical` (or `--source infisical`), for each
environment (development, staging, production-blue and production-green
unless `upgrade_environments` says otherwise) it lists the root folders
of Infisical (a folder starting with `_` is not an application) and reads
each application's keys, then its server's from
`/_servers/<DOCKER_DEPLOY_HOST>/` (an application without
`DOCKER_DEPLOY_HOST` is skipped, with the reason).
The target is a semver `DOCKER_IMAGE_VERSION` as it is; a rolling tag
(`latest`, `alpha`, `beta`, ...) is resolved through the image's version
label (`docker buildx imagetools inspect`), else through the newest
matching release of the image's GitHub repository (`gh release list`).
The running version is the container's version label, read over SSH.
Each row is `update`, `up-to-date`, `missing` (first deploy), `disabled`
or `error` (with the reason), production first.

```sh
nerv-release upgrade-check [--source infisical] [--env staging] [--json]
nerv-release upgrade-check plan staging/api      # the exact command, no change
nerv-release upgrade-check apply staging/api --yes
```

`apply` runs the same core as a deploy target (the server's compose
script, `pull` then `up`) and verifies the container is healthy and runs
the target version; it never rolls back. `/release:upgrade-check` shows
each plan and asks before every `apply`.
