package processor

import (
	"errors"
	"fmt"
	"strings"
)

// ErrReadOnlyViolation reports that a read_only step changed the work tree.
var ErrReadOnlyViolation = errors.New("read-only step changed the working tree")

// readOnlyDeniedTools are added to --disallowedTools for read_only steps.
var readOnlyDeniedTools = []string{"Edit", "Write", "NotebookEdit"}

// readOnlyGuard compares work-tree snapshots taken around a read_only step.
// The tool denials cover file edits; the snapshot also catches changes made
// through Bash.
type readOnlyGuard struct {
	repo   string
	before string
}

// startReadOnlyGuard snapshots the work tree before a read_only step. It
// returns nil (no check) for other steps or outside a git work tree.
func (p *Processor) startReadOnlyGuard(step Step) *readOnlyGuard {
	if !step.Config.ReadOnly {
		return nil
	}
	repo, err := gitRepoRoot(p.workTreeDir())
	if err != nil {
		p.debugf("read_only step %q: %v; relying on tool denials only", step.Name, err)
		return nil
	}
	before, err := snapshotTree(repo)
	if err != nil {
		p.debugf("read_only step %q: snapshot failed: %v; relying on tool denials only", step.Name, err)
		return nil
	}
	return &readOnlyGuard{repo: repo, before: before}
}

// verify fails if the work tree differs from the snapshot taken before.
func (g *readOnlyGuard) verify(stepName string) error {
	if g == nil {
		return nil
	}
	after, err := snapshotTree(g.repo)
	if err != nil {
		return fmt.Errorf("step %q: verify read_only: %w", stepName, err)
	}
	if after == g.before {
		return nil
	}
	changed, _ := runGit(g.repo, nil, "diff", "--name-only", g.before, after)
	return fmt.Errorf("%w: step %q changed %s", ErrReadOnlyViolation, stepName, strings.Join(strings.Split(strings.TrimSpace(changed), "\n"), ", "))
}

// workTreeDir is the directory agentic steps work in.
func (p *Processor) workTreeDir() string {
	if dir := p.getEffectiveWorkDir(); dir != "" {
		return dir
	}
	return "."
}
