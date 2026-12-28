---
name: deepswarm
description: "Run DeepSwarm (`deepswarm` Go CLI + optional Bloodlang `deepswarm-plan-check` validator) for Plan High, Execute Cheap parallel DeepSeek V4.1 Flash worker swarms on OpenRouter. Trigger whenever the user says 'deepswarm', 'deepswam', 'deep swarm', 'run deepswarm', 'use deepswarm', 'deepseek swarm', 'flash swarm', 'normal/turbo/insane/army', or says 'build a plan and then deepswarm on it'."
---

# DeepSwarm — Plan High, Execute Cheap

One frontier planner (**Claude Code / Codex / Antigravity**) designs the spec, disjoint file lanes, read-only `inputs`, and `$0` verification gates. **DeepSwarm** fans out 4 to 64 **DeepSeek V4.1 Flash** workers over OpenRouter and returns a compact ~200-token `summary.json` + `digest.md` — keeping your main context window clean.

## 1. Two Ways to Trigger (No Extra Skill Needed)

- **Plan First, Then Swarm** *(e.g. "let's build a plan first", `/plan`, or `!grill`, then "deepswarm army on it")*: Write `job.json`, validate offline with `deepswarm-plan-check` + `deepswarm run --dry-run` (`$0.00`), show slice count, `gate_cmd`, and budget cap, and wait for approval before running.
- **Direct Swarm** *(e.g. "deepswarm army 40 tests for these packages")*: Run the High-Plan slicing + `$0` gate setup automatically first (never fire blind workers), validate with `deepswarm-plan-check`, execute `deepswarm run`, and report `digest.md`.

## 2. Modes

| Mode | Workers | Default Cap | Retries | Reasoning | Use For |
| --- | ---: | ---: | ---: | --- | --- |
| `normal` | 4 | `$0.25` | 2 | `low` | Default supervisor slices, audits, targeted code tasks |
| `turbo` | 12 | `$0.75` | 2 | `off` | Fast parallel drafts, docs, extractions, multi-lens reviews |
| `insane` | 32 | `$1.50` | 2 | `off` | Large independent specs, style packs, test matrices |
| `army` | 64 | `$3.00` | 3 | `off` | Max wave — **requires `gate_cmd` + disjoint `files` on every task** |

## 3. Workflow

1. **Lock the contract & slice vertically:** Give every task non-overlapping `files: [...]` and pass any read-only files workers need to see via `inputs: [...]`.
2. **Keep `system` static:** Shared instructions and types go in `system` or `context_file` for prompt cache hits.
3. **Attach a `$0` `gate_cmd`:** Gate every output with a real compiler, test, linter, or `jq` check (`{{out}}`, `{{id}}`, or `{{out.SECTION}}` when `"format": "delim"` + `"out_files"` is used). Candidate drafts promote atomically only when the gate passes.
4. **Read `summary.json` + `digest.md`:** Review winners on standards and spec compliance instead of rewriting failed drafts from scratch.

## 4. Commands

```bash
export PATH="$HOME/.local/bin:$PATH"
deepswarm doctor
deepswarm modes
deepswarm plan --mode normal --out /tmp/job.json --force
deepswarm run --spec /tmp/job.json --dry-run
deepswarm run --spec /tmp/job.json
deepswarm run --spec /tmp/job.json --resume
deepswarm eval --spec /tmp/job.json --modes normal,turbo --runs 1
```

Configure `OPENROUTER_API_KEY` in `~/.config/deepswarm/env` (`OPENROUTER_API_KEY=sk-or-v1-...`) or export `OPENROUTER_API_KEY` in your shell.
