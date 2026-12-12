package processor

import (
	"errors"
	"math"
	"testing"

	"github.com/kris-hansen/comanda/utils/config"
	"github.com/kris-hansen/comanda/utils/models"
)

func budgetLoop(name string, maxUSD float64, dir string) *AgenticLoopConfig {
	loop := &AgenticLoopConfig{
		Name: name, Stateful: true, MaxIterations: 10, AllowedPaths: []string{dir},
		Steps: []Step{{Name: "work", Config: StepConfig{Input: "NA", Model: "claude-code", Action: "x", Output: "STDOUT"}}},
	}
	if maxUSD > 0 {
		loop.Budget = &BudgetConfig{MaxUSD: maxUSD}
	}
	return loop
}

func costlyFake(cost float64) *fakeAgenticProvider {
	fake := newFakeAgenticProvider()
	fake.respond = func(call fakeAgenticCall) (*models.AgenticResult, error) {
		return &models.AgenticResult{Text: "working", CostUSD: cost, SessionID: "s"}, nil
	}
	return fake
}

func TestLoopBudgetStopsOnSecondCall(t *testing.T) {
	fake := costlyFake(0.03)
	p := newLoopTestProcessor(t, fake)
	dir := t.TempDir()

	_, err := p.processAgenticLoop("budget-loop", budgetLoop("budget-loop", 0.05, dir), "start")
	if !errors.Is(err, ErrBudgetExhausted) {
		t.Fatalf("processAgenticLoop() error = %v, want ErrBudgetExhausted", err)
	}
	calls := fake.Calls()
	if len(calls) != 2 {
		t.Fatalf("provider called %d times, want 2", len(calls))
	}
	if calls[0].Opts.MaxBudgetUSD != 0.05 || math.Abs(calls[1].Opts.MaxBudgetUSD-0.02) > 1e-9 {
		t.Errorf("MaxBudgetUSD per call = %v, %v; want 0.05, 0.02", calls[0].Opts.MaxBudgetUSD, calls[1].Opts.MaxBudgetUSD)
	}

	state, err := NewLoopStateManager(p.getLoopStateDir()).LoadState("budget-loop")
	if err != nil {
		t.Fatalf("LoadState() error: %v", err)
	}
	if state.Status != LoopStatusBudgetExhausted {
		t.Errorf("status = %q, want %q", state.Status, LoopStatusBudgetExhausted)
	}
	if math.Abs(state.TotalCostUSD-0.06) > 1e-9 {
		t.Errorf("TotalCostUSD = %v, want 0.06", state.TotalCostUSD)
	}
	if state.Iteration != 1 || len(state.History) != 1 {
		t.Errorf("iteration %d with %d history entries; want the unfinished 2nd iteration not counted", state.Iteration, len(state.History))
	}

	// Same budget again: refused before any call, state kept.
	p2 := NewProcessor(&DSLConfig{}, createTestEnvConfig(), &config.ServerConfig{}, false, "")
	p2.providers["claude-code"] = fake
	if _, err := p2.processAgenticLoop("budget-loop", budgetLoop("budget-loop", 0.05, dir), "start"); !errors.Is(err, ErrBudgetExhausted) {
		t.Fatalf("rerun error = %v, want ErrBudgetExhausted", err)
	}
	if got := len(fake.Calls()); got != 2 {
		t.Fatalf("rerun made %d new calls, want 0", got-2)
	}

	// Resume with a higher --budget: continues from iteration 2 and counts
	// the earlier spend.
	p3 := NewProcessor(&DSLConfig{}, createTestEnvConfig(), &config.ServerConfig{}, false, "")
	p3.providers["claude-code"] = fake
	p3.SetBudgetOverride(0.12)
	_, err = p3.processAgenticLoop("budget-loop", budgetLoop("budget-loop", 0.05, dir), "start")
	if !errors.Is(err, ErrBudgetExhausted) {
		t.Fatalf("resume error = %v, want ErrBudgetExhausted at $0.12", err)
	}
	calls = fake.Calls()
	if len(calls) != 4 {
		t.Fatalf("resume made %d calls, want 2 (0.06 -> 0.12)", len(calls)-2)
	}
	if math.Abs(calls[2].Opts.MaxBudgetUSD-0.06) > 1e-9 {
		t.Errorf("first resumed call MaxBudgetUSD = %v, want 0.06", calls[2].Opts.MaxBudgetUSD)
	}
	state, _ = NewLoopStateManager(p.getLoopStateDir()).LoadState("budget-loop")
	if math.Abs(state.TotalCostUSD-0.12) > 1e-9 || state.Iteration != 2 {
		t.Errorf("after resume: cost %v iteration %d; want 0.12 and 2", state.TotalCostUSD, state.Iteration)
	}
}

func TestWorkflowBudgetCapsCalls(t *testing.T) {
	fake := costlyFake(0.04)
	p := newLoopTestProcessor(t, fake)
	p.config.Budget = &BudgetConfig{MaxUSD: 0.1}

	_, err := p.processAgenticLoop("wf-budget", budgetLoop("wf-budget", 0, t.TempDir()), "start")
	if !errors.Is(err, ErrBudgetExhausted) {
		t.Fatalf("error = %v, want ErrBudgetExhausted", err)
	}
	if got := len(fake.Calls()); got != 3 {
		t.Fatalf("provider called %d times, want 3 (0.04, 0.08, 0.12)", got)
	}
}

func TestBudgetExceededSubtypeStopsLoop(t *testing.T) {
	fake := newFakeAgenticProvider()
	fake.respond = func(call fakeAgenticCall) (*models.AgenticResult, error) {
		return &models.AgenticResult{CostUSD: 0.01, IsError: true, Subtype: models.ClaudeBudgetExceededSubtype},
			errors.New("claude reported an error")
	}
	p := newLoopTestProcessor(t, fake)
	_, err := p.processAgenticLoop("cap", budgetLoop("cap", 1, t.TempDir()), "start")
	if !errors.Is(err, ErrBudgetExhausted) {
		t.Fatalf("error = %v, want ErrBudgetExhausted", err)
	}
}

func TestValidateBudget(t *testing.T) {
	ok := ValidateWorkflowStructure(`
budget:
  max_usd: 5
loops:
  build:
    budget: {max_usd: 0.5}
    steps:
      work:
        input: NA
        model: claude-code
        action: x
        output: STDOUT
`)
	if !ok.Valid {
		t.Fatalf("expected valid, got %s", ok.ErrorSummary())
	}
	bad := ValidateWorkflowStructure(`
budget:
  max_usd: 0
  max_usdd: 3
step:
  input: NA
  model: claude-code
  action: x
  output: STDOUT
`)
	if bad.Valid || len(bad.Errors) != 2 {
		t.Fatalf("expected 2 errors (non-positive max_usd, unknown key), got %s", bad.ErrorSummary())
	}
}
