package openrouter

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestTransientInFlight402RetriesWhileHard402Halts(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if n == 1 {
			w.Header().Set("Retry-After", "0.02")
			w.WriteHeader(http.StatusPaymentRequired)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": map[string]any{
					"code":     402,
					"message":  "In-flight reservation exceeded; retry shortly",
					"metadata": map[string]any{"limit_source": "openrouter_in_flight_budget"},
				},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":       "gen-1",
			"provider": "ModelRun",
			"choices": []any{map[string]any{
				"finish_reason": "stop",
				"message":       map[string]any{"content": "recovered", "reasoning": "step-by-step"},
			}},
			"usage": map[string]any{"prompt_tokens": 50, "completion_tokens": 10, "cost": 0.0005},
		})
	}))
	defer srv.Close()

	c := NewClient("k")
	c.BaseURL = srv.URL
	c.BaseDelay = 10 * time.Millisecond

	cr, err := c.Chat(context.Background(), ChatRequest{
		Model:     "deepseek/deepseek-v4.1-flash-1214",
		SessionID: "sess-1",
		Messages:  []Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("expected transient 402 to recover, got %v", err)
	}
	if cr.Content != "recovered" || cr.ReasoningContent != "step-by-step" || calls.Load() != 2 {
		t.Fatalf("unexpected result: %+v calls=%d", cr, calls.Load())
	}

	// Hard 402 must return ErrBudgetExceeded immediately on attempt 1.
	var hardCalls atomic.Int32
	hardSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hardCalls.Add(1)
		w.WriteHeader(http.StatusPaymentRequired)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{"code": 402, "message": "Insufficient credits"},
		})
	}))
	defer hardSrv.Close()

	c.BaseURL = hardSrv.URL
	_, err = c.Chat(context.Background(), ChatRequest{Model: "m", Messages: []Message{{Role: "user", Content: "hi"}}})
	if !errors.Is(err, ErrBudgetExceeded) || hardCalls.Load() != 1 {
		t.Fatalf("expected immediate ErrBudgetExceeded, got err=%v calls=%d", err, hardCalls.Load())
	}
}

func TestBilledUsagePreservedAcrossEmptyAndLengthResponses(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if n == 1 {
			// Empty content with finish_reason="stop" should retry AND keep billed usage!
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"content": ""}}},
				"usage":   map[string]any{"prompt_tokens": 100, "completion_tokens": 20, "cost": 0.002},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"content": "ok"}}},
			"usage":   map[string]any{"prompt_tokens": 100, "completion_tokens": 30, "cost": 0.003},
		})
	}))
	defer srv.Close()

	c := NewClient("k")
	c.BaseURL = srv.URL
	c.BaseDelay = 10 * time.Millisecond

	cr, err := c.Chat(context.Background(), ChatRequest{Model: "m", Messages: []Message{{Role: "user", Content: "hi"}}})
	if err != nil {
		t.Fatal(err)
	}
	if cr.Usage.PromptTokens != 200 || cr.Usage.CompletionTokens != 50 || cr.Usage.Cost < 0.0049 {
		t.Fatalf("expected cumulative billed usage across retry, got %+v", cr.Usage)
	}

	// Empty completion caused by finish_reason=length must NOT spin uselessly, and must report billed usage.
	var lenCalls atomic.Int32
	lenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lenCalls.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"finish_reason": "length", "message": map[string]any{"content": ""}}},
			"usage":   map[string]any{"prompt_tokens": 80, "completion_tokens": 512, "cost": 0.004},
		})
	}))
	defer lenSrv.Close()

	c.BaseURL = lenSrv.URL
	partial, err := c.Chat(context.Background(), ChatRequest{Model: "m", Messages: []Message{{Role: "user", Content: "hi"}}})
	if err == nil || lenCalls.Load() != 1 {
		t.Fatalf("expected single attempt failure on finish_reason=length, got err=%v calls=%d", err, lenCalls.Load())
	}
	if partial == nil || partial.FinishReason != "length" || partial.Usage.Cost != 0.004 {
		t.Fatalf("expected partial billed usage on length failure, got %+v", partial)
	}
}

func TestHTTP200Embedded429ErrorRetriesWithJitter(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": map[string]any{"code": 429, "message": "Provider rate limited"},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"content": "done"}}},
			"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 5, "cost": 0.0001},
		})
	}))
	defer srv.Close()

	c := NewClient("k")
	c.BaseURL = srv.URL
	c.BaseDelay = 10 * time.Millisecond

	cr, err := c.Chat(context.Background(), ChatRequest{Model: "m", Messages: []Message{{Role: "user", Content: "hi"}}})
	if err != nil || cr.Content != "done" || calls.Load() != 2 {
		t.Fatalf("expected embedded 429 retry to succeed, err=%v cr=%+v calls=%d", err, cr, calls.Load())
	}
}
