package runner

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

const DefaultModel = "deepseek/deepseek-v4.1-flash-1214"

// ModePreset defines the built-in swarm intensity levels.
type ModePreset struct {
	Name        string  `json:"name"`
	Concurrency int     `json:"concurrency"`
	BudgetUSD   float64 `json:"budget_usd"`
	Retries     int     `json:"retries"`
	Reasoning   string  `json:"reasoning"`
	Description string  `json:"description"`
}

var Modes = map[string]ModePreset{
	"normal": {Name: "normal", Concurrency: 4, BudgetUSD: 0.25, Retries: 2, Reasoning: "low", Description: "Supervisor default: 4 focused workers, reasoning low, tight budget"},
	"turbo":  {Name: "turbo", Concurrency: 12, BudgetUSD: 0.75, Retries: 2, Reasoning: "off", Description: "Fast parallel fan-out for drafts, docs, extractions, and audits"},
	"insane": {Name: "insane", Concurrency: 32, BudgetUSD: 1.50, Retries: 2, Reasoning: "off", Description: "High-throughput batch wave for independent specs and sweeps"},
	"army":   {Name: "army", Concurrency: 64, BudgetUSD: 3.00, Retries: 3, Reasoning: "off", Description: "Max parallel wave: requires disjoint file scopes and gate_cmd"},
}

// ReduceSpec configures an optional budgeted synthesis step over passing artifacts.
type ReduceSpec struct {
	Prompt    string `json:"prompt"`
	Model     string `json:"model,omitempty"`
	MaxTokens int    `json:"max_tokens,omitempty"`
	OutFile   string `json:"out_file,omitempty"`
	GateCmd   string `json:"gate_cmd,omitempty"`
}

// JobSpec is the supervisor manifest written by a planner model (Claude / Codex / AGY)
// and executed cheaply in parallel by DeepSwarm workers.
type JobSpec struct {
	Name          string      `json:"name"`
	Mode          string      `json:"mode,omitempty"`
	Model         string      `json:"model,omitempty"`
	System        string      `json:"system"`
	ContextFile   string      `json:"context_file,omitempty"`
	Format        string      `json:"format,omitempty"`
	Delimiters    []string    `json:"delimiters,omitempty"`
	Reasoning     string      `json:"reasoning,omitempty"`
	Temperature   *float64    `json:"temperature,omitempty"`
	MaxTokens     int         `json:"max_tokens,omitempty"`
	MaxInputBytes int         `json:"max_input_bytes,omitempty"`
	BudgetUSD     float64     `json:"budget_usd,omitempty"`
	Concurrency   int         `json:"concurrency,omitempty"`
	Retries       int         `json:"retries,omitempty"`
	NoRetries     bool        `json:"no_retries,omitempty"`
	Sort          string      `json:"sort,omitempty"`
	Providers     []string    `json:"providers,omitempty"`
	WarmCache     *bool       `json:"warm_cache,omitempty"`
	GateCmd       string      `json:"gate_cmd,omitempty"`
	GateTimeout   int         `json:"gate_timeout_s,omitempty"`
	OutDir        string      `json:"out_dir"`
	Reduce        *ReduceSpec `json:"reduce,omitempty"`
	Tasks         []TaskSpec  `json:"tasks"`

	Resume    bool   `json:"-"`
	NoBleeds  bool   `json:"-"`
	BleedsBin string `json:"-"`
}

type TaskSpec struct {
	ID       string            `json:"id"`
	BleedsID string            `json:"bleeds_id,omitempty"`
	Prompt   string            `json:"prompt"`
	Files    []string          `json:"files,omitempty"`
	Inputs   []string          `json:"inputs,omitempty"`
	OutFile  string            `json:"out_file,omitempty"`
	OutFiles map[string]string `json:"out_files,omitempty"`
	Meta     map[string]string `json:"meta,omitempty"`
}

