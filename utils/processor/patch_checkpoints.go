package processor

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

// Patch checkpoints record what a loop changed without committing: at loop
// start the work tree is snapshotted (base_tree); after every step that
// changes the tree, NN-<step>.patch with the diff from base_tree to the
// current tree is written to the loop's state directory. Edits made before
// the loop started are part of base_tree and so never appear in a patch.

var unsafePatchNameChars = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// startPatchCheckpoints records the loop's base tree, unless a resumed loop
// already has one. Outside a git work tree checkpoints are disabled.
func (p *Processor) startPatchCheckpoints(loopCtx *LoopContext, loopName string) {
	repo, err := gitRepoRoot(p.workTreeDir())
	if err != nil {
		p.debugf("Patch checkpoints disabled for loop %q: %v", loopName, err)
		return
	}
	loopCtx.patchRepo = repo
	loopCtx.patchDir = filepath.Join(p.getLoopStateDir(), loopName)
	if loopCtx.BaseTree != "" {
		return
	}
	tree, err := snapshotTree(repo)
	if err != nil {
		p.debugf("Patch checkpoints disabled for loop %q: %v", loopName, err)
		loopCtx.patchRepo = ""
		return
	}
	loopCtx.BaseTree = tree
	loopCtx.LastTree = tree
}

// checkpointPatch writes a patch if the work tree changed since the last
// checkpoint. Failures are logged, not fatal: checkpoints are a record, not
// a gate.
func (p *Processor) checkpointPatch(loopCtx *LoopContext, stepName string) {
	if loopCtx.patchRepo == "" || loopCtx.BaseTree == "" {
		return
	}
	tree, err := snapshotTree(loopCtx.patchRepo)
	if err != nil {
		p.debugf("Patch checkpoint after %q skipped: %v", stepName, err)
		return
	}
	if tree == loopCtx.LastTree {
		return
	}
	patch, err := treeDiff(loopCtx.patchRepo, loopCtx.BaseTree, tree)
	if err != nil {
		p.debugf("Patch checkpoint after %q skipped: %v", stepName, err)
		return
	}
	if err := os.MkdirAll(loopCtx.patchDir, 0o755); err != nil {
		p.debugf("Patch checkpoint after %q skipped: %v", stepName, err)
		return
	}
	name := fmt.Sprintf("%02d-%s.patch", len(loopCtx.Patches)+1, unsafePatchNameChars.ReplaceAllString(stepName, "_"))
	path := filepath.Join(loopCtx.patchDir, name)
	if err := os.WriteFile(path, []byte(patch), 0o644); err != nil {
		p.debugf("Patch checkpoint after %q skipped: %v", stepName, err)
		return
	}
	loopCtx.LastTree = tree
	loopCtx.Patches = append(loopCtx.Patches, path)
	if p.streamLog != nil {
		p.streamLog.Log("📝 Saved %s (changes since loop start)", path)
	}
}
