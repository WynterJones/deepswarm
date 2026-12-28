package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/WynterJones/deepswarm/internal/openrouter"
)

// Run executes the job spec with static prompt prefix caching, warm-cache canary preflight,
// pre-call USD budget reservation, deterministic gate checks, surgical repair loops, and synthesis.
func Run(ctx context.Context, client *openrouter.Client, spec JobSpec, logFn func(string)) (*Summary, []TaskResult, error) {
	if err := spec.ApplyDefaults(); err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(spec.OutDir, 0o755); err != nil {
		return nil, nil, err
	}

	staticSystem := strings.TrimSpace(spec.System)
	if spec.ContextFile != "" {
		b, err := os.ReadFile(spec.ContextFile)
		if err != nil {
			return nil, nil, fmt.Errorf("read context_file: %w", err)
		}
		staticSystem = strings.TrimSpace(staticSystem + "\n\n" + string(b))
	}

	taskPrompts := make([]string, len(spec.Tasks))
	taskFingerprints := make([]string, len(spec.Tasks))
	for i, t := range spec.Tasks {
		builtPrompt, err := buildUserPromptWithInputs(t, spec.MaxInputBytes)
		if err != nil {
			return nil, nil, err
		}
		taskPrompts[i] = builtPrompt
		taskFingerprints[i] = computeTaskFingerprint(staticSystem, spec, t, builtPrompt)
	}

	resultsPath := filepath.Join(spec.OutDir, "results.jsonl")
	var resumedMap map[string]TaskResult
	if spec.Resume {
		resumedMap = loadResumableResults(resultsPath)
	} else {
		_ = os.Remove(resultsPath)
	}

	promptRate, complRate := 0.00000015, 0.00000060
	var maxPrice *openrouter.MaxPricePrefs
	if models, err := client.ListModels(ctx, spec.Model); err == nil {
		for _, m := range models {
			if strings.EqualFold(m.ID, spec.Model) {
				promptRate, complRate = m.PerTokenRates()
				maxPrice = &openrouter.MaxPricePrefs{
					Prompt:     round(max(promptRate*1e6*4, 0.50), 4),
					Completion: round(max(complRate*1e6*4, 2.00), 4),
				}
				break
			}
		}
	}

	budget := newBudgetTracker(spec.BudgetUSD, promptRate, complRate)
	bleeds := newBleedsTracker(spec)
	var bleedsClosed atomic.Int32
	start := time.Now()

	var startKeyUsage *float64
	if ki, err := client.KeyStatus(ctx); err == nil {
		u := ki.Usage
		startKeyUsage = &u
	}

	var (
		persistMu       sync.Mutex
		persistErr      error
		totalCalls      atomic.Int64
		nextKeyPollAt   atomic.Int64
		keyPollBusy     atomic.Bool
		totalPrompt     atomic.Int64
		totalCached     atomic.Int64
		totalCompletion atomic.Int64
		doneCount       atomic.Int64
	)
	nextKeyPollAt.Store(20)

	reasoningPrefs := buildReasoning(spec.Reasoning)
	allowFB := true
	provPrefs := &openrouter.ProviderPrefs{
		Sort:           spec.Sort,
		Order:          spec.Providers,
		AllowFallbacks: &allowFB,
		MaxPrice:       maxPrice,
	}
	var respFmt *openrouter.ResponseFormat
	if spec.Format == "json" {
		respFmt = &openrouter.ResponseFormat{Type: "json_object"}
	}

	gateLimit := min(spec.Concurrency, max(2, runtime.NumCPU()*2))
	gateSem := make(chan struct{}, gateLimit)

	sessionShards := 1
	if spec.Concurrency >= 32 {
		sessionShards = 4
	} else if spec.Concurrency >= 12 {
		sessionShards = 2
	}
	sessionBase := "ds-" + sanitizeID(spec.Name)
	if sessionBase == "ds-" {
		sessionBase = "ds-wave"
	}

	results := make([]TaskResult, len(spec.Tasks))

	recordTask := func(idx int, res TaskResult) {
		results[idx] = res
		d := doneCount.Add(1)
		if logFn != nil {
			tag := ""
			if res.Resumed {
				tag = " [resumed]"
			}
			logFn(fmt.Sprintf("[%d/%d] %s => %s%s (a%d) $%.5f (total $%.4f)",
				d, len(spec.Tasks), res.ID, res.Outcome, tag, res.Attempts, res.CostUSD, budget.spentUSD()))
		}
		persistMu.Lock()
		if err := appendJSONL(resultsPath, res); err != nil && persistErr == nil {
			persistErr = err
		}
		persistMu.Unlock()
	}

	onUsage := func(u openrouter.Usage) {
		calls := totalCalls.Add(1)
		totalPrompt.Add(int64(u.PromptTokens))
		totalCached.Add(int64(u.PromptTokensDetails.CachedTokens))
		totalCompletion.Add(int64(u.CompletionTokens))

		target := nextKeyPollAt.Load()
		if startKeyUsage != nil && calls >= target && !budget.isStopped() {
			if keyPollBusy.CompareAndSwap(false, true) {
				nextKeyPollAt.Store(calls + 20)
				go func() {
					defer keyPollBusy.Store(false)
					pCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
					defer cancel()
					if ki, err := client.KeyStatus(pCtx); err == nil {
						if ki.Usage-*startKeyUsage >= spec.BudgetUSD {
							budget.markStopped()
						}
					}
				}()
			}
		}
	}

	runOne := func(idx int) {
		t := spec.Tasks[idx]
		fp := taskFingerprints[idx]
		if prev, ok := resumedMap[t.ID]; ok && prev.Fingerprint == fp {
			prev.Resumed = true
			recordTask(idx, prev)
			return
		}
		if ctx.Err() != nil {
			r := TaskResult{ID: t.ID, Fingerprint: fp, Error: ctx.Err().Error(), Meta: t.Meta}
			r.Transition(StatusCancelled)
			recordTask(idx, r)
			return
		}
		if budget.isStopped() {
			r := TaskResult{ID: t.ID, Fingerprint: fp, Meta: t.Meta}
			r.Transition(StatusSkippedBudget)
			recordTask(idx, r)
			return
		}
		sessID := fmt.Sprintf("%s-%d", sessionBase, idx%sessionShards)
		bid := strings.TrimSpace(t.BleedsID)
		if bleeds != nil && bid != "" {
			if cErr := bleeds.claim(bid); cErr != nil {
				r := TaskResult{ID: t.ID, Fingerprint: fp, Error: cErr.Error(), Meta: t.Meta}
				r.Transition(StatusError)
				recordTask(idx, r)
				return
			}
		}
		res := execTask(ctx, client, spec, staticSystem, t, taskPrompts[idx], fp, sessID, idx, reasoningPrefs, provPrefs, respFmt, budget, gateSem, onUsage)
		if bleeds != nil && bid != "" {
			switch res.Outcome {
			case StatusOK:
				bleeds.closeOK(bid, res)
				bleedsClosed.Add(1)
			case StatusSkippedBudget, StatusCancelled:
				bleeds.releaseOnIncomplete(bid)
			default:
				bleeds.recordFailure(bid, res)
			}
		}
		recordTask(idx, res)
	}

	startIdx := 0
	useWarmCanary := len(spec.Tasks) >= 4 && spec.Concurrency >= 2
	if spec.WarmCache != nil {
		useWarmCanary = *spec.WarmCache && len(spec.Tasks) > 1 && spec.Concurrency > 1
	}
	if useWarmCanary {
		runOne(0)
		startIdx = 1
	}

	rem := len(spec.Tasks) - startIdx
	if rem > 0 {
		workers := min(spec.Concurrency, rem)
		jobs := make(chan int, rem)
		for i := startIdx; i < len(spec.Tasks); i++ {
			jobs <- i
		}
		close(jobs)

		var wg sync.WaitGroup
		wg.Add(workers)
		for range workers {
			go func() {
				defer wg.Done()
				for idx := range jobs {
					runOne(idx)
				}
			}()
		}
		wg.Wait()
	}

	var reducePath string
	if spec.Reduce != nil && ctx.Err() == nil && !budget.isStopped() {
		rp, err := runReducePass(ctx, client, spec, results, budget, gateSem, onUsage, logFn)
		if err != nil && logFn != nil {
			logFn(fmt.Sprintf("[reduce] warning: %v", err))
		} else {
			reducePath = rp
		}
	}

	var endKeyUsage *float64
	kCtx, kCancel := context.WithTimeout(context.Background(), 5*time.Second)
	if ki, err := client.KeyStatus(kCtx); err == nil {
		u := ki.Usage
		endKeyUsage = &u
	}
	kCancel()

	sum := buildSummary(spec, results, start, totalCalls.Load(), totalPrompt.Load(), totalCached.Load(), totalCompletion.Load(), budget, startKeyUsage, endKeyUsage, reducePath)
	sum.BleedsClosed = int(bleedsClosed.Load())

	digestPath := filepath.Join(spec.OutDir, "digest.md")
	sum.DigestFile = digestPath
	if err := writeAtomicFile(digestPath, []byte(renderDigestMarkdown(sum))); err != nil && persistErr == nil {
		persistErr = err
	}

	summaryBytes, err := json.MarshalIndent(sum, "", "  ")
	if err != nil {
		return sum, results, err
	}
	if err := writeAtomicFile(filepath.Join(spec.OutDir, "summary.json"), append(summaryBytes, '\n')); err != nil && persistErr == nil {
		persistErr = err
	}
	if persistErr != nil {
		return sum, results, fmt.Errorf("persist run artifacts: %w", persistErr)
	}
	return sum, results, nil
}

