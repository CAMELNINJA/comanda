package processor

import (
	"fmt"
	"math"
	"testing"

	"github.com/kris-hansen/comanda/utils/models"
)

func TestAgenticLoopRecordsCostAndSessions(t *testing.T) {
	fake := newFakeAgenticProvider()
	fake.respond = func(call fakeAgenticCall) (*models.AgenticResult, error) {
		text := "working"
		if call.Index == 1 {
			text = "DONE"
		}
		return &models.AgenticResult{
			Text:      text,
			CostUSD:   0.01 * float64(call.Index+1),
			SessionID: fmt.Sprintf("session-%d", call.Index+1),
		}, nil
	}
	p := newLoopTestProcessor(t, fake)
	dir := t.TempDir()

	loop := &AgenticLoopConfig{
		Name:          "cost-loop",
		Stateful:      true,
		MaxIterations: 5,
		AllowedPaths:  []string{dir},
		Steps: []Step{{Name: "work", Config: StepConfig{
			Input: "NA", Model: "claude-code", Action: "do the work", Output: "STDOUT",
		}}},
	}
	if _, err := p.processAgenticLoop("cost-loop", loop, "start"); err != nil {
		t.Fatalf("processAgenticLoop() error: %v", err)
	}

	state, err := NewLoopStateManager(p.getLoopStateDir()).LoadState("cost-loop")
	if err != nil {
		t.Fatalf("LoadState() error: %v", err)
	}
	if state.Status != "completed" {
		t.Errorf("status = %q, want completed", state.Status)
	}
	if math.Abs(state.TotalCostUSD-0.03) > 1e-9 {
		t.Errorf("TotalCostUSD = %v, want 0.03", state.TotalCostUSD)
	}
	if state.LastSessionID != "session-2" || state.LastSessionStep != "work" {
		t.Errorf("last session = %q/%q, want session-2/work", state.LastSessionID, state.LastSessionStep)
	}
	if len(state.History) != 2 {
		t.Fatalf("history has %d iterations, want 2", len(state.History))
	}
	first := state.History[0]
	if len(first.Calls) != 1 || first.Calls[0].SessionID != "session-1" || first.Calls[0].Step != "work" {
		t.Errorf("iteration 1 calls = %+v", first.Calls)
	}
	if math.Abs(first.CostUSD-0.01) > 1e-9 {
		t.Errorf("iteration 1 cost = %v, want 0.01", first.CostUSD)
	}
}

func TestAgenticLoopKeepsCostOfFailedCall(t *testing.T) {
	fake := newFakeAgenticProvider()
	fake.respond = func(call fakeAgenticCall) (*models.AgenticResult, error) {
		return &models.AgenticResult{CostUSD: 0.02, SessionID: "s-fail", IsError: true}, fmt.Errorf("claude reported an error")
	}
	p := newLoopTestProcessor(t, fake)

	loop := &AgenticLoopConfig{
		Name: "fail-loop", Stateful: true, MaxIterations: 3, AllowedPaths: []string{t.TempDir()},
		Steps: []Step{{Name: "work", Config: StepConfig{Input: "NA", Model: "claude-code", Action: "x", Output: "STDOUT"}}},
	}
	if _, err := p.processAgenticLoop("fail-loop", loop, "start"); err == nil {
		t.Fatal("expected loop error")
	}
	state, err := NewLoopStateManager(p.getLoopStateDir()).LoadState("fail-loop")
	if err != nil {
		t.Fatalf("LoadState() error: %v", err)
	}
	if state.Status != "failed" || math.Abs(state.TotalCostUSD-0.02) > 1e-9 || state.LastSessionID != "s-fail" {
		t.Errorf("state = status %q cost %v session %q; want failed 0.02 s-fail", state.Status, state.TotalCostUSD, state.LastSessionID)
	}
	if len(state.LastCalls) != 1 || !state.LastCalls[0].IsError {
		t.Errorf("LastCalls = %+v, want the failed call", state.LastCalls)
	}
}
