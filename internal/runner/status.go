package runner

import "fmt"

// TaskStatus enumerates all valid lifecycle states of a swarm worker slice.
type TaskStatus string

const (
	StatusPending       TaskStatus = "pending"
	StatusOK            TaskStatus = "ok"
	StatusGateFail      TaskStatus = "gate_fail"
	StatusParseFail     TaskStatus = "parse_fail"
	StatusTruncFail     TaskStatus = "trunc_fail"
	StatusError         TaskStatus = "error"
	StatusSkippedBudget TaskStatus = "skipped_budget"
	StatusCancelled     TaskStatus = "cancelled"
)

// CanTransition enforces the legal task state machine:
// pending -> any terminal/retryable outcome;
// retryable failures (gate_fail, parse_fail, trunc_fail) -> ok | retryable | terminal halt;
// terminal states (ok, skipped_budget, cancelled, error) are immutable once set.
func CanTransition(from, to TaskStatus) bool {
	if from == "" {
		from = StatusPending
	}
	switch from {
	case StatusPending:
		switch to {
		case StatusOK, StatusGateFail, StatusParseFail, StatusTruncFail, StatusError, StatusSkippedBudget, StatusCancelled:
			return true
		}
	case StatusGateFail, StatusParseFail, StatusTruncFail:
		switch to {
		case StatusOK, StatusGateFail, StatusParseFail, StatusTruncFail, StatusError, StatusSkippedBudget, StatusCancelled:
			return true
		}
	}
	return false
}

// TransitionStatus validates a lifecycle transition and returns an error on illegal jumps.
func TransitionStatus(from, to TaskStatus) (TaskStatus, error) {
	if !CanTransition(from, to) {
		return from, fmt.Errorf("invalid task status transition %q -> %q", from, to)
	}
	return to, nil
}
