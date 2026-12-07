package processor

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Working-tree snapshots let comanda see what a step changed without
// committing anything: the whole tree (tracked and untracked files, minus
// ignored ones) is written as a git tree object through a private copy of the
// index. The user's index, HEAD, branches and history are never touched; the
// only side effect is unreferenced objects in .git/objects, which git gc
// removes.

// errNotGitRepo means the directory is not inside a git work tree.
var errNotGitRepo = errors.New("not inside a git work tree")

// gitRepoRoot returns the top-level directory of the work tree containing dir.
func gitRepoRoot(dir string) (string, error) {
	out, err := runGit(dir, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", errNotGitRepo
	}
	return strings.TrimSpace(out), nil
}

// snapshotTree writes the current work tree of repo as a git tree object and
// returns its id.
func snapshotTree(repo string) (string, error) {
	indexPath, err := runGit(repo, nil, "rev-parse", "--git-path", "index")
	if err != nil {
		return "", fmt.Errorf("locate git index: %w", err)
	}
	indexPath = strings.TrimSpace(indexPath)
	if !filepath.IsAbs(indexPath) {
		indexPath = filepath.Join(repo, indexPath)
	}

	tmp, err := os.MkdirTemp("", "comanda-snapshot-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)

	// Starting from a copy of the real index reuses its stat cache, so only
	// changed files are hashed.
	tmpIndex := filepath.Join(tmp, "index")
	if err := copyFileIfExists(indexPath, tmpIndex); err != nil {
		return "", fmt.Errorf("copy git index: %w", err)
	}
	env := []string{"GIT_INDEX_FILE=" + tmpIndex}
	if _, err := runGit(repo, env, "add", "-A"); err != nil {
		return "", fmt.Errorf("snapshot work tree: %w", err)
	}
	tree, err := runGit(repo, env, "write-tree")
	if err != nil {
		return "", fmt.Errorf("write snapshot tree: %w", err)
	}
	return strings.TrimSpace(tree), nil
}

// treeDiff returns a binary-safe patch from tree a to tree b.
func treeDiff(repo, a, b string) (string, error) {
	return runGit(repo, nil, "diff", "--binary", "--no-color", "--no-ext-diff", a, b)
}

// runGit runs git in dir with extra environment variables.
func runGit(dir string, env []string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return stdout.String(), fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// copyFileIfExists copies src to dst; a missing src is not an error.
func copyFileIfExists(src, dst string) error {
	in, err := os.Open(src)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
