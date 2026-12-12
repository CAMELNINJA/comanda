package processor

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kris-hansen/comanda/utils/config"
	"github.com/kris-hansen/comanda/utils/models"
)

func fixGate(maxAttempts int) QualityGateConfig {
	return QualityGateConfig{
		Name:    "marker",
		Command: "echo checking; test -f ready",
		OnFail:  "fix",
		Fix:     &GateFixConfig{Prompt: "Fix what the check reported.", MaxAttempts: maxAttempts},
	}
}

func TestRunQualityGatesFixPassesAfterFix(t *testing.T) {
	dir := t.TempDir()
	var prompts []string
	fixer := func(gate QualityGateConfig, attempt int, failure *QualityGateResult) error {
		prompts = append(prompts, buildGateFixPrompt(gate, attempt, failure))
		if attempt == 2 {
			return os.WriteFile(filepath.Join(dir, "ready"), nil, 0o644)
		}
		return nil
	}
	results, err := RunQualityGatesWithFixer([]QualityGateConfig{fixGate(3)}, dir, fixer)
	if err != nil {
		t.Fatalf("RunQualityGatesWithFixer() error = %v", err)
	}
	if len(prompts) != 2 || !results[0].Passed || results[0].Details["fix_attempts"] != 2 {
		t.Fatalf("prompts=%d results=%#v; want 2 fixes and a pass", len(prompts), results)
	}
	for _, want := range []string{"Fix what the check reported.", `quality gate "marker" failed (fix attempt 1 of 3)`, "Command: echo checking; test -f ready", "Exit code: 1", "checking"} {
		if !strings.Contains(prompts[0], want) {
			t.Errorf("fix prompt missing %q:\n%s", want, prompts[0])
		}
	}
}

func TestRunQualityGatesFixExhausted(t *testing.T) {
	calls := 0
	fixer := func(QualityGateConfig, int, *QualityGateResult) error { calls++; return nil }

	_, err := RunQualityGatesWithFixer([]QualityGateConfig{fixGate(0)}, t.TempDir(), fixer)
	if err == nil || !strings.Contains(err.Error(), "still failing after 2 fix attempt(s)") {
		t.Fatalf("error = %v, want exhausted after the default 2 fixes", err)
	}
	if calls != DefaultGateFixAttempts {
		t.Fatalf("fixer called %d times, want %d", calls, DefaultGateFixAttempts)
	}

	gate := fixGate(1)
	gate.OnExhausted = GateOnExhaustedContinue
	results, err := RunQualityGatesWithFixer([]QualityGateConfig{gate}, t.TempDir(), fixer)
	if err != nil || results[0].Passed {
		t.Fatalf("on_exhausted: continue: err=%v results=%#v", err, results)
	}

	if _, err := RunQualityGates([]QualityGateConfig{fixGate(1)}, t.TempDir()); err == nil {
		t.Fatal("on_fail: fix without a fixer must fail")
	}
}

// gateLoop: implement writes nothing; the gate checks for a marker file the
// fix agent may create.
func gateLoop(name, dir string, maxFix int) *AgenticLoopConfig {
	return &AgenticLoopConfig{
		Name: name, Stateful: true, MaxIterations: 3, AllowedPaths: []string{dir},
		QualityGatesAfter: "implement",
		QualityGates: []QualityGateConfig{{
			Name: "gate", Command: "test -f " + filepath.Join(dir, "ready"), OnFail: "fix",
			Fix: &GateFixConfig{Prompt: "Make the gate pass.", MaxAttempts: maxFix},
		}},
		Steps: []Step{
			{Name: "implement", Config: StepConfig{Input: "NA", Model: "claude-code", Action: "implement", Output: "STDOUT"}},
			{Name: "review", Config: StepConfig{Input: "STDIN", Model: "claude-code", Action: "review", Output: "STDOUT"}},
		},
	}
}

// callStep classifies a fake agent call by its action: the whole prompt for
// input NA, else the text after "Task: " (file/STDIN input) or "Action: ".
func callStep(prompt string) string {
	action := prompt
	for _, marker := range []string{"\n\nTask: ", "\n\nAction: "} {
		if i := strings.LastIndex(prompt, marker); i >= 0 {
			action = prompt[i+len(marker):]
			break
		}
	}
	switch {
	case strings.HasPrefix(action, "Make the gate pass."):
		return "fix"
	case strings.HasPrefix(action, "review"):
		return "review"
	default:
		return "implement"
	}
}

