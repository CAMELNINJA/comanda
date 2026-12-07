package processor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kris-hansen/comanda/utils/config"
	"github.com/kris-hansen/comanda/utils/models"
)

// installFakeClaude puts a `claude` on PATH that records its arguments, one
// per line, and prints a result envelope.
func installFakeClaude(t *testing.T) (argsFile string) {
	t.Helper()
	bin := t.TempDir()
	argsFile = filepath.Join(bin, "args")
	script := "#!/bin/sh\ncat >/dev/null\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > '" + argsFile + "'\n" +
		`echo '{"type":"result","subtype":"success","is_error":false,"result":"DONE","session_id":"s1","total_cost_usd":0.001}'` + "\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return argsFile
}

func TestReadOnlyAgentStepClaudeArgs(t *testing.T) {
	argsFile := installFakeClaude(t)
	claude := models.NewClaudeCodeProvider()
	original := models.DetectProvider
	models.DetectProvider = func(modelName string) models.Provider {
		if strings.HasPrefix(modelName, "claude-code") {
			return claude
		}
		return original(modelName)
	}
	t.Cleanup(func() { models.DetectProvider = original })
	t.Setenv("HOME", t.TempDir())

	repo := newGitRepo(t)
	p := NewProcessor(&DSLConfig{}, createTestEnvConfig(), &config.ServerConfig{}, false, "")
	p.SetSourceRoot(repo)
	loop := &AgenticLoopConfig{
		Name: "agent-args", MaxIterations: 1, AllowedPaths: []string{repo},
		Steps: []Step{{Name: "review", Config: StepConfig{
			Input: "NA", Action: "review the change", Output: "STDOUT", ReadOnly: true, Agent: "reviewer",
		}}},
	}
	if _, err := p.processAgenticLoop("agent-args", loop, ""); err != nil {
		t.Fatalf("processAgenticLoop() error = %v", err)
	}

	data, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("fake claude was not run: %v", err)
	}
	args := strings.Split(strings.TrimSpace(string(data)), "\n")
	joined := "\n" + strings.Join(args, "\n") + "\n"
	for _, want := range []string{"--agent\nreviewer\n", "\nEdit\n", "\nWrite\n", "\nBash(git push:*)\n", "\nBash(git commit:*)\n", "--permission-mode\nacceptEdits\n"} {
		if !strings.Contains(joined, want) {
			t.Errorf("claude args missing %q:\n%s", strings.TrimSpace(want), strings.Join(args, " "))
		}
	}
	for _, unwanted := range []string{"--model", "--dangerously-skip-permissions"} {
		for _, arg := range args {
			if arg == unwanted {
				t.Errorf("claude args must not contain %s: %v", unwanted, args)
			}
		}
	}
}

func TestValidateWorkflowAgents(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".claude", "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude", "agents", "reviewer.md"), []byte("---\nname: reviewer\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	valid := ValidateWorkflowStructure(`
loops:
  build:
    quality_gates:
      - name: tests
        command: make test
        on_fail: fix
        fix: {prompt: "Fix it.", agent: reviewer}
    steps:
      review:
        input: NA
        agent: reviewer
        read_only: true
        action: review
        output: STDOUT
`)
	if !valid.Valid {
		t.Fatalf("expected valid (agent step needs no model), got:\n%s", valid.ErrorSummary())
	}

	invalid := ValidateWorkflowStructure(`
loops:
  build:
    quality_gates:
      - name: tests
        command: make test
        on_fail: fix
        fix: {prompt: "Fix it.", agent: fixer}
    steps:
      review:
        input: NA
        agent: revewer
        action: review
        output: STDOUT
`)
	summary := invalid.ErrorSummary()
	for _, want := range []string{`agent "revewer" not found`, `agent "fixer" not found`} {
		if !strings.Contains(summary, want) {
			t.Errorf("missing %q in:\n%s", want, summary)
		}
	}
}
