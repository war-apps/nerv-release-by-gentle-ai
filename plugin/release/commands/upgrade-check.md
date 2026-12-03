---
description: Check what to update on the servers with nerv-release upgrade-check — the version each container runs against its target from Infisical — then offer the updates, showing each one's exact command and running it only after the user's explicit yes, one at a time
argument-hint: [--env <name> ...] (nothing else is accepted)
---

# /release:upgrade-check

Report, for every application deployed from the Infisical environments,
the version its container runs against the version it should run, then
update the instances the user picks. The query and each update are
`nerv-release upgrade-check`: this command only drives it and asks. It
holds no server, credential or Infisical data: every setting is the
user's own, in the global `release.yaml` under
`deploy.providers.ssh-compose` (`nerv-release configure`).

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

**Accepted arguments.** `$ARGUMENTS` may be empty or hold any number of
`--env <name>`, each followed by a non-empty value that does not start
with `-`. Anything else (including `--yes`, `--json`, an instance): say
which part is not accepted and stop without running `nerv-release`.
Below, `<envs>` means the `--env` flags given.

1. **Query.** Run `nerv-release upgrade-check --json <envs>` (read-only).
   - Exit 1 with "the Infisical project id is not set": say the settings
     are personal and how to set them —
     `nerv-release configure --set ssh-compose.infisical_project_id=<id>`
     (and `infisical_domain`, `upgrade_environments`, `ssh_auth`,
     `ssh_known_hosts`, `plink_path` on Windows, `allow_local`), or
     `nerv-release configure` for the wizard — and stop.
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
   (an environment that cannot be listed, an application without
   `DOCKER_DEPLOY_HOST`, a server folder that is missing or incomplete).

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
   1. Run `nerv-release upgrade-check plan <env>/<app>` and show its output
      as it is: the current and target versions, the exact command and
      where it runs (`ssh <user>@<host>`, or `local: <host>`). For a
      blue-green instance, show the warning: the container is recreated in
      place, and if it is the live color its traffic goes down during the
      update (the proxy is not checked).
   2. Ask for an explicit yes for that instance, naming environment, app,
      variant, target and server (and the live-color risk for blue-green).
      Anything but an explicit yes: skip it, say so, and stop — do not ask
      about the remaining ones.
   3. Run `nerv-release upgrade-check apply <env>/<app> --yes`. It runs the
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
