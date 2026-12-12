package processor

import (
	"strings"
	"testing"
)

func TestCheckForbiddenCommand(t *testing.T) {
	forbidden := []string{
		"git commit -m wip",
		"git push origin main",
		"make lint && git push",
		"git -C ../repo push",
		"git -c user.name=x commit -m y",
		"git --no-pager reset --hard",
		"git checkout -- file.go",
		"git switch main",
		"git stash",
		"git rebase -i HEAD~2",
		"git merge feature",
		"gh pr create",
		"jq . | gh api repos",
		"glab mr create",
		"(cd x; gh release list)",
	}
	for _, command := range forbidden {
		if err := CheckForbiddenCommand(command); err == nil {
			t.Errorf("CheckForbiddenCommand(%q) = nil, want error", command)
		}
	}

	allowed := []string{
		"make lint test",
		"git status",
		"git diff --stat",
		"git log --grep commit",
		"git show HEAD:checkout.go",
		"grep -qx 'hello zavod' hello.txt",
		"go test ./... -run TestCommit",
		"ghostscript -v",
		"echo legit",
	}
	for _, command := range allowed {
		if err := CheckForbiddenCommand(command); err != nil {
			t.Errorf("CheckForbiddenCommand(%q) = %v, want nil", command, err)
		}
	}
}

func TestAgenticOptionsAlwaysDenyGitHistory(t *testing.T) {
	p := &Processor{}
	opts := p.agenticOptions(&AgenticLoopConfig{DisallowedTools: []string{"WebFetch"}}, nil)
	joined := strings.Join(opts.DisallowedTools, " ")
	for _, want := range []string{"WebFetch", "Bash(git push:*)", "Bash(git commit:*)", "Bash(gh:*)"} {
		if !strings.Contains(joined, want) {
			t.Errorf("DisallowedTools %v missing %q", opts.DisallowedTools, want)
		}
	}
}

func TestQualityGateRefusesForbiddenCommand(t *testing.T) {
	_, err := RunQualityGates([]QualityGateConfig{{Name: "ship", Command: "make test && git push", OnFail: "skip"}}, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "git push") {
		t.Fatalf("RunQualityGates() error = %v, want refusal of git push", err)
	}
}

func TestToolExecutorRefusesForbiddenCommandInPipeline(t *testing.T) {
	executor := NewToolExecutor(&ToolConfig{Allowlist: []string{"echo"}, Timeout: 5}, false, nil)
	if _, _, err := executor.Execute("echo hi | gh issue create", ""); err == nil || !strings.Contains(err.Error(), "gh") {
		t.Fatalf("Execute() error = %v, want refusal of gh", err)
	}
}

func TestValidateWorkflowCommands(t *testing.T) {
	workflow := `
publish:
  input: "tool: git push origin HEAD"
  model: NA
  action: NA
  output: STDOUT

loops:
  build:
    quality_gates:
      - name: tests
        command: make test
        on_fail: repair
        repair_command: git stash
    steps:
      work:
        input: NA
        model: claude-code
        action: "x"
        output: "STDOUT|gh pr comment 1 -F -"
`
	errs := ValidateWorkflowCommands(workflow)
	joined := strings.Join(keyErrorStrings(errs), "\n")
	for _, want := range []string{
		"Step 'publish': input",
		"Step 'loops.build.quality_gates[0]': repair_command",
		"Step 'loops.build.steps.work': output",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in:\n%s", want, joined)
		}
	}
	if len(errs) != 3 {
		t.Errorf("got %d errors, want 3:\n%s", len(errs), joined)
	}
	if result := ValidateWorkflowStructure(workflow); result.Valid {
		t.Error("ValidateWorkflowStructure() should reject forbidden commands")
	}
}
