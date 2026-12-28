package openrouter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const BaseURL = "https://openrouter.ai/api/v1"

// ErrBudgetExceeded indicates permanent OpenRouter credit/key limit exhaustion
// (as opposed to transient in-flight reservation 402s, which are retried).
var ErrBudgetExceeded = errors.New("budget limit exceeded")

// APIError captures structured OpenRouter HTTP and body-level provider errors.
type APIError struct {
	Status      int
	Code        int
	Message     string
	LimitSource string
	RetryAfter  time.Duration
	Transient   bool
}

func (e *APIError) Error() string {
	if e.LimitSource != "" {
		return fmt.Sprintf("openrouter HTTP %d (%s): %s", e.Status, e.LimitSource, e.Message)
	}
	if e.Code != 0 && e.Code != e.Status {
		return fmt.Sprintf("openrouter HTTP %d (code %d): %s", e.Status, e.Code, e.Message)
	}
	return fmt.Sprintf("openrouter HTTP %d: %s", e.Status, e.Message)
}

func (e *APIError) Unwrap() error {
	if e.Status == http.StatusPaymentRequired && !e.Transient {
		return ErrBudgetExceeded
	}
	return nil
}

type Client struct {
	APIKey     string
	BaseURL    string
	HTTP       *http.Client
	Referer    string
	Title      string
	MaxRetries int

	// Shared adaptive cooldown when sibling workers hit 429 or transient 402.
	coolMu    sync.Mutex
	coolUntil time.Time
	BaseDelay time.Duration // Overrideable in tests (defaults to 900ms)
}

func NewClient(apiKey string) *Client {
	var tr *http.Transport
	if dt, ok := http.DefaultTransport.(*http.Transport); ok {
		tr = dt.Clone()
		tr.MaxIdleConns = 128
		tr.MaxIdleConnsPerHost = 128
		tr.MaxConnsPerHost = 128
		tr.IdleConnTimeout = 90 * time.Second
		tr.TLSHandshakeTimeout = 10 * time.Second
	} else {
		tr = &http.Transport{
			MaxIdleConns:        128,
			MaxIdleConnsPerHost: 128,
			IdleConnTimeout:     90 * time.Second,
		}
	}
	return &Client{
		APIKey:     apiKey,
		BaseURL:    BaseURL,
		HTTP:       &http.Client{Timeout: 120 * time.Second, Transport: tr},
		Referer:    "https://deepswarm.wynter.ai",
		Title:      "deepswarm",
		MaxRetries: 3,
		BaseDelay:  900 * time.Millisecond,
	}
}

type Message struct {
	Role             string          `json:"role"`
	Content          string          `json:"content"`
	Reasoning        string          `json:"reasoning,omitempty"`
	ReasoningContent string          `json:"reasoning_content,omitempty"`
	ReasoningDetails json.RawMessage `json:"reasoning_details,omitempty"`
}

type MaxPricePrefs struct {
	Prompt     float64 `json:"prompt,omitempty"`     // USD per 1M prompt tokens
	Completion float64 `json:"completion,omitempty"` // USD per 1M completion tokens
}

type ProviderPrefs struct {
	Sort           string         `json:"sort,omitempty"`
	Order          []string       `json:"order,omitempty"`
	AllowFallbacks *bool          `json:"allow_fallbacks,omitempty"`
	MaxPrice       *MaxPricePrefs `json:"max_price,omitempty"`
}

type ReasoningPrefs struct {
	Enabled *bool  `json:"enabled,omitempty"`
	Effort  string `json:"effort,omitempty"`
}

type ResponseFormat struct {
	Type string `json:"type"`
}

type ChatRequest struct {
	Model          string          `json:"model"`
	Messages       []Message       `json:"messages"`
	MaxTokens      int             `json:"max_tokens,omitempty"`
	Temperature    *float64        `json:"temperature,omitempty"`
	SessionID      string          `json:"session_id,omitempty"`
	Provider       *ProviderPrefs  `json:"provider,omitempty"`
	Reasoning      *ReasoningPrefs `json:"reasoning,omitempty"`
	ResponseFormat *ResponseFormat `json:"response_format,omitempty"`
}

