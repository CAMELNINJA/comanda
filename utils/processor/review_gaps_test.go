package processor

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kris-hansen/comanda/utils/models"
)

func TestParseReviewGaps(t *testing.T) {
	gaps, err := parseReviewGaps(`{"gaps":[{"file":"a.go","line":3,"problem":"nil deref","fix":"check err"}]}`)
	if err != nil || len(gaps) != 1 || gaps[0].Line != 3 {
		t.Fatalf("gaps=%+v err=%v", gaps, err)
	}
	if gaps, err := parseReviewGaps(`{"gaps":[]}`); err != nil || len(gaps) != 0 {
		t.Fatalf("empty: gaps=%+v err=%v", gaps, err)
	}
	for _, bad := range []string{"", "DONE", `{"ok":true}`} {
		if _, err := parseReviewGaps(bad); err == nil {
			t.Errorf("parseReviewGaps(%q) should fail", bad)
		}
	}
}

func TestCheckExitConditionGaps(t *testing.T) {
	p := &Processor{}
	config := &AgenticLoopConfig{ExitCondition: ExitConditionGaps}
	if exit, _ := p.checkExitCondition(config, `{"gaps":[]}`); !exit {
		t.Error("empty gaps should exit")
	}
	if exit, _ := p.checkExitCondition(config, `{"gaps":[{"problem":"x"}]}`); exit {
		t.Error("open gaps must not exit")
	}
	// The sentinel regex still drives the default mode
	if exit, _ := p.checkExitCondition(&AgenticLoopConfig{}, "work\nDONE"); !exit {
		t.Error("llm_decides should still exit on DONE")
	}
}

// TestFactoryLoopOrder runs the full cycle from the plan with a fake agent
// and a real shell gate:
// implement → gate fails → fix → gate passes → review (1 gap)
// → implement (gets the gap) → gate passes → review (0 gaps) → done.
func TestFactoryLoopOrder(t *testing.T) {
	dir := t.TempDir()
	gateLog := filepath.Join(dir, "gate.log")
	ready := filepath.Join(dir, "ready")

	fake := newFakeAgenticProvider()
	var order []string
	var secondImplementPrompt string
	reviews := 0
	fake.respond = func(call fakeAgenticCall) (*models.AgenticResult, error) {
		step := callStep(call.Prompt)
		order = append(order, step)
		switch step {
		case "fix":
			if err := os.WriteFile(ready, nil, 0o644); err != nil {
				return nil, err
			}
			return &models.AgenticResult{Text: "fixed", CostUSD: 0.01}, nil
		case "review":
			reviews++
			if call.Opts.JSONSchema != gapsSchema || !strings.Contains(call.Prompt, "as `gaps`") {
				t.Errorf("review call without gaps schema/instruction: schema=%q", call.Opts.JSONSchema)
			}
			verdict := `{"gaps":[]}`
			if reviews == 1 {
				verdict = `{"gaps":[{"file":"main.go","line":7,"problem":"missing error check","fix":"return err"}]}`
			}
			return &models.AgenticResult{Text: "review done", StructuredOutput: json.RawMessage(verdict), CostUSD: 0.02}, nil
		default:
			if call.Opts.JSONSchema != "" {
				t.Errorf("implement call must not get the gaps schema")
			}
			if strings.Count(strings.Join(order, ","), "implement") == 2 {
				secondImplementPrompt = call.Prompt
			}
			return &models.AgenticResult{Text: "implemented", CostUSD: 0.05}, nil
		}
	}
	p := newLoopTestProcessor(t, fake)

	loop := &AgenticLoopConfig{
		Name: "factory", Stateful: true, MaxIterations: 5, AllowedPaths: []string{dir},
		ExitCondition:     ExitConditionGaps,
		QualityGatesAfter: "implement",
		QualityGates: []QualityGateConfig{{
			Name:    "gate",
			Command: "echo run >> " + gateLog + "; test -f " + ready,
			OnFail:  "fix",
			Fix:     &GateFixConfig{Prompt: "Make the gate pass."},
		}},
		Steps: []Step{
			{Name: "implement", Config: StepConfig{Input: "STDIN", Model: "claude-code", Action: "implement the task", Output: "STDOUT"}},
			{Name: "review", Config: StepConfig{Input: "STDIN", Model: "claude-code", Action: "review the change", Output: "STDOUT"}},
		},
	}
	p.SetLastOutput("task: write main.go")
	if _, err := p.processAgenticLoop("factory", loop, "task: write main.go"); err != nil {
		t.Fatalf("processAgenticLoop() error = %v", err)
	}

	if got, want := strings.Join(order, ","), "implement,fix,review,implement,review"; got != want {
		t.Fatalf("agent call order = %s, want %s", got, want)
	}
	gateRuns, _ := os.ReadFile(gateLog)
	if n := strings.Count(string(gateRuns), "run"); n != 3 {
		t.Fatalf("gate ran %d times, want 3 (fail, pass after fix, pass)", n)
	}
	if !strings.Contains(secondImplementPrompt, `"problem": "missing error check"`) {
		t.Fatalf("second implement did not get the gap as input:\n%s", secondImplementPrompt)
	}

	state, err := NewLoopStateManager(p.getLoopStateDir()).LoadState("factory")
	if err != nil {
		t.Fatal(err)
	}
	if state.Status != "completed" || state.Iteration != 2 {
		t.Fatalf("status %q iteration %d; want completed after 2", state.Status, state.Iteration)
	}
	if state.StopReason != "Reviewer reported no gaps" {
		t.Errorf("StopReason = %q", state.StopReason)
	}
	if g := state.History[0].Gates; len(g) != 1 || !g[0].Passed || g[0].Details["fix_attempts"] != float64(1) {
		t.Errorf("iteration 1 gates = %#v, want passed after 1 fix", g)
	}
	if len(state.History[0].Gaps) != 1 || len(state.History[1].Gaps) != 0 {
		t.Fatalf("gaps per iteration: %+v / %+v", state.History[0].Gaps, state.History[1].Gaps)
	}
	if want := 0.05 + 0.01 + 0.02 + 0.05 + 0.02; state.TotalCostUSD < want-1e-9 || state.TotalCostUSD > want+1e-9 {
		t.Fatalf("TotalCostUSD = %v, want %v", state.TotalCostUSD, want)
	}
}

func TestGapsLoopFailsWithoutVerdict(t *testing.T) {
	fake := newFakeAgenticProvider()
	fake.respond = func(call fakeAgenticCall) (*models.AgenticResult, error) {
		return &models.AgenticResult{Text: "looks fine to me"}, nil
	}
	p := newLoopTestProcessor(t, fake)
	loop := &AgenticLoopConfig{
		Name: "no-verdict", Stateful: true, MaxIterations: 3, AllowedPaths: []string{t.TempDir()},
		ExitCondition: ExitConditionGaps,
		Steps:         []Step{{Name: "review", Config: StepConfig{Input: "NA", Model: "claude-code", Action: "review", Output: "STDOUT"}}},
	}
	_, err := p.processAgenticLoop("no-verdict", loop, "")
	if err == nil || !strings.Contains(err.Error(), "verdict") {
		t.Fatalf("error = %v, want missing verdict", err)
	}
	if n := len(fake.Calls()); n != 1 {
		t.Fatalf("made %d calls, want 1", n)
	}
}
