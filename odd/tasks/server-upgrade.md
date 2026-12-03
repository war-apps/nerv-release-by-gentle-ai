# server-upgrade

Bring `/app:upgrade-check` into nerv-release, split into an update core (the native `ssh-compose` target) and a read-only "what to update on the servers" query, with every server, credential and Infisical setting in the user's global configuration.
Branch: `feature/server-upgrade-core-and-check` (off `develop`). Delivery: `ask-on-risk`. Test runner: `go test ./...`.

## Specs

- **S1 — Core on the server model.** "una que sea el core que actualice la imagen de docker". The `ssh-compose` target resolves the SSH/compose coordinates of an app from `/_servers/<DOCKER_DEPLOY_HOST>/` of the same Infisical environment (keys `DOCKER_SSH_HOST`, `DOCKER_SSH_USER`, `DOCKER_SSH_PASS`, `DOCKER_COMPOSE_PATH`, `DOCKER_COMPOSE_SCRIPT`); the value `PENDIENTE` counts as missing; missing keys are reported by name only, never by value. Assumption: an app folder without `DOCKER_DEPLOY_HOST` keeps today's behavior (coordinates from the environment root), so existing deploys do not break.
- **S2 — Local server.** A server whose `DOCKER_SSH_HOST` is an address of this machine (loopback, `localhost`, host name, FQDN, any local interface address) runs the same compose/docker commands locally through `bash -c`, without SSH, user, password or host key.
- **S3 — Windows.** On Windows, password authentication uses `plink` (`-batch -hostkey <SHA256 fingerprint from the pinned known_hosts> -pwfile <temporary file>`; the password never goes on a command line); its path is a global setting.
- **S4 — Global configuration.** "los datos de los servidores, claves, etc deben ser configurables a nivel global, no dejar nada dentro del command". Infisical project id and domain, SSH auth, key file, known_hosts, plink path, the environments the query walks, and the GitHub lookup for rolling tags are user-scope settings (`nerv-release configure`), never in a repository file or in a command's prose.
- **S5 — Per-repository destinations.** "en cada repo deberia poder configurarse a donde va cada imagen". A repository's `release.yaml` `deploy.targets[]` (provider `ssh-compose`) names only the destination: Infisical environment and app folder; no server data or credentials.
- **S6 — The query.** "la segunda que sea la consulta de que actualizar en los servidores". A new read-only command, `/release:upgrade-check` backed by `nerv-release upgrade-check`, walks the configured environments' app folders (folders starting with `_` are not apps), resolves each target version (`DOCKER_IMAGE_VERSION` semver as-is; a rolling tag resolved through the image's version label, else the git host's releases), reads the running version label, and reports per (env, app, variant): update available, up to date, missing (first deploy), DISABLED, or ERROR with its reason; skipped apps with their reason. It then offers the updates; each one runs through the S1 core after showing its exact plan and getting an explicit yes, one at a time, stopping at the first failure, no automatic rollback; blue-green shows the live-downtime warning.
- **S7 — Ship.** "agregar la primera al momento de hacer un ship completo con previa confirmacion". `/release:ship` updates the repository's declared `ssh-compose` destinations through the S1 core, naming each server update (env, app, server alias) in its plan and asking an explicit yes before running it.
- **S8 — Secrets.** Never show, log or copy `DOCKER_SSH_PASS` or any secret value.

## Tasks

| ID | Specs | Route | Status | Commit |
|----|-------|-------|--------|--------|
| T1 | S1, S4 (project id/domain), S5, S8 | inline | done | 8c80e8f |
| T2 | S2 | inline | done | 59e5499 |
| T3 | S3, S4 (plink path) | inline | done | 4150685 |
| T4 | S6, S4 (environments, git host lookup) — Go `nerv-release upgrade-check` | inline | done | 9134ef9 |
| T5 | S6 — `/release:upgrade-check` command + docs | inline | done | 17c17d6 |
| T6 | S7 — `/release:ship` + deploy docs | inline | done | 31edf9a |

Risk: T1–T3 item 2 (SSH credentials) and item 3 (ssh-compose config contract) — each gets its own commit and an independent verifier.

## Log

- **L1 (2026-12-03, user):** "necesito agregar al tool de release el command de "/app:upgrade-check", separalo en dos partes: una que sea el core que actualice la imagen de docker y la segunda que sea la consulta de que actualizar en los servidores. agregar la primera al momento de hacer un ship completo con previa confirmacion. los datos de los servidores, claves, etc deben ser configurables a nivel global, no dejar nada dentro del command"
- **L2 (user decision):** core = extend the existing `ssh-compose` provider (chosen over a separate new core).
- **L3 (user):** "usa targets declarados pero que sean globales no por repo" — then clarified: "en cada repo deberia poder configurarse a donde va cada imagen". Reading: server/credential/Infisical data global; per-repo only the destination of each image (S4, S5).
- **L4 (exploration):** gaps in the Go core — no `/_servers` model, no `PENDIENTE`, no local server, no plink/Windows, no rolling-tag resolution, no query. `infisical_project_id` is `scope: repo` today (`provider.yaml`); a repo file setting a user-scope key is refused by `deployconfig.Load`.
- **L5 (2026-12-03, user):** "no quiero tener ninguna dependencia con infisical" — then, after clarifying what ssh-compose reads from Infisical: "bueno continua usando infisical, y termina de implementar lo pedido". Infisical stays; the plan is unchanged.
- **L6 (security review, T2):** a host value in the deploy data alone made a target local (code execution on the operator's machine for whoever edits Infisical). Fixed in T3: local needs the personal `allow_local` opt-in (default false) and runs with a minimal environment.
- **L7 (design):** plink is a path, not a PATH name, so the preflight checks `plink_path` itself on Windows instead of listing it in `requires`. New personal keys: `plink_path`, `allow_local`, `upgrade_environments`. Tests that encoded sshpass on a Windows host now pin `GOOS` or skip that case on Windows.
- **L8 (evidence):** full `go test ./...` green after each task (T1–T6); RED observed before each implementation.
- **Next:** independent verifier over S1–S8 (risk items 2 and 3), then report.
