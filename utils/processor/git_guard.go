package processor

import (
	"fmt"
	"regexp"

	"gopkg.in/yaml.v3"
)

// Workflows may change files but never history or remotes: committing,
// pushing, rewriting or switching branches, and talking to GitHub/GitLab
// stay with the person running comanda.

// DeniedGitTools are Claude Code permission rules passed as --disallowedTools
// on every agentic call.
var DeniedGitTools = []string{
	"Bash(git commit:*)", "Bash(git push:*)", "Bash(git reset:*)", "Bash(git checkout:*)",
	"Bash(git switch:*)", "Bash(git stash:*)", "Bash(git rebase:*)", "Bash(git merge:*)",
	"Bash(gh:*)", "Bash(glab:*)",
}

// forbiddenCommandRe matches the same operations in shell commands run by
// comanda itself (quality gates, repair commands, tool steps). Global git
// options such as `-C dir` or `-c key=value` before the subcommand do not
// hide it.
var forbiddenCommandRe = regexp.MustCompile(
	`\bgit(?:\s+(?:-[Cc]\s+\S+|--?[\w-]+(?:=\S+)?))*\s+(commit|push|reset|checkout|switch|stash|rebase|merge)\b` +
		`|(?:^|[\s;&|(])(gh|glab)(?:\s|$)`)

// CheckForbiddenCommand returns an error if command would commit, push,
// rewrite history, switch branches or call the GitHub/GitLab CLI.
func CheckForbiddenCommand(command string) error {
	match := forbiddenCommandRe.FindStringSubmatch(command)
	if match == nil {
		return nil
	}
	operation := "git " + match[1]
	if match[1] == "" {
		operation = match[2]
	}
	return fmt.Errorf("command %q runs `%s`; workflows may not commit, push, rewrite history, switch branches or use gh/glab", command, operation)
}

// ValidateWorkflowCommands reports shell commands in a workflow that would
// touch history or remotes: tool inputs/outputs of steps and the command and
// repair_command of quality gates.
func ValidateWorkflowCommands(yamlContent string) []ValidationError {
	var workflow map[string]interface{}
	if err := yaml.Unmarshal([]byte(yamlContent), &workflow); err != nil {
		return nil
	}

	var errs []ValidationError
	report := func(path, field, command string) {
		if err := CheckForbiddenCommand(command); err != nil {
			errs = append(errs, ValidationError{
				Field:   path,
				Message: fmt.Sprintf("%s %v", field, err),
				Fix:     "Leave commits, pushes, branch changes and gh/glab to the person running the workflow.",
			})
		}
	}
	walkWorkflow(workflow,
		func(path string, stepMap map[string]interface{}) {
			for _, field := range []string{"input", "output"} {
				for _, value := range stringValues(stepMap[field]) {
					if IsToolInput(value) || IsToolOutput(value) {
						report(path, field, value)
					}
				}
			}
		},
		func(path string, loopMap map[string]interface{}) {
			gates, _ := loopMap["quality_gates"].([]interface{})
			for i, gate := range gates {
				gateMap, ok := gate.(map[string]interface{})
				if !ok {
					continue
				}
				gatePath := fmt.Sprintf("%s.quality_gates[%d]", path, i)
				for _, field := range []string{"command", "repair_command"} {
					if command, ok := gateMap[field].(string); ok {
						report(gatePath, field, command)
					}
				}
			}
		})
	return errs
}

// stringValues returns value as a list of strings (a string or a list).
func stringValues(value interface{}) []string {
	switch v := value.(type) {
	case string:
		return []string{v}
	case []interface{}:
		var out []string
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}
