package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/WynterJones/deepswarm/internal/runner"
)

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
