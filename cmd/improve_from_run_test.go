package cmd

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kris-hansen/comanda/utils/processor"
)

func TestBuildRunReport(t *testing.T) {
	state := &processor.LoopState{
		LoopName: "factory", Status: processor.LoopStatusGateFailed, Iteration: 15, MaxIterations: 20,
		ExitCondition: "gaps", StopReason: "quality gate failed: gate 'tests' still failing", TotalCostUSD: 1.25,
		LastCalls: []processor.AgenticCall{{Step: "fix-tests", IsError: true, Subtype: "error_max_turns", CostUSD: 0.2}},
		QualityGateResults: []processor.QualityGateResult{{
			GateName: "tests", Passed: false, Attempts: 3, Details: map[string]interface{}{"output": "FAIL TestX"},
		}},
		Resume: &processor.LoopResumePoint{Iteration: 16, NextStep: 1, RunGates: true},
	}
	for i := 1; i <= 15; i++ {
		state.History = append(state.History, processor.LoopIteration{
			Index:  i,
			Output: strings.Repeat("x", 5000) + fmt.Sprintf("END-%d", i),
			Calls:  []processor.AgenticCall{{Step: "implement", NumTurns: 4, CostUSD: 0.05, PermissionDenials: 1}},
			Gaps:   []processor.ReviewGap{{File: "main.go", Line: 3, Problem: "missing check"}},
		})
	}

	report := buildRunReport(state)
	for _, want := range []string{
		"Status: gate_failed", "Stop reason: quality gate failed", "Cost: $1.2500",
		"(3 earlier iterations omitted)", "## Iteration 4\n", "END-15",
		"Step implement: ok, 4 turn(s), $0.0500, 1 tool call(s) denied",
		"- main.go:3 missing check",
		"## Iteration 16 (stopped)", "Step fix-tests: error (error_max_turns)",
		"Gate tests: FAILED after 3 attempt(s); output tail:\nFAIL TestX", "(quality gates failed)",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("report missing %q", want)
		}
	}
	if strings.Contains(report, "## Iteration 3\n") {
		t.Error("report should only include the last 12 iterations")
	}
	for _, section := range strings.Split(report, "Output (tail):\n")[1:] {
		if body := strings.SplitN(section, "\n", 2)[0]; len(body) > runReportOutputBytes+len("…") {
			t.Fatalf("output tail is %d bytes, want <= %d", len(body), runReportOutputBytes)
		}
	}

	feedback := buildRunFeedback(state, "be stricter")
	for _, want := range []string{"Do not try to fix the product code", "Keep the existing step names", "return the workflow unchanged", "be stricter", "--- RUN REPORT ---"} {
		if !strings.Contains(feedback, want) {
			t.Errorf("feedback missing %q", want)
		}
	}
}

func TestProposeWorkflowChange(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "wf.yaml")
	current := "step:\n  input: NA\n  model: m\n  action: a\n  output: STDOUT\n"
	if err := os.WriteFile(file, []byte(current), 0o644); err != nil {
		t.Fatal(err)
	}

	// Same content, different formatting: nothing to propose
	var out bytes.Buffer
	if err := proposeWorkflowChange(file, current, "step: {input: NA, model: m, action: a, output: STDOUT}\n", strings.NewReader("y\n"), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "No workflow changes proposed") {
		t.Fatalf("output = %q", out.String())
	}
	if _, err := os.Stat(proposedPath(file)); !os.IsNotExist(err) {
		t.Fatal("no proposal file expected for an unchanged workflow")
	}

	proposed := strings.Replace(current, "action: a", "action: be specific", 1)

	// Declined: proposal kept, workflow untouched
	out.Reset()
	if err := proposeWorkflowChange(file, current, proposed, strings.NewReader("\n"), &out); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(file); string(got) != current {
		t.Fatal("workflow changed without confirmation")
	}
	if got, _ := os.ReadFile(proposedPath(file)); string(got) != proposed {
		t.Fatal("proposal not written")
	}
	if !strings.Contains(out.String(), "+  action: be specific") || !strings.Contains(out.String(), "[y/N]") {
		t.Fatalf("expected a diff and a prompt, got:\n%s", out.String())
	}

	// Confirmed: applied, proposal removed
	out.Reset()
	if err := proposeWorkflowChange(file, current, proposed, strings.NewReader("y\n"), &out); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(file); string(got) != proposed {
		t.Fatal("workflow not updated after confirmation")
	}
	if _, err := os.Stat(proposedPath(file)); !os.IsNotExist(err) {
		t.Fatal("proposal should be removed once applied")
	}
}
