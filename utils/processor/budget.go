package processor

import (
	"errors"
	"fmt"
	"math"
)

// ErrBudgetExhausted reports that an agentic call would exceed, or has
// reached, a configured budget. Loops stop with status budget_exhausted and
// keep their state so they can be resumed with a higher limit.
var ErrBudgetExhausted = errors.New("budget exhausted")

// LoopStatusBudgetExhausted is the loop state status after ErrBudgetExhausted.
const LoopStatusBudgetExhausted = "budget_exhausted"

// budgetScope is one active spending limit. Spend is the cost already
// counted before the scope started (e.g. earlier runs of a resumed loop) plus
// every agentic call recorded since callMark.
type budgetScope struct {
	name     string
	maxUSD   float64
	priorUSD float64
	callMark int
}

// SetBudgetOverride replaces budget.max_usd of the workflow and of every loop
// for this run (the --budget flag). Zero or negative removes the override.
func (p *Processor) SetBudgetOverride(maxUSD float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if maxUSD > 0 {
		p.budgetOverride = &maxUSD
	} else {
		p.budgetOverride = nil
	}
}

// effectiveBudget returns the limit for a configured budget, honoring the
// --budget override. ok is false when no limit applies.
func (p *Processor) effectiveBudget(config *BudgetConfig) (maxUSD float64, ok bool) {
	p.mu.Lock()
	override := p.budgetOverride
	p.mu.Unlock()
	if override != nil {
		return *override, true
	}
	if config == nil || config.MaxUSD <= 0 {
		return 0, false
	}
	return config.MaxUSD, true
}

// pushLoopBudget starts the budget scope of a loop that has already spent
// priorUSD in earlier runs. The returned function ends the scope.
func (p *Processor) pushLoopBudget(loopName string, config *BudgetConfig, priorUSD float64) func() {
	maxUSD, ok := p.effectiveBudget(config)
	if !ok {
		return func() {}
	}
	scope := budgetScope{name: "loop '" + loopName + "'", maxUSD: maxUSD, priorUSD: priorUSD, callMark: p.agenticCallCount()}
	p.mu.Lock()
	p.budgetScopes = append(p.budgetScopes, scope)
	depth := len(p.budgetScopes)
	p.mu.Unlock()
	return func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if len(p.budgetScopes) >= depth {
			p.budgetScopes = p.budgetScopes[:depth-1]
		}
	}
}

// activeBudgetScopes returns the workflow scope (if configured) and the
// loop scopes currently running.
func (p *Processor) activeBudgetScopes() []budgetScope {
	var scopes []budgetScope
	var workflowBudget *BudgetConfig
	if p.config != nil {
		workflowBudget = p.config.Budget
	}
	if maxUSD, ok := p.effectiveBudget(workflowBudget); ok {
		scopes = append(scopes, budgetScope{name: "workflow", maxUSD: maxUSD})
	}
	p.mu.Lock()
	scopes = append(scopes, p.budgetScopes...)
	p.mu.Unlock()
	return scopes
}

// scopeSpent returns what a scope has spent so far.
func (p *Processor) scopeSpent(scope budgetScope) float64 {
	return scope.priorUSD + sumCallCost(p.agenticCallsSince(scope.callMark))
}

// remainingBudget returns the smallest amount left across active budgets.
// limited is false when no budget applies.
func (p *Processor) remainingBudget() (remaining float64, limited bool, tightest budgetScope) {
	remaining = math.Inf(1)
	for _, scope := range p.activeBudgetScopes() {
		left := scope.maxUSD - p.scopeSpent(scope)
		if left < remaining {
			remaining, tightest = left, scope
		}
		limited = true
	}
	return remaining, limited, tightest
}

// budgetExhaustedError describes which budget ran out.
func (p *Processor) budgetExhaustedError(scope budgetScope) error {
	return fmt.Errorf("%w: %s spent $%.4f of $%.4f; state is saved, rerun with a higher --budget to resume",
		ErrBudgetExhausted, scope.name, p.scopeSpent(scope), scope.maxUSD)
}

// minBudgetUSD is the smallest remaining amount worth starting a call with.
const minBudgetUSD = 0.0001
