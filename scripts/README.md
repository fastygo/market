# scripts

| Script | Use | Status |
| --- | --- | --- |
| `dev.sh` | `make dev`: local run with demo data in `storage/dev` | current |
| `smoke.sh <market> [pb_data]` | CI smoke: fresh SQLite or PostgreSQL, fake-gateway purchase, cabinets, managed API auth, MCP; `HEADLESS=1` for the headless build | current |
| `verify.sh` | hygiene gate (secrets, PII, Cyrillic, UI8Kit rules, templ, CSS, EditorY) plus vet and race tests; `make verify` runs it with the rest of CI | current |
| `ui8px.sh` | ui8px 8+4 gate on the panel views (built from ui8kit/ui8px-cli) | current |
| `ui8kit.sh` | reinstall the pinned UI8Kit templ kit | current |
| `editor.sh` | build or check the EditorY island | current |
| `uisem/`, `fontver/`, `designgen/` | generators behind `make css` and `make design` | current |
| `pbport/` | generated the first migration and `internal/pbimport/mapping_gen.go` from the PocketBase schema; the migration is released, do not regenerate it with changes | PocketBase import, keep |
| `rehearse-import.sh`, `rehearse/` | import rehearsal: builds the PocketBase market from commit 1536e70 (`rehearse/build-pocketbase.sh`), plays money flows, runs `pb:import` and `pb:verify`; CI runs it on PostgreSQL | PocketBase import and rollback drills, keep |

The PocketBase-only tools stay as long as a `pb_data` may still be imported or a server may roll
back to the PocketBase binary (`docs/migration-from-pocketbase.md`, "Rollback"). The Medusa
reference generator lives with its output in `.project/reference/medusa/`.
