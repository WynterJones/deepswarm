# deepswarm — Agent Instructions

Uses **Farmwork v3** (`.mcp.json` → `farmwork mcp`), **Bleeds** (`.bleeds/`), and a maintained **`justfile`**.

## Workflow Rules
1. **Checklists = Humans & Big Picture (`_AUDIT/CHECKLIST.md`):** Keep concise (<=30 items) so humans can scan standards, **big plans**, and **future plans** at a glance. When the user says "big plan" or mentions a future plan, add one concise item under `## Big Plans & Future Roadmap` and link its Bleeds epic (`beads: <id>`). NEVER put granular tasks in the checklist.
2. **Bleeds = Agents & Execution (`.bleeds/`):** Break active work into granular tasks and dependencies in Bleeds (`bd ready` → claim → close, or `farmwork_bleeds`). Graduate plan steps via `farmwork_plan` (`to-beads`), which links the Bleeds epic back to the checklist; closing that epic checks the item off.
3. **Plan first:** Save non-trivial specs to `_PLANS/` via `farmwork_plan` (`create`) and confirm before large edits.
4. **Maintain `justfile`:** Run `just --list` / `just check`; update `justfile` whenever scripts change.
5. **Explicit state machines:** Avoid boolean flag explosions (`isLoading`/`isError`/`isSaving`) and loose status strings. Model lifecycles with native language types/enums and guarded transitions — no state-machine library required.
6. **Verify before shipping:** Run `farmwork_gates` (lint, test, build, security), verify non-trivial diffs in a fresh read-only subagent, only parallelize strictly disjoint `lanes` (`farmwork://standards`), keep modules under 700 lines, preserve "why" comments, plant tangents in `_AUDIT/GARDEN.md`, and refresh `_AUDIT/FARMHOUSE.md` with `farmwork_audit`.
7. **Wynter Analytics:** Any web app on `wynter.ai` / `*.wynter.ai` must include `<script defer data-domain="<host>,all.wynter.ai" src="https://stats.wynter.ai/js/script.outbound-links.tagged-events.js"></script>` in `<head>` (allowing `https://stats.wynter.ai` in CSP) and register `<host>` with `wynter-analytics add <host>`.

## Commands (`go`)
- **Justfile:** `just --list` · `just check` · `just ready`
- **Lint:** `go vet ./...`
- **Test:** `go test ./...`
- **Build:** `go build ./...`

## MCP Tools (`farmwork`)
`farmwork_status` · `farmwork_audit` (incl. lazy `security`/`performance`/`accessibility`/`code-quality` pillars) · `farmwork_gates` · `farmwork_bleeds` (agent tasks) · `farmwork_checklist` (human big plans & standards) · `farmwork_just` · `farmwork_garden` · `farmwork_plan`
