package runner

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/WynterJones/deepswarm/internal/openrouter"
)

func TestGateRepairLoopPreservesReasoningInputsAndSessionAffinity(t *testing.T) {
	var calls atomic.Int32
	var sawReasoning bool
	var sawInputFile bool
	var sawSessionID bool
	var sameSystem = true

	// Create a temporary read-only input file inside current working dir
	tmpDir := t.TempDir()
	origWD, _ := os.Getwd()
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	if err := os.WriteFile("spec.txt", []byte("NEEDLE_SPEC_42\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/key":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"usage": 0.1, "limit": 2.0, "limit_remaining": 1.9}})
		case "/models":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
		case "/chat/completions":
			var req openrouter.ChatRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.SessionID != "" {
				sawSessionID = true
			}
			if len(req.Messages) == 0 || req.Messages[0].Role != "system" || req.Messages[0].Content != "STATIC_SYS" {
				sameSystem = false
			}
			for _, m := range req.Messages {
				if m.Role == "user" && strings.Contains(m.Content, "NEEDLE_SPEC_42") {
					sawInputFile = true
				}
			}
			n := calls.Add(1)
			content := `{"ok":false}`
			if n == 2 {
				for _, m := range req.Messages {
					if m.Role == "assistant" && (m.ReasoningContent == "think-1" || m.Reasoning == "think-1") {
						sawReasoning = true
					}
				}
				content = `{"ok":true}`
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model":    "deepseek/deepseek-v4.1-flash-1214",
				"provider": "mock",
				"choices": []any{map[string]any{
					"finish_reason": "stop",
					"message":       map[string]any{"content": content, "reasoning": "think-1"},
				}},
				"usage": map[string]any{
					"prompt_tokens":         100,
					"completion_tokens":     20,
					"cost":                  0.001,
					"prompt_tokens_details": map[string]any{"cached_tokens": 80},
				},
			})
		}
	}))
	defer srv.Close()

	c := openrouter.NewClient("test")
	c.BaseURL = srv.URL

	outDir := filepath.Join(tmpDir, "out")
	spec := JobSpec{
		Name:        "repair-test",
		System:      "STATIC_SYS",
		Format:      "json",
		Reasoning:   "low",
		BudgetUSD:   0.50,
		Concurrency: 1,
		Retries:     2,
		GateCmd:     `grep -q '"ok":true' "{{out}}"`,
		OutDir:      outDir,
		Tasks:       []TaskSpec{{ID: "t1", Inputs: []string{"spec.txt"}, Prompt: "go"}},
	}
	sum, res, err := Run(context.Background(), c, spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	if sum.OK != 1 || res[0].Attempts != 2 {
		t.Fatalf("expected OK on attempt 2, got sum=%+v res=%+v", sum, res[0])
	}
	if !sawReasoning || !sawInputFile || !sawSessionID || !sameSystem {
		t.Fatalf("flags: reasoning=%v input=%v session=%v sameSys=%v", sawReasoning, sawInputFile, sawSessionID, sameSystem)
	}
	if sum.CacheHitPct != 80 {
		t.Fatalf("expected 80%% cache hit pct, got %v", sum.CacheHitPct)
	}

	// Verify --resume skips the completed task with 0 new API calls!
	beforeCalls := calls.Load()
	spec.Resume = true
	sum2, res2, err := Run(context.Background(), c, spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	if sum2.OK != 1 || sum2.Resumed != 1 || !res2[0].Resumed || calls.Load() != beforeCalls {
		t.Fatalf("expected resume with 0 calls, got sum2=%+v calls=%d", sum2, calls.Load())
	}
}

func TestBudgetCapReservesPreCallAndFinishesPaidInFlightGate(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/key":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"usage": 0.0, "limit": 2.0, "limit_remaining": 2.0}})
			return
		case "/models":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
			return
		}
		calls.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"provider": "mock",
			"choices":  []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"content": "verified-payload"}}},
			"usage":    map[string]any{"prompt_tokens": 10, "completion_tokens": 5, "cost": 0.06},
		})
	}))
	defer srv.Close()

	c := openrouter.NewClient("test")
	c.BaseURL = srv.URL

	spec := JobSpec{
		Name:        "budget-test",
		System:      "sys",
		BudgetUSD:   0.05,
		Concurrency: 1,
		// Crucially, task 'a' crosses the $0.05 cap AND has a gate_cmd: its gate MUST NOT be cancelled!
		GateCmd: `grep -q "verified-payload" "{{out}}"`,
		OutDir:  filepath.Join(t.TempDir(), "out"),
		Tasks: []TaskSpec{
			{ID: "a", Prompt: "1"},
			{ID: "b", Prompt: "2"},
			{ID: "c", Prompt: "3"},
		},
	}
	sum, res, err := Run(context.Background(), c, spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !sum.StoppedForBudget || calls.Load() != 1 || sum.OK != 1 || sum.SkippedBudget != 2 {
		t.Fatalf("expected task 'a' to pass gate and 'b','c' skipped_budget, got calls=%d sum=%+v res=%+v", calls.Load(), sum, res)
	}

	// Pre-call reservation check: 20 concurrent workers against a tiny $0.005 budget with max_tokens=4096
	// (~$0.0025 worst-case reservation per worker) must admit at most 2 concurrent calls!
	var waveCalls atomic.Int32
	waveSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
			return
		}
		waveCalls.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"content": "ok"}}},
			"usage":   map[string]any{"prompt_tokens": 100, "completion_tokens": 100, "cost": 0.003},
		})
	}))
	defer waveSrv.Close()

	c.BaseURL = waveSrv.URL
	f := false
	tasks := make([]TaskSpec, 20)
	for i := range tasks {
		tasks[i] = TaskSpec{ID: "w" + string(rune('a'+i)), Prompt: "work"}
	}
	waveSpec := JobSpec{
		Name:        "pre-reserve",
		BudgetUSD:   0.005,
		Concurrency: 16,
		MaxTokens:   4096,
		WarmCache:   &f,
		OutDir:      filepath.Join(t.TempDir(), "wave"),
		Tasks:       tasks,
	}
	waveSum, _, err := Run(context.Background(), c, waveSpec, nil)
	if err != nil {
		t.Fatal(err)
	}
	if waveCalls.Load() > 2 || !waveSum.StoppedForBudget {
		t.Fatalf("expected pre-call reservation to cap calls <= 2, got calls=%d sum=%+v", waveCalls.Load(), waveSum)
	}
}

