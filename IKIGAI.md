# IKIGAI — DeepSwarm

## Why This Exists
Frontier models (Claude Opus, GPT-5/Codex, Gemini Pro) excel at architectural judgment, vertical-slice planning, and final spec review, while burning slow and expensive when asked to grind through dozens of independent files. DeepSwarm splits the loop cleanly: **one planner designs disjoint slices and zero-token local gates**, and **4 to 64 DeepSeek V4.1 Flash workers execute in parallel over OpenRouter** for pennies.

## Who It Serves
Builders running Antigravity (`agy`), Claude Code (`claude`), or Codex (`codex`) who want parallel worker batches without context-window pollution, file collisions, or surprise API spend.

## Core Boundaries
- **Go (`cmd/deepswarm`, `internal/`):** Zero-dependency stdlib binary handling HTTPS/TLS to OpenRouter, pre-call USD budget reservations, sticky-session cache affinity, warm-cache canary preflight, process-group-isolated local gates, surgical repair loops, `--resume`, `reduce`, and `eval`.
- **Bloodlang (`blood/src/main.blood`):** Local zero-network preflight binary (`deepswarm-plan-check`) enforcing disjoint file/directory ownership, path traversal bans, numeric bounds, and `army`-mode gate requirements before a single network byte is sent.
- **`[PLAY]` Open Source Tool:** Zero hosted backend, zero user accounts, zero COGS. Bring your own `OPENROUTER_API_KEY`.
