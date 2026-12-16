---
name: release
description: nerv-release extension contract. Covers the release section of .ai-workflow/release.yaml (projects, branches, release rules, tag_format, changelog, build modes, stages, hooks, coverage), the native version engine behind nerv-release version next, the local artifact nerv-release build leaves, the dry-run-then-yes rule and the migration from the 4.2.0 release:, pipeline: and semantic-release. Loaded by the /release:* commands and by the release:versioner and release:builder agents.
---

# nerv-release Extension — Contract

The release extension computes the next version of a repository (or of each project of a monorepo), and builds, tests and packages what is on origin into a **local artifact**. It never writes to git and never publishes: the release commit, the tag, the push, the images and the git host release belong to `nerv-release deploy`, the extension's deploy half (`release:deploy` skill).

The extension drives two `nerv-release` subcommands and nothing else:

| Command | Does |
|---|---|
| `nerv-release version next` | Computes the next version with the native engine. Read-only. |
| `nerv-release build` | Builds, tests and packages in a throwaway clone of origin and writes `.nerv/artifacts/<project>/<version>/`. |
| `nerv-release setup --import [--dry-run]` | Translates an existing semantic-release config into the release section, once. |

If `nerv-release` is not on PATH, tell the user to install it — `curl -fsSL https://raw.githubusercontent.com/war-apps/nerv-release-by-gentle-ai/main/scripts/install.sh | bash`, or `go install github.com/war-apps/nerv-release-by-gentle-ai/cmd/nerv-release@latest` — and stop.

## 1. Rules

- **Never run semantic-release**, node or npm to get a version: the engine is native Go. The only contact with semantic-release is reading an existing config through `nerv-release setup --import`.
- **Never write to git**: no commit, no tag, no push, from this extension. Never run `git tag`, `git push`, `docker push`, `dotnet nuget push` or `npm publish`.
- **Dry run first, always.** A real `nerv-release build` runs only after the user's explicit yes to the exact versions the dry run printed, bound with `--expect` (§5).
- Agents never ask the user anything. A question goes back to the session that launched them.

## 2. Configuration

The configuration is the `release:` section of `<repo>/.ai-workflow/release.yaml`. Unknown keys are refused, with a path-qualified message per problem.

**Layers.** `release.yaml` resolves key by key from three files, highest first: the local `<repo>/.ai-workflow/release.local.yaml` (only this user; git ignores it through `.ai-workflow/*.local.yaml*`, and one git tracks is refused), the repository's `<repo>/.ai-workflow/release.yaml` and the user's global `release.yaml`, the base of every initialized repository (one holding `.ai-workflow/release.yaml`; elsewhere only the global file is read). Mappings merge key by key; a scalar or a list replaces the lower layer's whole. The personal keys (`scope: user` provider keys, also inside `deploy.targets[].config`, and the inventory `deploy.servers` and `deploy.instances`) are read from the local and global files only: one the repository sets is ignored with a warning (`nerv-release migrate` offers to move it). Read the merged configuration with `nerv-release config show --json`: `values`, each key's layer in `sources` (`global`, `repo` or `local`) and the `warnings`; secrets are redacted. Never merge the YAML files by hand.

The release extension has two provider slots (docs/extensions.md): the **version engine** (`release.version`, default `conventional-commits`) and the **build** (`release.build` for every project, overridden by `projects[].build`: `docker-compose` or `bash`). All three providers are installed with release. A provider's keys live under `release.providers.<provider>`; a project overrides a build provider's keys under `projects[].providers.<provider>`. A key a provider does not declare is refused, and so are the alpha keys that moved (an engine key directly under `release:`, a `build:` mapping), each naming its new place.

```yaml
release:
  version: conventional-commits     # the default; may be left out
  build: docker-compose             # every project's, unless it names its own
  providers:
    conventional-commits:
      branches:                     # semantic-release's order: first match wins
        - main
        - { name: develop, prerelease: alpha, channel: alpha }
        - { name: "release/*", prerelease: rc, channel: beta }
        - { name: "hotfix/*", prerelease: beta, channel: beta }
      tag_format: "v${version}"
      changelog:
        file: CHANGELOG.md
        title: "# Changelog"
    docker-compose:
      file: docker-compose.yml
      test_service: tests
  projects:
    - name: api
      path: src/api
      shared_paths: [Directory.Build.props]
      scopes: [api]
      depends_on:
        - { project: core, bump: patch }
      images: ["ghcr.io/org/api:${version}"]
      version_files: [src/api/Api.csproj]
      coverage: { line: 80 }
      stages:
        restore: { run: dotnet restore }
      hooks:
        prepare:
          - { run: ./scripts/stamp.sh, shell: bash }
    - name: core
      path: src/core
      build: bash
      providers:
        bash: { shared_host: true }
      stages:
        build: { run: dotnet build src/core -c Release }
```

