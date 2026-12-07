package processor

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kris-hansen/comanda/utils/models"
)

// newGitRepo creates a repository with one commit and returns its path.
func newGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test"},
		{"config", "commit.gpgsign", "false"},
	} {
		mustGit(t, dir, args...)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit(t, dir, "add", "-A")
	mustGit(t, dir, "commit", "-q", "-m", "init")
	return dir
}

func mustGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func TestSnapshotTreeLeavesIndexAlone(t *testing.T) {
	repo := newGitRepo(t)
	if err := os.WriteFile(filepath.Join(repo, "staged.txt"), []byte("staged\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit(t, repo, "add", "staged.txt")
	statusBefore := mustGit(t, repo, "status", "--porcelain")
	cachedBefore := mustGit(t, repo, "diff", "--cached", "--name-only")

	first, err := snapshotTree(repo)
	if err != nil {
		t.Fatalf("snapshotTree() error: %v", err)
	}
	again, _ := snapshotTree(repo)
	if first != again {
		t.Fatalf("unchanged tree gave different snapshots: %s vs %s", first, again)
	}

	if err := os.WriteFile(filepath.Join(repo, "untracked.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	second, _ := snapshotTree(repo)
	if second == first {
		t.Fatal("untracked file not captured by the snapshot")
	}
	diff, err := treeDiff(repo, first, second)
	if err != nil || !strings.Contains(diff, "+new") {
		t.Fatalf("treeDiff() = %q, %v", diff, err)
	}

	if got := mustGit(t, repo, "diff", "--cached", "--name-only"); got != cachedBefore {
		t.Fatalf("user index changed: %q -> %q", cachedBefore, got)
	}
	if got := mustGit(t, repo, "status", "--porcelain"); got != statusBefore+"?? untracked.txt\n" {
		t.Fatalf("status changed unexpectedly:\n%s", got)
	}
}

func readOnlyLoop(dir string) *AgenticLoopConfig {
	return &AgenticLoopConfig{
		Name: "ro", Stateful: true, MaxIterations: 2, AllowedPaths: []string{dir},
		Steps: []Step{{Name: "review", Config: StepConfig{Input: "NA", Model: "claude-code", Action: "review", Output: "STDOUT", ReadOnly: true}}},
	}
}

func TestReadOnlyStepThatChangesTreeStopsLoop(t *testing.T) {
	repo := newGitRepo(t)
	fake := newFakeAgenticProvider()
	fake.respond = func(call fakeAgenticCall) (*models.AgenticResult, error) {
		// e.g. a `sed -i` through Bash, which the tool denials do not cover
		return &models.AgenticResult{Text: "DONE"}, os.WriteFile(filepath.Join(repo, "main.go"), []byte("package changed\n"), 0o644)
	}
	p := newLoopTestProcessor(t, fake)
	p.SetSourceRoot(repo)

	_, err := p.processAgenticLoop("ro", readOnlyLoop(repo), "")
	if !errors.Is(err, ErrReadOnlyViolation) || !strings.Contains(err.Error(), "main.go") {
		t.Fatalf("error = %v, want read-only violation naming main.go", err)
	}
	calls := fake.Calls()
	if len(calls) != 1 {
		t.Fatalf("made %d calls, want 1 (loop stops)", len(calls))
	}
	denied := strings.Join(calls[0].Opts.DisallowedTools, " ")
	for _, want := range []string{"Edit", "Write", "NotebookEdit", "Bash(git push:*)"} {
		if !strings.Contains(denied, want) {
			t.Errorf("read-only call DisallowedTools %v missing %s", calls[0].Opts.DisallowedTools, want)
		}
	}
	state, _ := NewLoopStateManager(p.getLoopStateDir()).LoadState("ro")
	if state == nil || state.Status != LoopStatusFailed {
		t.Fatalf("state = %+v, want failed", state)
	}
}

func TestReadOnlyStepThatOnlyReadsPasses(t *testing.T) {
	repo := newGitRepo(t)
	fake := newFakeAgenticProvider()
	fake.respond = func(call fakeAgenticCall) (*models.AgenticResult, error) {
		return &models.AgenticResult{Text: "DONE"}, nil
	}
	p := newLoopTestProcessor(t, fake)
	p.SetSourceRoot(repo)
	if _, err := p.processAgenticLoop("ro", readOnlyLoop(repo), ""); err != nil {
		t.Fatalf("processAgenticLoop() error = %v", err)
	}
}
