package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// BleedsPlanOptions configures pulling ready parallel-safe tasks directly from Bleeds (.bleeds/).
type BleedsPlanOptions struct {
	Mode      string
	ParentID  string
	Label     string
	Limit     int
	System    string
	Format    string
	GateCmd   string
	OutDir    string
	BleedsBin string // Optional override for testing; defaults to FindBleedsBin()
}

// BleedsReport summarizes which ready issues were admitted vs skipped for path overlap.
type BleedsReport struct {
	Binary          string   `json:"binary"`
	ReadyTotal      int      `json:"ready_total"`
	Admitted        int      `json:"admitted"`
	SkippedOverlaps []string `json:"skipped_overlaps,omitempty"`
}

type bleedsReadyEnvelope struct {
	Ready []bleedsIssue `json:"ready"`
	Lanes struct {
		Mode               string            `json:"mode"`
		ParallelSafeCount  int               `json:"parallel_safe_count"`
		ParallelSafeGroups []bleedsLaneGroup `json:"parallel_safe_groups"`
		Overlaps           []json.RawMessage `json:"overlaps"`
		UnscopedIDs        []string          `json:"unscoped_ids"`
	} `json:"lanes"`
}

type bleedsIssue struct {
	ID                 string `json:"id"`
	Title              string `json:"title"`
	Description        string `json:"description"`
	Notes              string `json:"notes"`
	Design             string `json:"design"`
	AcceptanceCriteria string `json:"acceptance_criteria"`
	Status             string `json:"status"`
}

type bleedsLaneGroup struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Lane  string   `json:"lane"`
	Paths []string `json:"paths"`
}

// FindBleedsBin locates the Pure-Blood `bleeds` binary (or `bd` drop-in alias) on PATH.
func FindBleedsBin() string {
	if p, err := exec.LookPath("bleeds"); err == nil {
		return p
	}
	if p, err := exec.LookPath("bd"); err == nil {
		return p
	}
	return ""
}

// HasBleedsWorkspace checks whether dir or any ancestor directory has a `.bleeds` store.
func HasBleedsWorkspace(dir string) bool {
	if dir == "" {
		dir, _ = os.Getwd()
	}
	cur, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	for {
		if st, err := os.Stat(filepath.Join(cur, ".bleeds")); err == nil && st.IsDir() {
			return true
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return false
		}
		cur = parent
	}
}

// BuildSpecFromBleeds queries `bleeds ready --lanes --json` and converts parallel-safe
// open issues into a validated DeepSwarm JobSpec.
func BuildSpecFromBleeds(opts BleedsPlanOptions) (JobSpec, BleedsReport, error) {
	var spec JobSpec
	var rep BleedsReport

	bin := opts.BleedsBin
	if bin == "" {
		bin = FindBleedsBin()
	}
	if bin == "" {
		return spec, rep, errors.New("bleeds CLI not found on PATH")
	}
	rep.Binary = bin

	args := []string{"ready", "--lanes", "--json", "--readonly"}
	if strings.TrimSpace(opts.ParentID) != "" {
		args = append(args, "--parent", strings.TrimSpace(opts.ParentID))
	}
	if strings.TrimSpace(opts.Label) != "" {
		args = append(args, "-l", strings.TrimSpace(opts.Label))
	}
	if opts.Limit > 0 {
		args = append(args, "-n", fmt.Sprintf("%d", opts.Limit))
	}

	out, err := exec.Command(bin, args...).CombinedOutput()
	if err != nil {
		return spec, rep, fmt.Errorf("bleeds ready failed: %s", strings.TrimSpace(string(out)))
	}

	var env bleedsReadyEnvelope
	if err := json.Unmarshal(out, &env); err != nil {
		return spec, rep, fmt.Errorf("parse bleeds ready JSON: %w", err)
	}
	rep.ReadyTotal = len(env.Ready)
	if len(env.Ready) == 0 {
		return spec, rep, errors.New("bleeds has 0 ready unblocked tasks")
	}

	issueByID := make(map[string]bleedsIssue, len(env.Ready))
	for _, iss := range env.Ready {
		issueByID[iss.ID] = iss
	}

	safePathsByID := make(map[string]bleedsLaneGroup, len(env.Lanes.ParallelSafeGroups))
	for _, g := range env.Lanes.ParallelSafeGroups {
		safePathsByID[g.ID] = g
	}
	unscopedSet := make(map[string]bool, len(env.Lanes.UnscopedIDs))
	for _, id := range env.Lanes.UnscopedIDs {
		unscopedSet[id] = true
	}

	modeName := strings.ToLower(strings.TrimSpace(opts.Mode))
	if modeName == "" {
		modeName = "normal"
	}
	preset, ok := Modes[modeName]
	if !ok {
		return spec, rep, fmt.Errorf("invalid mode %q (expected normal, turbo, insane, or army)", opts.Mode)
	}

	tasks := make([]TaskSpec, 0, len(env.Ready))
	for _, iss := range env.Ready {
		if grp, isSafe := safePathsByID[iss.ID]; isSafe {
			cleanFiles := make([]string, 0, len(grp.Paths))
			existingInputs := make([]string, 0, len(grp.Paths))
			for _, p := range grp.Paths {
				if norm, _, nErr := NormalizeRelPath(p); nErr == nil {
					cleanFiles = append(cleanFiles, norm)
					if st, sErr := os.Stat(filepath.FromSlash(norm)); sErr == nil && !st.IsDir() && st.Size() <= 192*1024 {
						existingInputs = append(existingInputs, norm)
					}
				}
			}
			meta := map[string]string{"title": iss.Title}
			if grp.Lane != "" {
				meta["lane"] = grp.Lane
			}
			tasks = append(tasks, TaskSpec{
				ID:       iss.ID,
				BleedsID: iss.ID,
				Files:    cleanFiles,
				Inputs:   existingInputs,
				Prompt:   formatBleedsTaskPrompt(iss),
				Meta:     meta,
			})
			continue
		}

		if unscopedSet[iss.ID] && preset.Name != "army" {
			tasks = append(tasks, TaskSpec{
				ID:       iss.ID,
				BleedsID: iss.ID,
				Prompt:   formatBleedsTaskPrompt(iss),
				Meta:     map[string]string{"title": iss.Title},
			})
			continue
		}

		// Excluded due to path overlap with another ready issue (or unscoped in army mode).
		rep.SkippedOverlaps = append(rep.SkippedOverlaps, iss.ID)
	}

	if len(tasks) == 0 {
		return spec, rep, fmt.Errorf("0 parallel-safe tasks eligible for %s mode (%d skipped due to overlapping/missing paths)", preset.Name, len(rep.SkippedOverlaps))
	}
	rep.Admitted = len(tasks)

	sys := strings.TrimSpace(opts.System)
	if sys == "" {
		sys = "You are a focused DeepSwarm worker executing a single Bleeds task slice. Respect the task scope and acceptance criteria strictly. Emit clean, complete, production-ready output with no filler."
	}
	fmtName := strings.TrimSpace(opts.Format)
	if fmtName == "" {
		fmtName = "raw"
	}

	spec = JobSpec{
		Name:        "bleeds-" + preset.Name,
		Mode:        preset.Name,
		Model:       DefaultModel,
		System:      sys,
		Format:      fmtName,
		Reasoning:   preset.Reasoning,
		MaxTokens:   4096,
		BudgetUSD:   preset.BudgetUSD,
		Concurrency: preset.Concurrency,
		Retries:     preset.Retries,
		Sort:        "price",
		GateCmd:     strings.TrimSpace(opts.GateCmd),
		OutDir:      opts.OutDir,
		Tasks:       tasks,
	}
	if spec.OutDir == "" {
		spec.OutDir = "deepswarm-out"
	}
	if err := spec.ApplyDefaults(); err != nil {
		return spec, rep, err
	}
	return spec, rep, nil
}

