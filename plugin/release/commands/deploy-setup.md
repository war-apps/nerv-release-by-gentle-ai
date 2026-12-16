---
description: Set up the deploy section of .ai-workflow/release.yaml interactively — the git host provider (release-github), the targets with their provider config (release-ssh-compose, release-script), and git (commit message, remote)
argument-hint: [--target <name>]
---

# /release:deploy-setup

Build the `deploy:` section of `<repo>/.ai-workflow/release.yaml` for `nerv-release deploy`:
detect what the repository uses, propose a complete section, ask only what
cannot be detected (one question at a time), write it, and prove it with a
dry run when an artifact exists. It never commits, pushes or deploys. Load
the `deploy` skill first: its §2 to §4 are the source of truth for every
key, default and rule.

**Arguments.** `$ARGUMENTS` may be empty or `--target <name>`: then only
that target of an existing section is added or edited. Anything else: say
what is not accepted and stop.

Talk to the user in their language; everything written to files is in
English.

## 1. Preconditions

1. Run `nerv-release version`. If `nerv-release` is not on PATH, give the install line of
   the skill's §1 and stop.
2. Run `git rev-parse --show-toplevel`; on failure, say deploy needs a git
   repository and stop.
3. Read `.ai-workflow/release.yaml`.
   - No `.ai-workflow/` folder (the repository is not initialized): offer
     `nerv-release init` first (the repository's configuration overrides
     the global one); on a no, stop.
   - No `release:` section: say deploy consumes release's artifacts and that
     `/release:setup` comes first; stop.
   - A `deploy:` key: show it and ask **edit it** (the default) or **start
     over**. Stop and wait.
   - An old `pipeline:` key: it is no longer read. Say `nerv-release migrate
     --dry-run` shows its translation, and offer to build `deploy:` here
     from its `pipeline.deploy` environments instead (one
     `release-ssh-compose` target each). Its `pipeline.images` are not a
     `deploy:` key: release builds the images now, from the `release:` project's
     the release project's `images` (`/release:setup` writes them), and `release-ssh-compose`
     pushes them.

