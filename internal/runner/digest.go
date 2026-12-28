package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/WynterJones/deepswarm/internal/openrouter"
)

func buildSummary(
	spec JobSpec,
	results []TaskResult,
	start time.Time,
	calls, promptToks, cachedToks, complToks int64,
	budget *budgetTracker,
	startKeyUsage, endKeyUsage *float64,
	reducePath string,
) *Summary {
	sum := &Summary{
		Name:             spec.Name,
		Mode:             spec.Mode,
		Model:            spec.Model,
		ElapsedS:         round(time.Since(start).Seconds(), 2),
		BudgetUSD:        spec.BudgetUSD,
		Concurrency:      spec.Concurrency,
		TasksTotal:       len(spec.Tasks),
		Calls:            calls,
		PromptTokens:     promptToks,
		CachedTokens:     cachedToks,
		CompletionTokens: complToks,
		CostUSD:          round(budget.spentUSD(), 6),
		KeyStartUsage:    startKeyUsage,
		KeyEndUsage:      endKeyUsage,
		StoppedForBudget: budget.isStopped(),
		OutDir:           spec.OutDir,
		ReduceFile:       reducePath,
	}
	if sum.PromptTokens > 0 {
		sum.CacheHitPct = round(float64(sum.CachedTokens)/float64(sum.PromptTokens)*100, 1)
	}

	latencies := make([]int64, 0, len(results))
	for _, r := range results {
		if r.DurationMS > 0 && !r.Resumed {
			latencies = append(latencies, r.DurationMS)
		}
		switch r.Outcome {
		case StatusOK:
			sum.OK++
			if r.Resumed {
				sum.Resumed++
			}
			if r.Attempts <= 1 {
				sum.FirstPassOK++
			}
			if r.OutFile != "" {
				sum.PassingFiles = append(sum.PassingFiles, r.OutFile)
			} else {
				for _, p := range r.OutFiles {
					sum.PassingFiles = append(sum.PassingFiles, p)
				}
			}
		case StatusGateFail:
			sum.GateFail++
			sum.Failures = append(sum.Failures, compactFailure(r))
		case StatusParseFail, StatusTruncFail:
			sum.ParseFail++
			sum.Failures = append(sum.Failures, compactFailure(r))
		case StatusSkippedBudget:
			sum.SkippedBudget++
		case StatusCancelled:
			sum.Cancelled++
		default:
			sum.Errors++
			sum.Failures = append(sum.Failures, compactFailure(r))
		}
	}
	if len(latencies) > 0 {
		sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
		sum.P50LatencyMS = percentile(latencies, 0.50)
		sum.P95LatencyMS = percentile(latencies, 0.95)
	}
	return sum
}

func compactFailure(r TaskResult) TaskResult {
	c := TaskResult{
		ID:       r.ID,
		Outcome:  r.Outcome,
		Attempts: r.Attempts,
		CostUSD:  r.CostUSD,
		Error:    truncate(r.Error, 180),
	}
	if r.GateOutput != "" {
		c.GateOutput = truncate(r.GateOutput, 220)
	}
	return c
}

