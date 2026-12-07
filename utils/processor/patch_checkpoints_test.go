package processor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kris-hansen/comanda/utils/models"
)

func TestLoopPatchCheckpoints(t *testing.T) {
	repo := newGitRepo(t)
	commitsBefore := strings.TrimSpace(mustGit(t, repo, "rev-list", "--count", "HEAD"))

	// Edits made before the loop starts must not appear in any patch
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\n// edited before loop\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	fake := newFakeAgenticProvider()
	fake.respond = func(call fakeAgenticCall) (*models.AgenticResult, error) {
		switch callStep(call.Prompt) {
		case "implement":
			return &models.AgenticResult{Text: "implemented"}, os.WriteFile(filepath.Join(repo, "hello.txt"), []byte("hello zavod\n"), 0o644)
		default: // review: read-only, changes nothing
			return &models.AgenticResult{Text: "DONE"}, nil
		}
	}
	p := newLoopTestProcessor(t, fake)
	p.SetSourceRoot(repo)

	loop := &AgenticLoopConfig{
		Name: "patches", Stateful: true, MaxIterations: 2, AllowedPaths: []string{repo},
		Steps: []Step{
			{Name: "implement", Config: StepConfig{Input: "NA", Model: "claude-code", Action: "implement", Output: "STDOUT"}},
			{Name: "review", Config: StepConfig{Input: "STDIN", Model: "claude-code", Action: "review", Output: "STDOUT", ReadOnly: true}},
		},
	}
	if _, err := p.processAgenticLoop("patches", loop, ""); err != nil {
		t.Fatalf("processAgenticLoop() error = %v", err)
	}

	state, err := NewLoopStateManager(p.getLoopStateDir()).LoadState("patches")
	if err != nil {
		t.Fatal(err)
	}
	if state.BaseTree == "" || len(state.Patches) != 1 {
		t.Fatalf("base tree %q, patches %v; want one patch (only implement changed the tree)", state.BaseTree, state.Patches)
	}
	if filepath.Base(state.Patches[0]) != "01-implement.patch" {
		t.Errorf("patch name = %s, want 01-implement.patch", filepath.Base(state.Patches[0]))
	}
	patch, err := os.ReadFile(state.Patches[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(patch), "+hello zavod") {
		t.Errorf("patch lacks the loop's change:\n%s", patch)
	}
	if strings.Contains(string(patch), "edited before loop") || strings.Contains(string(patch), "main.go") {
		t.Errorf("patch contains edits made before the loop:\n%s", patch)
	}

	// The patch is exactly what the work tree has on top of the base tree
	mustGit(t, repo, "apply", "--check", "-R", state.Patches[0])

	if cached := mustGit(t, repo, "diff", "--cached", "--name-only"); cached != "" {
		t.Errorf("index changed: %q", cached)
	}
	if after := strings.TrimSpace(mustGit(t, repo, "rev-list", "--count", "HEAD")); after != commitsBefore {
		t.Errorf("commit count %s -> %s", commitsBefore, after)
	}
}

func TestLoopPatchCheckpointsOutsideGit(t *testing.T) {
	dir := t.TempDir()
	fake := newFakeAgenticProvider()
	fake.respond = func(call fakeAgenticCall) (*models.AgenticResult, error) {
		return &models.AgenticResult{Text: "DONE"}, os.WriteFile(filepath.Join(dir, "x.txt"), nil, 0o644)
	}
	p := newLoopTestProcessor(t, fake)
	p.SetSourceRoot(dir)
	loop := &AgenticLoopConfig{
		Name: "nogit", Stateful: true, MaxIterations: 1, AllowedPaths: []string{dir},
		Steps: []Step{{Name: "implement", Config: StepConfig{Input: "NA", Model: "claude-code", Action: "x", Output: "STDOUT"}}},
	}
	if _, err := p.processAgenticLoop("nogit", loop, ""); err != nil {
		t.Fatalf("processAgenticLoop() error = %v", err)
	}
	state, _ := NewLoopStateManager(p.getLoopStateDir()).LoadState("nogit")
	if state.BaseTree != "" || len(state.Patches) != 0 {
		t.Fatalf("outside git: base %q patches %v; want none", state.BaseTree, state.Patches)
	}
}
