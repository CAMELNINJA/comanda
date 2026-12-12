package processor

import "errors"

// ErrGateFailed reports that a quality gate stopped the loop.
var ErrGateFailed = errors.New("quality gate failed")

// Loop state statuses for loops that stopped and can be resumed.
const (
	LoopStatusFailed          = "failed"
	LoopStatusBudgetExhausted = "budget_exhausted"
	LoopStatusGateFailed      = "gate_failed"
)

// loopStopStatus maps the error that stopped a loop to its state status.
func loopStopStatus(err error) string {
	switch {
	case errors.Is(err, ErrBudgetExhausted):
		return LoopStatusBudgetExhausted
	case errors.Is(err, ErrGateFailed):
		return LoopStatusGateFailed
	default:
		return LoopStatusFailed
	}
}
