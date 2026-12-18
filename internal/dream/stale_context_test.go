package dream

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/goals"
	"github.com/jadmadi/sila/internal/store"
)

func initGitTestRepo(t *testing.T, dir, branch string) {
	t.Helper()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", branch)
	runGit("config", "user.name", "Tester")
	runGit("config", "user.email", "tester@example.com")
	runGit("config", "commit.gpgsign", "false")
}

func TestPrimeSuppressesOffBranchStaleHandoffAndShowsFreshWorkspaceHint(t *testing.T) {
	repo := t.TempDir()
	initGitTestRepo(t, repo, "goal/async-await")
	if err := os.WriteFile(filepath.Join(repo, "app.py"), []byte("pass\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "-C", repo, "add", "app.py")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, string(out))
	}
	cmd = exec.Command("git", "-C", repo, "commit", "-m", "init")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, string(out))
	}

	st, err := store.Open(filepath.Join(t.TempDir(), "stale-branch.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	proj, err := st.EnsureProject(repo)
	if err != nil {
		t.Fatal(err)
	}

	// Fresh workspace before any handoff/facts shows an actionable next step.
	freshBrief, err := PrimeContext(st, proj.ID, repo, 5)
	if err != nil {
		t.Fatalf("PrimeContext fresh: %v", err)
	}
	if !strings.Contains(freshBrief.Markdown, "_Fresh workspace_") {
		t.Fatalf("expected fresh workspace next-step hint in Markdown:\n%s", freshBrief.Markdown)
	}

	// Insert a handoff recorded on an older branch with old open items.
	if err := st.InsertHandoff(store.Handoff{
		ProjectID: proj.ID,
		Agent:     "agent",
		Branch:    "goal/promise-runtime",
		Summary:   "Old promise runtime handoff",
		OpenItems: []string{"goals/old-finished/goal.md"},
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
		Status:    "open",
	}); err != nil {
		t.Fatal(err)
	}

	brief, err := PrimeContext(st, proj.ID, repo, 5)
	if err != nil {
		t.Fatalf("PrimeContext off-branch: %v", err)
	}
	if brief.ActiveHandoff != nil {
		t.Fatalf("off-branch handoff must not appear as ActiveHandoff, got %+v", brief.ActiveHandoff)
	}
	if !brief.StaleHandoffIgnored || brief.StaleHandoff == nil {
		t.Fatalf("expected StaleHandoffIgnored=true, got %+v", brief)
	}
	if strings.Contains(brief.Markdown, "goals/old-finished/goal.md") {
		t.Fatalf("stale handoff open items must not be foregrounded in Markdown:\n%s", brief.Markdown)
	}
	if !strings.Contains(brief.Markdown, "sila prime --stale") {
		t.Fatalf("expected --stale hint in Markdown:\n%s", brief.Markdown)
	}

	// SessionStartBrief must also hide stale open items.
	sb, err := BuildSessionStartBrief(st, proj.ID, repo, "sess-1", 4096)
	if err != nil {
		t.Fatalf("BuildSessionStartBrief: %v", err)
	}
	if !sb.HandoffStale || len(sb.OpenItems) != 0 {
		t.Fatalf("expected stale handoff with 0 active OpenItems, got stale=%v open=%v", sb.HandoffStale, sb.OpenItems)
	}
	if strings.Contains(sb.Markdown, "goals/old-finished/goal.md") {
		t.Fatalf("SessionStartBrief must not render stale open items:\n%s", sb.Markdown)
	}
}

func TestStateBlockReadyParityAndStaleCardSuppression(t *testing.T) {
	repo := t.TempDir()
	// Create 1 implemented prereq goal and 1 dependent goal whose prereq is met,
	// plus 1 independent pending goal -> canonical ReadyCount must be 2.
	mkGoal := func(slug, body string) {
		t.Helper()
		dir := filepath.Join(repo, "goals", slug)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "goal.md"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "facts.md"), []byte("# Facts\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "plan.md"), []byte("# Plan\n- [ ] Step\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mkGoal("prereq-done", "# Goal: Prereq\n- **Status**: implemented\n- **Commit**: abc1234\n")
	if err := os.WriteFile(filepath.Join(repo, "goals", "prereq-done", "plan.md"), []byte("# Plan\n- [x] Done\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mkGoal("dep-unblocked", "# Goal: Dep Unblocked\n- **Mode**: Dependent\n- **Depends On**: prereq-done\n")
	mkGoal("indep-ready", "# Goal: Indep Ready\n- **Mode**: Independent\n")

	audit, err := goals.ScanGoalsReadOnly(repo)
	if err != nil {
		t.Fatalf("ScanGoalsReadOnly: %v", err)
	}
	if audit.ReadyCount != 2 {
		t.Fatalf("expected canonical ReadyCount=2 (1 independent + 1 unblocked dependent), got %d", audit.ReadyCount)
	}

	st, err := store.Open(filepath.Join(t.TempDir(), "state-block.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	proj, err := st.EnsureProject(repo)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	if _, err := st.SaveSessionCard(context.Background(), store.SessionCard{
		ProjectID: proj.ID,
		SessionID: "sess-fresh",
		Agent:     "claude",
		CreatedAt: now.Add(-10 * time.Minute),
		Outcome:   "recent work",
	}); err != nil {
		t.Fatal(err)
	}
	block := LoadStateBlock(context.Background(), st, proj.ID, repo, now, 0, StateBlockBudget)
	if !strings.Contains(block, "; 2 ready") {
		t.Fatalf("expected state block ready count to match goals.ReadyCount (2), got:\n%s", block)
	}

	// Expired session card (>24h) must not lead with a stale "- Next:" action.
	staleOut := BuildStateBlock(StateBlockInput{
		ProjectID: proj.ID,
		Now:       now,
		Cards: []store.SessionCard{
			{
				Agent:      "claude",
				CreatedAt:  now.Add(-96 * time.Hour),
				Outcome:    "old work",
				NextAction: store.CardNextAction{Text: "do yesterday's obsolete task"},
			},
		},
	}, StateBlockBudget)
	if strings.Contains(staleOut, "do yesterday's obsolete task") {
		t.Fatalf("expired session card next action must not be foregrounded:\n%s", staleOut)
	}
}

func TestRecallDemotesStaleCaseBelowFreshCurrentBranchMemo(t *testing.T) {
	repo := t.TempDir()
	initGitTestRepo(t, repo, "goal/async-await")
	targetFile := filepath.Join(repo, "py2apk.py")
	if err := os.WriteFile(targetFile, []byte("def old(): pass\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	runGit("add", "py2apk.py")
	runGit("commit", "-m", "initial py2apk")

	st, err := store.Open(filepath.Join(t.TempDir(), "recall-rank.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	proj, err := st.EnsureProject(repo)
	if err != nil {
		t.Fatal(err)
	}

	// Record a case before py2apk.py changes (will become stale after commit).
	staleCase, err := st.InsertCase(proj.ID, "async await Future lowering via legacy state machine; must preserve Future resolution", "agent", repo, []string{"py2apk.py"})
	if err != nil {
		t.Fatal(err)
	}

	// Modify py2apk.py and commit so staleCase becomes stale.
	if err := os.WriteFile(targetFile, []byte("async def lowered(): return Future()\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "py2apk.py")
	runGit("commit", "-m", "update py2apk async await Future")

	// Record a fresh memo at the current HEAD/branch.
	freshMemo, err := st.InsertMemoWithProvenanceAndVisibility(proj.ID, "async await Future uses direct coroutine lowering in py2apk.py", "agent", repo, []string{"py2apk.py"}, "", store.VisibilityProject, store.Provenance{})
	if err != nil {
		t.Fatal(err)
	}

	res, err := RecallSolutions(st, "async await Future", RecallOptions{
		Project:    proj.ID,
		ProjectDir: repo,
		Limit:      10,
		Now:        time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("RecallSolutions: %v", err)
	}
	if len(res.Hits) < 2 {
		t.Fatalf("expected at least 2 hits, got %d", len(res.Hits))
	}
	if res.Hits[0].ID != freshMemo.ID || res.Hits[0].Stale {
		t.Fatalf("expected fresh current-branch memo (%s) to outrank stale case (%s), got first=%+v", freshMemo.ID, staleCase.ID, res.Hits[0])
	}
}
