package runner

import "testing"

func TestTaskStatusStateMachine(t *testing.T) {
	// Pending -> retryable failure -> OK on repair attempt
	cur, err := TransitionStatus(StatusPending, StatusGateFail)
	if err != nil || cur != StatusGateFail {
		t.Fatalf("expected pending -> gate_fail, got %v %v", cur, err)
	}
	cur, err = TransitionStatus(cur, StatusOK)
	if err != nil || cur != StatusOK {
		t.Fatalf("expected gate_fail -> ok on repair, got %v %v", cur, err)
	}
	// Once StatusOK (terminal), cannot transition back to failure!
	if _, err := TransitionStatus(cur, StatusError); err == nil {
		t.Fatal("expected terminal ok -> error to be rejected")
	}
	if _, err := TransitionStatus(StatusSkippedBudget, StatusOK); err == nil {
		t.Fatal("expected terminal skipped_budget -> ok to be rejected")
	}
}
