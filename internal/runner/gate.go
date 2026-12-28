package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/WynterJones/deepswarm/internal/openrouter"
)

func stageTaskOutputs(
	spec JobSpec,
	t TaskSpec,
	taskIdx int,
	attempt int,
	finalOutPath string,
	rawContent string,
	sections map[string]string,
) (stagedPrimary string, stagedMap map[string]string, finalMap map[string]string, err error) {
	stagePrefix := fmt.Sprintf(".ds-stage-%d-a%d-", taskIdx, attempt)

	if len(t.OutFiles) > 0 && len(sections) > 0 {
		stagedMap = make(map[string]string, len(t.OutFiles))
		finalMap = make(map[string]string, len(t.OutFiles))
		for sec, relDest := range t.OutFiles {
			cleanRel, _, nErr := NormalizeRelPath(relDest)
			if nErr != nil {
				cleanupStagedOutputs("", stagedMap)
				return "", nil, nil, nErr
			}
			destPath := filepath.Join(spec.OutDir, filepath.FromSlash(cleanRel))
			if mkErr := os.MkdirAll(filepath.Dir(destPath), 0o755); mkErr != nil {
				cleanupStagedOutputs("", stagedMap)
				return "", nil, nil, mkErr
			}
			stPath := filepath.Join(filepath.Dir(destPath), stagePrefix+filepath.Base(destPath))
			body := sections[sec]
			if body != "" && body[len(body)-1] != '\n' {
				body += "\n"
			}
			if wErr := os.WriteFile(stPath, []byte(body), 0o644); wErr != nil {
				cleanupStagedOutputs("", stagedMap)
				return "", nil, nil, wErr
			}
			stagedMap[sec] = stPath
			finalMap[sec] = destPath
		}
	}

	if finalOutPath != "" {
		if mkErr := os.MkdirAll(filepath.Dir(finalOutPath), 0o755); mkErr != nil {
			cleanupStagedOutputs("", stagedMap)
			return "", nil, nil, mkErr
		}
		stagedPrimary = filepath.Join(filepath.Dir(finalOutPath), stagePrefix+filepath.Base(finalOutPath))
		payload := rawContent
		switch spec.Format {
		case "json":
			payload = extractJSONObject(rawContent)
		case "delim":
			if len(spec.Delimiters) == 1 {
				payload = sections[spec.Delimiters[0]]
			} else if len(stagedMap) == 0 && len(sections) > 0 {
				stagedMap = make(map[string]string, len(sections))
				finalMap = make(map[string]string, len(sections))
				base := strings.TrimSuffix(finalOutPath, filepath.Ext(finalOutPath))
				for _, sec := range spec.Delimiters {
					secDest := base + "." + strings.ToLower(sanitizeID(sec))
					stSec := filepath.Join(filepath.Dir(secDest), stagePrefix+filepath.Base(secDest))
					if wErr := os.WriteFile(stSec, []byte(sections[sec]+"\n"), 0o644); wErr != nil {
						cleanupStagedOutputs("", stagedMap)
						return "", nil, nil, wErr
					}
					stagedMap[sec] = stSec
					finalMap[sec] = secDest
				}
			}
		}
		if wErr := os.WriteFile(stagedPrimary, []byte(payload), 0o644); wErr != nil {
			cleanupStagedOutputs("", stagedMap)
			return "", nil, nil, wErr
		}
	}

	return stagedPrimary, stagedMap, finalMap, nil
}

func promoteStagedOutputs(stagedPrimary, finalPrimary string, stagedMap, finalMap map[string]string) error {
	if stagedPrimary != "" && finalPrimary != "" {
		if err := os.Rename(stagedPrimary, finalPrimary); err != nil {
			return err
		}
	}
	for sec, st := range stagedMap {
		if dest := finalMap[sec]; dest != "" {
			if err := os.Rename(st, dest); err != nil {
				return err
			}
		}
	}
	return nil
}

func cleanupStagedOutputs(stagedPrimary string, stagedMap map[string]string) {
	if stagedPrimary != "" {
		_ = os.Remove(stagedPrimary)
	}
	for _, st := range stagedMap {
		_ = os.Remove(st)
	}
}