4. Read the user's global `release.yaml` (the path `nerv-release configure
   --print --json` reports as `config_path`). Its `defaults.deploy`, when
   present, has the shape of `deploy:` and is the user's seed for new
   sections: it never applies at run time. Its other `deploy:` keys are
   the base of every initialized repository, and its personal keys
   (`scope: user` provider keys under `deploy.providers.<provider>.`,
   `deploy.servers`, `deploy.instances`) apply everywhere unless the local
   `.ai-workflow/release.local.yaml` overrides them. Run `nerv-release
   config show --json` to see the merged configuration, each key's source
   (`sources`) and the `warnings`. Hold the seed for §3.

Only the `deploy:` block is added or replaced, with the same rule as
`/release:setup` (from the `deploy:` line up to the next column-0 key); every
other byte stays as it is.

## 2. Providers

The deploy providers come with the release extension (`nerv-release install`
installs them all; nothing else to install). Pick the ones the
repository needs:

- **Git host.** `origin` on GitHub (`git remote get-url origin`): `github`
  (`release-github`, needs the `gh` CLI and `gh auth login`). Another host:
  say no provider ships for it yet, and leave `host` unset (no host
  release).
- **Targets.** A compose file with images and a host compose script, an old
  `pipeline.deploy` section, or Infisical deploy data: `ssh-compose`
  (`release-ssh-compose`, needs `docker`, `ssh`, and `sshpass` or a key;
  `source: infisical` also needs the optional `release-infisical` source
  provider and the `infisical` CLI). The repository's own
  deploy scripts: `script` (`release-script`, needs `bash`).
- **None.** When nothing deploys from nerv-release, the section may be left out
  altogether: `/release:ship` then stops at the local artifact.

The repository's own deploy providers, `.ai-workflow/providers/release-<name>/provider.yaml`
(docs/extensions.md, "Project extensions and providers"), are available too,
with no install: list them with their `slot` and `config` keys next to the
installed ones, and offer them for `host` or a target like any other.

## 3. Propose the section

Show the whole `deploy:` section as one YAML block:

- **Seed.** Start from the user's `defaults.deploy` (§1.4): copy each of
  its keys the section does not set yet, once (the repository's values and
  what detection shows always win), leaving out any `scope: user` provider
  key. Mark every copied key in the proposal ("from your
  `defaults.deploy`"); never re-copy a default into an existing section on
  later runs unless the user asks.
- `host`: the git host provider's `name` (`github`).
- `targets`: optional. One entry per environment nerv-release should deploy to,
  in deploy order (staging before production), each with `name`,
  `provider` and `config` holding only the `scope: repo` keys of the
  provider's manifest that differ from their default. When the servers
  are rolled out by another tool, leave `targets` out: `nerv-release deploy`
  then pushes the release, publishes the artifact's images and creates the git
  host release, and connects to no server.
- `publish`: leave it out (the default `true` pushes the artifact's
  images). Write `publish: false` only when the user wants a target to be
  the only one that publishes.
- `git.commit_message` and `git.remote` only when the repository needs
  other values than the defaults (an imported `@semantic-release/git`
  `message` goes here).

`scope: user` keys (`ssh_auth`, `ssh_key_file`, `ssh_known_hosts`,
`ssh_connect_timeout`, `plink_path`, `allow_local`, `upgrade_source`,
`upgrade_environments`, and the infisical provider's `project_id` and
`domain`) never go into the repository, nor do
`deploy.servers` and `deploy.instances` (the servers and instances of
`source: config`): they are personal, read from the local
`.ai-workflow/release.local.yaml` or the global `release.yaml` only, and a
repository that sets one has it ignored with a warning. `nerv-release
configure --set <provider>.<key>=<value> --scope local|global` edits them.
List the ones the user still has to set.

## 4. Ask only what cannot be detected

ONE question at a time, with a recommended default, then STOP and wait.
Typical questions: the environments and their order, per `ssh-compose`
target its `source` (`config`, the default:
the instance `deploy.instances.<environment>.<app>` of the user's local
`release.local.yaml` or global `release.yaml`, named by the target's
`environment` and `app`; `env`; and
`infisical` only when the Infisical source provider is active, that is
`release-infisical@nerv-release` (shown as `infisical@nerv-release`
below) is enabled in `~/.claude/settings.json`), then
`infisical_app_path` (the application's Infisical folder, such as
`/my-app`) only for `source: infisical`, the SSH port, whether to create a git
host release. When the user wants Infisical and `infisical@nerv-release`
is not enabled, say to run `nerv-release install --with-provider
infisical` (then restart Claude Code) and offer `config` meanwhile. With
`source: config`, when neither the local nor the global file has such
an instance, show the `deploy.servers` and `deploy.instances` entries to
add to one of them (never in the repository).

Show the final section in full and ask once whether to write it. Write
only on an explicit yes.

**Where to save.** `release.yaml` resolves from three layers, highest
first: the local `.ai-workflow/release.local.yaml` (only this user; git
ignores it through `.ai-workflow/*.local.yaml*`), the repository's
`.ai-workflow/release.yaml` (shared through git) and the user's global
`release.yaml` (the base of every initialized repository). Before writing,
ask ONE question, then STOP and wait:
"Save to: [g]lobal, [r]epository (shared), [l]ocal (only me) [r]". The repository is the default for this
section. Personal keys (`scope: user` provider keys, `deploy.servers`,
`deploy.instances`) are never offered the repository: they go to the local
or the global file. Write the block into the chosen file with the same
block rule; a local file is created holding only the block. Before
writing a local file, check `git check-ignore -q
.ai-workflow/release.local.yaml`; when it is not ignored, add the line
`.ai-workflow/*.local.yaml*` to the repository's `.gitignore` first.

## 5. Write and validate

1. Write the section into the chosen file. Then run `nerv-release config show --json` and check that every key just
   written resolves from the chosen layer (its `sources` entry is `global`,
   `repo` or `local`) and that `warnings` is empty; a warning names a personal
   key the repository sets, which was ignored: move it with `nerv-release
   migrate` or to the local file.
2. When `.nerv/artifacts/` holds an artifact, run `nerv-release deploy --artifact
   <newest> --dry-run --json` and show the steps; a configuration error is
   path-qualified: fix the section and rerun, at most two rounds. A
   preflight refusal names a missing tool or value: say what to install or
   set. No artifact: say the section is validated by the first `/release:deploy`.

## 6. Next steps

Tell the user, without doing any of it: set the user-scope keys with `nerv-release
configure` (`--scope local` keeps them to this repository), run
`/release:build`, then `/release:deploy`.

Never commit, push, run `nerv-release deploy` without `--dry-run`, or edit any file
other than `.ai-workflow/release.yaml`.
