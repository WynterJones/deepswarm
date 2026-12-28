# NEVER — DeepSwarm Refusals

## Global UI & Engineering Refusals
- **NEVER** ship horizontal page overflow (`scrollWidth > innerWidth`) at `320px`, `375px`, `768px`, or `1440px`.
- **NEVER** split a single-word brand logo (`DEEPSWARM`) into two letter fill colors — all 9 letters share one unified crisp white fill inside the sticker lockup.
- **NEVER** ship flat lifeless primary buttons, generic AI eyebrow labels above every heading, thick left accent bars on cards, or bottom/left active tab bars (use solid high-contrast fills for active tabs).
- **NEVER** set prose headings in monospace or leave 1-word orphan tails under centered subheadlines (`text-wrap: balance`).
- **NEVER** ship two footers or omit `<wynter-ecosystem theme="dark">` directly above the single `"Created by Wynter Jones"` footer.
- **NEVER** add `.github/workflows/*.yml` (all verification and release builds run locally via `just`).

## Project-Specific Refusals
- **NEVER** use Bloodlang for TLS, HTTPS, or OpenRouter network calls (`blood` is pre-alpha for crypto/TLS; keep network calls in Go stdlib and local plan validation in Blood).
- **NEVER** hardcode, log, or commit an `OPENROUTER_API_KEY` (`sk-or-v1-...`).
- **NEVER** interpolate raw task IDs or file paths directly into `bash -c` source strings (always bind `DEEPSWARM_OUT` and `DEEPSWARM_ID` via process environment variables).
- **NEVER** reference private infrastructure hostnames, Tailscale IPs, or unrelated internal/client repositories in this public repo or on `deepswarm.wynter.ai`.
