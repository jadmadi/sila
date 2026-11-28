package goals

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func gitCommitAll(t *testing.T, dir, message string) {
	t.Helper()
	gitTest(t, dir, "add", "-A")
	cmd := exec.Command("git", "-C", dir, "commit", "-q", "-m", message)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.test",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.test")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, out)
	}
}

func archiveFixture(t *testing.T) (root, slug string) {
	t.Helper()
	root = t.TempDir()
	gitTest(t, root, "init", "-q")
	slug = "archive-goal"
	dir := filepath.Join(root, "goals", slug)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"goal.md":  "---\nfiles_to_touch:\n  - internal/example.go\n---\n# Goal: Archive Goal\n\n## Goal Description\nLossless archive fixture.\n",
		"plan.md":  "# Plan\n\n- [x] Phase 1 - Implement it\n",
		"facts.md": "# Facts\n\n## Constraints\nKeep this line.\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	internalDir := filepath.Join(root, "internal")
	if err := os.MkdirAll(internalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(internalDir, "example.go"), []byte("package example\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCommitAll(t, root, "feat: implement archive fixture (goals/"+slug+"/goal.md)")
	if _, err := RecordVerification(root, slug, LevelL2, "verify"); err != nil {
		t.Fatalf("record verification: %v", err)
	}
	gitCommitAll(t, root, "docs(goals): certify "+slug)
	return root, slug
}

func TestParseGoalsLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "GOALS_LOG.md")
	content := "# Goals Log\n\n* one-goal: 2026-01-01 abc1234, 2026-01-02 def5678, 2026-01-03 999aaaa\n  * First archived goal\n* two-goal: 2026-02-01 aaa1111, 2026-02-02 bbb2222, 2026-02-03 ccc3333\n  * Second archived goal\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	entries, err := ParseGoalsLog(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
	if entries[0].Slug != "one-goal" || entries[0].HexOut != "999aaaa" || entries[0].Summary != "First archived goal" {
		t.Fatalf("entry[0] = %+v", entries[0])
	}
	if entries[1].HexVerify != "bbb2222" {
		t.Fatalf("entry[1] = %+v", entries[1])
	}
	if missing, err := ParseGoalsLog(filepath.Join(t.TempDir(), "absent.md")); err != nil || missing != nil {
		t.Fatalf("missing log = %v, %v", missing, err)
	}
}

func TestArchiveGoalsLosslessAndLog(t *testing.T) {
	root, slug := archiveFixture(t)
	planBefore, err := os.ReadFile(filepath.Join(root, "goals", slug, "plan.md"))
	if err != nil {
		t.Fatal(err)
	}
	head := CurrentShortSHA(root)

	entries, err := ArchiveGoals(root, []string{slug}, false)
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	if len(entries) != 1 || entries[0].HexOut != head {
		t.Fatalf("entries = %+v, head = %s", entries, head)
	}
	if _, err := os.Stat(filepath.Join(root, "goals", slug)); !os.IsNotExist(err) {
		t.Fatalf("goal directory still exists: %v", err)
	}
	logData, err := os.ReadFile(filepath.Join(root, "goals", "GOALS_LOG.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logData), slug+":") {
		t.Fatalf("GOALS_LOG missing entry:\n%s", logData)
	}
	recovered := gitTest(t, root, "show", head+":goals/"+slug+"/plan.md")
	if recovered != strings.TrimRight(string(planBefore), "\n") {
		t.Fatalf("recovered plan mismatch:\n%s", recovered)
	}
}

func TestArchiveGoalsDryRunAndNegativeCases(t *testing.T) {
	root, slug := archiveFixture(t)

	// Dry run leaves everything in place and writes no ledger.
	entries, err := ArchiveGoals(root, []string{slug}, true)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("dry entries = %d", len(entries))
	}
	if _, err := os.Stat(filepath.Join(root, "goals", slug)); err != nil {
		t.Fatalf("dry run removed the goal: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "goals", "GOALS_LOG.md")); !os.IsNotExist(err) {
		t.Fatalf("dry run wrote GOALS_LOG.md")
	}

	// Dirty goal directory is refused.
	if err := os.WriteFile(filepath.Join(root, "goals", slug, "scratch.txt"), []byte("dirty"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ArchiveGoals(root, []string{slug}, false); err == nil {
		t.Fatal("dirty goal was archived")
	}
	if _, err := os.Stat(filepath.Join(root, "goals", slug, "scratch.txt")); err != nil {
		t.Fatalf("dirty goal content lost: %v", err)
	}
	if err := os.Remove(filepath.Join(root, "goals", slug, "scratch.txt")); err != nil {
		t.Fatal(err)
	}

	// Pending goal is refused.
	pendingDir := filepath.Join(root, "goals", "pending-goal")
	if err := os.MkdirAll(pendingDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"goal.md", "plan.md", "facts.md"} {
		if err := os.WriteFile(filepath.Join(pendingDir, name), []byte("# x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitCommitAll(t, root, "docs(goals): add pending fixture")
	if _, err := ArchiveGoals(root, []string{"pending-goal"}, false); err == nil {
		t.Fatal("pending goal was archived")
	}
	if _, err := os.Stat(pendingDir); err != nil {
		t.Fatalf("pending goal removed: %v", err)
	}
}

func TestArchivedPrerequisiteSatisfiesDependent(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "goals"), 0o755); err != nil {
		t.Fatal(err)
	}
	log := "* base-goal: 2026-01-01 abc1234, 2026-01-02 def5678, 2026-01-03 999aaaa\n  * Base goal archived\n"
	if err := os.WriteFile(filepath.Join(root, "goals", "GOALS_LOG.md"), []byte(log), 0o644); err != nil {
		t.Fatal(err)
	}
	childDir := filepath.Join(root, "goals", "child-goal")
	if err := os.MkdirAll(childDir, 0o755); err != nil {
		t.Fatal(err)
	}
	goalContent := "---\ndepends_on:\n  - base-goal\n---\n# Goal: Child Goal\n\n## Goal Description\nDepends on archived base.\n"
	if err := os.WriteFile(filepath.Join(childDir, "goal.md"), []byte(goalContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(childDir, "plan.md"), []byte("# Plan\n\n- [ ] Phase 1 - Do it\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(childDir, "facts.md"), []byte("# Facts\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	audit, err := ScanGoals(root)
	if err != nil {
		t.Fatal(err)
	}
	if audit.ArchivedCount != 1 {
		t.Fatalf("ArchivedCount = %d, want 1", audit.ArchivedCount)
	}
	var child *Goal
	for i := range audit.Goals {
		if audit.Goals[i].Slug == "child-goal" {
			child = &audit.Goals[i]
		}
	}
	if child == nil {
		t.Fatal("child-goal missing")
	}
	if child.Blocked {
		t.Fatalf("child goal blocked by archived prerequisite: %+v", child.UnmetDeps)
	}
	if len(child.UnmetDeps) != 0 {
		t.Fatalf("unmet deps = %v", child.UnmetDeps)
	}
}