type Usage struct {
	PromptTokens        int     `json:"prompt_tokens"`
	CompletionTokens    int     `json:"completion_tokens"`
	TotalTokens         int     `json:"total_tokens"`
	Cost                float64 `json:"cost"`
	HasCost             bool    `json:"-"`
	PromptTokensDetails struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
}

func (u *Usage) Add(other Usage) {
	u.PromptTokens += other.PromptTokens
	u.CompletionTokens += other.CompletionTokens
	u.TotalTokens += other.TotalTokens
	u.Cost += other.Cost
	if other.HasCost {
		u.HasCost = true
	}
	u.PromptTokensDetails.CachedTokens += other.PromptTokensDetails.CachedTokens
}

type ChatResult struct {
	ID               string
	Content          string
	Reasoning        string
	ReasoningContent string
	ReasoningDetails json.RawMessage
	Provider         string
	Model            string
	FinishReason     string
	Usage            Usage
}

type rawErrorBody struct {
	Message  string         `json:"message"`
	Code     int            `json:"code"`
	Metadata map[string]any `json:"metadata"`
}

type rawChatResponse struct {
	ID       string `json:"id"`
	Model    string `json:"model"`
	Provider string `json:"provider"`
	Choices  []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Content          string          `json:"content"`
			Reasoning        string          `json:"reasoning"`
			ReasoningContent string          `json:"reasoning_content"`
			ReasoningDetails json.RawMessage `json:"reasoning_details"`
		} `json:"message"`
	} `json:"choices"`
	Usage json.RawMessage `json:"usage"`
	Error *rawErrorBody   `json:"error"`
}

type KeyInfo struct {
	Label          string  `json:"label"`
	Limit          float64 `json:"limit"`
	LimitRemaining float64 `json:"limit_remaining"`
	Usage          float64 `json:"usage"`
	IsFreeTier     bool    `json:"is_free_tier"`
}

