package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/WynterJones/deepswarm/internal/openrouter"
	"github.com/WynterJones/deepswarm/internal/runner"
)

//go:embed skill_embed.md
var embeddedSkillMD string

const Version = "0.2.0"

// ExitError carries an explicit process exit status (1 = task failures, 2 = invalid usage/plan, 3 = incomplete budget/cancelled run).
type ExitError struct {
	Code int
	Msg  string
}

func (e *ExitError) Error() string { return e.Msg }

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd := os.Args[1]
	args := os.Args[2:]

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var err error
	switch cmd {
	case "run":
		err = cmdRun(ctx, args)
	case "eval", "bench":
		err = cmdEval(ctx, args)
	case "ask":
		err = cmdAsk(ctx, args)
	case "credits":
		err = cmdCredits(ctx, args)
	case "models":
		err = cmdModels(ctx, args)
	case "modes":
		cmdModes()
		return
	case "skill":
		err = cmdSkill(args)
	case "doctor":
		err = cmdDoctor(ctx, args)
	case "version", "--version", "-v":
		cmdVersion()
		return
	case "init", "plan":
		err = cmdInit(args)
	case "-h", "--help", "help":
		usage()
		return
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n\n", cmd)
		usage()
		os.Exit(2)
	}
	if err != nil {
		var ee *ExitError
		if errors.As(err, &ee) {
			fmt.Fprintf(os.Stderr, "error: %s\n", ee.Msg)
			os.Exit(ee.Code)
		}
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Printf(`deepswarm v%s — Plan High, Execute Cheap supervisor runner (Go + Bloodlang plan-check)
Works identically from Antigravity (agy), Claude Code (claude), and Codex (codex).

Commands:
  deepswarm modes                             Show normal / turbo / insane / army presets
  deepswarm plan [--from-bleeds] [flags]      Write a Plan-High manifest (or pull ready Bleeds lanes)
  deepswarm run [--spec f | --from-bleeds]    Validate (Blood + Go) and execute gated swarm (auto-syncs Bleeds)
  deepswarm eval --spec job.json [flags]      Benchmark pass rate, cost, cache hit %%, and p95 latency
  deepswarm ask --prompt "..." [flags]        Single cheap worker call (reads stdin if omitted)
  deepswarm credits [--key-env VAR]           Check live OpenRouter usage and remaining limit
  deepswarm models [--filter deepseek]        List OpenRouter models and $/1M pricing
  deepswarm skill [--install] [--force]       Print or install SKILL.md for Claude Code, Codex, and AGY
  deepswarm doctor [--key-env VAR]            Verify Go binary, Blood plan-check, and OpenRouter key
  deepswarm version                           Print version and platform details

Modes:
  normal   4 workers · $0.25 cap · reasoning low  (supervisor default)
  turbo   12 workers · $0.75 cap · reasoning off  (fast parallel drafts/audits)
  insane  32 workers · $1.50 cap · reasoning off  (heavy batch waves)
  army    64 workers · $3.00 cap · reasoning off  (max wave, gate_cmd + disjoint files required)

Key env:
  OPENROUTER_API_KEY (override with --key-env)
`, Version)
}

func cmdVersion() {
	bloodStatus := "not installed (Go validator active)"
	if bin, err := exec.LookPath("deepswarm-plan-check"); err == nil {
		bloodStatus = bin
	}
	fmt.Printf("deepswarm %s (%s %s/%s)\nblood-validator: %s\n",
		Version, runtime.Version(), runtime.GOOS, runtime.GOARCH, bloodStatus)
}

func cmdModes() {
	for _, name := range []string{"normal", "turbo", "insane", "army"} {
		m := runner.Modes[name]
		fmt.Printf("%-8s workers=%-2d  budget=$%-4.2f  retries=%d  reasoning=%-4s  %s\n",
			m.Name, m.Concurrency, m.BudgetUSD, m.Retries, m.Reasoning, m.Description)
	}
}

