package mcp

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/jadmadi/sila/internal/goals"
	"github.com/jadmadi/sila/internal/store"
)

func runGitMCPTest(t *testing.T, dir string, args ...string) {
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

func TestListGoalsReportsSameCanonicalCountsAcrossWorktrees(t *testing.T) {
	base := t.TempDir()
	mainRepo := filepath.Join(base, "repo")
	if err := os.MkdirAll(mainRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	runGitMCPTest(t, mainRepo, "init", "-b", "main")
	for _, slug := range []string{"alpha", "beta"} {
		gDir := filepath.Join(mainRepo, "goals", slug)
		if err := os.MkdirAll(gDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(gDir, "goal.md"), []byte("# Goal: "+slug+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(gDir, "plan.md"), []byte("# Plan\n- [ ] Task 1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGitMCPTest(t, mainRepo, "add", "-A")
	runGitMCPTest(t, mainRepo, "commit", "-m", "chore: seed canonical goals")

	wtA := filepath.Join(base, "wt-a")
	wtB := filepath.Join(base, "wt-b")
	runGitMCPTest(t, mainRepo, "worktree", "add", "--detach", wtA, "HEAD")
	runGitMCPTest(t, mainRepo, "worktree", "add", "--detach", wtB, "HEAD")

	// Diverge wtA's local goals/ directory (unmerged branch goal) and delete
	// beta locally in wtB to simulate stale worktree checkouts.
	if err := os.MkdirAll(filepath.Join(wtA, "goals", "unmerged-local"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtA, "goals", "unmerged-local", "goal.md"), []byte("# Goal: unmerged-local\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(wtB, "goals", "beta")); err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(filepath.Join(base, "sila.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	resA, rpcErr := executeMCPCall(t, st, "list_goals", map[string]any{"project": wtA})
	if rpcErr != nil {
		t.Fatalf("list_goals(wtA) error: %+v", rpcErr)
	}
	resB, rpcErr := executeMCPCall(t, st, "list_goals", map[string]any{"project": wtB})
	if rpcErr != nil {
		t.Fatalf("list_goals(wtB) error: %+v", rpcErr)
	}

	bytesA, _ := json.Marshal(resA)
	bytesB, _ := json.Marshal(resB)
	var listA, listB []goals.Goal
	if err := json.Unmarshal(bytesA, &listA); err != nil {
		t.Fatalf("unmarshal listA: %v", err)
	}
	if err := json.Unmarshal(bytesB, &listB); err != nil {
		t.Fatalf("unmarshal listB: %v", err)
	}
	if len(listA) != 2 || len(listB) != 2 {
		t.Fatalf("worktree list_goals counts diverged: wtA=%d wtB=%d, want 2", len(listA), len(listB))
	}
	if listA[0].Slug != listB[0].Slug || listA[1].Slug != listB[1].Slug {
		t.Fatalf("worktree list_goals slugs diverged: wtA=%+v wtB=%+v", listA, listB)
	}
}