func TestDelimMultiFileAtomicPromotionAndReduce(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
			return
		}
		var req openrouter.ChatRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		last := req.Messages[len(req.Messages)-1].Content
		if strings.Contains(last, "SYNTHESIZE_NOW") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"content": "ALL_SLICES_CLEAN"}}},
				"usage":   map[string]any{"prompt_tokens": 50, "completion_tokens": 10, "cost": 0.0002},
			})
			return
		}
		raw := "<<<COMPONENT>>>\n```tsx\nexport const Hero = () => null;\n```\n<<<SPECIMEN>>>\nexport const spec = 1;"
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"content": raw}}},
			"usage":   map[string]any{"prompt_tokens": 40, "completion_tokens": 30, "cost": 0.0003},
		})
	}))
	defer srv.Close()

	c := openrouter.NewClient("test")
	c.BaseURL = srv.URL

	outDir := filepath.Join(t.TempDir(), "delim-out")
	spec := JobSpec{
		Name:       "delim-reduce",
		Format:     "delim",
		Delimiters: []string{"COMPONENT", "SPECIMEN"},
		BudgetUSD:  0.25,
		// Gate inspects extracted COMPONENT file directly AND tests that $(...) in ID cannot inject shell commands!
		GateCmd: `grep -q "export const Hero" {{out.COMPONENT}}`,
		OutDir:  outDir,
		Reduce: &ReduceSpec{
			Prompt:  "SYNTHESIZE_NOW",
			OutFile: "synthesis.md",
		},
		Tasks: []TaskSpec{
			{
				ID:     "hero-$(echo_safe)",
				Prompt: "build hero",
				OutFiles: map[string]string{
					"COMPONENT": "ui/Hero.tsx",
					"SPECIMEN":  "ui/Hero.spec.ts",
				},
			},
		},
	}
	sum, _, err := Run(context.Background(), c, spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	if sum.OK != 1 || sum.ReduceFile == "" {
		t.Fatalf("expected 1 OK + reduce synthesis, got %+v", sum)
	}
	compBytes, err := os.ReadFile(filepath.Join(outDir, "ui/Hero.tsx"))
	if err != nil || strings.Contains(string(compBytes), "<<<") || !strings.Contains(string(compBytes), "export const Hero") {
		t.Fatalf("expected clean extracted component without fences or markers, got %q err=%v", string(compBytes), err)
	}
}