func getClient(keyEnv string) (*openrouter.Client, error) {
	if keyEnv == "" {
		keyEnv = "OPENROUTER_API_KEY"
	}
	k := readConfigKey(keyEnv)
	if k == "" {
		k = strings.TrimSpace(os.Getenv(keyEnv))
	}
	if k == "" {
		return nil, fmt.Errorf("%s is not set (configure ~/.config/deepswarm/env or export %s)", keyEnv, keyEnv)
	}
	return openrouter.NewClient(k), nil
}

func readConfigKey(keyName string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(home, ".config", "deepswarm", "env"))
	if err != nil {
		return ""
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if ok && strings.TrimSpace(k) == keyName {
			val := strings.Trim(strings.TrimSpace(v), `"'`)
			if val != "" {
				return val
			}
		}
	}
	return ""
}

func cmdSkill(args []string) error {
	fs := flag.NewFlagSet("skill", flag.ContinueOnError)
	install := fs.Bool("install", false, "install SKILL.md into ~/.agents/skills/deepswarm and link ~/.claude/skills/deepswarm")
	force := fs.Bool("force", false, "overwrite existing SKILL.md if already present")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !*install {
		fmt.Print(embeddedSkillMD)
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return errors.New("cannot resolve user home directory")
	}
	sharedDir := filepath.Join(home, ".agents", "skills", "deepswarm")
	skillFile := filepath.Join(sharedDir, "SKILL.md")
	if err := os.MkdirAll(sharedDir, 0o755); err != nil {
		return err
	}
	if _, statErr := os.Stat(skillFile); os.IsNotExist(statErr) || *force {
		if err := os.WriteFile(skillFile, []byte(embeddedSkillMD), 0o644); err != nil {
			return err
		}
		fmt.Printf("installed %s (Codex + Antigravity)\n", skillFile)
	} else {
		fmt.Printf("kept existing %s (pass --force to overwrite)\n", skillFile)
	}

	claudeSkills := filepath.Join(home, ".claude", "skills")
	if err := os.MkdirAll(claudeSkills, 0o755); err == nil {
		linkPath := filepath.Join(claudeSkills, "deepswarm")
		if _, lErr := os.Lstat(linkPath); os.IsNotExist(lErr) {
			if err := os.Symlink(sharedDir, linkPath); err == nil {
				fmt.Printf("linked %s -> %s (Claude Code)\n", linkPath, sharedDir)
			}
		}
	}
	return nil
}