func runReducePass(
	ctx context.Context,
	client *openrouter.Client,
	spec JobSpec,
	results []TaskResult,
	budget *budgetTracker,
	gateSem chan struct{},
	onUsage func(openrouter.Usage),
	logFn func(string),
) (string, error) {
	var sb strings.Builder
	included := 0
	const maxReduceBytes = 192 * 1024
	for _, r := range results {
		if r.Outcome != StatusOK {
			continue
		}
		path := r.OutFile
		if path == "" {
			for _, p := range r.OutFiles {
				path = p
				break
			}
		}
		if path == "" {
			continue
		}
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if sb.Len()+len(b) > maxReduceBytes {
			break
		}
		sb.WriteString("<artifact id=\"")
		sb.WriteString(r.ID)
		sb.WriteString("\">\n")
		sb.Write(b)
		if len(b) == 0 || b[len(b)-1] != '\n' {
			sb.WriteByte('\n')
		}
		sb.WriteString("</artifact>\n\n")
		included++
	}
	if included == 0 {
		return "", errors.New("no passing artifacts to synthesize")
	}

	model := strings.TrimSpace(spec.Reduce.Model)
	if model == "" {
		model = spec.Model
	}
	maxTok := spec.Reduce.MaxTokens
	if maxTok <= 0 {
		maxTok = 4096
	}
	userMsg := sb.String() + spec.Reduce.Prompt
	estNano := budget.estimateNano(len(userMsg), maxTok)
	if !budget.reserve(estNano) {
		return "", errors.New("insufficient remaining budget for reduce pass")
	}

	f := false
	cr, err := client.Chat(ctx, openrouter.ChatRequest{
		Model:     model,
		Messages:  []openrouter.Message{{Role: "user", Content: userMsg}},
		MaxTokens: maxTok,
		Reasoning: &openrouter.ReasoningPrefs{Enabled: &f},
	})
	if cr != nil && (cr.Usage.PromptTokens > 0 || cr.Usage.CompletionTokens > 0 || cr.Usage.Cost > 0) {
		budget.settle(estNano, cr.Usage)
		onUsage(cr.Usage)
	} else {
		budget.release(estNano)
	}
	if err != nil {
		return "", err
	}

	cleanRel, _, _ := NormalizeRelPath(spec.Reduce.OutFile)
	finalDest := filepath.Join(spec.OutDir, filepath.FromSlash(cleanRel))
	if err := os.MkdirAll(filepath.Dir(finalDest), 0o755); err != nil {
		return "", err
	}
	stageDest := filepath.Join(filepath.Dir(finalDest), ".ds-stage-reduce-"+filepath.Base(finalDest))
	if err := os.WriteFile(stageDest, []byte(cr.Content+"\n"), 0o644); err != nil {
		return "", err
	}
	if strings.TrimSpace(spec.Reduce.GateCmd) != "" {
		gateSem <- struct{}{}
		ok, gOut := runGate(ctx, spec.Reduce.GateCmd, "__reduce__", spec.OutDir, stageDest, nil, time.Duration(spec.GateTimeout)*time.Second)
		<-gateSem
		if !ok {
			_ = os.Remove(stageDest)
			return "", fmt.Errorf("reduce gate failed: %s", truncate(gOut, 400))
		}
	}
	if err := os.Rename(stageDest, finalDest); err != nil {
		_ = os.Remove(stageDest)
		return "", err
	}
	if logFn != nil {
		logFn(fmt.Sprintf("[reduce] synthesized %d artifacts -> %s", included, finalDest))
	}
	return finalDest, nil
}

