package processor

import (
	"fmt"
	"reflect"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Strict key checking. yaml.v3 silently drops keys that do not match a struct
// field, so a typo such as `on_fial:` or `max_iteration:` used to change
// behavior without any warning. The checks below compare every mapping key
// against the yaml tags of the struct it decodes into.

// extraStepKeys are accepted on a step although StepConfig has no field for
// them.
var extraStepKeys = map[string]string{
	// Documented alias; dispatch relies on the codebase_index block.
	"step_type": "",
}

var (
	stepConfigType        = reflect.TypeOf(StepConfig{})
	agenticLoopConfigType = reflect.TypeOf(AgenticLoopConfig{})
	yamlUnmarshalerType   = reflect.TypeOf((*yaml.Unmarshaler)(nil)).Elem()
)

// checkStepKeys reports unknown keys in a step definition and in its typed
// sub-blocks (agentic_loop, chunk, tool, generate, quality gates, ...).
func checkStepKeys(stepName string, stepMap map[string]interface{}) []ValidationError {
	return checkStructKeys(stepName, stepMap, stepConfigType, extraStepKeys)
}

// checkAgenticLoopKeys reports unknown keys in an agentic loop configuration.
// Sub-steps are not checked here; callers validate them as steps.
func checkAgenticLoopKeys(loopName string, loopMap map[string]interface{}) []ValidationError {
	return checkStructKeys(loopName, loopMap, agenticLoopConfigType, map[string]string{"steps": ""})
}

// checkStructKeys compares the keys of m with the yaml fields of t and
// recurses into nested struct-typed fields. extra lists keys accepted (and
// not descended into) in addition to t's fields.
func checkStructKeys(path string, m map[string]interface{}, t reflect.Type, extra map[string]string) []ValidationError {
	fields := yamlFields(t)

	var errs []ValidationError
	for _, key := range sortedKeys(m) {
		if _, ok := extra[key]; ok {
			continue
		}
		field, ok := fields[key]
		if !ok {
			errs = append(errs, unknownKeyError(path, key, t, fields))
			continue
		}
		errs = append(errs, checkValueKeys(path+"."+key, m[key], field.Type)...)
	}
	return errs
}

// checkValueKeys descends into value according to the Go type it decodes into.
func checkValueKeys(path string, value interface{}, t reflect.Type) []ValidationError {
	for t.Kind() == reflect.Ptr {
		t = t.Elem()
	}

	switch t.Kind() {
	case reflect.Struct:
		m, ok := value.(map[string]interface{})
		if !ok {
			return nil // shape errors are reported by the type-specific checks
		}
		if t == agenticLoopConfigType {
			return nil // walkWorkflow visits loop configs and their steps
		}
		if reflect.PointerTo(t).Implements(yamlUnmarshalerType) {
			return nil // custom syntax, e.g. memory: true | {recall: ...}
		}
		return checkStructKeys(path, m, t, nil)
	case reflect.Slice:
		items, ok := value.([]interface{})
		if !ok {
			return nil
		}
		var errs []ValidationError
		for i, item := range items {
			errs = append(errs, checkValueKeys(fmt.Sprintf("%s[%d]", path, i), item, t.Elem())...)
		}
		return errs
	case reflect.Map:
		m, ok := value.(map[string]interface{})
		if !ok {
			return nil
		}
		var errs []ValidationError
		for _, key := range sortedKeys(m) {
			errs = append(errs, checkValueKeys(path+"."+key, m[key], t.Elem())...)
		}
		return errs
	default:
		return nil
	}
}

// yamlFields maps yaml key names to the struct fields of t.
func yamlFields(t reflect.Type) map[string]reflect.StructField {
	fields := make(map[string]reflect.StructField)
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}
		tag := field.Tag.Get("yaml")
		name := strings.Split(tag, ",")[0]
		if name == "-" {
			continue
		}
		if name == "" {
			name = strings.ToLower(field.Name) // yaml.v3 default
		}
		fields[name] = field
	}
	return fields
}

func unknownKeyError(path, key string, t reflect.Type, fields map[string]reflect.StructField) ValidationError {
	fix := "Remove it or fix the spelling."
	if suggestion := closestKey(key, fields); suggestion != "" {
		fix = fmt.Sprintf("Did you mean '%s'?", suggestion)
	}
	return ValidationError{
		Field:   path,
		Message: fmt.Sprintf("Unknown key '%s' (not a %s field)", key, t.Name()),
		Fix:     fix,
	}
}

