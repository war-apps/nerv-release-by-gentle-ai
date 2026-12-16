---
description: Check what to update on the servers with nerv-release upgrade-check — the version each container runs against its target, from your own release.yaml settings (or Infisical) — then offer the updates, showing each one's exact command and running it only after the user's explicit yes, one at a time
argument-hint: [--source config|infisical] [--env <name> ...] (nothing else is accepted)
---

# /release:upgrade-check

Report, for every deployed instance, the version its container runs
against the version it should run, then update the instances the user
picks. The query and each update are `nerv-release upgrade-check`: this
command only drives it and asks. It holds no server, credential or
Infisical data: every setting is the user's own, in the global
`release.yaml` or, inside an initialized repository, its local
`.ai-workflow/release.local.yaml`, which overrides the global file key by
key (`nerv-release config show --json` shows which one each key came
from).

- **Source config (the default):** the instances are
  `deploy.instances.<environment>.<app>` and their servers
  `deploy.servers.<alias>` of the local `release.local.yaml` or the
  global `release.yaml`; a server's SSH
  password is read from the environment variable its `password_env`
  names, never from the file.
- **Source infisical** (`--source infisical`, or `upgrade_source:
  infisical`): the application folders of the Infisical environments,
  each with its server in `/_servers/<DOCKER_DEPLOY_HOST>/`, read through
  the optional Infisical source provider (`release-infisical`).

**Hard rules.**

1. Every update is shown (its exact command and where it runs) and needs
   its own explicit yes before it runs. Silence is not a yes; a yes to one
   instance never counts for another.
2. Updates run one at a time, in the report's order, with feedback after
   each one.
3. No automatic rollback: when an update fails, show the whole error and
   stop; do not run the next ones.
4. Never show, log or copy `DOCKER_SSH_PASS` or any other secret, and never
   read the Infisical session files.

**Accepted arguments.** `$ARGUMENTS` may be empty or hold at most one
`--source config` or `--source infisical` and any number of
`--env <name>`, each followed by a non-empty value that does not start
with `-`. Anything else (including `--yes`, `--json`, an instance): say
which part is not accepted and stop without running `nerv-release`.
Below, `<args>` means the `--source` and `--env` flags given, and
`<source>` the `--source` flag alone.

1. **Query.** Run `nerv-release upgrade-check --json <args>` (read-only).
   - Exit 1 with "no deploy.instances in <file>": the inventory is empty. Show
     the shape to add to the global `release.yaml` or the local
     `release.local.yaml` (`deploy.servers` with
     `host`, `user`, `password_env`, `compose_path`, `compose_script`;
     `deploy.instances.<environment>.<app>` with `server`, `container`,
     `variant`, `image`, `version`, `strategy`, `enabled`), and stop.
   - Exit 1 with "the Infisical project id is not set": say the settings
     are personal and how to set them —
     `nerv-release configure --set infisical.project_id=<id>`
     (and `infisical.domain`), or `nerv-release configure` for the wizard —
     and stop.
   - Exit 1 naming "run nerv-release migrate --user": the global file
     still holds the old `ssh-compose` Infisical keys; say to run that
     command, then retry, and stop.
   - Exit 1 with "needs the infisical source provider": say to run
     `nerv-release install --with-provider infisical` and stop.
   - Another refusal: show it and stop. An `infisical` error means the
     CLI session expired: say to run `infisical login` and stop.

2. **Report.** Show one table, in the report's order (production first),
   in the user's language: environment, app, variant, container, server
   (host and alias, "local" for a local server), target, running, status.
   - `update`: the running version is not the target.
   - `up-to-date`: it is.
   - `missing`: no such container on its server yet (a first deploy).
   - `disabled`: `DOCKER_DEPLOY_ENABLED` is off.
   - `error`: show its reason.

   Then list the skipped applications and environments with their reason
   (an instance with missing data; with Infisical, an environment that
   cannot be listed, an application without `DOCKER_DEPLOY_HOST`, a server
   folder that is missing or incomplete). A missing password with source
   config means its server's `password_env` variable is not set.

3. **Choose.** Ask which instances to update, as a multi-select: each
   `update` row as `<env>/<app>/<variant> → <target>`, each `missing` row as
   `<env>/<app>/<variant> — first deploy → <target>`, and each `up-to-date`
   row as `<env>/<app>/<variant> — up to date (<version>), force re-deploy`.
   `disabled` and `error` rows are not choices: list them as a note.
   - At most 4 options per question; with more, split them across
     successive questions (at most 4 questions per prompt).
   - Before offering a `missing` row, warn when another instance on the
     same server shares its container name or project: they would clash.
   - Nothing chosen: say nothing was updated and stop.

4. **Update each chosen instance, one at a time, in the report's order.**
   For each one:
   1. Run `nerv-release upgrade-check plan <env>/<app> <source>` and show its output
      as it is: the current and target versions, the exact command and
      where it runs (`ssh <user>@<host>`, or `local: <host>`). For a
      blue-green instance, show the warning: the container is recreated in
      place, and if it is the live color its traffic goes down during the
      update (the proxy is not checked).
   2. Ask for an explicit yes for that instance, naming environment, app,
      variant, target and server (and the live-color risk for blue-green).
      Anything but an explicit yes: skip it, say so, and stop — do not ask
      about the remaining ones.
   3. Run `nerv-release upgrade-check apply <env>/<app> --yes <source>`. It runs the
      server's compose script (`pull`, then `up`) with the
      `release-ssh-compose` core, then waits until the container is healthy
      and checks that it runs the target version.
   4. On failure (exit 1): show the whole error and stop. Say which
      instances were updated and which were not, that nothing was rolled
      back, and that running `/release:upgrade-check` again shows the
      current state.

5. **Report.** One row per chosen instance: environment, app, variant,
   target, and done, failed, skipped or not run. When a memory tool is
   available, save `<env>/<app>/<variant> updated to <version> on
   <YYYY-MM-DD>` for each one done.