type TaskResult struct {
	ID               string            `json:"id"`
	Outcome          TaskStatus        `json:"status"`
	Resumed          bool              `json:"resumed,omitempty"`
	Fingerprint      string            `json:"fingerprint,omitempty"`
	Attempts         int               `json:"attempts"`
	Provider         string            `json:"provider,omitempty"`
	FinishReason     string            `json:"finish_reason,omitempty"`
	OutFile          string            `json:"out_file,omitempty"`
	OutFiles         map[string]string `json:"out_files,omitempty"`
	Sections         map[string]string `json:"sections,omitempty"`
	PromptTokens     int               `json:"prompt_tokens"`
	CachedTokens     int               `json:"cached_tokens"`
	CompletionTokens int               `json:"completion_tokens"`
	CostUSD          float64           `json:"cost_usd"`
	DurationMS       int64             `json:"duration_ms"`
	Error            string            `json:"error,omitempty"`
	GateOutput       string            `json:"gate_output,omitempty"`
	Meta             map[string]string `json:"meta,omitempty"`
}

// Transition validates and applies a TaskStatus transition through the state machine.
func (r *TaskResult) Transition(next TaskStatus) {
	if validated, err := TransitionStatus(r.Outcome, next); err == nil {
		r.Outcome = validated
	}
}

type Summary struct {
	Name             string       `json:"name"`
	Mode             string       `json:"mode"`
	Model            string       `json:"model"`
	ElapsedS         float64      `json:"elapsed_s"`
	BudgetUSD        float64      `json:"budget_usd"`
	Concurrency      int          `json:"concurrency"`
	TasksTotal       int          `json:"tasks_total"`
	OK               int          `json:"ok"`
	BleedsClosed     int          `json:"bleeds_closed,omitempty"`
	Resumed          int          `json:"resumed,omitempty"`
	FirstPassOK      int          `json:"first_pass_ok"`
	GateFail         int          `json:"gate_fail"`
	ParseFail        int          `json:"parse_fail"`
	Errors           int          `json:"errors"`
	SkippedBudget    int          `json:"skipped_budget"`
	Cancelled        int          `json:"cancelled,omitempty"`
	Calls            int64        `json:"calls"`
	PromptTokens     int64        `json:"prompt_tokens"`
	CachedTokens     int64        `json:"cached_tokens"`
	CacheHitPct      float64      `json:"cache_hit_pct"`
	CompletionTokens int64        `json:"completion_tokens"`
	CostUSD          float64      `json:"cost_usd"`
	P50LatencyMS     int64        `json:"p50_latency_ms"`
	P95LatencyMS     int64        `json:"p95_latency_ms"`
	KeyStartUsage    *float64     `json:"key_start_usage,omitempty"`
	KeyEndUsage      *float64     `json:"key_end_usage,omitempty"`
	StoppedForBudget bool         `json:"stopped_for_budget"`
	OutDir           string       `json:"out_dir"`
	DigestFile       string       `json:"digest_file"`
	ReduceFile       string       `json:"reduce_file,omitempty"`
	PassingFiles     []string     `json:"passing_files,omitempty"`
	Failures         []TaskResult `json:"failures,omitempty"`
}

func (s *JobSpec) ApplyModeOverride(mode string) error {
	m, ok := Modes[strings.ToLower(strings.TrimSpace(mode))]
	if !ok {
		return fmt.Errorf("invalid mode %q (expected normal, turbo, insane, or army)", mode)
	}
	s.Mode = m.Name
	s.Concurrency = m.Concurrency
	s.BudgetUSD = m.BudgetUSD
	s.Reasoning = m.Reasoning
	if !s.NoRetries {
		s.Retries = m.Retries
	}
	return nil
}

func NormalizeRelPath(raw string) (cleanRel string, lowerKey string, err error) {
	trimmed := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	if trimmed == "" {
		return "", "", errors.New("empty path")
	}
	if strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "~") {
		return "", "", fmt.Errorf("absolute path %q is not allowed", raw)
	}
	if len(trimmed) >= 2 && trimmed[1] == ':' {
		return "", "", fmt.Errorf("drive-qualified path %q is not allowed", raw)
	}
	parts := strings.Split(trimmed, "/")
	segs := make([]string, 0, len(parts))
	for _, p := range parts {
		switch p {
		case "", ".":
			continue
		case "..":
			return "", "", fmt.Errorf("path traversal '..' is not allowed in %q", raw)
		default:
			segs = append(segs, p)
		}
	}
	if len(segs) == 0 {
		return "", "", fmt.Errorf("path %q resolves to current root '.'", raw)
	}
	cleanRel = strings.Join(segs, "/")
	if !filepath.IsLocal(filepath.FromSlash(cleanRel)) {
		return "", "", fmt.Errorf("non-local path %q is not allowed", raw)
	}
	return cleanRel, strings.ToLower(cleanRel), nil
}

