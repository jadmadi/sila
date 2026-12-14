package goals

import (
	"os"
	"path/filepath"
	"testing"
)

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
}
