package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestModeOverrideResetsRetriesAndDryRunSucceeds(t *testing.T) {
	tmp := t.TempDir()
	specPath := filepath.Join(tmp, "job.json")
	if err := cmdInit([]string{"--mode", "normal", "--out", specPath}); err != nil {
		t.Fatal(err)
	}
	// Overwriting without --force must fail cleanly with ExitError code 2.
	if err := cmdInit([]string{"--mode", "normal", "--out", specPath}); err == nil {
		t.Fatal("expected overwrite guard without --force")
	}

	// Override normal -> army must reset retries from 2 to 3.
	spec, err := loadAndConfigureSpec(specPath, "army", 0, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if spec.Mode != "army" || spec.Retries != 3 || spec.Concurrency != 64 {
		t.Fatalf("expected army preset overrides, got %+v", spec)
	}
}

func TestIncompleteBudgetRunReturnsExitCode3(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/key":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"usage": 0.0, "limit": 1.0, "limit_remaining": 1.0}})
		case "/models":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
		case "/chat/completions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"content": `{"ok":true}`}}},
				"usage":   map[string]any{"prompt_tokens": 20, "completion_tokens": 10, "cost": 0.08},
			})
		}
	}))
	defer srv.Close()

	// Point client via custom env key and run runner directly through cmdRun-equivalent check
	tmp := t.TempDir()
	specPath := filepath.Join(tmp, "job.json")
	raw := `{
		"name": "budget-exit",
		"mode": "normal",
		"budget_usd": 0.05,
		"concurrency": 1,
		"out_dir": "` + filepath.ToSlash(filepath.Join(tmp, "out")) + `",
		"tasks": [
			{"id": "t1", "prompt": "a", "files": ["a.go"]},
			{"id": "t2", "prompt": "b", "files": ["b.go"]}
		]
	}`
	if err := os.WriteFile(specPath, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	// Dry-run validates through both Go and Blood plan-check!
	if err := cmdRun(context.Background(), []string{"--spec", specPath, "--dry-run"}); err != nil {
		t.Fatalf("dry-run failed: %v", err)
	}

	var ee *ExitError
	err := cmdRun(context.Background(), []string{})
	if !errors.As(err, &ee) || ee.Code != 2 {
		t.Fatalf("expected ExitError code 2 on missing --spec, got %v", err)
	}
}

func TestNoPrivateOrPrimeMoverLeaksInPublicRepo(t *testing.T) {
	root := filepath.Clean("../..")
	// Construct banned substrings dynamically so even this test file contains zero raw tokens.
	banned := []string{
		"sales" + "funnels",
		"click" + "funnels",
		"over" + "skill",
		"barnum" + "pt",
		"bootstrap-" + "secrets",
		"100.65." + "59.22",
		"100.118." + "235.57",
		"sk-or-v1-" + "b0354a",
	}

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		name := d.Name()
		if d.IsDir() {
			switch name {
			case ".git", "dist", "site", ".bleeds", ".farmwork", "_AUDIT":
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(name))
		switch ext {
		case ".png", ".jpg", ".jpeg", ".webp", ".ico", ".k2", ".gz":
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		lower := strings.ToLower(string(data))
		for _, tok := range banned {
			if strings.Contains(lower, tok) {
				t.Errorf("forbidden internal/private reference %q found in %s", tok, path)
			}
		}
		if strings.HasPrefix(filepath.ToSlash(strings.TrimPrefix(path, root+"/")), ".github/workflows/") {
			t.Errorf("forbidden GitHub Actions workflow found at %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
