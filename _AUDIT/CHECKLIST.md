# Project Checklist

> Human-readable big-picture standards, **big plans**, and **future roadmap** for **deepswarm** (`go`). Keep concise (<=30 items) — granular execution tasks belong in Bleeds (`.bleeds/`). Use `[x]` done, `[ ]` pending, or `[-]` skipped (excluded from completion %).

## Foundation
- [x] Farmwork v3 initialized (`.farmwork.json` & `AGENTS.md`)
- [x] `justfile` maintained with accurate dev, lint, test, and build recipes
- [-] Active agent tasks & dependencies tracked in Bleeds (`bd ready` / `bd close`)
- [x] README documents local setup and architecture
- [x] Environment variables documented in `.env.example`

## Quality & Testing
- [x] Automated test suite runs cleanly via `farmwork_gates`
- [x] Linter / static analysis passes with zero errors
- [x] Production build succeeds cleanly
- [x] Implicit state machines (boolean flag clusters, loose status strings) audited and modeled with native types/enums

## Security & Shipping
- [x] Secrets excluded via `.gitignore` and never committed
- [x] Error handling & logging verified for production paths
- [x] Deployment / release workflow verified

## Big Plans & Future Roadmap
<!-- Concise big plans & future roadmap items for humans. Link Bleeds epics with `(beads: <id>)`; keep granular task breakdowns in Bleeds. -->
