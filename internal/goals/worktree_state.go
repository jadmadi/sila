package goals

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const sharedStateGitTimeout = 3 * time.Second

// ResolveSharedSilaStateDir returns the repository-wide Sila runtime state
// directory shared across linked git worktrees (<git-common-dir>/sila). Outside
// git repositories it falls back to <rootDir>/.sila.
func ResolveSharedSilaStateDir(rootDir string) string {
	resolved := resolveGoalsRootDir(rootDir)
	ctx, cancel := context.WithTimeout(context.Background(), sharedStateGitTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", "-C", resolved, "rev-parse", "--git-common-dir")
	if out, err := cmd.Output(); err == nil {
		if cd := strings.TrimSpace(string(out)); cd != "" {
			if !filepath.IsAbs(cd) {
				cd = filepath.Join(resolved, cd)
			}
			cd = filepath.Clean(cd)
			if eval, eErr := filepath.EvalSymlinks(cd); eErr == nil {
				cd = eval
			}
			return filepath.Join(cd, "sila")
		}
	}
	return filepath.Join(resolved, ".sila")
}

// ClaimsDir returns the shared directory mirroring active goal claims across
// linked git worktrees.
func ClaimsDir(rootDir string) string {
	return filepath.Join(ResolveSharedSilaStateDir(rootDir), "claims")
}

// SharedClaimPath returns the shared claim mirror path for slug.
func SharedClaimPath(rootDir, slug string) string {
	return filepath.Join(ClaimsDir(rootDir), filepath.Clean(slug)+".json")
}

// SaveSharedClaim atomically persists an active GoalClaim mirror under
// <git-common-dir>/sila/claims/<slug>.json so other worktrees observe the claim.
func SaveSharedClaim(rootDir, slug string, claim *GoalClaim) error {
	cleanSlug := filepath.Clean(strings.TrimSpace(slug))
	if claim == nil || cleanSlug == "" || cleanSlug == "." {
		return fmt.Errorf("invalid shared claim: missing goal slug")
	}
	ensureEphemeralDirGitignore(ClaimsDir(rootDir))
	data, err := json.MarshalIndent(claim, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal shared claim: %w", err)
	}
	return AtomicWriteFile(SharedClaimPath(rootDir, cleanSlug), data, 0644)
}

// LoadEffectiveClaim loads the active claim for slug from the worktree-local
// goals/<slug>/claim.json first, falling back to the shared common-dir mirror.
// Stale shared mirrors for goals with verified commit closure are pruned unless
// another linked worktree actively holds an unclosed local claim.
func LoadEffectiveClaim(rootDir, slug string) (*GoalClaim, error) {
	return loadEffectiveClaim(rootDir, slug, false)
}

// LoadEffectiveClaimReadOnly loads the active claim for slug without mutating or
// deleting shared claim mirrors on disk.
func LoadEffectiveClaimReadOnly(rootDir, slug string) (*GoalClaim, error) {
	return loadEffectiveClaim(rootDir, slug, true)
}

func loadEffectiveClaim(rootDir, slug string, readOnly bool) (*GoalClaim, error) {
	return loadEffectiveClaimWithClaimsDir(rootDir, slug, "", readOnly)
}

func loadEffectiveClaimWithClaimsDir(rootDir, slug, claimsDir string, readOnly bool) (*GoalClaim, error) {
	cleanSlug := filepath.Clean(strings.TrimSpace(slug))
	if cleanSlug == "" || cleanSlug == "." {
		return nil, nil
	}
	cleanRoot := rootDir
	if claimsDir == "" {
		cleanRoot = resolveGoalsRootDir(rootDir)
	}

	localPath := filepath.Join(cleanRoot, "goals", cleanSlug, "claim.json")
	if fileExists(localPath) {
		return readClaim(localPath)
	}

	var sharedPath string
	if claimsDir != "" {
		sharedPath = filepath.Join(claimsDir, cleanSlug+".json")
	} else {
		sharedPath = SharedClaimPath(cleanRoot, cleanSlug)
	}
	if fileExists(sharedPath) {
		claim, err := readClaim(sharedPath)
		if err != nil {
			if !readOnly && HasEffectiveCommitClosureReadOnly(cleanRoot, cleanSlug) {
				_ = os.Remove(sharedPath)
				return nil, nil
			}
			return nil, err
		}
		if claim != nil && (claim.GoalSlug == "" || claim.GoalSlug == "claims") {
			claim.GoalSlug = cleanSlug
		}
		if HasEffectiveCommitClosureReadOnly(cleanRoot, cleanSlug) {
			if isActiveForeignWorktreeClaim(cleanRoot, cleanSlug, claim) {
				return claim, nil
			}
			if !readOnly {
				_ = os.Remove(sharedPath)
			}
			return nil, nil
		}
		return claim, nil
	}

	return nil, nil
}

func isActiveForeignWorktreeClaim(cleanRoot, cleanSlug string, claim *GoalClaim) bool {
	if claim == nil || strings.TrimSpace(claim.WorktreePath) == "" {
		return false
	}
	wt := resolveGoalsRootDir(claim.WorktreePath)
	if SameWorktreePath(wt, cleanRoot) {
		return false
	}
	if !fileExists(filepath.Join(wt, "goals", cleanSlug, "claim.json")) {
		return false
	}
	return !HasEffectiveCommitClosureReadOnly(wt, cleanSlug)
}

// RemoveSharedClaim deletes the shared claim mirror for slug if present.
func RemoveSharedClaim(rootDir, slug string) {
	cleanSlug := filepath.Clean(strings.TrimSpace(slug))
	if cleanSlug == "" || cleanSlug == "." {
		return
	}
	_ = os.Remove(SharedClaimPath(rootDir, cleanSlug))
}

// SameWorktreePath reports whether paths a and b refer to the same worktree
// checkout root after goals-root resolution, absolutization, and symlink
// evaluation.
func SameWorktreePath(a, b string) bool {
	aNorm := canonicalWorktreePath(a)
	bNorm := canonicalWorktreePath(b)
	return aNorm != "" && bNorm != "" && aNorm == bNorm
}

func canonicalWorktreePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	resolved := ResolveGoalsRootDir(p)
	abs, err := filepath.Abs(resolved)
	if err != nil {
		abs = filepath.Clean(resolved)
	}
	if eval, err := filepath.EvalSymlinks(abs); err == nil {
		abs = eval
	}
	return filepath.ToSlash(filepath.Clean(abs))
}
