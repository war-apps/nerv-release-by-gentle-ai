# release-infisical

The Infisical source of nerv-release: a deploy target with
`source: infisical` and `nerv-release upgrade-check` with
`upgrade_source: infisical` read each environment's deploy data from
Infisical, in update-deploy's single-folder layout (the application's
folder, then `/_servers/<DOCKER_DEPLOY_HOST>/`).

It runs the `infisical` CLI with your `infisical login` session and reads
with `--include-imports=false --expand=true --secret-overriding=false`: a
secret holding a `${...}` reference is returned expanded. Expansion
resolves references with your session's access: a reference written in
one environment can pull a secret from another environment or folder you
can read, so keep write access to an environment's folders to the people
trusted with everything those references can reach.

## Install

It is optional: `nerv-release install` (and `nerv install`, through it)
asks `Activate the Infisical source provider? [y/N]`. Without a terminal,
or to answer ahead:

    nerv-release install --with-provider infisical
    nerv-release install --without-provider infisical

It is activated without asking when your global `release.yaml` already
uses Infisical.

## Configuration

Personal keys, in your global `release.yaml` (`nerv-release configure`):

| Key | |
|---|---|
| `deploy.providers.infisical.project_id` | The Infisical project id |
| `deploy.providers.infisical.domain` | The Infisical URL (empty uses the CLI session's) |

Per target, in the repository's `release.yaml`: `source: infisical` and
`infisical_app_path: /my-app` (the application's folder).

The old `deploy.providers.ssh-compose.infisical_project_id` and
`infisical_domain` are moved here by `nerv-release migrate --user`.