func execTask(
	ctx context.Context,
	client *openrouter.Client,
	spec JobSpec,
	staticSystem string,
	t TaskSpec,
	userPrompt string,
	fingerprint string,
	sessionID string,
	taskIdx int,
	baseReasoning *openrouter.ReasoningPrefs,
	provider *openrouter.ProviderPrefs,
	respFmt *openrouter.ResponseFormat,
	budget *budgetTracker,
	gateSem chan struct{},
	onUsage func(openrouter.Usage),
) TaskResult {
	t0 := time.Now()
	res := TaskResult{ID: t.ID, Outcome: StatusPending, Fingerprint: fingerprint, Meta: t.Meta}

	outRel := strings.TrimSpace(t.OutFile)
	if outRel == "" && len(t.OutFiles) == 0 {
		outRel = defaultTaskOutRel(spec.Format, t.ID)
	}
	var finalOutPath string
	if outRel != "" {
		cleanRel, _, _ := NormalizeRelPath(outRel)
		finalOutPath = filepath.Join(spec.OutDir, filepath.FromSlash(cleanRel))
	}

	baseMsgs := make([]openrouter.Message, 0, 2)
	if staticSystem != "" {
		baseMsgs = append(baseMsgs, openrouter.Message{Role: "system", Content: staticSystem})
	}
	baseMsgs = append(baseMsgs, openrouter.Message{Role: "user", Content: userPrompt})

	curMsgs := baseMsgs
	callMaxTokens := spec.MaxTokens
	callReasoning := baseReasoning
	maxAttempts := 1 + spec.Retries

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if ctx.Err() != nil {
			res.Transition(StatusCancelled)
			res.Error = ctx.Err().Error()
			break
		}

		promptChars := len(staticSystem) + len(userPrompt)
		for _, m := range curMsgs[len(baseMsgs):] {
			promptChars += len(m.Content)
		}
		estNano := budget.estimateNano(promptChars, callMaxTokens)
		if !budget.reserve(estNano) {
			res.Transition(StatusSkippedBudget)
			if res.Attempts == 0 {
				res.Error = "budget limit reached before call"
			}
			break
		}

		res.Attempts = attempt
		cr, err := client.Chat(ctx, openrouter.ChatRequest{
			Model:          spec.Model,
			Messages:       curMsgs,
			MaxTokens:      callMaxTokens,
			Temperature:    spec.Temperature,
			SessionID:      sessionID,
			Provider:       provider,
			Reasoning:      callReasoning,
			ResponseFormat: respFmt,
		})

		if cr != nil && (cr.Usage.PromptTokens > 0 || cr.Usage.CompletionTokens > 0 || cr.Usage.Cost > 0) {
			cost, _ := budget.settle(estNano, cr.Usage)
			res.PromptTokens += cr.Usage.PromptTokens
			res.CachedTokens += cr.Usage.PromptTokensDetails.CachedTokens
			res.CompletionTokens += cr.Usage.CompletionTokens
			res.CostUSD = round(res.CostUSD+cost, 6)
			if cr.Provider != "" {
				res.Provider = cr.Provider
			}
			if cr.FinishReason != "" {
				res.FinishReason = cr.FinishReason
			}
			onUsage(cr.Usage)
		} else {
			budget.release(estNano)
		}

		if err != nil {
			if ctx.Err() != nil {
				res.Transition(StatusCancelled)
				res.Error = ctx.Err().Error()
				break
			}
			if errors.Is(err, openrouter.ErrBudgetExceeded) {
				budget.markStopped()
				res.Transition(StatusSkippedBudget)
				res.Error = err.Error()
				break
			}
			if cr != nil && cr.FinishReason == "length" && attempt < maxAttempts && !budget.isStopped() {
				res.Transition(StatusTruncFail)
				res.Error = err.Error()
				callMaxTokens = min(16384, callMaxTokens+max(1024, callMaxTokens/2))
				f := false
				callReasoning = &openrouter.ReasoningPrefs{Enabled: &f}
				continue
			}
			res.Transition(StatusError)
			res.Error = err.Error()
			break
		}

		if cr.FinishReason == "length" {
			res.Transition(StatusTruncFail)
			res.Error = fmt.Sprintf("completion truncated at max_tokens=%d (finish_reason=length)", callMaxTokens)
			if attempt < maxAttempts && !budget.isStopped() {
				callMaxTokens = min(16384, callMaxTokens+max(1024, callMaxTokens/2))
				f := false
				callReasoning = &openrouter.ReasoningPrefs{Enabled: &f}
				curMsgs = buildRepairTurn(baseMsgs, cr, "Your previous response was cut off at max_tokens. Emit a tighter, complete response matching the required format.")
				continue
			}
			break
		}

		content := cr.Content
		sections, parseErr := ParseFormat(spec.Format, spec.Delimiters, content)
		if parseErr != nil {
			res.Transition(StatusParseFail)
			res.Error = parseErr.Error()
			if attempt < maxAttempts && !budget.isStopped() {
				curMsgs = buildRepairTurn(baseMsgs, cr, fmt.Sprintf("Output parse failed: %s. Re-emit the complete corrected output strictly matching the required format.", parseErr.Error()))
				continue
			}
			break
		}

		stagedPrimary, stagedMap, finalMap, stageErr := stageTaskOutputs(spec, t, taskIdx, attempt, finalOutPath, content, sections)
		if stageErr != nil {
			res.Transition(StatusError)
			res.Error = stageErr.Error()
			break
		}

		if len(sections) > 0 {
			res.Sections = make(map[string]string, len(sections))
			for k := range sections {
				res.Sections[k] = fmt.Sprintf("%d bytes", len(sections[k]))
			}
		}

		if strings.TrimSpace(spec.GateCmd) == "" {
			if err := promoteStagedOutputs(stagedPrimary, finalOutPath, stagedMap, finalMap); err != nil {
				cleanupStagedOutputs(stagedPrimary, stagedMap)
				res.Transition(StatusError)
				res.Error = err.Error()
				break
			}
			res.OutFile = finalOutPath
			if len(finalMap) > 0 {
				res.OutFiles = finalMap
			}
			res.Transition(StatusOK)
			res.Error = ""
			res.GateOutput = ""
			break
		}

		gateCtx := context.WithoutCancel(ctx)
		if ctx.Err() != nil {
			cleanupStagedOutputs(stagedPrimary, stagedMap)
			res.Transition(StatusCancelled)
			res.Error = ctx.Err().Error()
			break
		}

		gatePrimary := stagedPrimary
		if gatePrimary == "" {
			for _, d := range spec.Delimiters {
				if p, ok := stagedMap[d]; ok {
					gatePrimary = p
					break
				}
			}
		}

		gateSem <- struct{}{}
		ok, gateOut := runGate(gateCtx, spec.GateCmd, t.ID, spec.OutDir, gatePrimary, stagedMap, time.Duration(spec.GateTimeout)*time.Second)
		<-gateSem

		res.GateOutput = truncate(gateOut, 1600)
		if ok {
			if err := promoteStagedOutputs(stagedPrimary, finalOutPath, stagedMap, finalMap); err != nil {
				cleanupStagedOutputs(stagedPrimary, stagedMap)
				res.Transition(StatusError)
				res.Error = err.Error()
				break
			}
			res.OutFile = finalOutPath
			if len(finalMap) > 0 {
				res.OutFiles = finalMap
			}
			res.Transition(StatusOK)
			res.Error = ""
			break
		}

		cleanupStagedOutputs(stagedPrimary, stagedMap)
		res.Transition(StatusGateFail)
		res.Error = "gate command exited non-zero"
		if attempt < maxAttempts && !budget.isStopped() {
			curMsgs = buildRepairTurn(baseMsgs, cr, fmt.Sprintf("Validation gate FAILED with this exact output:\n%s\n\nFix every reported error and re-emit the complete corrected output.", truncate(gateOut, 2400)))
			continue
		}
		break
	}

	res.DurationMS = time.Since(t0).Milliseconds()
	return res
}

