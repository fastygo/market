# Documentation map

| Document | What it covers |
| --- | --- |
| [README.md](../README.md) | what the market is, quickstart, build variants, configuration, payment and mail setup |
| [CONTRIBUTING.md](../CONTRIBUTING.md) | workflow, the gate before a push, what never goes into the repo |
| [AGENTS.md](../AGENTS.md) | architecture rules for coding agents and humans |
| [HANDOFF.md](../HANDOFF.md) | orientation for a new backend engineer: layout, money path, what is real and what is a stub |
| [CHANGELOG.md](../CHANGELOG.md) | releases and unreleased changes |
| [deploy/README.md](../deploy/README.md) | systemd, env file, Caddy edge, UI language, stores and releases, update and rollback |
| [deploy/market.env.example](../deploy/market.env.example) | every environment variable with placeholders |
| [docs/managed.md](managed.md) | managed API `/api/v1` and MCP `/mcp`: access, scopes, coverage |
| [docs/migration-from-pocketbase.md](migration-from-pocketbase.md) | ADR-0040 migration: table mapping, `pb:import` / `pb:verify`, cut-over runbook and its production corrections |
| [scripts/README.md](../scripts/README.md) | what each script does and which ones exist only for the PocketBase import |
| [.project/README.md](../.project/README.md) | design record: plan, SLOs, open questions, ADR index |

The `.project/` folder is design history: ADRs are never deleted, superseded ones say so in their
status line. `.project/loadtest/` and `.project/reference/medusa/` are measurements and references
from the PocketBase era, kept for comparison.
