# Local deploy configuration (default) with Infisical as an option

Objective: release-ssh-compose and upgrade-check read servers and instances from the user's global release.yaml by default (`source: config`); Infisical and env stay as options.
Branch: feature/local-deploy-config (stacked on feature/server-upgrade-core-and-check, PR #14). Delivery: ask-on-risk. Runner: `go test ./...`.

## Specs

- **S1** — "deja como default la configuracion local y como opcion infisical": a new source `config` is the default `source` of an ssh-compose target; `infisical` and `env` stay selectable.
- **S2** — Servers and instances live in the global `release.yaml` only (`deploy.servers.<alias>`, `deploy.instances.<environment>.<app>`); a repository cannot declare them. A repository target names its instance with `environment` and `app`.
- **S3** — No password is stored in the YAML: a server names the environment variable that holds it (`password_env`); a `password` field is refused.
- **S4** — `upgrade-check` reads the same inventory by default (`upgrade_source: config`, personal key) and Infisical when `upgrade_source: infisical` or `--source infisical`; the Infisical project id is required only then. With source config and no environments configured, it walks every environment of the inventory.
- **S5** — `/release:upgrade-check`, `/release:ship`, `/release:deploy-setup` and the docs describe the local configuration first and Infisical as the option; the default change is documented as breaking (`source: env` must now be explicit).

## Tasks

| ID | Specs | Route | Status | Commit |
|---|---|---|---|---|
| T1 | S1, S2, S3 — `deploy.Inventory` + `ConfigSource`, default `source: config`, repo key `app` | inline | done | 404ed9e |
| T2 | S4 — upgrade-check over the inventory, `upgrade_source`, `--source` | inline | done | e730b74 |
| T3 | S5 — commands and docs | inline | done | 01df94c |

Risk: item 2 (credentials: password from an environment variable) and item 3 (the default of `source` changes).

## Log

- **L1 (2026-12-03, user):** "si sacaramos la dependencia de infisical que necesitariamos? como quedarian las configuraciones de los repos y global?" — then: "ok no lo saques pero deja como default la configuracion local y como opcion infisical".
- **L2 (design):** the inventory is global because upgrade-check runs outside any repository and needs one list of what is deployed where; a repository target only picks its instance (`environment` + `app`). Assumption: one `ssh_auth` for all servers, as with Infisical today. `upgrade_environments` defaults to empty: Infisical then walks the four default environments, config walks the inventory's.
- **L3 (evidence):** RED observed for the inventory, source config in upgradecheck and the CLI (`--source`, default), and the docs prose test; the compose source-config test was written before the wiring but its RED run was not captured. The default change broke the deployrun fixtures, which now set `source: env` explicitly (the documented migration). Full suite green (packages re-run alone after a machine sleep inflated the timings).
- **Next:** independent verifier over S1–S5 (risk items 2 and 3), then report.
