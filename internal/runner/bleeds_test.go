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
	"testing"

	"github.com/WynterJones/deepswarm/internal/openrouter"
)

func TestBleedsEndToEndPlanClaimCloseAndReopenOnFail(t *testing.T) {
	bin := FindBleedsBin()
	if bin == "" {
		t.Skip("bleeds CLI not installed")
	}

	tmp := t.TempDir()
	origWD, _ := os.Getwd()
	if err := os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	// Create real existing input file so BuildSpecFromBleeds auto-wires Inputs!
	if err := os.MkdirAll("pkg/a", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("pkg/a/a.go", []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if out, err := exec.Command(bin, "init", "--prefix", "ds", "--quiet").CombinedOutput(); err != nil {
		t.Fatalf("bleeds init: %s (%v)", string(out), err)
	}

	// Create 2 disjoint lane tasks + 2 overlapping tasks (which Bleeds flags in overlaps!)
	mustBleeds := func(args ...string) {
		if out, err := exec.Command(bin, args...).CombinedOutput(); err != nil {
			t.Fatalf("bleeds %v: %s (%v)", args, string(out), err)
		}
	}
	mustBleeds("create", "Task A pass", "--lane", "lane-a", "--paths", "pkg/a/a.go", "--description", "PASS_ME")
	mustBleeds("create", "Task B fail", "--lane", "lane-b", "--paths", "pkg/b/b.go", "--description", "FAIL_ME")
	mustBleeds("create", "Task C overlap 1", "--lane", "lane-c1", "--paths", "pkg/shared.go")
	mustBleeds("create", "Task D overlap 2", "--lane", "lane-c2", "--paths", "pkg/shared.go")

	spec, rep, err := BuildSpecFromBleeds(BleedsPlanOptions{
		Mode:    "army",
		GateCmd: `grep -q "OK_ARTIFACT" {{out}}`,
		OutDir:  filepath.Join(tmp, "out"),
	})
	if err != nil {
		t.Fatalf("BuildSpecFromBleeds failed: %v", err)
	}
	if rep.ReadyTotal != 4 || rep.Admitted != 2 || len(rep.SkippedOverlaps) != 2 {
		t.Fatalf("expected 2 admitted parallel-safe tasks and 2 skipped overlaps, got %+v", rep)
	}

	// Mock OpenRouter: return OK_ARTIFACT for PASS_ME, BAD_ARTIFACT for FAIL_ME
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
			return
		}
		var req openrouter.ChatRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		userMsg := req.Messages[len(req.Messages)-1].Content
		body := "BAD_ARTIFACT"
		if strings.Contains(req.Messages[1].Content, "PASS_ME") && !strings.Contains(userMsg, "FAIL_ME") {
			body = "OK_ARTIFACT"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"content": body}}},
			"usage":   map[string]any{"prompt_tokens": 30, "completion_tokens": 10, "cost": 0.0002},
		})
	}))
	defer srv.Close()

	c := openrouter.NewClient("test")
	c.BaseURL = srv.URL
	spec.NoRetries = true
	spec.Retries = 0

	sum, res, err := Run(context.Background(), c, spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	if sum.OK != 1 || sum.GateFail != 1 || sum.BleedsClosed != 1 {
		t.Fatalf("expected 1 OK + 1 BleedsClosed + 1 GateFail, got sum=%+v res=%+v", sum, res)
	}

	// Verify Bleeds DB state: passing issue is CLOSED, failing issue is OPEN with failure comment!
	var passID, failID string
	for _, r := range res {
		if r.Outcome == StatusOK {
			passID = r.ID
		} else {
			failID = r.ID
		}
	}
	showPass, _ := exec.Command(bin, "show", passID).CombinedOutput()
	if !strings.Contains(string(showPass), "(closed/") {
		t.Fatalf("expected passing Bleeds task %s to be closed, got:\n%s", passID, string(showPass))
	}
	showFail, _ := exec.Command(bin, "show", failID).CombinedOutput()
	if !strings.Contains(string(showFail), "(open/") || !strings.Contains(string(showFail), "deepswarm gate_fail") {
		t.Fatalf("expected failing Bleeds task %s to return to open with failure comment, got:\n%s", failID, string(showFail))
	}
}