func PathsOverlap(a, b string) bool {
	if a == b {
		return true
	}
	return strings.HasPrefix(b, a+"/") || strings.HasPrefix(a, b+"/")
}

func isReservedArtifact(lowerKey string) bool {
	switch lowerKey {
	case "results.jsonl", "summary.json", "digest.md", "eval-scorecard.json":
		return true
	default:
		return false
	}
}

func (s *JobSpec) ApplyDefaults() error {
	if strings.TrimSpace(s.Mode) == "" {
		s.Mode = "normal"
	}
	preset, ok := Modes[strings.ToLower(strings.TrimSpace(s.Mode))]
	if !ok {
		return fmt.Errorf("invalid mode %q (expected normal, turbo, insane, or army)", s.Mode)
	}
	s.Mode = preset.Name

	if strings.TrimSpace(s.Model) == "" {
		s.Model = DefaultModel
	}
	if strings.TrimSpace(s.Format) == "" {
		s.Format = "raw"
	} else {
		s.Format = strings.ToLower(strings.TrimSpace(s.Format))
	}
	if strings.TrimSpace(s.Reasoning) == "" {
		s.Reasoning = preset.Reasoning
	} else {
		s.Reasoning = strings.ToLower(strings.TrimSpace(s.Reasoning))
	}
	if s.MaxTokens == 0 {
		s.MaxTokens = 4096
	}
	if s.MaxInputBytes <= 0 {
		s.MaxInputBytes = 262144
	}
	if s.BudgetUSD == 0 {
		s.BudgetUSD = preset.BudgetUSD
	}
	if s.Concurrency == 0 {
		s.Concurrency = preset.Concurrency
	}
	if s.NoRetries || s.Retries < 0 {
		s.Retries = 0
		s.NoRetries = true
	} else if s.Retries == 0 {
		s.Retries = preset.Retries
	}
	if strings.TrimSpace(s.Sort) == "" {
		s.Sort = "price"
	}
	if s.GateTimeout <= 0 {
		s.GateTimeout = 60
	}
	if strings.TrimSpace(s.OutDir) == "" {
		s.OutDir = "deepswarm-out"
	}
	return s.Validate()
}

