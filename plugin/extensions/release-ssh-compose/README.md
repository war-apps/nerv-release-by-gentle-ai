# release-ssh-compose

The SSH and docker compose target for `nerv-release deploy` (Claude Code plugin
`release-ssh-compose`, provider name `ssh-compose`, slot `target`). It
has no commands of its own: `nerv-release deploy` runs its operations from
`provider.yaml`, the provider contract (`docs/extensions.md`) that the
release extension's `deploy` skill details. It is a native provider: `preflight`,
`deploy` and `verify` run nerv-release's hidden `nerv-release provider release-ssh-compose
<operation>`.

- `preflight` checks the configuration and answers the tools it needs,
  before `nerv-release deploy` writes anything.
- `publish` runs `docker load -i` for each image tar of the artifact, then
  `docker push` for each image. Log in to the registry first. With
  `deploy.publish: true` (the default) `nerv-release deploy` has already pushed the
  same images in its own `publish` step, so this re-push uploads nothing.
- `deploy` reads the target's deploy data (from the global `release.yaml`
  with `source: config`, the `NERV_DEPLOY_<ENVIRONMENT>_<KEY>` variables
  with `source: env`, or Infisical with `source: infisical`) and runs the
  host's compose script over SSH: `pull`, then `up`.
- `verify` waits until the container is healthy and checks that its version
  label is the released version.

With `source: config` (the default), the data is the instance
`deploy.instances.<environment>.<app>` of your global `release.yaml`
(the target's `environment` and `app`) and the server it names in
`deploy.servers`; a repository never declares either:

```yaml
deploy:
  servers:
    srv_01:
      host: 10.0.0.1
      user: deploy
      password_env: NERV_SRV_01_PASS   # ssh_auth password: the variable that holds it
      compose_path: /srv/apps
      compose_script: ./manage.sh
  instances:
    staging:
      api:
        server: srv_01
        container: api
        variant: beta
        image: ghcr.io/acme/api
        version: beta        # DOCKER_IMAGE_VERSION: a semver or a rolling tag
        strategy: single     # or blue-green
        enabled: true
```

A `password` key is refused: the password is only read from the
variable `password_env` names. Since this release `source` defaults to
`config`; a target that relied on the previous default must set
`source: env`.

With `source: infisical` it reads the deploy data through the optional
Infisical source provider (`release-infisical`, activated with
`nerv-release install --with-provider infisical`), which reads the
application folder (`infisical_app_path`) first. When that folder sets `DOCKER_DEPLOY_HOST`,
the server's keys (`DOCKER_SSH_HOST`, `DOCKER_SSH_USER`,
`DOCKER_SSH_PASS`, `DOCKER_COMPOSE_PATH`, `DOCKER_COMPOSE_SCRIPT`) come
from `/_servers/<DOCKER_DEPLOY_HOST>/` of the same environment; without
it, from the environment's root. A value of `PENDIENTE` counts as
missing, and a missing key is named, never its value. The Infisical
project id and domain are that provider's own personal (`scope: user`)
settings: `nerv-release configure --set infisical.project_id=<id>`.

With `allow_local: true` (a personal setting, off by default), a server
whose `DOCKER_SSH_HOST` is this machine (a loopback address, `localhost`,
the machine's host name, or an address of one of its interfaces) is
local: its compose script and checks run here with `bash -c`, with a
minimal environment and no ssh, user, password or pinned host key, so it
only needs `DOCKER_SSH_HOST`, `DOCKER_COMPOSE_PATH` and
`DOCKER_COMPOSE_SCRIPT`. On Windows that needs a `bash` on `PATH` (Git
Bash). It is an opt-in because the deploy data alone must never be able
to run commands on your machine.

On Windows, `ssh_auth: password` runs through PuTTY's `plink`
(`plink_path`, `C:\Program Files\PuTTY\plink.exe` by default, 0.77 or
newer) instead of `sshpass`: the host key passed with `-hostkey` is the
one pinned in `ssh_known_hosts` (an unpinned host is never contacted) and
the password goes through a temporary `-pwfile`, removed afterwards.

An environment whose `DOCKER_DEPLOY_ENABLED` is off, or whose
`DOCKER_IMAGE_VERSION` points at other releases, is skipped; one with no
`DOCKER_IMAGE_VERSION` is refused. It needs `docker` and `ssh`, plus `sshpass`
with `ssh_auth: password`, and the `infisical` CLI and its provider with
`source: infisical`;
`nerv-release deploy` checks them before any push. The configuration keys and their
scopes are in `provider.yaml` and in `docs/deploy.md`.

## Install

```sh
nerv-release install
```

Then add a `deploy.targets[]` entry with `provider: ssh-compose` to the
project configuration, or run `/release:deploy-setup`.