// runBloodPlanCheck validates the effective JSON payload with the companion Bloodlang binary when present.
func runBloodPlanCheck(effectiveSpec runner.JobSpec) error {
	bin, err := exec.LookPath("deepswarm-plan-check")
	if err != nil {
		fmt.Fprintln(os.Stderr, "[plan-check] deepswarm-plan-check not on PATH; enforced Go parity validator")
		return nil
	}
	tmp, err := os.CreateTemp("", "deepswarm-effective-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	data, err := json.Marshal(effectiveSpec)
	if err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	tmp.Close()

	out, err := exec.Command(bin, tmpName).CombinedOutput()
	if err != nil {
		return &ExitError{Code: 2, Msg: fmt.Sprintf("blood plan-check failed:\n%s", strings.TrimSpace(string(out)))}
	}
	if s := strings.TrimSpace(string(out)); s != "" {
		fmt.Fprintln(os.Stderr, "[blood]", s)
	}
	return nil
}

func cmdDoctor(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	keyEnv := fs.String("key-env", "OPENROUTER_API_KEY", "env var holding OpenRouter API key")
	if err := fs.Parse(args); err != nil {
		return err
	}

	fmt.Printf("1. deepswarm CLI:       ok (v%s %s/%s)\n", Version, runtime.GOOS, runtime.GOARCH)
	if bin, err := exec.LookPath("deepswarm-plan-check"); err == nil {
		probe := runner.JobSpec{
			Mode:  "normal",
			Tasks: []runner.TaskSpec{{ID: "probe", Prompt: "ok", Files: []string{"a.go"}}},
		}
		if err := runBloodPlanCheck(probe); err != nil {
			fmt.Printf("2. blood plan-check:    FAIL (%v)\n", err)
			return err
		}
		fmt.Printf("2. blood plan-check:    ok (%s)\n", bin)
	} else {
		fmt.Printf("2. blood plan-check:    optional companion not on PATH (Go parity validator active)\n")
	}

	if bBin := runner.FindBleedsBin(); bBin != "" {
		ws := "no .bleeds/ in current dir"
		if runner.HasBleedsWorkspace("") {
			ws = ".bleeds/ active in workspace"
		}
		fmt.Printf("3. bleeds task store:   ok (%s · %s)\n", bBin, ws)
	} else {
		fmt.Printf("3. bleeds task store:   optional (bleeds/bd not on PATH)\n")
	}

	c, err := getClient(*keyEnv)
	if err != nil {
		fmt.Printf("4. openrouter key:      missing (%s not set)\n", *keyEnv)
		return nil
	}
	ki, err := c.KeyStatus(ctx)
	if err != nil {
		fmt.Printf("4. openrouter key:      FAIL (%v)\n", err)
		return err
	}
	fmt.Printf("4. openrouter key:      ok (usage=$%.4f remaining=$%.4f free_tier=%v)\n",
		ki.Usage, ki.LimitRemaining, ki.IsFreeTier)
	return nil
}

func cmdCredits(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("credits", flag.ContinueOnError)
	keyEnv := fs.String("key-env", "OPENROUTER_API_KEY", "env var holding OpenRouter API key")
	if err := fs.Parse(args); err != nil {
		return err
	}
	c, err := getClient(*keyEnv)
	if err != nil {
		return err
	}
	ki, err := c.KeyStatus(ctx)
	if err != nil {
		return err
	}
	b, _ := json.MarshalIndent(ki, "", "  ")
	fmt.Println(string(b))
	return nil
}

func cmdModels(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("models", flag.ContinueOnError)
	filter := fs.String("filter", "deepseek", "substring filter on id/name")
	if err := fs.Parse(args); err != nil {
		return err
	}
	c := openrouter.NewClient("")
	list, err := c.ListModels(ctx, *filter)
	if err != nil {
		return err
	}
	for _, m := range list {
		fmt.Printf("%-44s ctx=%-7d in=$%s/tok  cache=$%s/tok  out=$%s/tok\n",
			m.ID, m.ContextLength, m.Pricing.Prompt, m.Pricing.InputCacheRead, m.Pricing.Completion)
	}
	return nil
}

func cmdAsk(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("ask", flag.ContinueOnError)
	keyEnv := fs.String("key-env", "OPENROUTER_API_KEY", "env var holding OpenRouter API key")
	model := fs.String("model", runner.DefaultModel, "OpenRouter model slug")
	system := fs.String("system", "", "static system prompt (cache-friendly)")
	prompt := fs.String("prompt", "", "user prompt (defaults to stdin)")
	maxTok := fs.Int("max-tokens", 2048, "max completion tokens")
	reasoning := fs.String("reasoning", "off", "off|low|medium|high")
	sortPref := fs.String("sort", "price", "provider sort: price|throughput")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p := strings.TrimSpace(*prompt)
	if p == "" {
		b, _ := io.ReadAll(os.Stdin)
		p = strings.TrimSpace(string(b))
	}
	if p == "" {
		return &ExitError{Code: 2, Msg: "missing --prompt (or pipe input via stdin)"}
	}
	c, err := getClient(*keyEnv)
	if err != nil {
		return err
	}
	msgs := make([]openrouter.Message, 0, 2)
	if strings.TrimSpace(*system) != "" {
		msgs = append(msgs, openrouter.Message{Role: "system", Content: *system})
	}
	msgs = append(msgs, openrouter.Message{Role: "user", Content: p})
	allowFB := true
	var rp *openrouter.ReasoningPrefs
	if *reasoning == "off" {
		f := false
		rp = &openrouter.ReasoningPrefs{Enabled: &f}
	} else {
		rp = &openrouter.ReasoningPrefs{Effort: *reasoning}
	}
	cr, err := c.Chat(ctx, openrouter.ChatRequest{
		Model:     *model,
		Messages:  msgs,
		MaxTokens: *maxTok,
		Reasoning: rp,
		Provider:  &openrouter.ProviderPrefs{Sort: *sortPref, AllowFallbacks: &allowFB},
	})
	if err != nil {
		return err
	}
	fmt.Println(cr.Content)
	fmt.Fprintf(os.Stderr, "[deepswarm] provider=%s finish=%s in=%d (cached=%d) out=%d cost=$%.6f\n",
		cr.Provider, cr.FinishReason, cr.Usage.PromptTokens, cr.Usage.PromptTokensDetails.CachedTokens, cr.Usage.CompletionTokens, cr.Usage.Cost)
	return nil
}

func loadAndConfigureSpec(specPath, modeOverride string, par int, budget float64, resume bool) (runner.JobSpec, error) {
	var spec runner.JobSpec
	raw, err := os.ReadFile(specPath)
	if err != nil {
		return spec, err
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		return spec, &ExitError{Code: 2, Msg: fmt.Sprintf("parse spec: %v", err)}
	}
	if modeOverride != "" {
		if err := spec.ApplyModeOverride(modeOverride); err != nil {
			return spec, &ExitError{Code: 2, Msg: err.Error()}
		}
	}
	if par > 0 {
		spec.Concurrency = par
	}
	if budget > 0 {
		spec.BudgetUSD = budget
	}
	spec.Resume = resume
	if err := spec.ApplyDefaults(); err != nil {
		return spec, &ExitError{Code: 2, Msg: err.Error()}
	}
	return spec, nil
}

func cmdRun(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	specPath := fs.String("spec", "", "path to job spec JSON")
	fromBleeds := fs.Bool("from-bleeds", false, "pull ready parallel-safe tasks directly from Bleeds (.bleeds/)")
	parentID := fs.String("parent", "", "filter Bleeds ready tasks by parent/epic ID (with --from-bleeds)")
	label := fs.String("label", "", "filter Bleeds ready tasks by label (with --from-bleeds)")
	limit := fs.Int("limit", 0, "max Bleeds ready tasks to pull (with --from-bleeds)")
	system := fs.String("system", "", "system prompt override when running --from-bleeds")
	gate := fs.String("gate", "", "gate_cmd override (e.g. 'go test ./...')")
	outDir := fs.String("out-dir", "", "output directory override")
	noBleeds := fs.Bool("no-bleeds", false, "disable automatic Bleeds claim/close lifecycle sync")
	keyEnv := fs.String("key-env", "OPENROUTER_API_KEY", "env var holding OpenRouter API key")
	mode := fs.String("mode", "", "override mode: normal|turbo|insane|army")
	par := fs.Int("par", 0, "override concurrency")
	budget := fs.Float64("budget", 0, "override USD cap")
	resume := fs.Bool("resume", false, "skip tasks already marked ok with matching fingerprint in results.jsonl")
	skipPlanCheck := fs.Bool("skip-plan-check", false, "skip Bloodlang deepswarm-plan-check preflight")
	dryRun := fs.Bool("dry-run", false, "validate spec and print plan without calling OpenRouter")
	if err := fs.Parse(args); err != nil {
		return err
	}

	var (
		spec runner.JobSpec
		err  error
	)
	if *fromBleeds {
		mName := *mode
		if mName == "" {
			mName = "normal"
		}
		var rep runner.BleedsReport
		spec, rep, err = runner.BuildSpecFromBleeds(runner.BleedsPlanOptions{
			Mode:     mName,
			ParentID: *parentID,
			Label:    *label,
			Limit:    *limit,
			System:   *system,
			GateCmd:  *gate,
			OutDir:   *outDir,
		})
		if err != nil {
			return &ExitError{Code: 2, Msg: err.Error()}
		}
		fmt.Fprintf(os.Stderr, "[bleeds] admitted %d/%d ready parallel-safe tasks", rep.Admitted, rep.ReadyTotal)
		if len(rep.SkippedOverlaps) > 0 {
			fmt.Fprintf(os.Stderr, " (skipped overlapping/unscoped: %s)", strings.Join(rep.SkippedOverlaps, ", "))
		}
		fmt.Fprintln(os.Stderr)
		if *par > 0 {
			spec.Concurrency = *par
		}
		if *budget > 0 {
			spec.BudgetUSD = *budget
		}
		spec.Resume = *resume
		if err := spec.ApplyDefaults(); err != nil {
			return &ExitError{Code: 2, Msg: err.Error()}
		}
	} else {
		if *specPath == "" {
			return &ExitError{Code: 2, Msg: "missing --spec <job.json> (or pass --from-bleeds)"}
		}
		spec, err = loadAndConfigureSpec(*specPath, *mode, *par, *budget, *resume)
		if err != nil {
			return err
		}
		if strings.TrimSpace(*gate) != "" {
			spec.GateCmd = strings.TrimSpace(*gate)
		}
		if strings.TrimSpace(*outDir) != "" {
			spec.OutDir = strings.TrimSpace(*outDir)
		}
		if err := spec.Validate(); err != nil {
			return &ExitError{Code: 2, Msg: err.Error()}
		}
	}
	spec.NoBleeds = *noBleeds
	if !*skipPlanCheck {
		if err := runBloodPlanCheck(spec); err != nil {
			return err
		}
	}
	if len(spec.Providers) > 0 {
		fmt.Fprintln(os.Stderr, "[deepswarm] note: explicit providers list may reduce OpenRouter sticky cache affinity")
	}
	if *dryRun {
		fmt.Printf("DRY RUN ok: mode=%s name=%q model=%s tasks=%d par=%d retries=%d budget=$%.2f format=%s reasoning=%s out=%s\n",
			spec.Mode, spec.Name, spec.Model, len(spec.Tasks), spec.Concurrency, spec.Retries, spec.BudgetUSD, spec.Format, spec.Reasoning, spec.OutDir)
		return nil
	}
	c, err := getClient(*keyEnv)
	if err != nil {
		return err
	}
	sum, _, err := runner.Run(ctx, c, spec, func(line string) {
		fmt.Fprintln(os.Stderr, line)
	})
	if err != nil {
		return err
	}
	b, _ := json.MarshalIndent(sum, "", "  ")
	fmt.Println(string(b))

	if sum.GateFail > 0 || sum.ParseFail > 0 || sum.Errors > 0 {
		return &ExitError{
			Code: 1,
			Msg:  fmt.Sprintf("finished with failures: ok=%d gate_fail=%d parse_fail=%d errors=%d", sum.OK, sum.GateFail, sum.ParseFail, sum.Errors),
		}
	}
	if sum.SkippedBudget > 0 || sum.Cancelled > 0 {
		return &ExitError{
			Code: 3,
			Msg:  fmt.Sprintf("incomplete run: ok=%d/%d skipped_budget=%d cancelled=%d (re-run with --resume)", sum.OK, sum.TasksTotal, sum.SkippedBudget, sum.Cancelled),
		}
	}
	return nil
}

type evalRow struct {
	Model          string  `json:"model"`
	Mode           string  `json:"mode"`
	Run            int     `json:"run"`
	OK             int     `json:"ok"`
	FirstPassOK    int     `json:"first_pass_ok"`
	TasksTotal     int     `json:"tasks_total"`
	PassPct        float64 `json:"pass_pct"`
	FirstPassPct   float64 `json:"first_pass_pct"`
	CostUSD        float64 `json:"cost_usd"`
	CostPerPassUSD float64 `json:"cost_per_pass_usd"`
	CacheHitPct    float64 `json:"cache_hit_pct"`
	P95LatencyMS   int64   `json:"p95_latency_ms"`
	ElapsedS       float64 `json:"elapsed_s"`
}

func cmdEval(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("eval", flag.ContinueOnError)
	specPath := fs.String("spec", "", "path to job spec JSON")
	keyEnv := fs.String("key-env", "OPENROUTER_API_KEY", "env var holding OpenRouter API key")
	modelsCSV := fs.String("models", "", "comma-separated models to compare (defaults to spec model)")
	modesCSV := fs.String("modes", "", "comma-separated modes to compare (defaults to spec mode)")
	runs := fs.Int("runs", 1, "number of repeats per configuration")
	outFile := fs.String("out", "", "optional scorecard JSON path (defaults to <out_dir>/eval-scorecard.json)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *specPath == "" {
		return &ExitError{Code: 2, Msg: "missing --spec <job.json>"}
	}
	if *runs < 1 || *runs > 10 {
		return &ExitError{Code: 2, Msg: "--runs must be between 1 and 10"}
	}
	baseSpec, err := loadAndConfigureSpec(*specPath, "", 0, 0, false)
	if err != nil {
		return err
	}
	c, err := getClient(*keyEnv)
	if err != nil {
		return err
	}

	models := []string{baseSpec.Model}
	if strings.TrimSpace(*modelsCSV) != "" {
		models = splitClean(*modelsCSV)
	}
	modes := []string{baseSpec.Mode}
	if strings.TrimSpace(*modesCSV) != "" {
		modes = splitClean(*modesCSV)
	}

	rows := make([]evalRow, 0, len(models)*len(modes)*(*runs))
	for _, mdl := range models {
		for _, md := range modes {
			for r := 1; r <= *runs; r++ {
				sp := baseSpec
				if err := sp.ApplyModeOverride(md); err != nil {
					return err
				}
				sp.Model = mdl
				sp.OutDir = filepath.Join(baseSpec.OutDir, fmt.Sprintf("eval-%s-r%d", md, r))
				if err := sp.ApplyDefaults(); err != nil {
					return err
				}
				sum, _, runErr := runner.Run(ctx, c, sp, func(line string) {
					fmt.Fprintln(os.Stderr, line)
				})
				if runErr != nil {
					return runErr
				}
				passPct, fpPct, cpp := 0.0, 0.0, 0.0
				if sum.TasksTotal > 0 {
					passPct = float64(sum.OK) / float64(sum.TasksTotal) * 100
					fpPct = float64(sum.FirstPassOK) / float64(sum.TasksTotal) * 100
				}
				if sum.OK > 0 {
					cpp = sum.CostUSD / float64(sum.OK)
				}
				rows = append(rows, evalRow{
					Model:          mdl,
					Mode:           md,
					Run:            r,
					OK:             sum.OK,
					FirstPassOK:    sum.FirstPassOK,
					TasksTotal:     sum.TasksTotal,
					PassPct:        passPct,
					FirstPassPct:   fpPct,
					CostUSD:        sum.CostUSD,
					CostPerPassUSD: cpp,
					CacheHitPct:    sum.CacheHitPct,
					P95LatencyMS:   sum.P95LatencyMS,
					ElapsedS:       sum.ElapsedS,
				})
			}
		}
	}

	fmt.Printf("%-36s %-7s %-4s %-8s %-9s %-10s %-10s %-7s %-7s\n",
		"MODEL", "MODE", "RUN", "PASS", "1ST-PASS", "COST", "$/PASS", "CACHE%", "P95ms")
	for _, row := range rows {
		fmt.Printf("%-36s %-7s #%-3d %2d/%-5d %6.1f%%   $%-9.5f $%-9.5f %5.1f%%  %dms\n",
			row.Model, row.Mode, row.Run, row.OK, row.TasksTotal, row.FirstPassPct,
			row.CostUSD, row.CostPerPassUSD, row.CacheHitPct, row.P95LatencyMS)
	}

	dest := *outFile
	if dest == "" {
		dest = filepath.Join(baseSpec.OutDir, "eval-scorecard.json")
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err == nil {
		b, _ := json.MarshalIndent(rows, "", "  ")
		_ = os.WriteFile(dest, append(b, '\n'), 0o644)
	}
	return nil
}

func splitClean(csv string) []string {
	var out []string
	for p := range strings.SplitSeq(csv, ",") {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func cmdInit(args []string) error {
	fs := flag.NewFlagSet("plan", flag.ContinueOnError)
	out := fs.String("out", "deepswarm.job.json", "output path for starter job spec")
	mode := fs.String("mode", "normal", "normal|turbo|insane|army")
	fromBleeds := fs.Bool("from-bleeds", false, "populate tasks from ready parallel-safe Bleeds issues (.bleeds/)")
	parentID := fs.String("parent", "", "filter Bleeds ready tasks by parent/epic ID")
	label := fs.String("label", "", "filter Bleeds ready tasks by label")
	limit := fs.Int("limit", 0, "max Bleeds ready tasks to pull")
	system := fs.String("system", "", "custom static system prompt (with --from-bleeds)")
	gate := fs.String("gate", "", "deterministic gate_cmd (with --from-bleeds)")
	force := fs.Bool("force", false, "overwrite existing output file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !*force {
		if _, err := os.Stat(*out); err == nil {
			return &ExitError{Code: 2, Msg: fmt.Sprintf("%s already exists (pass --force to overwrite)", *out)}
		}
	}
	if *fromBleeds {
		spec, rep, err := runner.BuildSpecFromBleeds(runner.BleedsPlanOptions{
			Mode:     *mode,
			ParentID: *parentID,
			Label:    *label,
			Limit:    *limit,
			System:   *system,
			GateCmd:  *gate,
		})
		if err != nil {
			return &ExitError{Code: 2, Msg: err.Error()}
		}
		b, _ := json.MarshalIndent(spec, "", "  ")
		if err := os.WriteFile(*out, append(b, '\n'), 0o644); err != nil {
			return err
		}
		fmt.Printf("wrote %s from Bleeds (%d/%d ready parallel-safe tasks, mode=%s, workers=%d, budget=$%.2f)\n",
			*out, rep.Admitted, rep.ReadyTotal, spec.Mode, spec.Concurrency, spec.BudgetUSD)
		return nil
	}
	m, ok := runner.Modes[strings.ToLower(*mode)]
	if !ok {
		return &ExitError{Code: 2, Msg: fmt.Sprintf("invalid mode %q (expected normal, turbo, insane, or army)", *mode)}
	}
	sample := runner.JobSpec{
		Name:        "plan-high-execute-cheap",
		Mode:        m.Name,
		Model:       runner.DefaultModel,
		System:      "You are a focused worker subagent. Follow the spec strictly. Return ONLY valid JSON with keys: id, summary, risks (string[]), verified_checks (string[]), next_action.",
		Format:      "json",
		Reasoning:   m.Reasoning,
		MaxTokens:   2048,
		BudgetUSD:   m.BudgetUSD,
		Concurrency: m.Concurrency,
		Retries:     m.Retries,
		Sort:        "price",
		GateCmd:     `jq -e '.id and .summary and (.risks | type == "array")' "{{out}}" >/dev/null`,
		OutDir:      "deepswarm-out",
		Tasks: []runner.TaskSpec{
			{
				ID:     "slice-runner",
				Files:  []string{"internal/runner/runner.go"},
				Inputs: []string{"go.mod"},
				Prompt: "Review module constraints and emit structured JSON risks and verified_checks.",
			},
			{
				ID:     "slice-client",
				Files:  []string{"internal/openrouter/client.go"},
				Inputs: []string{"go.mod"},
				Prompt: "Review retry and timeout invariants and emit structured JSON risks and verified_checks.",
			},
		},
	}
	b, _ := json.MarshalIndent(sample, "", "  ")
	if err := os.WriteFile(*out, append(b, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %s (mode=%s, workers=%d, budget=$%.2f)\n", *out, m.Name, m.Concurrency, m.BudgetUSD)
	return nil
}