func formatBleedsTaskPrompt(iss bleedsIssue) string {
	var sb strings.Builder
	sb.WriteString("Task ID: ")
	sb.WriteString(iss.ID)
	sb.WriteString("\nTitle: ")
	sb.WriteString(strings.TrimSpace(iss.Title))
	if desc := stripBleedsMetadataLines(iss.Description); desc != "" {
		sb.WriteString("\n\nDescription:\n")
		sb.WriteString(desc)
	}
	if des := strings.TrimSpace(iss.Design); des != "" {
		sb.WriteString("\n\nDesign Notes:\n")
		sb.WriteString(des)
	}
	if acc := strings.TrimSpace(iss.AcceptanceCriteria); acc != "" {
		sb.WriteString("\n\nAcceptance Criteria:\n")
		sb.WriteString(acc)
	}
	return sb.String()
}

func stripBleedsMetadataLines(desc string) string {
	var kept []string
	for line := range strings.SplitSeq(strings.TrimSpace(desc), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "Lane:") || strings.HasPrefix(trimmed, "Paths:") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

// bleedsTracker syncs worker claim/close/failure comments back into `.bleeds/` during a run.
type bleedsTracker struct {
	bin string
}

func newBleedsTracker(spec JobSpec) *bleedsTracker {
	if spec.NoBleeds {
		return nil
	}
	hasLinkedTask := false
	for _, t := range spec.Tasks {
		if strings.TrimSpace(t.BleedsID) != "" {
			hasLinkedTask = true
			break
		}
	}
	if !hasLinkedTask || !HasBleedsWorkspace("") {
		return nil
	}
	bin := spec.BleedsBin
	if bin == "" {
		bin = FindBleedsBin()
	}
	if bin == "" {
		return nil
	}
	return &bleedsTracker{bin: bin}
}

func (bt *bleedsTracker) claim(issueID string) error {
	if bt == nil || issueID == "" {
		return nil
	}
	out, err := exec.Command(bt.bin, "claim", issueID, "--assignee", "deepswarm", "-q").CombinedOutput()
	if err != nil {
		return fmt.Errorf("bleeds claim %s: %s", issueID, strings.TrimSpace(string(out)))
	}
	return nil
}

func (bt *bleedsTracker) closeOK(issueID string, res TaskResult) {
	if bt == nil || issueID == "" {
		return
	}
	art := res.OutFile
	if art == "" {
		for _, p := range res.OutFiles {
			art = p
			break
		}
	}
	reason := fmt.Sprintf("deepswarm ok (%s, $%.5f)", art, res.CostUSD)
	_ = exec.Command(bt.bin, "close", issueID, "--reason", reason, "-q").Run()
}

func (bt *bleedsTracker) releaseOnIncomplete(issueID string) {
	if bt == nil || issueID == "" {
		return
	}
	_ = exec.Command(bt.bin, "update", issueID, "--status", "open", "-q").Run()
}

func (bt *bleedsTracker) recordFailure(issueID string, res TaskResult) {
	if bt == nil || issueID == "" {
		return
	}
	_ = exec.Command(bt.bin, "update", issueID, "--status", "open", "-q").Run()
	detail := res.Error
	if res.GateOutput != "" {
		detail = strings.ReplaceAll(truncate(res.GateOutput, 220), "\n", " ")
	}
	note := fmt.Sprintf("deepswarm %s after %d attempt(s): %s", res.Outcome, res.Attempts, truncate(detail, 260))
	_ = exec.Command(bt.bin, "comments", "add", issueID, note, "-q").Run()
}