func (c *Client) KeyStatus(ctx context.Context) (*KeyInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.BaseURL, "/")+"/auth/key", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("auth/key HTTP %d: %s", resp.StatusCode, truncate(string(body), 240))
	}
	var env struct {
		Data KeyInfo `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, err
	}
	return &env.Data, nil
}

// Chat sends a chat completion request, preserving billed usage across internal retries,
// honoring Retry-After and shared adaptive cooldowns, and distinguishing transient in-flight
// 402 reservation locks from true credit exhaustion. Even on error, partial billed Usage may
// be returned in a non-nil *ChatResult so callers never lose track of spent tokens.
func (c *Client) Chat(ctx context.Context, payload ChatRequest) (*ChatResult, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	maxAttempts := c.MaxRetries
	if maxAttempts < 1 {
		maxAttempts = 3
	}
	base := c.BaseDelay
	if base <= 0 {
		base = 900 * time.Millisecond
	}

	var accUsage Usage
	var lastErr error

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if err := c.waitCooldown(ctx); err != nil {
			return partialResult(accUsage), err
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.BaseURL, "/")+"/chat/completions", bytes.NewReader(data))
		if err != nil {
			return partialResult(accUsage), err
		}
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
		req.Header.Set("Content-Type", "application/json")
		if c.Referer != "" {
			req.Header.Set("HTTP-Referer", c.Referer)
		}
		if c.Title != "" {
			req.Header.Set("X-Title", c.Title)
		}

		resp, err := c.HTTP.Do(req)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil || attempt == maxAttempts {
				return partialResult(accUsage), lastErr
			}
			sleepCtx(ctx, jitterBackoff(base, attempt, 0))
			continue
		}

		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			if attempt == maxAttempts {
				return partialResult(accUsage), lastErr
			}
			sleepCtx(ctx, jitterBackoff(base, attempt, 0))
			continue
		}

		retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"))

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			apiErr := parseHTTPError(resp.StatusCode, body, retryAfter)
			lastErr = apiErr
			if apiErr.Transient && attempt < maxAttempts {
				wait := jitterBackoff(base, attempt, apiErr.RetryAfter)
				c.setCooldown(wait / 2)
				sleepCtx(ctx, wait)
				continue
			}
			return partialResult(accUsage), apiErr
		}

		var raw rawChatResponse
		if err := json.Unmarshal(body, &raw); err != nil {
			return partialResult(accUsage), fmt.Errorf("decode response: %w", err)
		}

		// Always capture billed usage BEFORE checking body errors or empty content.
		u := decodeUsage(raw.Usage)
		accUsage.Add(u)

		if raw.Error != nil && (raw.Error.Message != "" || raw.Error.Code != 0) {
			code := raw.Error.Code
			if code == 0 {
				code = 502
			}
			transient := code == http.StatusTooManyRequests || code >= 500 || isInFlight402(code, raw.Error)
			apiErr := &APIError{
				Status:      http.StatusOK,
				Code:        code,
				Message:     raw.Error.Message,
				LimitSource: extractLimitSource(raw.Error),
				RetryAfter:  retryAfter,
				Transient:   transient,
			}
			lastErr = apiErr
			if transient && attempt < maxAttempts {
				wait := jitterBackoff(base, attempt, retryAfter)
				if code == http.StatusTooManyRequests {
					c.setCooldown(wait / 2)
				}
				sleepCtx(ctx, wait)
				continue
			}
			return partialResult(accUsage), apiErr
		}

		if len(raw.Choices) == 0 || strings.TrimSpace(raw.Choices[0].Message.Content) == "" {
			fr := ""
			if len(raw.Choices) > 0 {
				fr = raw.Choices[0].FinishReason
			}
			if fr == "length" {
				// Reasoning consumed max_tokens; retrying identical params burns money for nothing.
				return &ChatResult{
					ID:           raw.ID,
					Provider:     raw.Provider,
					Model:        raw.Model,
					FinishReason: "length",
					Usage:        accUsage,
				}, errors.New("empty completion content (finish_reason=length: max_tokens exhausted)")
			}
			lastErr = errors.New("empty completion content")
			if attempt < maxAttempts {
				sleepCtx(ctx, jitterBackoff(base/2, attempt, 0))
				continue
			}
			return partialResult(accUsage), lastErr
		}

		ch := raw.Choices[0]
		rc := ch.Message.ReasoningContent
		if rc == "" {
			rc = ch.Message.Reasoning
		}
		return &ChatResult{
			ID:               raw.ID,
			Content:          ch.Message.Content,
			Reasoning:        ch.Message.Reasoning,
			ReasoningContent: rc,
			ReasoningDetails: ch.Message.ReasoningDetails,
			Provider:         raw.Provider,
			Model:            raw.Model,
			FinishReason:     ch.FinishReason,
			Usage:            accUsage,
		}, nil
	}
	return partialResult(accUsage), lastErr
}

func partialResult(u Usage) *ChatResult {
	if u.PromptTokens == 0 && u.CompletionTokens == 0 && u.Cost == 0 {
		return nil
	}
	return &ChatResult{Usage: u}
}

func decodeUsage(raw json.RawMessage) Usage {
	var u Usage
	if len(raw) == 0 {
		return u
	}
	_ = json.Unmarshal(raw, &u)
	var probe map[string]any
	if json.Unmarshal(raw, &probe) == nil {
		if _, ok := probe["cost"]; ok {
			u.HasCost = true
		}
	}
	return u
}

func parseHTTPError(status int, body []byte, retryAfter time.Duration) *APIError {
	var env struct {
		Error *rawErrorBody `json:"error"`
	}
	_ = json.Unmarshal(body, &env)

	msg := truncate(string(body), 260)
	code := status
	limitSrc := ""
	if env.Error != nil {
		if env.Error.Message != "" {
			msg = truncate(env.Error.Message, 260)
		}
		if env.Error.Code != 0 {
			code = env.Error.Code
		}
		limitSrc = extractLimitSource(env.Error)
	}

	transient := status == http.StatusTooManyRequests || status >= 500 || status == http.StatusRequestTimeout
	if status == http.StatusPaymentRequired && isInFlight402(status, env.Error) {
		transient = true
	}

	return &APIError{
		Status:      status,
		Code:        code,
		Message:     msg,
		LimitSource: limitSrc,
		RetryAfter:  retryAfter,
		Transient:   transient,
	}
}

func extractLimitSource(eb *rawErrorBody) string {
	if eb == nil || eb.Metadata == nil {
		return ""
	}
	if s, ok := eb.Metadata["limit_source"].(string); ok {
		return s
	}
	return ""
}

func isInFlight402(status int, eb *rawErrorBody) bool {
	if status != http.StatusPaymentRequired {
		return false
	}
	if eb == nil {
		return false
	}
	src := strings.ToLower(extractLimitSource(eb))
	if strings.Contains(src, "in_flight") || strings.Contains(src, "inflight") {
		return true
	}
	m := strings.ToLower(eb.Message)
	return strings.Contains(m, "in-flight") || strings.Contains(m, "in_flight") || strings.Contains(m, "fewer max_tokens")
}

func parseRetryAfter(hdr string) time.Duration {
	hdr = strings.TrimSpace(hdr)
	if hdr == "" {
		return 0
	}
	if secs, err := strconv.ParseFloat(hdr, 64); err == nil && secs > 0 {
		d := time.Duration(secs * float64(time.Second))
		if d > 30*time.Second {
			return 30 * time.Second
		}
		return d
	}
	if t, err := http.ParseTime(hdr); err == nil {
		d := time.Until(t)
		if d > 30*time.Second {
			return 30 * time.Second
		}
		if d > 0 {
			return d
		}
	}
	return 0
}

func jitterBackoff(base time.Duration, attempt int, retryAfter time.Duration) time.Duration {
	if retryAfter > 0 {
		// Add 0–25% positive jitter so waiting workers don't wake at the exact same millisecond.
		extra := time.Duration(rand.Int64N(int64(retryAfter)/4 + 1))
		return retryAfter + extra
	}
	shift := min(attempt-1, 4)
	capDur := min(base*(1<<shift), 15*time.Second)
	if capDur <= 0 {
		return 50 * time.Millisecond
	}
	// Full jitter with a small 25% floor so retries spread out smoothly.
	floor := capDur / 4
	span := max(int64(capDur-floor), 1)
	return floor + time.Duration(rand.Int64N(span))
}

func (c *Client) setCooldown(d time.Duration) {
	if d <= 0 {
		return
	}
	c.coolMu.Lock()
	until := time.Now().Add(d)
	if until.After(c.coolUntil) {
		c.coolUntil = until
	}
	c.coolMu.Unlock()
}

func (c *Client) waitCooldown(ctx context.Context) error {
	c.coolMu.Lock()
	until := c.coolUntil
	c.coolMu.Unlock()
	wait := time.Until(until)
	if wait <= 0 {
		return ctx.Err()
	}
	sleepCtx(ctx, wait)
	return ctx.Err()
}

type ModelEntry struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	ContextLength int    `json:"context_length"`
	Pricing       struct {
		Prompt         string `json:"prompt"`
		Completion     string `json:"completion"`
		InputCacheRead string `json:"input_cache_read"`
	} `json:"pricing"`
}

// PerTokenRates parses OpenRouter string token prices (USD per 1 token) with conservative fallbacks.
func (m ModelEntry) PerTokenRates() (promptPerTok, completionPerTok float64) {
	p, errP := strconv.ParseFloat(strings.TrimSpace(m.Pricing.Prompt), 64)
	c, errC := strconv.ParseFloat(strings.TrimSpace(m.Pricing.Completion), 64)
	if errP != nil || p < 0 {
		p = 0.00000015
	}
	if errC != nil || c < 0 {
		c = 0.00000060
	}
	return p, c
}

func (c *Client) ListModels(ctx context.Context, filter string) ([]ModelEntry, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.BaseURL, "/")+"/models", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("models HTTP %d", resp.StatusCode)
	}
	var env struct {
		Data []ModelEntry `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(filter))
	if needle == "" {
		return env.Data, nil
	}
	out := make([]ModelEntry, 0, 16)
	for _, m := range env.Data {
		if strings.Contains(strings.ToLower(m.ID), needle) || strings.Contains(strings.ToLower(m.Name), needle) {
			out = append(out, m)
		}
	}
	return out, nil
}

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
