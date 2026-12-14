package goals

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func runGitCanonicalTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, string(out))
	}
}

func TestCanonicalGoalsRootUnifiesLinkedWorktrees(t *testing.T) {
	mainRepo, wtA, wtB := setupGitRepoWithWorktrees(t, map[string][]string{
		"goal-one": {"internal/a/one.go"},
		"goal-two": {"internal/b/two.go"},
	})

	// Simulate worktree A drafting an extra unmerged goal locally so its
	// branch's goals/ directory diverges from worktree B and main.
	extraGoalDir := filepath.Join(wtA, "goals", "goal-forked-in-wta")
	if err := os.MkdirAll(extraGoalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extraGoalDir, "goal.md"), []byte("# Goal: goal-forked-in-wta\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	rootA, err := ResolveReadProjectDir(nil, wtA)
	if err != nil {
		t.Fatalf("ResolveReadProjectDir(wtA): %v", err)
	}
	rootB, err := ResolveReadProjectDir(nil, wtB)
	if err != nil {
		t.Fatalf("ResolveReadProjectDir(wtB): %v", err)
	}
	if !SameWorktreePath(rootA, mainRepo) || !SameWorktreePath(rootB, mainRepo) {
		t.Fatalf("canonical roots diverged: main=%q rootA=%q rootB=%q", mainRepo, rootA, rootB)
	}

	auditA, err := ScanGoals(rootA)
	if err != nil {
		t.Fatalf("ScanGoals(rootA): %v", err)
	}
	auditB, err := ScanGoals(rootB)
	if err != nil {
		t.Fatalf("ScanGoals(rootB): %v", err)
	}
	if auditA.Total != 2 || auditB.Total != 2 {
		t.Fatalf("worktree counts diverged: auditA.Total=%d auditB.Total=%d, want 2", auditA.Total, auditB.Total)
	}
	wantGoalsRoot := filepath.Join(auditA.ProjectDir, "goals")
	if auditA.GoalsRoot != wantGoalsRoot || auditB.GoalsRoot != wantGoalsRoot {
		t.Fatalf("GoalsRoot = (%q, %q), want %q", auditA.GoalsRoot, auditB.GoalsRoot, wantGoalsRoot)
	}

	// File-based writes in wtA still resolve to wtA via ResolveProjectDir.
	writeDirA, err := ResolveProjectDir(nil, wtA)
	if err != nil {
		t.Fatalf("ResolveProjectDir(wtA): %v", err)
	}
	if !SameWorktreePath(writeDirA, wtA) {
		t.Fatalf("write root collapsed worktree: got %q, want %q", writeDirA, wtA)
	}
}

func TestConfiguredGoalsRootOverridesEnvAndProjectConfig(t *testing.T) {
	mainRepo, wtA, _ := setupGitRepoWithWorktrees(t, map[string][]string{
		"goal-main": {"pkg/x.go"},
	})

	overrideRepo := filepath.Join(t.TempDir(), "custom-root")
	if err := os.MkdirAll(filepath.Join(overrideRepo, "goals", "goal-custom"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(overrideRepo, "goals", "goal-custom", "goal.md"), []byte("# Goal: goal-custom\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Project config (.sila/config.json) on mainRepo redirects worktree reads.
	cfgDir := filepath.Join(mainRepo, ".sila")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfgJSON := `{"goals_root": "` + filepath.ToSlash(overrideRepo) + `"}`
	if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), []byte(cfgJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	got := CanonicalGoalsRoot(wtA)
	if !SameWorktreePath(got, overrideRepo) {
		t.Fatalf("project config goals_root = %q, want %q", got, overrideRepo)
	}

	// 2. SILA_GOALS_ROOT overrides implicit-target reads.
	envRepo := filepath.Join(t.TempDir(), "env-root")
	if err := os.MkdirAll(filepath.Join(envRepo, "goals"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SILA_GOALS_ROOT", filepath.Join(envRepo, "goals"))
	resolvedEnv, err := ResolveReadProjectDir(nil, "")
	if err != nil {
		t.Fatalf("ResolveReadProjectDir with SILA_GOALS_ROOT: %v", err)
	}
	if !SameWorktreePath(resolvedEnv, envRepo) {
		t.Fatalf("SILA_GOALS_ROOT resolved = %q, want %q", resolvedEnv, envRepo)
	}

	// 3. Checkout whose directory basename is literally "goals" is not stripped to parent.
	checkoutNamedGoals := filepath.Join(t.TempDir(), "workspace", "goals")
	if err := os.MkdirAll(filepath.Join(checkoutNamedGoals, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(checkoutNamedGoals, "goals", "g-1"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SILA_GOALS_ROOT", checkoutNamedGoals)
	resolvedNamed, err := ResolveReadProjectDir(nil, "")
	if err != nil {
		t.Fatalf("ResolveReadProjectDir for checkout named goals: %v", err)
	}
	if !SameWorktreePath(resolvedNamed, checkoutNamedGoals) {
		t.Fatalf("checkout named goals stripped to parent: got %q, want %q", resolvedNamed, checkoutNamedGoals)
	}
}

func TestCanonicalGoalsRootPreservesSubmodulesAndSeparateGitDirWorktrees(t *testing.T) {
	base := t.TempDir()

	// 1. Absorbed Git submodule (.git pointer to ../.git/modules/sub) must stay on submodule checkout.
	superRepo := filepath.Join(base, "super")
	subRepo := filepath.Join(superRepo, "sub")
	if err := os.MkdirAll(filepath.Join(superRepo, ".git", "modules", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(superRepo, "goals", "super-goal"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(superRepo, "goals", "super-goal", "goal.md"), []byte("# Goal: super-goal\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(subRepo, "goals", "sub-goal"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subRepo, "goals", "sub-goal", "goal.md"), []byte("# Goal: sub-goal\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subRepo, ".git"), []byte("gitdir: ../.git/modules/sub\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gotSub := CanonicalGoalsRoot(subRepo)
	if !SameWorktreePath(gotSub, subRepo) {
		t.Fatalf("submodule collapsed to superproject: got %q, want %q", gotSub, subRepo)
	}

	// 2. External --separate-git-dir checkout + linked worktree resolves to primary checkout, not metadata parent.
	metaDir := filepath.Join(base, "external-meta", "repo.git")
	primaryCheckout := filepath.Join(base, "checkouts", "primary")
	if err := os.MkdirAll(filepath.Dir(metaDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(primaryCheckout, 0o755); err != nil {
		t.Fatal(err)
	}
	runGitCanonicalTest(t, primaryCheckout, "init", "--separate-git-dir", metaDir, "-b", "main")
	if err := os.MkdirAll(filepath.Join(primaryCheckout, "goals", "sep-goal"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(primaryCheckout, "goals", "sep-goal", "goal.md"), []byte("# Goal: sep-goal\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitCanonicalTest(t, primaryCheckout, "add", "-A")
	runGitCanonicalTest(t, primaryCheckout, "commit", "-m", "chore: seed separate-git-dir repo")

	linkedWT := filepath.Join(base, "checkouts", "wt-linked")
	runGitCanonicalTest(t, primaryCheckout, "worktree", "add", "--detach", linkedWT, "HEAD")

	// Without core.worktree in external metadata, neither external-meta nor repo.git
	// is a valid checkout; CanonicalGoalsRoot safely retains linkedWT.
	gotUnmapped := CanonicalGoalsRoot(linkedWT)
	if !SameWorktreePath(gotUnmapped, linkedWT) {
		t.Fatalf("unmapped separate-git-dir worktree resolved to %q, want retained checkout %q", gotUnmapped, linkedWT)
	}

	// When core.worktree points back to primaryCheckout, primaryWorktreeFromGit resolves it cleanly.
	runGitCanonicalTest(t, primaryCheckout, "config", "core.worktree", primaryCheckout)
	gotLinked := CanonicalGoalsRoot(linkedWT)
	if !SameWorktreePath(gotLinked, primaryCheckout) {
		t.Fatalf("separate-git-dir worktree with core.worktree resolved to %q, want primary checkout %q", gotLinked, primaryCheckout)
	}
}

func TestScanGoalsReadOnlyDoesNotPruneSharedClaims(t *testing.T) {
	mainRepo, wtA, _ := setupGitRepoWithWorktrees(t, map[string][]string{
		"closed-goal": {"pkg/closed.go"},
	})
	// Close the goal on mainRepo via conventional commit attribution.
	if err := os.MkdirAll(filepath.Join(mainRepo, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mainRepo, "pkg", "closed.go"), []byte("package pkg\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mainRepo, "goals", "closed-goal", "plan.md"), []byte("# Plan\n- [x] Done\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitCanonicalTest(t, mainRepo, "add", "-A")
	runGitCanonicalTest(t, mainRepo, "commit", "-m", "feat: close goal (goals/closed-goal/goal.md)")

	// Seed a shared claim file and ensure ScanGoalsReadOnly never deletes it from disk.
	if err := SaveSharedClaim(wtA, "closed-goal", &GoalClaim{
		GoalSlug:  "closed-goal",
		ClaimedBy: "tester",
	}); err != nil {
		t.Fatalf("SaveSharedClaim: %v", err)
	}
	sharedPath := SharedClaimPath(mainRepo, "closed-goal")
	if _, err := ScanGoalsReadOnly(mainRepo); err != nil {
		t.Fatalf("ScanGoalsReadOnly: %v", err)
	}
	if !fileExists(sharedPath) {
		t.Fatalf("ScanGoalsReadOnly deleted shared claim file %s", sharedPath)
	}
}