func renderDigestMarkdown(sum *Summary) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "# DeepSwarm Run Digest — %s\n\n", sum.Name)
	fmt.Fprintf(&sb, "- **Mode:** `%s` (%d workers) · **Model:** `%s`\n", sum.Mode, sum.Concurrency, sum.Model)
	fmt.Fprintf(&sb, "- **Outcome:** `%d/%d` ok (%d first-pass) · gate_fail=%d · parse_fail=%d · errors=%d · skipped_budget=%d\n",
		sum.OK, sum.TasksTotal, sum.FirstPassOK, sum.GateFail, sum.ParseFail, sum.Errors, sum.SkippedBudget)
	fmt.Fprintf(&sb, "- **Spend & Cache:** `$%.5f` / `$%.2f` cap · `%d` calls · `%.1f%%` prompt cache hit · `%.2fs` wall (p50 `%dms`, p95 `%dms`)\n",
		sum.CostUSD, sum.BudgetUSD, sum.Calls, sum.CacheHitPct, sum.ElapsedS, sum.P50LatencyMS, sum.P95LatencyMS)
	if sum.ReduceFile != "" {
		fmt.Fprintf(&sb, "- **Synthesis:** `%s`\n", sum.ReduceFile)
	}
	if len(sum.PassingFiles) > 0 {
		sb.WriteString("\n## Passing Artifacts\n")
		for _, p := range sum.PassingFiles {
			fmt.Fprintf(&sb, "- `%s`\n", p)
		}
	}
	if len(sum.Failures) > 0 {
		sb.WriteString("\n## Failures\n")
		for _, f := range sum.Failures {
			msg := f.Error
			if f.GateOutput != "" {
				msg = strings.ReplaceAll(truncate(f.GateOutput, 140), "\n", " ")
			}
			fmt.Fprintf(&sb, "- `%s` (`%s`, %d attempts): %s\n", f.ID, f.Outcome, f.Attempts, msg)
		}
	}
	return sb.String()
}

func computeTaskFingerprint(staticSystem string, spec JobSpec, t TaskSpec, fullUserPrompt string) string {
	h := sha256.New()
	_, _ = io.WriteString(h, staticSystem)
	_, _ = io.WriteString(h, "\x00"+spec.Model+"\x00"+spec.Format+"\x00"+spec.GateCmd+"\x00")
	_, _ = io.WriteString(h, t.ID+"\x00"+fullUserPrompt)
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func loadResumableResults(resultsPath string) map[string]TaskResult {
	raw, err := os.ReadFile(resultsPath)
	if err != nil {
		return nil
	}
	out := make(map[string]TaskResult)
	for line := range strings.SplitSeq(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var r TaskResult
		if json.Unmarshal([]byte(line), &r) != nil || r.Outcome != StatusOK || r.Fingerprint == "" {
			continue
		}
		if r.OutFile != "" {
			if _, err := os.Stat(r.OutFile); err != nil {
				continue
			}
		}
		allPresent := true
		for _, p := range r.OutFiles {
			if _, err := os.Stat(p); err != nil {
				allPresent = false
				break
			}
		}
		if allPresent && (r.OutFile != "" || len(r.OutFiles) > 0) {
			out[r.ID] = r
		}
	}
	return out
}

func defaultTaskOutRel(format, id string) string {
	ext := ".txt"
	if format == "json" {
		ext = ".json"
	}
	return sanitizeID(id) + ext
}

func percentile(sorted []int64, q float64) int64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(float64(len(sorted)-1)*q + 0.5)
	return sorted[min(max(idx, 0), len(sorted)-1)]
}

func writeAtomicFile(dest string, data []byte) error {
	tmp := dest + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, dest)
}

func buildReasoning(mode string) *openrouter.ReasoningPrefs {
	m := strings.ToLower(strings.TrimSpace(mode))
	switch m {
	case "", "off", "none", "false":
		f := false
		return &openrouter.ReasoningPrefs{Enabled: &f}
	case "low", "medium", "high":
		return &openrouter.ReasoningPrefs{Effort: m}
	default:
		return &openrouter.ReasoningPrefs{Effort: "low"}
	}
}

func sanitizeID(id string) string {
	var b strings.Builder
	for i := range len(id) {
		c := id[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' {
			b.WriteByte(c)
		} else {
			b.WriteString(fmt.Sprintf("_%02x", c))
		}
	}
	return b.String()
}

func sanitizeEnvName(s string) string {
	var b strings.Builder
	for i := range len(s) {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func appendJSONL(file string, v any) error {
	f, err := os.OpenFile(file, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	return err
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

func round(v float64, places int) float64 {
	p := 1.0
	for range places {
		p *= 10
	}
	if v < 0 {
		return float64(int64(v*p-0.5)) / p
	}
	return float64(int64(v*p+0.5)) / p
}
