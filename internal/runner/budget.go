package runner

import (
	"sync"

	"github.com/WynterJones/deepswarm/internal/openrouter"
)

// budgetTracker enforces atomic pre-call reservation + post-call settlement without
// cancelling already-paid in-flight HTTP responses or local $0 gates.
type budgetTracker struct {
	mu           sync.Mutex
	budgetNano   int64
	spentNano    int64
	reservedNano int64
	stopped      bool
	promptRate   float64 // USD per 1 prompt token
	complRate    float64 // USD per 1 completion token
}

func newBudgetTracker(budgetUSD, promptRate, complRate float64) *budgetTracker {
	if promptRate <= 0 {
		promptRate = 0.00000015
	}
	if complRate <= 0 {
		complRate = 0.00000060
	}
	return &budgetTracker{
		budgetNano: int64(budgetUSD*1e9 + 0.5),
		promptRate: promptRate,
		complRate:  complRate,
	}
}

func (b *budgetTracker) estimateNano(promptChars, maxTokens int) int64 {
	estPromptToks := max(promptChars/4, 32)
	usd := float64(estPromptToks)*b.promptRate + float64(maxTokens)*b.complRate
	n := int64(usd * 1e9)
	if n < 1000 {
		n = 1000
	}
	return n
}

func (b *budgetTracker) reserve(estNano int64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stopped {
		return false
	}
	if b.spentNano+b.reservedNano+estNano > b.budgetNano {
		if b.spentNano+b.reservedNano > 0 || estNano > b.budgetNano {
			b.stopped = true
			return false
		}
	}
	b.reservedNano += estNano
	return true
}

func (b *budgetTracker) settle(reservedNano int64, u openrouter.Usage) (costUSD float64, nowStopped bool) {
	cost := u.Cost
	if !u.HasCost {
		cost = float64(u.PromptTokens)*b.promptRate + float64(u.CompletionTokens)*b.complRate
	}
	costNano := int64(cost*1e9 + 0.5)

	b.mu.Lock()
	b.reservedNano = max(0, b.reservedNano-reservedNano)
	b.spentNano += costNano
	if b.spentNano >= b.budgetNano {
		b.stopped = true
	}
	stopped := b.stopped
	b.mu.Unlock()
	return cost, stopped
}

func (b *budgetTracker) release(reservedNano int64) {
	b.mu.Lock()
	b.reservedNano = max(0, b.reservedNano-reservedNano)
	b.mu.Unlock()
}

func (b *budgetTracker) markStopped() {
	b.mu.Lock()
	b.stopped = true
	b.mu.Unlock()
}

func (b *budgetTracker) isStopped() bool {
	b.mu.Lock()
	s := b.stopped
	b.mu.Unlock()
	return s
}

func (b *budgetTracker) spentUSD() float64 {
	b.mu.Lock()
	n := b.spentNano
	b.mu.Unlock()
	return float64(n) / 1e9
}
