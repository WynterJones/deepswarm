---
name: deepswarm
description: "Run DeepSwarm (`deepswarm` Go CLI + optional Bloodlang `deepswarm-plan-check` validator + `bleeds`/`bd` task sync) for Plan High, Execute Cheap parallel DeepSeek V4.1 Flash worker swarms on OpenRouter. Trigger whenever the user says 'deepswarm', 'deepswam', 'deep swarm', 'run deepswarm', 'use deepswarm', 'deepseek swarm', 'flash swarm', 'normal/turbo/insane/army', or says 'build a plan and then deepswarm on it'."
---

# DeepSwarm — Plan High, Execute Cheap

One frontier planner (**Claude Code / Codex / Antigravity**) designs the spec, disjoint file lanes, read-only `inputs`, and `$0` verification gates. **DeepSwarm** fans out 4 to 64 **DeepSeek V4.1 Flash** workers over OpenRouter, automatically claiming and closing linked **Bleeds / Beads** (`.bleeds/`) tasks on pass and returning a ~200-token `summary.json` + `digest.md`.

## 1. Automatic Bleeds Integration (`.bleeds/`)
- Whenever `.bleeds/` exists in the workspace, check `bleeds ready --lanes` first.
- Run ready parallel-safe Bleeds lanes directly with `deepswarm run --from-bleeds --mode turbo --gate "<cmd>"` (or export first via `deepswarm plan --from-bleeds --out /tmp/job.json --force`).
- When planning new multi-slice work in a `.bleeds/` repo, file slices with `bleeds create "<title>" --lane <lane> --paths "<files>" --acceptance "<gate>"` so DeepSwarm claims (`bleeds claim`), closes winners (`bleeds close`), and reopens + comments stderr on failures automatically.

## 2. Two Ways to Trigger (No Extra Skill Needed)
- **Plan First, Then Swarm** *(e.g. "let's build a plan first", `/plan`, or `!grill`, then "deepswarm army on it")*: File slices (in Bleeds if `.bleeds/` exists) and write `job.json`, validate offline with `deepswarm-plan-check` + `deepswarm run --dry-run` (`$0.00`), show slice count, `gate_cmd`, and budget cap, and wait for approval before running.
- **Direct Swarm** *(e.g. "deepswarm army on ready tasks" or "deepswarm turbo 40 tests")*: Check `bleeds ready --lanes` or slice automatically with a static `system` contract, disjoint `files`, and a `$0` `gate_cmd`, validate with `deepswarm-plan-check`, execute `deepswarm run`, and report `digest.md`.

## 3. Modes

| Mode | Workers | Default Cap | Retries | Reasoning | Use For |
| --- | ---: | ---: | ---: | --- | --- |
| `normal` | 4 | `$0.25` | 2 | `low` | Default supervisor slices, audits, targeted code tasks |
| `turbo` | 12 | `$0.75` | 2 | `off` | Fast parallel drafts, docs, extractions, multi-lens reviews |
| `insane` | 32 | `$1.50` | 2 | `off` | Large independent specs, style packs, test matrices |
| `army` | 64 | `$3.00` | 3 | `off` | Max wave — **requires `gate_cmd` + disjoint `files` on every task** |

## 4. Commands

```bash
export PATH="$HOME/.local/bin:$PATH"
deepswarm doctor
deepswarm run --from-bleeds --mode turbo --gate "go test ./..." --dry-run
deepswarm run --from-bleeds --mode turbo --gate "go test ./..."
deepswarm plan --from-bleeds --mode army --gate "go test ./..." --out /tmp/job.json --force
deepswarm run --spec /tmp/job.json --resume
deepswarm eval --spec /tmp/job.json --modes normal,turbo --runs 1
```

Configure `OPENROUTER_API_KEY` in `~/.config/deepswarm/env` (`OPENROUTER_API_KEY=sk-or-v1-...`) or export `OPENROUTER_API_KEY` in your shell.