func (s *JobSpec) Validate() error {
	mode := strings.ToLower(strings.TrimSpace(s.Mode))
	if _, ok := Modes[mode]; !ok {
		return fmt.Errorf("invalid mode %q (expected normal, turbo, insane, or army)", s.Mode)
	}
	switch s.Format {
	case "raw", "json", "delim":
	default:
		return fmt.Errorf("invalid format %q (expected raw, json, or delim)", s.Format)
	}
	if s.Format == "delim" {
		if len(s.Delimiters) == 0 {
			return errors.New("format \"delim\" requires at least one entry in delimiters")
		}
		seenD := make(map[string]bool, len(s.Delimiters))
		for _, d := range s.Delimiters {
			dt := strings.TrimSpace(d)
			if dt == "" {
				return errors.New("delimiters cannot contain empty strings")
			}
			if seenD[dt] {
				return fmt.Errorf("duplicate delimiter %q", dt)
			}
			seenD[dt] = true
		}
	}
	switch s.Reasoning {
	case "", "off", "none", "false", "low", "medium", "high":
	default:
		return fmt.Errorf("invalid reasoning %q (expected off, low, medium, or high)", s.Reasoning)
	}
	if s.BudgetUSD <= 0 || s.BudgetUSD > 100.0 {
		return fmt.Errorf("budget_usd %.4f must be > 0 and <= 100.00", s.BudgetUSD)
	}
	if s.Concurrency < 1 || s.Concurrency > 128 {
		return fmt.Errorf("concurrency %d must be between 1 and 128", s.Concurrency)
	}
	if s.Retries < 0 || s.Retries > 5 {
		return fmt.Errorf("retries %d must be between 0 and 5", s.Retries)
	}
	if s.MaxTokens < 1 || s.MaxTokens > 32768 {
		return fmt.Errorf("max_tokens %d must be between 1 and 32768", s.MaxTokens)
	}
	if (mode == "insane" || mode == "army") && s.MaxTokens > 16384 {
		return fmt.Errorf("max_tokens %d > 16384 in %s mode risks OpenRouter in-flight 402 locks", s.MaxTokens, mode)
	}
	if len(s.Tasks) == 0 {
		return errors.New("spec has no tasks")
	}
	if len(s.Tasks) > 1000 {
		return errors.New("spec exceeds 1000 tasks maximum per wave")
	}
	if mode == "army" && strings.TrimSpace(s.GateCmd) == "" {
		return errors.New("army mode requires gate_cmd so broken outputs never slip through")
	}

	type owned struct {
		key   string
		task  string
		label string
	}
	seenIDs := make(map[string]bool, len(s.Tasks))
	ownedFiles := make([]owned, 0, len(s.Tasks))
	outTargets := make([]owned, 0, len(s.Tasks))

	addOutTarget := func(tid, rawRel string) error {
		_, key, err := NormalizeRelPath(rawRel)
		if err != nil {
			return fmt.Errorf("task %q invalid output path %q: %w", tid, rawRel, err)
		}
		if isReservedArtifact(key) {
			return fmt.Errorf("task %q output path %q collides with reserved runner metadata", tid, rawRel)
		}
		for _, prev := range outTargets {
			if PathsOverlap(prev.key, key) {
				return fmt.Errorf("output path collision: %q (%q) collides with %q (%q)", rawRel, tid, prev.label, prev.task)
			}
		}
		outTargets = append(outTargets, owned{key: key, task: tid, label: rawRel})
		return nil
	}

	for i := range s.Tasks {
		t := &s.Tasks[i]
		id := strings.TrimSpace(t.ID)
		if id == "" {
			return fmt.Errorf("task[%d] missing id", i)
		}
		if strings.Contains(id, "..") || strings.HasPrefix(id, "/") {
			return fmt.Errorf("task id %q contains unsafe path characters", id)
		}
		idKey := strings.ToLower(id)
		if seenIDs[idKey] {
			return fmt.Errorf("duplicate task id %q", id)
		}
		seenIDs[idKey] = true
		t.ID = id

		if strings.TrimSpace(t.Prompt) == "" {
			return fmt.Errorf("task %q missing prompt", id)
		}

		validFileCount := 0
		for _, f := range t.Files {
			clean, key, err := NormalizeRelPath(f)
			if err != nil {
				return fmt.Errorf("task %q invalid file %q: %w", id, f, err)
			}
			for _, prev := range ownedFiles {
				if prev.task != id && PathsOverlap(prev.key, key) {
					return fmt.Errorf("file/directory overlap: %q (%q) collides with %q (%q)", clean, id, prev.label, prev.task)
				}
			}
			ownedFiles = append(ownedFiles, owned{key: key, task: id, label: clean})
			validFileCount++
		}
		if mode == "army" && validFileCount == 0 {
			return fmt.Errorf("army mode requires non-empty disjoint 'files' on every task (missing on %q)", id)
		}

		for _, inp := range t.Inputs {
			if _, _, err := NormalizeRelPath(inp); err != nil {
				return fmt.Errorf("task %q invalid input %q: %w", id, inp, err)
			}
		}

		outRel := strings.TrimSpace(t.OutFile)
		if outRel == "" && len(t.OutFiles) == 0 {
			outRel = defaultTaskOutRel(s.Format, id)
		}
		if outRel != "" {
			if err := addOutTarget(id, outRel); err != nil {
				return err
			}
		}
		if len(t.OutFiles) > 0 {
			if s.Format != "delim" {
				return fmt.Errorf("task %q specifies out_files, which requires format=\"delim\"", id)
			}
			delimSet := make(map[string]bool, len(s.Delimiters))
			for _, d := range s.Delimiters {
				delimSet[d] = true
			}
			keys := make([]string, 0, len(t.OutFiles))
			for k := range t.OutFiles {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, sec := range keys {
				if !delimSet[sec] {
					return fmt.Errorf("task %q out_files key %q is not in delimiters", id, sec)
				}
				if err := addOutTarget(id, t.OutFiles[sec]); err != nil {
					return err
				}
			}
		}
	}

	if s.Reduce != nil {
		if strings.TrimSpace(s.Reduce.Prompt) == "" {
			return errors.New("reduce.prompt cannot be empty when reduce is configured")
		}
		redOut := strings.TrimSpace(s.Reduce.OutFile)
		if redOut == "" {
			redOut = "synthesis.md"
			s.Reduce.OutFile = redOut
		}
		if err := addOutTarget("__reduce__", redOut); err != nil {
			return err
		}
	}

	return nil
}
