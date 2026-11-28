package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/jadmadi/sila/internal/goals"
)

const gateGitDirTimeout = 3 * time.Second

// gateGitDirInDir returns the worktree-local git directory for cwd (resolved via
// `git rev-parse --absolute-git-dir` so linked worktrees where `.git` is a
// regular pointer file write logs inside `<git-dir>` instead of failing).
func gateGitDirInDir(cwd string) string {
	dir := strings.TrimSpace(cwd)
	if dir == "" {
		dir = "."
	}
	ctx, cancel := context.WithTimeout(context.Background(), gateGitDirTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--absolute-git-dir")
	if out, err := cmd.Output(); err == nil {
		if gd := strings.TrimSpace(string(out)); gd != "" {
			return filepath.Clean(gd)
		}
	}

	dotGit := filepath.Join(dir, ".git")
	if fi, err := os.Stat(dotGit); err == nil && fi.IsDir() {
		return dotGit
	}
	return os.TempDir()
}

// saveGateJustLogInDir writes a failing just recipe log into the worktree-local
// git directory (0600) so linked worktrees with a regular `.git` file succeed.
func saveGateJustLogInDir(cwd, name string, out []byte) string {
	dir := gateGitDirInDir(cwd)
	path := filepath.Join(dir, "sila-"+strings.ReplaceAll(name, "/", "-")+".log")
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = os.WriteFile(path, out, 0o600)
	return path
}

// chartersForWorktree returns active charters owned by cwd (or legacy charters
// with an empty WorktreePath).
func chartersForWorktree(cwd string, charters []*goals.GoalCharter) []*goals.GoalCharter {
	var scoped []*goals.GoalCharter
	for _, c := range charters {
		if c == nil {
			continue
		}
		if c.WorktreePath == "" || goals.SameWorktreePath(c.WorktreePath, cwd) {
			scoped = append(scoped, c)
		}
	}
	return scoped
}
