# infisical-source-provider

Objective: extract Infisical from ssh-compose/upgrade-check into an optional `release-infisical` source provider. Branch: `feature/infisical-source-provider` (off develop). Delivery: ask-on-risk. Runner: `go test ./...` (+ gofmt, go vet, go build).
Design: `docs/superpowers/specs/2026-12-14-infisical-source-provider-design.md` · Plan: `docs/superpowers/plans/2026-12-14-infisical-source-provider.md`

## Specs

- S1. "vamos a separar la funcionalidad de infisical en un provider de nerv, que me permita instalarlo al momento de instalar/actualizar nerv" — scoped by L3/L4 to nerv-release: "si el unico que lo usa es nerv-release que pida activarlo ahi, su instalacion debe estar a cargo de nerv o de la extension que lo use".
- S2. Provider choice asked "al momento de configurar nerv y/o cada extension, solamente, tambien al inicializar el repo" (default vs infisical vs any other provider).
- S3. "insical debe correr con el flag expand = true".
- S4. "nerv debe poder eliminar las configuraciones antiguas una vez actualizada y/o migrada" (this project: the old Infisical keys only).
- S5. (deferred to project 2) "nerv debe dar opcion de guardar las configuraciones en forma global o en el repo (en los casos que este este inicializado)"; "debe dejarme inicializar el repo, cada configuracion del repo 'pisa' la global".

## Tasks

| ID | Specs | Route | Status | Commit |
|---|---|---|---|---|
| T1 expand=true | S3 | inline | done | e5c6b5a |
| T2 source slot + release-infisical provider | S1 | inline | done | c33b6ac |
| T3 ssh-compose via ProviderSource | S1 | inline | done | ff3afcf |
| T4 upgrade-check via ProviderSource | S1 | inline | done | 2f9e375 |
| T5 manifest cleanup + refuse old keys | S4 | inline | done | c5daea4 |
| T6 migrate old user keys | S4 | inline | done | de5a8da |
| T7 install offers optional provider | S1 | inline | done | 6ce543c |
| T8 configure asks source when active | S2 | inline | done | 292aa63 |
| T9 prose + docs | S1,S2 | inline | done | d58c765 |

Risk: item 3 (config format / personal keys consumed by users: T5, T6), item 5 (installer: T7).

## Log

- L1 (2026-12-14) user request: "vamos a separar la funcionalidad de infisical en un provider de nerv, que me permita instalarlo al momento de instalar/actualizar nerv y si está instalada que pregunte en cada fase que se utilice si usar la forma por default o infisical o cualquier otro provider de nerv. lo mismo debe pasar con las extensiones task y release. insical debe correr con el flag expand = true. nerv debe poder eliminar las configuraciones antiguas una vez actualizada y/o migrada. nerv debe dar opcion de guardar las configuraciones en forma global o en el repo (en los casos que este este inicializado)"
- L2 (2026-12-14) user: "2. al momento de configurar nerv y/o cada extension, solamente, tambien al inicializar el repo 3. deben tener esta misma funcionalidad con respecto a infisical ... 6. si, debe dejarme inicializar el repo, cada configuracion del repo 'pisa' la global"
- L3 (2026-12-14) user: "si el unico que lo usa es nerv-release que pida activarlo ahi, su instalacion debe estar a cargo de nerv o de la extension que lo use"
- L4 (2026-12-14) user chose approach A ("vamos por A por ahora"); design approved ("ok, dejemoslo asi").
- L5 Finding: nerv core has no Infisical code; implementation is in nerv-release (`internal/deploy/source.go:119` had `--expand=false`). develop is behind release/2.1.0 (no overlap with this feature's files).
- L6 (2026-12-15): all 9 tasks done; full gate green (gofmt, vet, build, go test ./... 28/28). Final whole-branch review (Opus): ready with fixes; Important fixed in 71b7fe6 (missing infisical.project_id refused before the run) plus a deploy-level moved-key test; 7 minors deferred (ledger). Engram mirror pending (Engram resolves to nerv-gentle-ai, not this repo). Next: push/PR is the user's decision.
