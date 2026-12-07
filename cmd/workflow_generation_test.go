package cmd

import (
	"errors"
	"strings"
	"testing"

	"github.com/kris-hansen/comanda/utils/models"
)

// scriptedProvider returns its replies in order and records the prompts.
type scriptedProvider struct {
	replies []string
	prompts []string
}

func (s *scriptedProvider) Name() string              { return "scripted" }
func (s *scriptedProvider) SupportsModel(string) bool { return true }
func (s *scriptedProvider) Configure(string) error    { return nil }
func (s *scriptedProvider) SetVerbose(bool)           {}
func (s *scriptedProvider) ValidateModel(string) bool { return true }
func (s *scriptedProvider) SendPromptWithFile(string, string, models.FileInput) (string, error) {
	return "", errors.New("unexpected")
}
func (s *scriptedProvider) SendPrompt(_ string, prompt string) (string, error) {
	s.prompts = append(s.prompts, prompt)
	reply := s.replies[0]
	if len(s.replies) > 1 {
		s.replies = s.replies[1:]
	}
	return reply, nil
}

const validWorkflowYAML = `summarize:
  input: STDIN
  model: gpt-4o-mini
  action: "Summarize"
  output: STDOUT
`

const invalidWorkflowYAML = `summarize:
  input: STDIN
  model: no-such-model
  output: STDOUT
`

func TestGenerateValidatedWorkflowRetriesWithErrors(t *testing.T) {
	provider := &scriptedProvider{replies: []string{invalidWorkflowYAML, validWorkflowYAML}}
	var feedback []string
	got, err := generateValidatedWorkflow(workflowGenerationRequest{
		Provider:        provider,
		Model:           "m",
		AvailableModels: []string{"gpt-4o-mini"},
		Verb:            "Generating workflow",
		BuildPrompt: func(invalidModels []string, structureErrors string) string {
			feedback = append(feedback, strings.Join(invalidModels, ",")+"|"+structureErrors)
			return "prompt"
		},
	})
	if err != nil {
		t.Fatalf("generateValidatedWorkflow() error: %v", err)
	}
	if !strings.Contains(got, "gpt-4o-mini") {
		t.Fatalf("got workflow %q, want the valid one", got)
	}
	if len(feedback) != 2 || feedback[0] != "|" {
		t.Fatalf("feedback = %q, want empty first then the errors", feedback)
	}
	if !strings.Contains(feedback[1], "no-such-model") || !strings.Contains(feedback[1], "action") {
		t.Fatalf("second prompt feedback = %q, want model and missing-action errors", feedback[1])
	}
}

func TestGenerateValidatedWorkflowFailsAfterMaxAttempts(t *testing.T) {
	provider := &scriptedProvider{replies: []string{invalidWorkflowYAML}}
	got, err := generateValidatedWorkflow(workflowGenerationRequest{
		Provider:        provider,
		Model:           "m",
		AvailableModels: []string{"gpt-4o-mini"},
		Verb:            "Generating workflow",
		BuildPrompt:     func([]string, string) string { return "prompt" },
	})
	if got != "" {
		t.Fatalf("got workflow %q, want none", got)
	}
	var validationErr *workflowValidationError
	if !errors.As(err, &validationErr) {
		t.Fatalf("error = %v, want *workflowValidationError", err)
	}
	if len(provider.prompts) != workflowGenerationAttempts {
		t.Fatalf("provider called %d times, want %d", len(provider.prompts), workflowGenerationAttempts)
	}
	msg := err.Error()
	for _, want := range []string{"nothing was saved", "no-such-model", "Missing required field 'action'"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error message missing %q:\n%s", want, msg)
		}
	}
}