func TestLoopGateExhaustedStopsAndResumeRerunsGate(t *testing.T) {
	dir := t.TempDir()
	fake := newFakeAgenticProvider()
	var order []string
	fake.respond = func(call fakeAgenticCall) (*models.AgenticResult, error) {
		order = append(order, callStep(call.Prompt))
		return &models.AgenticResult{Text: "DONE"}, nil
	}
	p := newLoopTestProcessor(t, fake)

	_, err := p.processAgenticLoop("gate-loop", gateLoop("gate-loop", dir, 2), "start")
	if !errors.Is(err, ErrGateFailed) {
		t.Fatalf("error = %v, want ErrGateFailed", err)
	}
	if got := strings.Join(order, ","); got != "implement,fix,fix" {
		t.Fatalf("call order = %s, want implement,fix,fix", got)
	}
	state, err := NewLoopStateManager(p.getLoopStateDir()).LoadState("gate-loop")
	if err != nil {
		t.Fatalf("LoadState() error: %v", err)
	}
	if state.Status != LoopStatusGateFailed || state.Iteration != 0 || state.Resume == nil || !state.Resume.RunGates || state.Resume.NextStep != 1 {
		t.Fatalf("state: status %q iteration %d resume %+v", state.Status, state.Iteration, state.Resume)
	}
	if len(state.QualityGateResults) != 1 || state.QualityGateResults[0].Passed {
		t.Fatalf("gate results = %#v", state.QualityGateResults)
	}
	if !strings.Contains(state.StopReason, "still failing after 2 fix attempt(s)") {
		t.Fatalf("StopReason = %q", state.StopReason)
	}

	// The person fixes the problem; resume re-runs the gate (not implement)
	// and continues with review.
	if err := os.WriteFile(filepath.Join(dir, "ready"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	order = nil
	p2 := NewProcessor(&DSLConfig{}, createTestEnvConfig(), &config.ServerConfig{}, false, "")
	p2.providers["claude-code"] = fake
	if _, err := p2.processAgenticLoop("gate-loop", gateLoop("gate-loop", dir, 2), "start"); err != nil {
		t.Fatalf("resume error = %v", err)
	}
	if got := strings.Join(order, ","); got != "review" {
		t.Fatalf("resumed call order = %s, want review only", got)
	}
	state, _ = NewLoopStateManager(p.getLoopStateDir()).LoadState("gate-loop")
	if state.Status != "completed" || state.Iteration != 1 || state.Resume != nil {
		t.Fatalf("after resume: status %q iteration %d resume %+v", state.Status, state.Iteration, state.Resume)
	}
}

func TestLoopGateFixRestoresStepOutputForNextStep(t *testing.T) {
	dir := t.TempDir()
	fake := newFakeAgenticProvider()
	var reviewInput string
	fake.respond = func(call fakeAgenticCall) (*models.AgenticResult, error) {
		switch callStep(call.Prompt) {
		case "implement":
			return &models.AgenticResult{Text: "IMPLEMENTED"}, nil
		case "fix":
			_ = os.WriteFile(filepath.Join(dir, "ready"), nil, 0o644)
			return &models.AgenticResult{Text: "FIXED", CostUSD: 0.01}, nil
		default:
			reviewInput = call.Prompt
			return &models.AgenticResult{Text: "DONE"}, nil
		}
	}
	p := newLoopTestProcessor(t, fake)
	if _, err := p.processAgenticLoop("gate-pass", gateLoop("gate-pass", dir, 2), "start"); err != nil {
		t.Fatalf("processAgenticLoop() error = %v", err)
	}
	if !strings.Contains(reviewInput, "IMPLEMENTED") || strings.Contains(reviewInput, "FIXED") {
		t.Fatalf("review got %q; want the implement output, not the fix output", reviewInput)
	}
	state, _ := NewLoopStateManager(p.getLoopStateDir()).LoadState("gate-pass")
	if len(state.History) != 1 || len(state.History[0].Calls) != 3 || state.History[0].Calls[1].Step != "fix-gate" {
		t.Fatalf("iteration calls = %+v", state.History[0].Calls)
	}
}

func TestValidateQualityGates(t *testing.T) {
	result := ValidateWorkflowStructure(`
loops:
  build:
    quality_gates_after: implemnt
    quality_gates:
      - name: tests
        command: make test
        on_fail: fix
      - name: lint
        command: make lint
        on_fail: retry
        on_exhausted: ignore
    steps:
      implement:
        input: NA
        model: claude-code
        action: x
        output: STDOUT
`)
	summary := result.ErrorSummary()
	for _, want := range []string{"quality_gates_after names unknown step 'implemnt'", "on_fail: fix requires a fix block", "Invalid on_exhausted 'ignore'"} {
		if !strings.Contains(summary, want) {
			t.Errorf("missing %q in:\n%s", want, summary)
		}
	}
}
