package goals

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func runGitTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func setupGitRepoWithWorktrees(t *testing.T, goalsSpec map[string][]string) (mainRepo, wtA, wtB string) {
	t.Helper()
	base := t.TempDir()
	mainRepo = filepath.Join(base, "main-repo")
	if err := os.MkdirAll(mainRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, mainRepo, "init", "-b", "main")

	for slug, files := range goalsSpec {
		gDir := filepath.Join(mainRepo, "goals", slug)
		if err := os.MkdirAll(gDir, 0o755); err != nil {
			t.Fatal(err)
		}
		var sb strings.Builder
		sb.WriteString("# Goal: " + slug + "\n\n## Files to Touch\n")
		for _, f := range files {
			sb.WriteString("- " + f + "\n")
			absF := filepath.Join(mainRepo, f)
			if err := os.MkdirAll(filepath.Dir(absF), 0o755); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(absF); os.IsNotExist(err) {
				if err := os.WriteFile(absF, []byte("package dummy\n// "+f+"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := os.WriteFile(filepath.Join(gDir, "goal.md"), []byte(sb.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(gDir, "plan.md"), []byte("# Plan\n- [ ] Do task\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	runGitTest(t, mainRepo, "add", "-A")
	runGitTest(t, mainRepo, "commit", "-m", "chore: seed repo")

	wtA = filepath.Join(base, "wt-a")
	wtB = filepath.Join(base, "wt-b")
	runGitTest(t, mainRepo, "worktree", "add", "--detach", wtA, "HEAD")
	runGitTest(t, mainRepo, "worktree", "add", "--detach", wtB, "HEAD")
	return mainRepo, wtA, wtB
}

func TestWorktreeSharedChartersAndClaimsBlockCrossWorktreeCollision(t *testing.T) {
	mainRepo, wtA, wtB := setupGitRepoWithWorktrees(t, map[string][]string{
		"goal-a":       {"internal/foo/a.go"},
		"goal-collide": {"internal/foo/a.go"},
		"goal-b":       {"internal/bar/b.go"},
	})

	stateMain := ResolveSharedSilaStateDir(mainRepo)
	stateA := ResolveSharedSilaStateDir(wtA)
	stateB := ResolveSharedSilaStateDir(wtB)
	if stateMain != stateA || stateA != stateB {
		t.Fatalf("shared state dirs diverged: main=%q wtA=%q wtB=%q", stateMain, stateA, stateB)
	}
	if !strings.HasSuffix(filepath.ToSlash(stateA), "/.git/sila") {
		t.Fatalf("expected shared state under <common-git-dir>/sila, got %q", stateA)
	}

	// Worktree A claims goal-a.
	claimA, charterA, err := ClaimGoalWithCharter(wtA, "goal-a", "agent-a", "working in wt-a", "sess-a", false, ClaimOptions{})
	if err != nil {
		t.Fatalf("wtA ClaimGoalWithCharter(goal-a) failed: %v", err)
	}
	if !SameWorktreePath(charterA.WorktreePath, wtA) || SameWorktreePath(charterA.WorktreePath, wtB) {
		t.Fatalf("charterA.WorktreePath = %q, want match for wtA=%q only", charterA.WorktreePath, wtA)
	}
	if !SameWorktreePath(claimA.WorktreePath, wtA) {
		t.Fatalf("claimA.WorktreePath = %q, want match for wtA=%q", claimA.WorktreePath, wtA)
	}
	if !fileExists(SharedClaimPath(wtB, "goal-a")) {
		t.Fatalf("expected shared claim mirror at %s", SharedClaimPath(wtB, "goal-a"))
	}

	// Worktree B immediately sees goal-a claim via LoadEffectiveClaim, LoadGoalClaim, ScanGoals, and session lookups.
	effClaim, err := LoadEffectiveClaim(wtB, "goal-a")
	if err != nil || effClaim == nil || effClaim.Agent != "agent-a" {
		t.Fatalf("wtB LoadEffectiveClaim(goal-a) = (%+v, %v), want agent-a", effClaim, err)
	}
	if loaded, err := LoadGoalClaim(wtB, "goal-a"); err != nil || loaded == nil || loaded.Agent != "agent-a" {
		t.Fatalf("wtB LoadGoalClaim(goal-a) = (%+v, %v), want agent-a", loaded, err)
	}
	if bound := SessionBoundGoal(wtB, "sess-a"); bound != "goal-a" {
		t.Fatalf("wtB SessionBoundGoal(sess-a) = %q, want goal-a", bound)
	}
	if active := ResolveSessionActiveGoal(wtB, "sess-a"); active != "goal-a" {
		t.Fatalf("wtB ResolveSessionActiveGoal(sess-a) = %q, want goal-a", active)
	}
	auditB, err := ScanGoals(wtB)
	if err != nil {
		t.Fatalf("ScanGoals(wtB): %v", err)
	}
	sawClaimed := false
	for _, g := range auditB.Goals {
		if g.Slug == "goal-a" && g.Claim != nil && g.Claim.Agent == "agent-a" {
			sawClaimed = true
		}
	}
	if !sawClaimed {
		t.Fatalf("ScanGoals(wtB) did not surface shared claim for goal-a")
	}

	// Negative (i): Worktree B cannot claim the same goal-a.
	if _, _, err := ClaimGoalWithCharter(wtB, "goal-a", "agent-b", "duplicate", "sess-b", false, ClaimOptions{}); err == nil {
		t.Fatalf("expected wtB duplicate claim of goal-a to fail closed")
	} else if !strings.Contains(err.Error(), "already claimed") {
		t.Fatalf("expected 'already claimed' error, got: %v", err)
	}
	if fileExists(filepath.Join(wtB, "goals", "goal-a", "claim.json")) {
		t.Fatalf("rejected duplicate claim created local claim.json in wtB")
	}

	// Negative (ii): Worktree B cannot claim goal-collide (overlapping internal/foo/a.go).
	if _, _, err := ClaimGoalWithCharter(wtB, "goal-collide", "agent-b", "overlap", "sess-b", false, ClaimOptions{}); err == nil {
		t.Fatalf("expected wtB overlapping claim of goal-collide to fail closed")
	} else if !strings.Contains(err.Error(), "collision") && !strings.Contains(err.Error(), "conflict") {
		t.Fatalf("expected collision/conflict error, got: %v", err)
	}
	if fileExists(CharterPath(wtB, "goal-collide")) {
		t.Fatalf("rejected overlapping claim left charter behind for goal-collide")
	}
	if fileExists(SharedClaimPath(wtB, "goal-collide")) {
		t.Fatalf("rejected overlapping claim left shared claim mirror behind for goal-collide")
	}

	// Positive (iii): Worktree B can claim disjoint goal-b.
	_, charterB, err := ClaimGoalWithCharter(wtB, "goal-b", "agent-b", "disjoint", "sess-b", false, ClaimOptions{})
	if err != nil {
		t.Fatalf("wtB ClaimGoalWithCharter(goal-b) failed: %v", err)
	}
	if !SameWorktreePath(charterB.WorktreePath, wtB) {
		t.Fatalf("charterB.WorktreePath = %q, want wtB=%q", charterB.WorktreePath, wtB)
	}

	// Release from wtA cleans up shared claim + charter for goal-a while leaving goal-b intact.
	if err := ReleaseGoal(wtA, "goal-a"); err != nil {
		t.Fatalf("ReleaseGoal(wtA, goal-a): %v", err)
	}
	if cl, err := LoadEffectiveClaim(wtB, "goal-a"); err != nil || cl != nil {
		t.Fatalf("expected nil claim for goal-a after release, got (%+v, %v)", cl, err)
	}
	if cl, err := LoadEffectiveClaim(wtA, "goal-b"); err != nil || cl == nil || cl.Agent != "agent-b" {
		t.Fatalf("expected goal-b claim to remain active, got (%+v, %v)", cl, err)
	}
}

func TestWorktreeSharedFlockMutualExclusion(t *testing.T) {
	if !flockSupported {
		t.Skip("platform does not support POSIX flock")
	}

	_, wtA, wtB := setupGitRepoWithWorktrees(t, map[string][]string{
		"goal-lock": {"internal/foo/lock.go"},
	})

	t.Run("AcquireCharterLock serializes across worktrees", func(t *testing.T) {
		unlockA, _, err := AcquireCharterLock(wtA, "goal-lock", time.Second)
		if err != nil {
			t.Fatalf("wtA AcquireCharterLock: %v", err)
		}

		// While wtA holds the shared charter flock, wtB must time out.
		if unlockB, _, err := AcquireCharterLock(wtB, "goal-lock", 120*time.Millisecond); err == nil {
			unlockB()
			unlockA()
			t.Fatalf("expected wtB AcquireCharterLock to block/time out while wtA holds lock")
		}

		unlockA()

		// Once wtA releases, wtB acquires cleanly.
		unlockB, _, err := AcquireCharterLock(wtB, "goal-lock", time.Second)
		if err != nil {
			t.Fatalf("wtB AcquireCharterLock after release failed: %v", err)
		}
		unlockB()
	})

	t.Run("acquireGoalLockWithTimeout serializes across worktrees", func(t *testing.T) {
		goalDirA := filepath.Join(wtA, "goals", "goal-lock")
		goalDirB := filepath.Join(wtB, "goals", "goal-lock")

		unlockA, err := acquireGoalLockWithTimeout(goalDirA, time.Second)
		if err != nil {
			t.Fatalf("wtA acquireGoalLockWithTimeout: %v", err)
		}

		if unlockB, err := acquireGoalLockWithTimeout(goalDirB, 120*time.Millisecond); err == nil {
			unlockB()
			unlockA()
			t.Fatalf("expected wtB acquireGoalLockWithTimeout to time out while wtA holds shared claim flock")
		}

		unlockA()

		// Concurrent critical-section mutual exclusion across wtA and wtB.
		var wg sync.WaitGroup
		var inCritical atomic.Int32
		var overlapDetected atomic.Bool
		start := make(chan struct{})

		for i := 0; i < 6; i++ {
			wg.Add(1)
			targetDir := goalDirA
			if i%2 == 1 {
				targetDir = goalDirB
			}
			go func(dir string) {
				defer wg.Done()
				<-start
				u, lErr := acquireGoalLockWithTimeout(dir, 5*time.Second)
				if lErr != nil {
					t.Errorf("concurrent lock failed in %s: %v", dir, lErr)
					return
				}
				if inCritical.Add(1) > 1 {
					overlapDetected.Store(true)
				}
				time.Sleep(15 * time.Millisecond)
				inCritical.Add(-1)
				u()
			}(targetDir)
		}
		close(start)
		wg.Wait()

		if overlapDetected.Load() {
			t.Fatalf("detected overlapping critical sections across linked worktrees")
		}
	})
}
