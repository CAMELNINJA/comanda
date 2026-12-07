package processor

import (
	"encoding/json"
	"time"

	"github.com/kris-hansen/comanda/utils/models"
)

// AgenticCall records one agentic provider call made while a loop ran: what
// it cost and which provider session holds its transcript.
type AgenticCall struct {
	Step              string          `json:"step"`
	Model             string          `json:"model"`
	CostUSD           float64         `json:"cost_usd"`
	SessionID         string          `json:"session_id,omitempty"`
	IsError           bool            `json:"is_error,omitempty"`
	Subtype           string          `json:"subtype,omitempty"`
	NumTurns          int             `json:"num_turns,omitempty"`
	PermissionDenials int             `json:"permission_denials,omitempty"`
	StructuredOutput  json.RawMessage `json:"structured_output,omitempty"`
	Time              time.Time       `json:"time"`
}

// recordAgenticCall appends one call to the processor's call log.
func (p *Processor) recordAgenticCall(step, model string, result *models.AgenticResult) {
	if result == nil {
		return
	}
	call := AgenticCall{
		Step:              step,
		Model:             model,
		CostUSD:           result.CostUSD,
		SessionID:         result.SessionID,
		IsError:           result.IsError,
		Subtype:           result.Subtype,
		NumTurns:          result.NumTurns,
		PermissionDenials: result.PermissionDenials,
		StructuredOutput:  result.StructuredOutput,
		Time:              time.Now(),
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.agenticCalls = append(p.agenticCalls, call)
}

// agenticCallsSince returns a copy of the calls recorded after the first n.
func (p *Processor) agenticCallsSince(n int) []AgenticCall {
	p.mu.Lock()
	defer p.mu.Unlock()
	if n >= len(p.agenticCalls) {
		return nil
	}
	return append([]AgenticCall(nil), p.agenticCalls[n:]...)
}

// agenticCallCount returns how many calls have been recorded.
func (p *Processor) agenticCallCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.agenticCalls)
}

// collectLoopCalls moves calls recorded since the loop last looked into the
// loop context: the current iteration's call list, the running total cost and
// the most recent session.
func (p *Processor) collectLoopCalls(loopCtx *LoopContext) {
	calls := p.agenticCallsSince(loopCtx.callMark)
	loopCtx.callMark += len(calls)
	for _, call := range calls {
		loopCtx.TotalCostUSD += call.CostUSD
		loopCtx.IterationCalls = append(loopCtx.IterationCalls, call)
		if call.SessionID != "" {
			loopCtx.LastSessionID = call.SessionID
			loopCtx.LastSessionStep = call.Step
		}
	}
}

// loopState collects pending calls and snapshots the loop for persistence.
func (p *Processor) loopState(loopCtx *LoopContext, config *AgenticLoopConfig, workflowFile string) *LoopState {
	p.collectLoopCalls(loopCtx)
	return loopStateFromContext(loopCtx, config.Name, config, workflowFile, p.variables)
}

// sumCallCost adds up the cost of calls.
func sumCallCost(calls []AgenticCall) float64 {
	var total float64
	for _, call := range calls {
		total += call.CostUSD
	}
	return total
}
