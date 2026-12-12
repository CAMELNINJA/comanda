package processor

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"gopkg.in/yaml.v3"
)

// DefaultAgentModel is the model of a step that names an agent but no model:
// Claude Code without --model, so the agent's own model applies.
const DefaultAgentModel = "claude-code"

var agentNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// claudeAgentDirs are where Claude Code looks for subagent definitions: the
// project's .claude/agents and the user's ~/.claude/agents.
func claudeAgentDirs() []string {
	var dirs []string
	if cwd, err := os.Getwd(); err == nil {
		dirs = append(dirs, filepath.Join(cwd, ".claude", "agents"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".claude", "agents"))
	}
	return dirs
}

// checkClaudeAgent returns an error unless an agent definition <name>.md
// exists in one of the agent directories.
func checkClaudeAgent(name string) error {
	if !agentNameRe.MatchString(name) {
		return fmt.Errorf("invalid agent name %q", name)
	}
	dirs := claudeAgentDirs()
	for _, dir := range dirs {
		if info, err := os.Stat(filepath.Join(dir, name+".md")); err == nil && !info.IsDir() {
			return nil
		}
	}
	return fmt.Errorf("agent %q not found (looked for %s.md in %v)", name, name, dirs)
}

// ValidateWorkflowAgents reports steps and gate fixes that name a Claude Code
// agent with no definition file.
func ValidateWorkflowAgents(yamlContent string) []ValidationError {
	var workflow map[string]interface{}
	if err := yaml.Unmarshal([]byte(yamlContent), &workflow); err != nil {
		return nil
	}
	var errs []ValidationError
	report := func(path, name string) {
		if err := checkClaudeAgent(name); err != nil {
			errs = append(errs, ValidationError{
				Field:   path,
				Message: err.Error(),
				Fix:     "Create ~/.claude/agents/" + name + ".md (or .claude/agents/ in the project), or fix the name.",
			})
		}
	}
	walkWorkflow(workflow,
		func(path string, stepMap map[string]interface{}) {
			if name, ok := stepMap["agent"].(string); ok {
				report(path, name)
			}
		},
		func(path string, loopMap map[string]interface{}) {
			gates, _ := loopMap["quality_gates"].([]interface{})
			for i, gate := range gates {
				gateMap, _ := gate.(map[string]interface{})
				fix, _ := gateMap["fix"].(map[string]interface{})
				if name, ok := fix["agent"].(string); ok {
					report(fmt.Sprintf("%s.quality_gates[%d].fix", path, i), name)
				}
			}
		})
	return errs
}
