package goals

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/jadmadi/sila/internal/config"
	"github.com/jadmadi/sila/internal/store"
	"github.com/jadmadi/sila/internal/workspace"
)

// ConfiguredGoalsRoot returns an explicitly configured goals root directory
// from SILA_GOALS_ROOT (when allowEnv is true) or `<repo>/.sila/config.json`
// (`goals_root`), or "" when none is configured.
func ConfiguredGoalsRoot(dir string, allowEnv bool) string {
	if allowEnv {
		if envRoot := strings.TrimSpace(os.Getenv("SILA_GOALS_ROOT")); envRoot != "" {
			if abs, ok := resolveExistingGoalsRootCandidate(dir, envRoot); ok {
				return abs
			}
		}
	}
	if cfgPath := config.FindProjectConfig(dir); cfgPath != "" {
		if cfgRoot := readGoalsRootFromConfig(cfgPath); cfgRoot != "" {
			baseDir := filepath.Dir(filepath.Dir(cfgPath))
			if abs, ok := resolveExistingGoalsRootCandidate(baseDir, cfgRoot); ok {
				return abs
			}
		}
	}
	return ""
}

func readGoalsRootFromConfig(cfgPath string) string {
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return ""
	}
	var raw struct {
		GoalsRoot string `json:"goals_root"`
	}
	if json.Unmarshal(data, &raw) != nil {
		return ""
	}
	return strings.TrimSpace(raw.GoalsRoot)
}

func resolveExistingGoalsRootCandidate(baseDir, candidate string) (string, bool) {
	p := strings.TrimSpace(candidate)
	if p == "" {
		return "", false
	}
	if !filepath.IsAbs(p) && baseDir != "" {
		p = filepath.Join(baseDir, p)
	}
	p = filepath.Clean(p)
	// Allow pointing directly at ".../goals" or at the enclosing checkout root.
	if filepath.Base(p) == "goals" {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			parent := filepath.Dir(p)
			if abs, aErr := filepath.Abs(parent); aErr == nil {
				return abs, true
			}
			return parent, true
		}
	}
	fi, err := os.Stat(p)
	if err != nil || !fi.IsDir() {
		return "", false
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = p
	}
	return ResolveGoalsRootDir(abs), true
}

// CanonicalGoalsRoot resolves a directory (including a linked Git worktree or
// nested subdirectory) to the repository's canonical primary-checkout root for
// goal reads. Non-worktree and non-Git paths resolve via ResolveGoalsRootDir.
func CanonicalGoalsRoot(dir string) string {
	return canonicalGoalsRootWithEnv(dir, false)
}

func canonicalGoalsRootWithEnv(dir string, allowEnv bool) string {
	if strings.TrimSpace(dir) == "" {
		if cwd, err := os.Getwd(); err == nil && cwd != "" {
			dir = cwd
		} else {
			dir = "."
		}
	}
	abs, err := filepath.Abs(filepath.Clean(dir))
	if err != nil {
		abs = filepath.Clean(dir)
	}
	if cfg := ConfiguredGoalsRoot(abs, allowEnv); cfg != "" {
		return cfg
	}

	wtRoot := workspace.CanonicalRoot(abs)
	mainRoot, ok := workspace.MainWorktreeRoot(abs)
	if !ok && isLinkedWorktreePointer(wtRoot) {
		mainRoot, ok = primaryWorktreeFromGit(wtRoot)
	}
	if ok && mainRoot != "" && !SameWorktreePath(mainRoot, wtRoot) {
		if cfg := ConfiguredGoalsRoot(mainRoot, false); cfg != "" {
			return cfg
		}
		if rel, relErr := filepath.Rel(wtRoot, abs); relErr == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			sub := filepath.Join(mainRoot, rel)
			if fi, sErr := os.Stat(sub); sErr == nil && fi.IsDir() {
				return ResolveGoalsRootDir(sub)
			}
		}
		return ResolveGoalsRootDir(mainRoot)
	}

	return ResolveGoalsRootDir(abs)
}

func isLinkedWorktreePointer(repoRoot string) bool {
	if repoRoot == "" {
		return false
	}
	fi, err := os.Stat(filepath.Join(repoRoot, ".git"))
	return err == nil && fi.Mode().IsRegular()
}

func primaryWorktreeFromGit(dir string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "worktree", "list", "--porcelain").Output()
	if err != nil {
		return "", false
	}
	var curPath string
	var curBare bool
	flush := func() (string, bool) {
		if curPath != "" && !curBare {
			if fi, sErr := os.Stat(curPath); sErr == nil && fi.IsDir() {
				return filepath.Clean(curPath), true
			}
		}
		return "", false
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			if p, ok := flush(); ok {
				return p, true
			}
			curPath = ""
			curBare = false
			continue
		}
		if after, ok := strings.CutPrefix(line, "worktree "); ok {
			curPath = strings.TrimSpace(after)
		} else if line == "bare" {
			curBare = true
		}
	}
	return flush()
}

// ResolveReadProjectDir resolves a project target for read-only goal surfaces
// (`list_goals`, `sila goals --json`, `sila dashboard`), mapping linked Git
// worktrees back to the repository's primary checkout (or configured root).
func ResolveReadProjectDir(st *store.Store, target string) (string, error) {
	implicitTarget := strings.TrimSpace(target) == "" || strings.TrimSpace(target) == "."
	if implicitTarget {
		cwd, _ := os.Getwd()
		if cfg := ConfiguredGoalsRoot(cwd, true); cfg != "" {
			return cfg, nil
		}
	}
	dir, err := ResolveProjectDir(st, target)
	if err != nil {
		return "", err
	}
	return canonicalGoalsRootWithEnv(dir, implicitTarget), nil
}