### 2.1 Version engine keys

The `conventional-commits` keys, under `release.providers.conventional-commits`:

| Key | Default | Meaning |
|---|---|---|
| `branches` | `main`; `develop` (alpha); `release/*` (rc on `beta`); `hotfix/*` (beta) | Release branches. An entry is a name or a glob, or `{name, prerelease, channel}`. `prerelease` is an identifier, or `true` for the branch name (which must then be a valid identifier). |
| `release_rules` | none | Extra commit-analyzer rules (`type`, `scope`, `breaking`, `revert`, `release`: `major`, `minor`, `patch` or `none`). A commit no rule matches falls back to the Conventional Commits defaults. |
| `note_keywords` | `BREAKING CHANGE`, `BREAKING CHANGES`, `BREAKING` | Keywords that start a breaking-change note. |
| `tag_format` | `v${version}` (one project); `<name>-v${version}` (several) | The tag. It holds `${version}` and no other placeholder, and is unique across projects. |
| `repository_url` | origin's URL, without credentials | What the release notes link to. |
| `changelog.file`, `changelog.title` | `CHANGELOG.md`, none | The CHANGELOG file under each project's path, and its title. |

The engine follows semantic-release with the `conventionalcommits` preset for these behaviours: the bump, the prerelease numbering per channel (it reads the `refs/notes/semantic-release-<tag>` channel notes), the tag, the release notes and the CHANGELOG section. It does not support maintenance branches (`1.x`, ranges), `addChannel`, `extends` or other presets; the importer warns about each.

### 2.2 Project keys

| Key | Default | Meaning |
|---|---|---|
| `projects[].name` | required | `[a-z0-9][a-z0-9-]*`, unique. |
| `projects[].path` | required | The project's folder; `.` is the whole repository. A commit touching it counts for the project. |
| `projects[].shared_paths` | none | Extra paths or globs whose changes count too. |
| `projects[].scopes` | `[<name>]` | Conventional-commit scopes that count wherever they touch. |
| `projects[].tag_format`, `projects[].changelog` | the engine's (§2.1) | Per-project overrides. |
| `projects[].depends_on` | none | `{project, bump}`: a release of `project` gives this one at least `bump` (`patch`, `minor`, `major` or `none`; default `patch`). |
| `projects[].submodules` | `false` | Initialize submodules in the clone before `restore`. |

No `release:` section means one project, the whole repository, for `nerv-release version next`; `nerv-release build` needs the section, because every project needs a build provider.

### 2.3 Build

A build provider is required for every project (`projects[].build`, else `release.build`) and has no default. There are no presets: with `bash` the project writes every stage command.

| Key | Where | Meaning |
|---|---|---|
| `build` | project or section | `docker-compose` or `bash`. |
| `file` | `providers.docker-compose` | The compose file (required). |
| `test_service` | `providers.docker-compose` | The service `docker compose run --rm` runs for the tests. |
| `shared_host` | `providers.bash` | Disables the reused dotnet build servers on a shared host. |
| `images` | project | The images saved into the artifact and recorded for deploy to push: a plain reference with `${version}`, or `{name: <repository>, tags: [version, channel, latest]}` (default all three: the version always, the channel off the default channel, `latest` on it). The build makes `<name>:<version>`; release `docker tag`s the others. |
| `version_files` | project | The files the release writes its version into, in the clone (§2.4). |
| `coverage` | project | Floors `{line, branch, method}` over the Cobertura reports in `$NERV_RELEASE_COVERAGE_DIR`, or `dir` where a compose test service writes them. |

