package cmd

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/kris-hansen/comanda/utils/config"
	"github.com/kris-hansen/comanda/utils/processor"
	"gopkg.in/yaml.v3"
)

// improveFromRun is the --from-run flag of improve: the loop whose saved
// state (status, stop reason, recent iterations) informs the improvement.
var improveFromRun string

const (
	runReportIterations  = 12
	runReportOutputBytes = 3 * 1024
)

// improveFromRunInstruction tells the model what it may change.
const improveFromRunInstruction = `Improve the workflow based on how the run below went.
Fix the workflow itself: step order, step inputs, vague prompts, quality checks, attempt limits and policies.
Do not try to fix the product code the workflow works on.
Keep the existing step names.
If the run's problems were not caused by the workflow, return the workflow unchanged.`

// loadLoopState reads a loop's saved state from the loop state directory.
func loadLoopState(loopName string) (*processor.LoopState, error) {
	stateDir, err := config.GetLoopStateDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get loop state directory: %w", err)
	}
	state, err := processor.NewLoopStateManager(stateDir).LoadState(loopName)
	if err != nil {
		return nil, fmt.Errorf("--from-run %s: %w", loopName, err)
	}
	return state, nil
}

// buildRunFeedback turns a loop's saved state into the feedback for improve:
// the instruction, the run report and any extra text from the user.
func buildRunFeedback(state *processor.LoopState, userFeedback string) string {
	var sb strings.Builder
	sb.WriteString(improveFromRunInstruction)
	if strings.TrimSpace(userFeedback) != "" {
		sb.WriteString("\n\nAdditional feedback from the user:\n")
		sb.WriteString(strings.TrimSpace(userFeedback))
	}
	sb.WriteString("\n\n--- RUN REPORT ---\n")
	sb.WriteString(buildRunReport(state))
	sb.WriteString("--- END RUN REPORT ---")
	return sb.String()
}

// buildRunReport summarizes a loop run: status, why it stopped and the last
// iterations with their steps, gate results and output tails.
func buildRunReport(state *processor.LoopState) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Loop: %s\n", state.LoopName)
	fmt.Fprintf(&sb, "Status: %s\n", state.Status)
	fmt.Fprintf(&sb, "Iterations: %d of max %d\n", state.Iteration, state.MaxIterations)
	if state.ExitCondition != "" {
		fmt.Fprintf(&sb, "Exit condition: %s\n", state.ExitCondition)
	}
	if state.StopReason != "" {
		fmt.Fprintf(&sb, "Stop reason: %s\n", state.StopReason)
	}
	if state.TotalCostUSD > 0 {
		fmt.Fprintf(&sb, "Cost: $%.4f\n", state.TotalCostUSD)
	}

	history := state.History
	if len(history) > runReportIterations {
		fmt.Fprintf(&sb, "(%d earlier iterations omitted)\n", len(history)-runReportIterations)
		history = history[len(history)-runReportIterations:]
	}
	for _, iter := range history {
		fmt.Fprintf(&sb, "\n## Iteration %d\n", iter.Index)
		writeCalls(&sb, iter.Calls)
		writeGates(&sb, iter.Gates)
		if len(iter.Gaps) > 0 {
			fmt.Fprintf(&sb, "Reviewer gaps: %d\n", len(iter.Gaps))
			for _, gap := range iter.Gaps {
				location := gap.File
				if gap.Line > 0 {
					location = fmt.Sprintf("%s:%d", gap.File, gap.Line)
				}
				fmt.Fprintf(&sb, "- %s %s\n", location, gap.Problem)
			}
		}
		fmt.Fprintf(&sb, "Output (tail):\n%s\n", tail(iter.Output, runReportOutputBytes))
	}

	// The iteration that stopped the loop is not in the history
	if state.Status != "completed" && (len(state.LastCalls) > 0 || len(state.QualityGateResults) > 0) {
		fmt.Fprintf(&sb, "\n## Iteration %d (stopped)\n", state.Iteration+1)
		writeCalls(&sb, state.LastCalls)
		writeGates(&sb, state.QualityGateResults)
		if state.Resume != nil {
			fmt.Fprintf(&sb, "Stopped before step %d", state.Resume.NextStep+1)
			if state.Resume.RunGates {
				sb.WriteString(" (quality gates failed)")
			}
			sb.WriteString("\n")
		}
	}
	return sb.String()
}

func writeCalls(sb *strings.Builder, calls []processor.AgenticCall) {
	for _, call := range calls {
		status := "ok"
		if call.IsError {
			status = "error"
			if call.Subtype != "" {
				status += " (" + call.Subtype + ")"
			}
		}
		note := ""
		if call.PermissionDenials > 0 {
			note = fmt.Sprintf(", %d tool call(s) denied", call.PermissionDenials)
		}
		fmt.Fprintf(sb, "Step %s: %s, %d turn(s), $%.4f%s\n", call.Step, status, call.NumTurns, call.CostUSD, note)
	}
}

func writeGates(sb *strings.Builder, gates []processor.QualityGateResult) {
	for _, gate := range gates {
		status := "passed"
		if !gate.Passed {
			status = "FAILED"
		}
		fmt.Fprintf(sb, "Gate %s: %s after %d attempt(s)", gate.GateName, status, gate.Attempts)
		if !gate.Passed {
			if output, ok := gate.Details["output"].(string); ok && output != "" {
				fmt.Fprintf(sb, "; output tail:\n%s", tail(output, runReportOutputBytes))
			}
		}
		sb.WriteString("\n")
	}
}

// tail returns the last n bytes of s, marking a cut.
func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}

// sameWorkflow reports whether two workflow documents have the same content,
// ignoring formatting and comments.
func sameWorkflow(a, b string) bool {
	var va, vb interface{}
	if yaml.Unmarshal([]byte(a), &va) != nil || yaml.Unmarshal([]byte(b), &vb) != nil {
		return false
	}
	return reflect.DeepEqual(va, vb)
}

// proposedPath is where improve --from-run writes its proposal.
func proposedPath(workflowFile string) string {
	ext := filepath.Ext(workflowFile)
	return strings.TrimSuffix(workflowFile, ext) + ".proposed" + ext
}

// proposeWorkflowChange writes the proposal next to the workflow, shows the
// diff and replaces the workflow only if the user confirms.
func proposeWorkflowChange(workflowFile, current, proposed string, in io.Reader, out io.Writer) error {
	if sameWorkflow(current, proposed) {
		fmt.Fprintf(out, "No workflow changes proposed: the run's problems do not look like workflow problems.\n")
		return nil
	}

	proposal := proposedPath(workflowFile)
	if err := os.WriteFile(proposal, []byte(proposed), 0o644); err != nil {
		return fmt.Errorf("write proposal %s: %w", proposal, err)
	}

	diff := exec.Command("git", "diff", "--no-index", "--", workflowFile, proposal)
	diff.Stdout = out
	diff.Stderr = out
	_ = diff.Run() // exit status 1 just means the files differ

	fmt.Fprintf(out, "\nApply these changes to %s? [y/N]: ", workflowFile)
	answer, _ := bufio.NewReader(in).ReadString('\n')
	answer = strings.ToLower(strings.TrimSpace(answer))
	if answer != "y" && answer != "yes" {
		fmt.Fprintf(out, "Not applied. The proposal is in %s\n", proposal)
		return nil
	}
	if err := os.WriteFile(workflowFile, []byte(proposed), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", workflowFile, err)
	}
	_ = os.Remove(proposal)
	fmt.Fprintf(out, "Applied to %s\n", workflowFile)
	return nil
}
