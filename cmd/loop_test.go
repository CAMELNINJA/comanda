package cmd

import (
	"testing"

	"github.com/kris-hansen/comanda/utils/processor"
)

func TestLoopGateSummary(t *testing.T) {
	tests := []struct {
		name      string
		state     *processor.LoopState
		wantGate  string
		wantError string
	}{
		{"no gates", &processor.LoopState{}, "-", "-"},
		{"passing gate", &processor.LoopState{QualityGateResults: []processor.QualityGateResult{{GateName: "tests", Passed: true}}}, "PASS tests", "-"},
		{"failed gate", &processor.LoopState{QualityGateResults: []processor.QualityGateResult{{GateName: "tests", Message: "test suite failed"}}}, "FAIL tests", "test suite failed"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gate, lastError := loopGateSummary(tt.state)
			if gate != tt.wantGate || lastError != tt.wantError {
				t.Fatalf("loopGateSummary() = (%q, %q), want (%q, %q)", gate, lastError, tt.wantGate, tt.wantError)
			}
		})
	}
}

func TestFormatAgenticCall(t *testing.T) {
	ok := formatAgenticCall(processor.AgenticCall{Step: "review", CostUSD: 0.0123, SessionID: "abc"})
	if ok != "review: $0.0123, claude --resume abc" {
		t.Errorf("formatAgenticCall() = %q", ok)
	}
	failed := formatAgenticCall(processor.AgenticCall{Step: "fix", IsError: true, Subtype: "error_max_turns"})
	if failed != "fix: - (error: error_max_turns)" {
		t.Errorf("formatAgenticCall() = %q", failed)
	}
}