func TestFailedDraftNeverPollutesFinalPath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"content": "BROKEN_CODE"}}},
			"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 5, "cost": 0.0001},
		})
	}))
	defer srv.Close()

	c := openrouter.NewClient("test")
	c.BaseURL = srv.URL
	outDir := filepath.Join(t.TempDir(), "atomic-out")
	spec := JobSpec{
		Name:      "atomic-fail",
		NoRetries: true,
		GateCmd:   "false",
		OutDir:    outDir,
		Tasks:     []TaskSpec{{ID: "bad", OutFile: "clean.go", Prompt: "write"}},
	}
	sum, _, err := Run(context.Background(), c, spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	if sum.GateFail != 1 {
		t.Fatalf("expected gate_fail=1, got %+v", sum)
	}
	if _, statErr := os.Stat(filepath.Join(outDir, "clean.go")); !os.IsNotExist(statErr) {
		t.Fatalf("expected failed draft NOT to exist at final path, statErr=%v", statErr)
	}
}

func TestGoAndBloodValidatorParity(t *testing.T) {
	bloodBin, _ := exec.LookPath("deepswarm-plan-check")

	cases := []struct {
		name   string
		raw    string
		wantOK bool
	}{
		{
			name:   "valid army disjoint",
			raw:    `{"mode":"Army","gate_cmd":"go test","tasks":[{"id":"a","prompt":"p","files":["src/a.go"]},{"id":"b","prompt":"p","files":["src2/a.go"]}]}`,
			wantOK: true,
		},
		{
			name:   "dot-slash and case collision",
			raw:    `{"mode":"turbo","tasks":[{"id":"a","prompt":"p","files":["./Shared.go"]},{"id":"b","prompt":"p","files":["shared.go"]}]}`,
			wantOK: false,
		},
		{
			name:   "directory prefix overlap",
			raw:    `{"mode":"normal","tasks":[{"id":"a","prompt":"p","files":["src/auth/"]},{"id":"b","prompt":"p","files":["src/auth/login.go"]}]}`,
			wantOK: false,
		},
		{
			name:   "path traversal in out_file",
			raw:    `{"mode":"normal","tasks":[{"id":"a","prompt":"p","out_file":"../../evil.txt"}]}`,
			wantOK: false,
		},
		{
			name:   "army missing files",
			raw:    `{"mode":"army","gate_cmd":"go test","tasks":[{"id":"a","prompt":"p"}]}`,
			wantOK: false,
		},
		{
			name:   "excessive max_tokens in army",
			raw:    `{"mode":"army","max_tokens":30000,"gate_cmd":"go test","tasks":[{"id":"a","prompt":"p","files":["a.go"]}]}`,
			wantOK: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var sp JobSpec
			if err := json.Unmarshal([]byte(tc.raw), &sp); err != nil {
				t.Fatal(err)
			}
			goErr := sp.ApplyDefaults()
			if tc.wantOK && goErr != nil {
				t.Fatalf("Go validator rejected valid plan: %v", goErr)
			}
			if !tc.wantOK && goErr == nil {
				t.Fatalf("Go validator accepted unsafe plan: %s", tc.raw)
			}

			if bloodBin != "" {
				f := filepath.Join(t.TempDir(), "plan.json")
				_ = os.WriteFile(f, []byte(tc.raw), 0o644)
				out, bErr := exec.Command(bloodBin, f).CombinedOutput()
				if tc.wantOK && bErr != nil {
					t.Fatalf("Blood validator disagreed with Go (rejected valid): %s", string(out))
				}
				if !tc.wantOK && bErr == nil {
					t.Fatalf("Blood validator disagreed with Go (accepted unsafe): %s", string(out))
				}
			}
		})
	}
}
