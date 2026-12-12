package processor

import (
	"strings"
	"testing"
)

func keyErrorStrings(errs []ValidationError) []string {
	out := make([]string, len(errs))
	for i, e := range errs {
		out[i] = e.String()
	}
	return out
}

func TestValidateWorkflowKeysAcceptsKnownKeys(t *testing.T) {
	workflow := `
index:
  step_type: codebase-index
  codebase_index:
    root: .
    output:
      path: .comanda/INDEX.md

summarize:
  input: STDIN
  model: gpt-4o-mini
  action: "Summarize"
  output: STDOUT
  memory: true
  chunk:
    by: lines
    size: 100
  tool:
    allowlist: [jq]

loops:
  build:
    name: build
    max_iterations: 3
    allowed_paths: [.]
    quality_gates:
      - name: tests
        command: go test ./...
        on_fail: retry
        retry:
          max_attempts: 2
    steps:
      - work:
          input: NA
          model: claude-code
          action: "Do the work"
          output: STDOUT

refine:
  input: NA
  model: claude-code
  action: "Improve"
  output: STDOUT
  agentic_loop:
    max_iterations: 2
    steps:
      draft:
        action: "Draft"
        output: STDOUT

agentic-loop:
  config:
    max_iterations: 2
  steps:
    step1:
      input: NA
      model: claude-code
      action: "x"
      output: STDOUT
`
	if errs := ValidateWorkflowKeys(workflow); len(errs) > 0 {
		t.Fatalf("expected no unknown keys, got:\n%s", strings.Join(keyErrorStrings(errs), "\n"))
	}
}

func TestValidateWorkflowKeysReportsTypos(t *testing.T) {
	workflow := `
summarize:
  input: STDIN
  model: gpt-4o-mini
  acton: "Summarize"
  output: STDOUT

loops:
  build:
    max_iteration: 3
    quality_gates:
      - name: tests
        command: go test ./...
        on_fial: abort
    steps:
      work:
        input: NA
        model: claude-code
        action: "Do the work"
        outptu: STDOUT

refine:
  input: NA
  model: claude-code
  action: "Improve"
  output: STDOUT
  agentic_loop:
    exit_conditio: llm_decides
    steps:
      draft:
        actoin: "Draft"

agentic-loop:
  config:
    max_iteratons: 2
  steps:
    step1:
      input: NA
      model: claude-code
      action: "x"
      output: STDOUT
      chunck: {by: lines}
`
	errs := keyErrorStrings(ValidateWorkflowKeys(workflow))
	joined := strings.Join(errs, "\n")
	wants := []string{
		"Step 'summarize': Unknown key 'acton'",
		"Did you mean 'action'?",
		"Step 'loops.build': Unknown key 'max_iteration'",
		"Did you mean 'max_iterations'?",
		"Step 'loops.build.quality_gates[0]': Unknown key 'on_fial' (not a QualityGateConfig field)",
		"Did you mean 'on_fail'?",
		"Step 'loops.build.steps.work': Unknown key 'outptu'",
		"Step 'refine.agentic_loop': Unknown key 'exit_conditio'",
		"Step 'refine.agentic_loop.steps.draft': Unknown key 'actoin'",
		"Step 'agentic-loop.config': Unknown key 'max_iteratons'",
		"Step 'agentic-loop.steps.step1': Unknown key 'chunck'",
	}
	for _, want := range wants {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in:\n%s", want, joined)
		}
	}
	if len(errs) != 8 {
		t.Errorf("got %d errors, want 8:\n%s", len(errs), joined)
	}
}

func TestValidateWorkflowStructureRejectsUnknownKey(t *testing.T) {
	result := ValidateWorkflowStructure(`
summarize:
  input: STDIN
  model: gpt-4o-mini
  action: "Summarize"
  output: STDOUT
  batchmode: combined
`)
	if result.Valid {
		t.Fatal("expected invalid workflow for unknown key")
	}
	if !strings.Contains(result.ErrorSummary(), "Did you mean 'batch_mode'?") {
		t.Fatalf("expected suggestion, got:\n%s", result.ErrorSummary())
	}
}

func TestClosestKeyNoSuggestionForUnrelatedKey(t *testing.T) {
	if got := closestKey("zzzzzzzz", yamlFields(stepConfigType)); got != "" {
		t.Fatalf("closestKey() = %q, want no suggestion", got)
	}
}