// closestKey returns the known key nearest to key, or "" if none is close.
func closestKey(key string, fields map[string]reflect.StructField) string {
	best, bestDist := "", -1
	for name := range fields {
		d := levenshtein(key, name)
		if bestDist < 0 || d < bestDist || (d == bestDist && name < best) {
			best, bestDist = name, d
		}
	}
	// Accept up to a third of the key length in edits (at least 2).
	limit := len(key) / 3
	if limit < 2 {
		limit = 2
	}
	if bestDist < 0 || bestDist > limit {
		return ""
	}
	return best
}

func levenshtein(a, b string) int {
	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		curr[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			best := prev[j] + 1 // deletion
			if curr[j-1]+1 < best {
				best = curr[j-1] + 1 // insertion
			}
			if prev[j-1]+cost < best {
				best = prev[j-1] + cost // substitution
			}
			curr[j] = best
		}
		prev, curr = curr, prev
	}
	return prev[len(b)]
}

// ValidateWorkflowKeys reports every unknown key in a workflow: in steps
// (top-level, grouped, deferred and loop sub-steps), in loop configurations
// and in their typed sub-blocks such as quality gates. YAML that does not
// parse yields no errors here; ValidateWorkflowStructure reports it.
func ValidateWorkflowKeys(yamlContent string) []ValidationError {
	var workflow map[string]interface{}
	if err := yaml.Unmarshal([]byte(yamlContent), &workflow); err != nil {
		return nil
	}

	var errs []ValidationError
	for _, name := range sortedKeys(workflow) {
		switch name {
		case "workflow":
			errs = append(errs, checkValueKeys(name, workflow[name], reflect.TypeOf(map[string]*WorkflowNode{}))...)
		case "worktrees":
			errs = append(errs, checkValueKeys(name, workflow[name], reflect.TypeOf(WorktreeConfig{}))...)
		case "budget":
			errs = append(errs, checkValueKeys(name, workflow[name], reflect.TypeOf(BudgetConfig{}))...)
		}
	}
	walkWorkflow(workflow,
		func(path string, stepMap map[string]interface{}) {
			errs = append(errs, checkStepKeys(path, stepMap)...)
		},
		func(path string, loopMap map[string]interface{}) {
			errs = append(errs, checkAgenticLoopKeys(path, loopMap)...)
		})
	return errs
}

// walkWorkflow calls visitStep for every step definition (top-level,
// grouped, deferred, loop and inline-loop sub-steps) and visitLoop for every
// loop configuration (loops entries, the agentic-loop config block and
// inline agentic_loop blocks), with a dotted path for messages.
func walkWorkflow(workflow map[string]interface{}, visitStep, visitLoop func(path string, m map[string]interface{})) {
	var walkStep func(path string, stepMap map[string]interface{})
	walkLoop := func(path string, loopMap map[string]interface{}) {
		visitLoop(path, loopMap)
		forEachLoopStep(loopMap["steps"], func(stepName string, stepMap map[string]interface{}) {
			walkStep(path+".steps."+stepName, stepMap)
		})
	}
	walkStep = func(path string, stepMap map[string]interface{}) {
		visitStep(path, stepMap)
		if loopMap, ok := stepMap["agentic_loop"].(map[string]interface{}); ok {
			walkLoop(path+".agentic_loop", loopMap)
		}
	}

	for _, name := range sortedKeys(workflow) {
		value := workflow[name]
		switch name {
		case "execute_loops", "parallel", "workflow", "worktrees", "budget":
			continue
		case "loops":
			loops, ok := value.(map[string]interface{})
			if !ok {
				continue
			}
			for _, loopName := range sortedKeys(loops) {
				if loopMap, ok := loops[loopName].(map[string]interface{}); ok {
					walkLoop(name+"."+loopName, loopMap)
				}
			}
		case "agentic-loop":
			block, ok := value.(map[string]interface{})
			if !ok {
				continue
			}
			if config, ok := block["config"].(map[string]interface{}); ok {
				visitLoop(name+".config", config)
			}
			forEachLoopStep(block["steps"], func(stepName string, stepMap map[string]interface{}) {
				walkStep(name+".steps."+stepName, stepMap)
			})
		default:
			stepMap, ok := value.(map[string]interface{})
			if !ok {
				continue
			}
			if name == "defer" || name == "steps" || isStepCollection(value) {
				for _, childName := range sortedKeys(stepMap) {
					if childMap, ok := stepMap[childName].(map[string]interface{}); ok {
						walkStep(name+"."+childName, childMap)
					}
				}
				continue
			}
			walkStep(name, stepMap)
		}
	}
}

func sortedKeys(m map[string]interface{}) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
