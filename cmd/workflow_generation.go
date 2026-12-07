package cmd

import (
	"fmt"
	"log"
	"strings"

	"github.com/kris-hansen/comanda/utils/models"
	"github.com/kris-hansen/comanda/utils/processor"
)

// workflowGenerationAttempts is how many times generate/improve ask the model
// for a workflow before giving up.
const workflowGenerationAttempts = 3

// workflowValidationError reports a workflow that still failed validation
// after the last attempt. Nothing is written in that case.
type workflowValidationError struct {
	Attempts        int
	InvalidModels   []string
	StructureErrors string
}

func (e *workflowValidationError) Error() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "generated workflow is still invalid after %d attempt(s); nothing was saved", e.Attempts)
	if len(e.InvalidModels) > 0 {
		fmt.Fprintf(&sb, "\n\nUnknown or unavailable model(s): %s", strings.Join(e.InvalidModels, ", "))
	}
	if e.StructureErrors != "" {
		fmt.Fprintf(&sb, "\n\nDSL structure errors:\n%s", strings.TrimRight(e.StructureErrors, "\n"))
	}
	return sb.String()
}

// workflowGenerationRequest describes one generate/improve run.
type workflowGenerationRequest struct {
	Provider        models.Provider
	Model           string // model name sent to the provider
	DisplayModel    string // model name shown in errors
	AvailableModels []string
	MaxAttempts     int
	Verb            string // spinner text, e.g. "Generating workflow"
	Verbose         bool
	// BuildPrompt returns the prompt for the next attempt, given the previous
	// attempt's validation failures (empty on the first attempt).
	BuildPrompt func(invalidModels []string, structureErrors string) string
}

// generateValidatedWorkflow asks the model for a workflow until it passes
// model and structure validation, feeding each failure back into the next
// prompt. It returns *workflowValidationError if every attempt failed.
func generateValidatedWorkflow(req workflowGenerationRequest) (string, error) {
	maxAttempts := req.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = workflowGenerationAttempts
	}
	displayModel := req.DisplayModel
	if displayModel == "" {
		displayModel = req.Model
	}

	spinner := processor.NewSpinner()
	if req.Verbose {
		// Avoid interfering with debug output
		spinner.Disable()
	}

	var invalidModels []string
	var structureErrors string
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		prompt := req.BuildPrompt(invalidModels, structureErrors)

		spinnerMsg := req.Verb
		if attempt > 1 {
			spinnerMsg = fmt.Sprintf("%s (attempt %d/%d)", req.Verb, attempt, maxAttempts)
		}
		spinner.Start(spinnerMsg)
		response, err := req.Provider.SendPrompt(req.Model, prompt)
		spinner.Stop()
		if err != nil {
			return "", fmt.Errorf("LLM execution failed for model '%s': %w", displayModel, err)
		}

		yamlContent := extractYAMLContent(response)
		invalidModels = processor.ValidateWorkflowModels(yamlContent, req.AvailableModels)
		structureErrors = ""
		if result := processor.ValidateWorkflowStructure(yamlContent); !result.Valid {
			structureErrors = result.ErrorSummary()
		}

		if len(invalidModels) == 0 && structureErrors == "" {
			if req.Verbose {
				log.Printf("Workflow passed all validations on attempt %d\n", attempt)
			}
			return yamlContent, nil
		}

		if attempt < maxAttempts {
			if len(invalidModels) > 0 {
				log.Printf("Retrying due to invalid model(s): %v\n", invalidModels)
			}
			if structureErrors != "" {
				log.Printf("Retrying due to DSL structure errors\n")
				if req.Verbose {
					log.Printf("Structure errors:\n%s\n", structureErrors)
				}
			}
		}
	}

	return "", &workflowValidationError{
		Attempts:        maxAttempts,
		InvalidModels:   invalidModels,
		StructureErrors: structureErrors,
	}
}