func ParseFormat(format string, delims []string, raw string) (map[string]string, error) {
	switch format {
	case "raw":
		if strings.TrimSpace(raw) == "" {
			return nil, errors.New("empty raw output")
		}
		return nil, nil
	case "json":
		clean := extractJSONObject(raw)
		var v any
		if err := json.Unmarshal([]byte(clean), &v); err != nil {
			return nil, fmt.Errorf("invalid JSON: %w", err)
		}
		return nil, nil
	case "delim":
		out := make(map[string]string, len(delims))
		cursor := 0
		for i, name := range delims {
			marker := "<<<" + name + ">>>"
			relIdx := strings.Index(raw[cursor:], marker)
			if relIdx < 0 {
				return nil, fmt.Errorf("missing delimiter %s", marker)
			}
			start := cursor + relIdx + len(marker)
			end := len(raw)
			if i+1 < len(delims) {
				nextMarker := "<<<" + delims[i+1] + ">>>"
				nIdx := strings.Index(raw[start:], nextMarker)
				if nIdx < 0 {
					return nil, fmt.Errorf("missing delimiter %s after %s", nextMarker, marker)
				}
				end = start + nIdx
			}
			if strings.Contains(raw[start:end], marker) {
				return nil, fmt.Errorf("duplicate delimiter %s", marker)
			}
			val := stripFence(raw[start:end])
			if strings.TrimSpace(val) == "" {
				return nil, fmt.Errorf("empty section %s", marker)
			}
			out[name] = val
			cursor = end
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unknown format %q", format)
	}
}

type limitedBuffer struct {
	buf       bytes.Buffer
	maxBytes  int
	truncated bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	origLen := len(p)
	rem := l.maxBytes - l.buf.Len()
	if rem <= 0 {
		l.truncated = true
		return origLen, nil
	}
	if len(p) > rem {
		p = p[:rem]
		l.truncated = true
	}
	_, _ = l.buf.Write(p)
	return origLen, nil
}

func (l *limitedBuffer) String() string {
	s := strings.TrimSpace(l.buf.String())
	if l.truncated {
		return s + "\n...[gate output truncated]"
	}
	return s
}

func runGate(ctx context.Context, cmdTmpl, id, outDir, outPath string, sectionPaths map[string]string, timeout time.Duration) (bool, string) {
	gCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	script := cmdTmpl
	script = strings.ReplaceAll(script, `"{{out}}"`, `"$DEEPSWARM_OUT"`)
	script = strings.ReplaceAll(script, `'{{out}}'`, `"$DEEPSWARM_OUT"`)
	script = strings.ReplaceAll(script, `{{out}}`, `"$DEEPSWARM_OUT"`)
	script = strings.ReplaceAll(script, `"{{id}}"`, `"$DEEPSWARM_ID"`)
	script = strings.ReplaceAll(script, `'{{id}}'`, `"$DEEPSWARM_ID"`)
	script = strings.ReplaceAll(script, `{{id}}`, `"$DEEPSWARM_ID"`)

	env := append(os.Environ(),
		"DEEPSWARM_OUT="+outPath,
		"DEEPSWARM_ID="+id,
		"DEEPSWARM_OUT_DIR="+outDir,
	)
	for sec, p := range sectionPaths {
		envKey := "DEEPSWARM_OUT_" + strings.ToUpper(sanitizeEnvName(sec))
		env = append(env, envKey+"="+p)
		ph := "{{out." + sec + "}}"
		script = strings.ReplaceAll(script, `"`+ph+`"`, `"$`+envKey+`"`)
		script = strings.ReplaceAll(script, `'`+ph+`'`, `"$`+envKey+`"`)
		script = strings.ReplaceAll(script, ph, `"$`+envKey+`"`)
	}

	cmd := exec.CommandContext(gCtx, "bash", "-cu", script)
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
	cmd.WaitDelay = 2 * time.Second

	out := &limitedBuffer{maxBytes: 64 * 1024}
	cmd.Stdout = out
	cmd.Stderr = out
	err := cmd.Run()
	return err == nil, out.String()
}

func extractJSONObject(raw string) string {
	s := stripFence(raw)
	if json.Valid([]byte(s)) {
		return s
	}
	a := strings.IndexAny(s, "{[")
	b := strings.LastIndexAny(s, "}]")
	if a >= 0 && b > a {
		return strings.TrimSpace(s[a : b+1])
	}
	return s
}

func stripFence(s string) string {
	t := strings.TrimSpace(s)
	if !strings.HasPrefix(t, "```") {
		return t
	}
	if nl := strings.IndexByte(t, '\n'); nl >= 0 {
		t = t[nl+1:]
	}
	if strings.HasSuffix(t, "```") {
		t = t[:len(t)-3]
	}
	return strings.TrimSpace(t)
}
