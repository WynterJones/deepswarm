# VERIFY — DeepSwarm Critical Laws

Every release of `deepswarm`, `deepswarm-plan-check`, and `deepswarm.wynter.ai` must satisfy these deterministic checks:

1. **Go & Blood Validator Parity (`go test -race ./...` + `blood test`):**
   - Both `JobSpec.Validate()` and `deepswarm-plan-check` reject `./a.go` vs `a.go`, directory-prefix overlaps (`src/auth/` vs `src/auth/login.go`), path traversal (`../`), colliding `out_file`/`out_files`, reserved metadata filenames (`summary.json`, `results.jsonl`, `digest.md`), negative/runaway budgets, and `army` plans missing `gate_cmd` or `files`.
2. **Pre-Call Budget Reservation & Paid Work Preservation:**
   - Every HTTP call atomically reserves estimated worst-case prompt + completion cost before dispatch and settles actual `usage.cost` (including partial billed usage on empty/truncated responses).
   - Crossing `budget_usd` stops admitting new calls while allowing in-flight paid responses to finish their local `$0` `gate_cmd`. Partial budget-halted runs exit with status `3` (never `0`).
3. **Atomic Artifact Staging & Injection-Safe Gates:**
   - Candidate outputs stage to temporary files and atomically `os.Rename` to final paths only after `gate_cmd` exits `0`.
   - `gate_cmd` receives paths via environment variables (`DEEPSWARM_OUT`, `DEEPSWARM_ID`, `DEEPSWARM_OUT_<SECTION>`) and runs in an isolated process group (`Setpgid: true`) with bounded 64 KB output capture.
4. **Public Repo & Site Hygiene:**
   - Zero secrets, zero `.github/workflows/*.yml`, zero private hostnames or unrelated internal project names anywhere in the repository.
   - `deepswarm.wynter.ai` passes `never-check.mjs` and `bloodline check` at `375px`, `768px`, and `1440px` with `0` horizontal overflow and `0` console/network errors.
