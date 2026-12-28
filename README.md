# DeepSwarm

<p align="center">
  <img src="site-src/assets/deepswarm-logo-transparent.png" alt="DeepSwarm — Plan High, Execute Cheap" width="460">
</p>

**Plan high. Execute cheap.** Zero-dependency **Go 1.25** supervisor CLI + local **Bloodlang** plan validator (`deepswarm-plan-check`) for running parallel **DeepSeek V4.1 Flash** worker waves over OpenRouter from **Claude Code (`claude`)**, **Codex (`codex`)**, and **Antigravity (`agy`)**.

Live docs & interactive flow: **[deepswarm.wynter.ai](https://deepswarm.wynter.ai)**

---

## Install

### npm (macOS, Linux & Windows — native Go + Bloodlang binary)
```bash
npm install -g deepswarm
deepswarm skill --install
```

### Shell script (macOS & Linux verified tarball)
```bash
curl -fsSL https://deepswarm.wynter.ai/install.sh | sh
```

### Go toolchain (`1.24+`)
```bash
go install github.com/WynterJones/deepswarm/cmd/deepswarm@latest
```

### From source (Go + optional Bloodlang companion)
```bash
git clone https://github.com/WynterJones/deepswarm.git
cd deepswarm
just install
deepswarm doctor
```

---

## Four Swarm Speeds

| Mode | Workers | Default Cap | Retries | Reasoning | Best For |
| --- | ---: | ---: | ---: | --- | --- |
| `normal` | `4` | `$0.25` | `2` | `low` | Default supervisor slices, audits, targeted refactors |
| `turbo` | `12` | `$0.75` | `2` | `off` | Fast parallel drafts, docs, extractions, multi-lens reviews |
| `insane` | `32` | `$1.50` | `2` | `off` | Large independent specs, style libraries, test sweeps |
| `army` | `64` | `$3.00` | `3` | `off` | Maximum parallel wave — **requires `gate_cmd` + disjoint `files`** |

---

## Why DeepSwarm Works (Lessons Built Into the Engine)

1. **Supervisor over chaotic chat swarms:** Workers never talk to each other or dump raw transcripts into your main agent's context. Your frontier planner reads back a ~200-token `summary.json`, `digest.md`, and optional `reduce` synthesis.
2. **Bloodlang + Go dual preflight before `$0.00` is spent:** `deepswarm-plan-check` (native 270 KB Bloodlang binary, mirrored identically in Go `JobSpec.Validate()`) rejects path traversal, duplicate IDs, case-folded collisions (`./Shared.go` vs `shared.go`), and directory-prefix overlaps (`src/auth/` vs `src/auth/login.go`).
3. **Read-only `inputs` + static cached prefix + warm canary:** Shared contracts live in `system` / `context_file`; task-specific files load via `inputs` (`<file path="...">`). DeepSwarm sets sticky `session_id` shards and runs Task 0 as a warm-cache preflight canary before releasing full concurrency.
4. **Atomic pre-call USD budget reservation:** Reserves worst-case token spend *before* each HTTP call, distinguishes transient OpenRouter `openrouter_in_flight_budget` `402`s (retrying with `Retry-After` + full jitter) from true credit exhaustion, and finishes local `$0` gates on already-paid responses when the cap is reached.
5. **Atomic staging & injection-safe process-group gates:** Supports `raw`, `json`, and multi-file `delim` (`out_files` mapping `<<<COMPONENT>>>` directly to clean files). Candidate outputs stage to temporary files and atomically `os.Rename` only when `gate_cmd` exits `0`.
6. **Resume & A/B Eval built in:** Re-run interrupted waves at `$0` for completed slices with `--resume`, or compare models/modes head-to-head with `deepswarm eval`.

---

## Quick Start

```bash
# 1. Save & verify your OpenRouter key once (~/.config/deepswarm/env, 0600)
pbpaste | deepswarm set-key
deepswarm doctor

# 2. Scaffold a vertical-slice job manifest (or pull ready parallel lanes from Bleeds .bleeds/)
deepswarm plan --mode normal --out job.json
# Or directly from Bleeds:
deepswarm run --from-bleeds --mode turbo --gate "go test ./..." --dry-run

# 3. Run zero-network Bloodlang preflight + dry run
deepswarm-plan-check job.json
deepswarm run --spec job.json --dry-run

# 4. Execute gated wave (or resume an interrupted wave)
deepswarm run --spec job.json
deepswarm run --spec job.json --resume

# 5. Compare modes or models with a measured scorecard
deepswarm eval --spec job.json --modes normal,turbo --runs 1
```

## Multi-File Vertical Slice Example (`format: "delim"`)

```json
{
  "name": "ui-slices",
  "mode": "turbo",
  "system": "Emit clean TypeScript modules inside <<<CODE>>> and <<<TEST>>> markers.",
  "format": "delim",
  "delimiters": ["CODE", "TEST"],
  "gate_cmd": "npx tsc --noEmit {{out.CODE}} {{out.TEST}}",
  "out_dir": "deepswarm-out",
  "reduce": {
    "prompt": "Summarize exported components and edge cases in 8 bullets.",
    "out_file": "synthesis.md"
  },
  "tasks": [
    {
      "id": "badge",
      "files": ["ui/Badge.tsx", "ui/Badge.test.ts"],
      "inputs": ["tsconfig.json"],
      "out_files": {
        "CODE": "ui/Badge.tsx",
        "TEST": "ui/Badge.test.ts"
      },
      "prompt": "Build a status Badge component and unit test."
    }
  ]
}
```

## Measured Live Runs (`deepseek/deepseek-v4.1-flash-1214`)
- **221 `DESIGN.md` design-system specifications** + 388 Chrome preview renders: **`$0.50` total**
- **96 strict-typed React/TSX UI components** (`41k` LOC, `0` TypeScript or lint errors): **`$0.07` total**

## License
MIT — Created by [Wynter Jones](https://wynter.ai).