func buildRepairTurn(baseMsgs []openrouter.Message, cr *openrouter.ChatResult, feedback string) []openrouter.Message {
	msgs := make([]openrouter.Message, 0, len(baseMsgs)+2)
	msgs = append(msgs, baseMsgs...)
	msgs = append(msgs, openrouter.Message{
		Role:             "assistant",
		Content:          cr.Content,
		Reasoning:        cr.Reasoning,
		ReasoningContent: cr.ReasoningContent,
		ReasoningDetails: cr.ReasoningDetails,
	})
	msgs = append(msgs, openrouter.Message{Role: "user", Content: feedback})
	return msgs
}

func buildUserPromptWithInputs(t TaskSpec, maxBytes int) (string, error) {
	if len(t.Inputs) == 0 {
		return t.Prompt, nil
	}
	var sb strings.Builder
	total := 0
	for _, rawPath := range t.Inputs {
		cleanRel, _, err := NormalizeRelPath(rawPath)
		if err != nil {
			return "", fmt.Errorf("task %q input %q: %w", t.ID, rawPath, err)
		}
		data, err := os.ReadFile(filepath.FromSlash(cleanRel))
		if err != nil {
			return "", fmt.Errorf("task %q cannot read input %q: %w", t.ID, cleanRel, err)
		}
		total += len(data)
		if total > maxBytes {
			return "", fmt.Errorf("task %q inputs exceed max_input_bytes (%d > %d)", t.ID, total, maxBytes)
		}
		sb.WriteString("<file path=\"")
		sb.WriteString(cleanRel)
		sb.WriteString("\">\n")
		sb.Write(data)
		if len(data) == 0 || data[len(data)-1] != '\n' {
			sb.WriteByte('\n')
		}
		sb.WriteString("</file>\n\n")
	}
	sb.WriteString(t.Prompt)
	return sb.String(), nil
}
