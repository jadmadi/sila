package goals

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runGitForPolicyTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func initGitRepoForPolicyTest(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	runGitForPolicyTest(t, root, "init", "-b", "main")
	if err := os.MkdirAll(filepath.Join(root, "goals"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("# demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitForPolicyTest(t, root, "add", "README.md")
	runGitForPolicyTest(t, root, "commit", "-m", "chore: init")
	return root
}

func TestGoalsIndexPolicyDefaultBranchSkipsFeatureBranch(t *testing.T) {
	root := initGitRepoForPolicyTest(t)
	if err := os.MkdirAll(filepath.Join(root, ".sila"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".sila", "config.json"), []byte(`{"goals_index_mode":"default-branch"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	resMain := &AuditResult{
		Project:      "demo",
		ProjectDir:   root,
		Total:        1,
		PendingCount: 1,
		ReadyCount:   1,
		Goals: []Goal{
			{Slug: "alpha", Title: "Alpha", Status: "pending", Independent: true},
		},
	}
	if err := SyncReadmeWithOpts(root, resMain, SyncReadmeOptions{}); err != nil {
		t.Fatalf("SyncReadmeWithOpts on main: %v", err)
	}
	readmePath := filepath.Join(root, "goals", "README.md")
	beforeBytes, err := os.ReadFile(readmePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(beforeBytes), "alpha") {
		t.Fatalf("expected alpha in goals/README.md on main")
	}

	// Switch to feature branch and add another goal to audit result.
	runGitForPolicyTest(t, root, "checkout", "-b", "feat/parallel-pr")
	resFeature := &AuditResult{
		Project:      "demo",
		ProjectDir:   root,
		Total:        2,
		PendingCount: 2,
		ReadyCount:   2,
		Goals: []Goal{
			{Slug: "alpha", Title: "Alpha", Status: "pending", Independent: true},
			{Slug: "beta", Title: "Beta", Status: "pending", Independent: true},
		},
	}

	if err := SyncReadmeWithOpts(root, resFeature, SyncReadmeOptions{}); err != nil {
		t.Fatalf("SyncReadmeWithOpts on feature branch: %v", err)
	}
	afterBytes, err := os.ReadFile(readmePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(afterBytes) != string(beforeBytes) {
		t.Fatalf("expected goals/README.md to remain untouched on feature branch under default-branch policy")
	}
	if err := CheckReadmeSync(root, resFeature); err != nil {
		t.Fatalf("expected CheckReadmeSync to pass when policy skips feature branch, got: %v", err)
	}

	// Force overrides the policy when explicitly requested.
	if err := SyncReadmeWithOpts(root, resFeature, SyncReadmeOptions{Force: true}); err != nil {
		t.Fatalf("SyncReadmeWithOpts with Force: %v", err)
	}
	forcedBytes, err := os.ReadFile(readmePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(forcedBytes), "beta") {
		t.Fatalf("expected --force sync to include beta in goals/README.md")
	}
}

func TestCertifyNoSyncLeavesReadmeUntouched(t *testing.T) {
	prev := markdownEvidenceVerifier
	SetMarkdownEvidenceVerifier(func(_, _, _ string, _ []byte) error { return nil })
	t.Cleanup(func() { SetMarkdownEvidenceVerifier(prev) })

	root := t.TempDir()
	slug := "no-sync-goal"
	goalDir := filepath.Join(root, "goals", slug)
	if err := os.MkdirAll(goalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	readmePath := filepath.Join(root, "goals", "README.md")
	sentinel := "# Custom Sentinel README\n"
	if err := os.WriteFile(readmePath, []byte(sentinel), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte("# Goal: No Sync\n\n## Files to Touch\n- a.go\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	evPath := filepath.Join(goalDir, "evidence.md")
	if err := os.WriteFile(evPath, []byte("# Evidence\n\nVerdict: PASS\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := CertifyGoalWithOptions(root, slug, evPath, "reviewer", "ok", CertifyOptions{
		NoMemory: true,
		NoSync:   true,
		Reason:   "unit test",
	}); err != nil {
		t.Fatalf("CertifyGoalWithOptions: %v", err)
	}

	got, err := os.ReadFile(readmePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != sentinel {
		t.Fatalf("goals/README.md was mutated despite NoSync=true:\ngot:  %q\nwant: %q", string(got), sentinel)
	}
}

func TestSyncReadmeResolveClearsConflictMarkersAndStages(t *testing.T) {
	root := initGitRepoForPolicyTest(t)
	readmePath := filepath.Join(root, "goals", "README.md")
	conflicted := "<<<<<<< HEAD\n# Goals Status & Pragmatic Execution Roadmap\nold\n=======\n# Goals Status & Pragmatic Execution Roadmap\nnew\n>>>>>>> feat/other\n"
	if err := os.WriteFile(readmePath, []byte(conflicted), 0o644); err != nil {
		t.Fatal(err)
	}

	res := &AuditResult{
		Project:      "demo",
		ProjectDir:   root,
		Total:        1,
		PendingCount: 1,
		ReadyCount:   1,
		Goals: []Goal{
			{Slug: "clean-goal", Title: "Clean Goal", Status: "pending", Independent: true},
		},
	}
	if err := SyncReadmeWithOpts(root, res, SyncReadmeOptions{Resolve: true, Stage: true}); err != nil {
		t.Fatalf("SyncReadmeWithOpts(Resolve+Stage): %v", err)
	}

	gotBytes, err := os.ReadFile(readmePath)
	if err != nil {
		t.Fatal(err)
	}
	got := string(gotBytes)
	if hasConflictMarkers(got) {
		t.Fatalf("goals/README.md still contains conflict markers:\n%s", got)
	}
	if !strings.Contains(got, "clean-goal") {
		t.Fatalf("expected regenerated goals/README.md to contain clean-goal:\n%s", got)
	}

	staged := runGitForPolicyTest(t, root, "diff", "--cached", "--name-only")
	if !strings.Contains(staged, "goals/README.md") {
		t.Fatalf("expected goals/README.md to be staged after --resolve, got staged=%q", staged)
	}
}

func TestHasConflictMarkersPreservesMarkdownSetextPreamble(t *testing.T) {
	setext := "Project Notes\n=======\nSome notes.\n"
	if hasConflictMarkers(setext) {
		t.Fatalf("valid Markdown Setext underline must not be treated as a Git conflict marker")
	}
	conflict := "<<<<<<< HEAD\nold\n=======\nnew\n>>>>>>> feat/other\n"
	if !hasConflictMarkers(conflict) {
		t.Fatalf("expected real Git conflict block to be detected")
	}
}
