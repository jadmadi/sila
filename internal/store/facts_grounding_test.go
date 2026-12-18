package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestAuditFileGroundingSeparatesActiveAndArchivedRefs(t *testing.T) {
	repo := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", "goal/current-branch")
	runGit("config", "user.name", "Tester")
	runGit("config", "user.email", "tester@example.com")
	runGit("config", "commit.gpgsign", "false")

	if err := os.WriteFile(filepath.Join(repo, "active.py"), []byte("pass\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Simulate an archived goal moved to goals/.archive/urlopen/.
	if err := os.MkdirAll(filepath.Join(repo, "goals", ".archive", "urlopen"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "goals", ".archive", "urlopen", "goal.md"), []byte("# Archived\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", ".")
	runGit("commit", "-m", "init")

	st, err := Open(filepath.Join(t.TempDir(), "grounding.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	proj, err := st.EnsureProject(repo)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Active grounded fact on current branch.
	if _, err := st.InsertMemo(proj.ID, "active.py handles current work", "agent", repo, []string{"active.py"}); err != nil {
		t.Fatal(err)
	}
	// 2. Fact referencing an archived goal path (goals/urlopen/goal.md -> moved to goals/.archive/urlopen/).
	if _, err := st.InsertMemo(proj.ID, "urlopen goal contract", "agent", repo, []string{"goals/urlopen/goal.md"}); err != nil {
		t.Fatal(err)
	}
	// 3. Fact recorded on a different older branch referencing a file not on current branch.
	offBranchFact, err := st.InsertMemo(proj.ID, "old branch module", "agent", repo, []string{"urllib/request.py"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.Exec(`UPDATE facts SET branch = 'goal/old-branch' WHERE id = ?`, offBranchFact.ID); err != nil {
		t.Fatal(err)
	}

	summary := st.AuditFileGrounding(proj.ID, repo)
	if summary == nil {
		t.Fatal("expected non-nil FileGroundingSummary")
	}
	if summary.ActiveFactsWithFiles != 1 || summary.ActiveGroundedFacts != 1 {
		t.Fatalf("expected active 1/1 grounded, got %d/%d (%+v)", summary.ActiveGroundedFacts, summary.ActiveFactsWithFiles, summary)
	}
	if len(summary.ActiveMissingFiles) != 0 {
		t.Fatalf("expected 0 active missing files, got %v", summary.ActiveMissingFiles)
	}
	if summary.ArchivedFactsWithFiles != 2 || len(summary.ArchivedMissingFiles) != 2 {
		t.Fatalf("expected 2 archived facts / 2 archived missing refs, got facts=%d refs=%v", summary.ArchivedFactsWithFiles, summary.ArchivedMissingFiles)
	}
}
