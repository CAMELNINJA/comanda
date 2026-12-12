package processor

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ExitConditionGaps ends a loop when its last step, the reviewer, reports no
// gaps. The reviewer answers in a JSON schema; remaining gaps become the next
// iteration's input.
const ExitConditionGaps = "gaps"

// gapsSchema is the JSON Schema the reviewing step must answer in.
const gapsSchema = `{"type":"object","properties":{"gaps":{"type":"array","items":{"type":"object",` +
	`"properties":{"file":{"type":"string"},"line":{"type":"integer"},"problem":{"type":"string"},"fix":{"type":"string"}},` +
	`"required":["problem"]}}},"required":["gaps"]}`

// gapsInstruction is appended to the reviewing step's prompt.
const gapsInstruction = "Return every concrete problem that must still be fixed as `gaps` (file, line, problem, fix). " +
	"Return an empty list when nothing must be fixed. Leave out nits and preferences without a rule behind them."

// ReviewGap is one problem the reviewer says must still be fixed.
type ReviewGap struct {
	File    string `json:"file,omitempty"`
	Line    int    `json:"line,omitempty"`
	Problem string `json:"problem"`
	Fix     string `json:"fix,omitempty"`
}

type reviewVerdict struct {
	Gaps *[]ReviewGap `json:"gaps"`
}

// parseReviewGaps decodes a reviewer verdict. The verdict must have a gaps
// list; an empty list means the work is done.
func parseReviewGaps(raw string) ([]ReviewGap, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("reviewer returned no verdict")
	}
	var verdict reviewVerdict
	if err := json.Unmarshal([]byte(raw), &verdict); err != nil {
		return nil, fmt.Errorf("reviewer verdict is not valid JSON: %w", err)
	}
	if verdict.Gaps == nil {
		return nil, fmt.Errorf("reviewer verdict has no gaps list")
	}
	return *verdict.Gaps, nil
}

// reviewerVerdict returns the reviewing step's verdict for this iteration:
// its structured output if the provider returned one, else its text.
func reviewerVerdict(loopCtx *LoopContext, reviewerStep, output string) string {
	for i := len(loopCtx.IterationCalls) - 1; i >= 0; i-- {
		call := loopCtx.IterationCalls[i]
		if call.Step == reviewerStep && len(call.StructuredOutput) > 0 {
			return string(call.StructuredOutput)
		}
	}
	return output
}

// formatGapsInput renders open gaps as the next iteration's input.
func formatGapsInput(gaps []ReviewGap) string {
	pretty, err := json.MarshalIndent(map[string][]ReviewGap{"gaps": gaps}, "", "  ")
	if err != nil {
		pretty = []byte(fmt.Sprintf("%v", gaps))
	}
	return fmt.Sprintf("The reviewer found %d problem(s) that must still be fixed:\n%s", len(gaps), pretty)
}

// withGapsInstruction appends the gaps instruction to a step's action.
func withGapsInstruction(action interface{}) interface{} {
	switch a := action.(type) {
	case string:
		return strings.TrimRight(a, "\n") + "\n\n" + gapsInstruction
	case []interface{}:
		out := make([]interface{}, len(a))
		for i, item := range a {
			out[i] = withGapsInstruction(item)
		}
		return out
	case []string:
		out := make([]string, len(a))
		for i, item := range a {
			out[i] = strings.TrimRight(item, "\n") + "\n\n" + gapsInstruction
		}
		return out
	default:
		return action
	}
}