**Stages** run in this order: `restore`, `lint`, `build`, `test`, `coverage`, `package`. With `bash` each one the project uses is a command `{run, shell, env, workdir, timeout}` (`shell`: `bash`, `pwsh` or `node`). With `docker-compose` only `restore`, `lint` and `coverage` may be written: compose builds, tests (`test_service`) and packages (`docker tag` and `docker save` of `images`) itself. The `package` stage writes what the artifact keeps into `$NERV_RELEASE_OUTPUTS_DIR`. There is no `publish` stage.

**Hooks**: `before_<stage>`, `after_<stage>`, `prepare` (after the pipeline, before the artifact is written) and `fail`, each a list of commands. Publishing hooks belong to deploy.

### 2.4 Version files

`projects[].version_files` lists the files the release writes the new version into, in the release clone, in order, before the stages; each file's new content is captured once into the artifact's `release-files/` and committed by deploy. Paths are relative to the repository root (not the project's path).

An entry is a **path** (its format inferred from the file name) or a **mapping** `{path, key | keys, pattern, format, style}`:

| Format | Inferred for | Default keys | Key syntax |
|---|---|---|---|
| `msbuild` | `*.csproj`, `*.fsproj`, `*.vbproj`, `*.props`, `*.targets` | `<Version>` (inserted when missing; `<PackageReleaseNotes>` gets the release link when origin is public) | none |
| `json` | `package.json`, `composer.json`; `package-lock.json` | `version`; `version` and `packages[""].version` | dotted, `[""]`/`["a.b"]` for odd names: `packages[""].version` |
| `toml` | `Cargo.toml`; `pyproject.toml` | `package.version`; the first of `project.version`, `tool.poetry.version` that exists | dotted: `workspace.package.version` |
| `yaml` | `Chart.yaml`; `pubspec.yaml` | `version` and `appVersion`; `version` | dotted |
| `xml` | `pom.xml` | `project/version` | slash path of element names |
| `properties` | `gradle.properties` | `version` | the property name itself (`app.version`) |
| `text` | `VERSION`, `VERSION.txt` | the whole file (only the version, trailing line breaks kept) | none |
| `regex` | never inferred | none | `pattern` with a named group `(?P<version>...)`; every match's group is replaced |

Every edit replaces only the old value's bytes: BOM, line endings, comments, indentation and key order stay as they are. A missing key, or a pattern with no match, fails the build (only `msbuild` inserts). `key` is one key, `keys` several (not both). `style: pep440` writes prereleases the Python way (`1.2.0-rc.1` → `1.2.0rc1`; only `alpha.N`, `beta.N`, `rc.N`). Any other file needs `format` (and `keys` or `pattern`).

The escape hatch is a **command** and the files it changes, `{command, files, style}`: the command runs with `bash` in the clone, `{version}` replaced by the version, and `files` are captured after it:

```yaml
version_files:
  - src/api/Api.csproj
  - package.json
  - { path: src/app/__init__.py, format: regex, pattern: '__version__ = "(?P<version>[^"]+)"', style: pep440 }
  - { path: deploy/values.yaml, format: yaml, key: image.tag }
  - command: npm version {version} --no-git-tag-version --allow-same-version
    files: [package.json, package-lock.json]
```

Every entry is checked when the section loads: an unknown format, keys a format does not take, a bad pattern, a path with a backslash, an absolute path or one with `..` are errors. At build time a version file (and the CHANGELOG) reached through a symlink or a junction, or that is not a regular file, is refused: a committed symlink must never make the release write outside the clone.

## 3. `nerv-release version next`

```
nerv-release version next [--branch <name>] [--project <name>] [--offline] [--fetch-timeout <dur>] [--format text|json|env | --json]
```

It reads origin's tags and channel notes into a throwaway copy (never the repository), then computes. `--offline` uses the local tags and notes only, and may differ from CI on prerelease branches. With several projects and no `--project`, `json` is an array in dependency order; otherwise one object. Each entry has `project`, `branch` and `new_release_published`, `new_release_version`, `new_release_channel`, `new_release_git_tag`, `new_release_notes`, `last_release_version`, `last_release_git_tag` and the other outputs, with the same names and meaning they had. Exit codes: 1 a refusal (invalid section, unknown project, not a git repository, a 4.2.0 `release:` section); 2 a usage or environment problem (git missing, origin unreachable: suggest `--offline`); 130, 143 or 129 interrupted.

## 4. The artifact

`nerv-release build` leaves one artifact per packaged project, outside the clone, in the user's repository:

```
.nerv/artifacts/<project>/<version>/
  manifest.json          schema nerv.release-artifact/v1: project, version, channel, tag,
                         base_commit, branch, build_provider, created_at, outputs, images,
                         release_files, and the sha256 of every file
  notes.md               the release notes
  CHANGELOG.section.md   the CHANGELOG section
  outputs/               the packaged outputs (image tars, packages, directories)
  release-files/         the new contents of the files the release changes
```

`.nerv/artifacts/` ignores itself, so the user's `.gitignore` is never changed. An artifact that is never deployed leaves no trace in the repository. `nerv-release deploy --artifact <dir>` consumes it.

## 5. `nerv-release build`

```
nerv-release build [--branch <name>] [--project <name>] [--version <semver>] [--dry-run] [--yes] [--expect <project>=<version> ...] [--force] [--rebuild] [--json]
```

- It builds **what is on origin**: the local branch must equal origin's. The `release:` section is the local `.ai-workflow/release.yaml`, committed or not.
- `--version <semver>` uses that version instead of computing it. It must be newer than the project's last tag, needs `--project` in a monorepo, and takes its channel from the `branches` entry of the branch.
- The dry run is real work in the clone (every stage and the `prepare` hooks) and writes no artifact. The real run needs `--yes` (its own `[y/N]` prompt cannot be answered from an agent's shell) and one `--expect <project>=<version>` per project the dry run would package: when origin moved and the versions differ, it refuses before any stage.
- The real run reuses the dry run's build instead of running the pipeline again: a dry run of a project without `prepare` hooks keeps its build under `.nerv/candidates/<project>/<version>/` (never among the artifacts), and the real run promotes it when the origin commit, version, tag, channel, branch and the repository's `release.yaml` are the same and it is less than 24h old and still verifies; the summary marks it `reused` (`"reused": true` in `--json`) and says why a build was not reused. `--rebuild` always runs the pipeline. A project with `prepare` hooks, or with a stage command whose `run` or `env` mentions `NERV_RELEASE_DRY_RUN`, always builds again: they may do something else in a dry run. A script a stage calls that reads it is not seen: such a project needs `--rebuild`.
- An existing artifact of the same version is refused with `pass --force to replace it`. Never add `--force` on your own.
- stdout is one JSON document `{status, error, projects}`; stderr carries progress and each project's plan. `status`: `dry-run`, `packaged`, `nothing-to-release`, `declined`, `refused`, `failed`, `interrupted`. Each project: `project`, `branch`, `status` (`dry-run`, `packaged`, `no-release`, `failed`, `not-started`), `version`, `channel`, `tag`, `last_version`, `artifact`, `error`, `action`.
- Exit codes: 0 packaged, nothing to release, or a dry run; 1 refused (invalid section or provider keys, a project without a build provider or with a preset key, local branch not origin's, an unknown project, an existing artifact); 2 a step or the environment failed; 128 + the signal interrupted.

## 6. Migration

- **4.2.0 `release:` section.** It has today's key but 4.2.0 keys (`semantic_release:`, the project presets): commands refuse it, naming each key and `nerv-release migrate`. `nerv-release migrate` converts it into today's section; by hand, drop `semantic_release:` (no node runner is left), give every project a build provider (`build: bash` runs the presets' commands as stages), and move the branches and rules from the semantic-release config into `release.providers.conventional-commits` (`nerv-release setup --import`).
- **Presets** (`presets:`, `dotnet:`, `node:`, `docker:`, `nuget:`, `npm:`, a `publish` stage, `publish` or `success` hooks) are removed. Write the stage commands in `script` mode or use `compose`; publishing goes to the `deploy:` section.
- **`pipeline:` section and `nerv pipeline`.** Removed. `validate` and `test` become release stages; `release` is `nerv-release build` then `nerv-release deploy`; `docker` push and `deploy` are the `release-ssh-compose` target; the `sync` back-merge is not ported.
- **semantic-release config** (`package.json` `release`, `.releaserc.json`, `.releaserc.yaml`/`.yml`). `nerv-release setup --import` translates it once and lists what it cannot translate: the `npm` and `exec` plugins, `presetConfig.types`, `extends`, maintenance branches. `@semantic-release/git` and `@semantic-release/github` go to the `deploy:` section. A `.js` config is never imported: it is reported, and the user migrates it by hand. After the import the semantic-release config is no longer used and can be removed.
