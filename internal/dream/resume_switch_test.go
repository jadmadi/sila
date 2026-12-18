package dream

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/store"
)

func initSwitchGitRepo(t *testing.T, branch string) string {
	t.Helper()
	dir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", branch)
	runGit("config", "user.name", "Test")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(dir, "base.txt"), []byte("init\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "base.txt")
	runGit("commit", "-m", "chore: init")
	return dir
}

func runSwitchGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, string(out))
	}
}

func TestResumeSwitch(t *testing.T) {
	t.Setenv("SILA_ACTIVE_GOAL", "")
	dir := initSwitchGitRepo(t, "feat/switch-check")
	st, err := store.Open(filepath.Join(t.TempDir(), "switch.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p, err := st.EnsureProject(dir)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	withAutoHandoffClock(t, func() time.Time { return now })

	// Agent 1 (Claude, session c1) edits c1.go and closes.
	if err := os.WriteFile(filepath.Join(dir, "c1.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const summary = "implement switch check"
	c1First, err := BuildAutoHandoff(st, p.ID, dir, "c1", summary, false)
	if err != nil {
		t.Fatalf("c1 first close: %v", err)
	}
	if !c1First.Written || c1First.Existing || c1First.HandoffID == "" {
		t.Fatalf("expected c1 first close to write handoff, got %+v", c1First)
	}

	// Agent 1 retries close 10s later -> must reuse c1 handoff ID.
	now = now.Add(10 * time.Second)
	c1Retry, err := BuildAutoHandoff(st, p.ID, dir, "c1", summary, false)
	if err != nil {
		t.Fatalf("c1 retry close: %v", err)
	}
	if c1Retry.Written || !c1Retry.Existing || c1Retry.HandoffID != c1First.HandoffID {
		t.Fatalf("expected c1 retry to reuse %s, got %+v", c1First.HandoffID, c1Retry)
	}

	// Agent 2 (Codex, session c2) edits c2.go and closes within 60s at same HEAD
	// with identical summary text (even in the exact same second as c1!).
	now = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	if err := os.WriteFile(filepath.Join(dir, "c2.go"), []byte("package main\n// codex\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c2Close, err := BuildAutoHandoff(st, p.ID, dir, "c2", summary, false)
	if err != nil {
		t.Fatalf("c2 close: %v", err)
	}
	if !c2Close.Written || c2Close.Existing {
		t.Fatalf("expected c2 close to write new handoff, got %+v", c2Close)
	}
	if c2Close.HandoffID == "" || c2Close.HandoffID == c1First.HandoffID {
		t.Fatalf("expected distinct handoff ID for c2, got c1=%s c2=%s", c1First.HandoffID, c2Close.HandoffID)
	}

	// Latest on branch must point to c2 with c2's changed files.
	latest, err := st.LatestHandoffForBranch(p.ID, "feat/switch-check")
	if err != nil || latest == nil {
		t.Fatalf("LatestHandoffForBranch: h=%v err=%v", latest, err)
	}
	if latest.ID != c2Close.HandoffID {
		t.Fatalf("latest branch handoff ID = %s, want c2=%s", latest.ID, c2Close.HandoffID)
	}
	if latest.SessionID != "c2" {
		t.Fatalf("latest branch handoff SessionID = %q, want %q", latest.SessionID, "c2")
	}
	foundC2File := false
	for _, f := range latest.RepoFiles {
		if f == "c2.go" {
			foundC2File = true
			break
		}
	}
	if !foundC2File {
		t.Fatalf("expected c2.go in latest.RepoFiles, got %v", latest.RepoFiles)
	}

	// c1 record must still exist as superseded, never overwritten by c2.
	c1Stored, err := st.GetHandoff(context.Background(), c1First.HandoffID)
	if err != nil || c1Stored == nil {
		t.Fatalf("GetHandoff(c1): h=%v err=%v", c1Stored, err)
	}
	if c1Stored.Status != string(store.HandoffSuperseded) {
		t.Fatalf("c1 status = %q, want superseded", c1Stored.Status)
	}
	if c1Stored.SessionID != "c1" {
		t.Fatalf("c1 stored SessionID = %q, want c1", c1Stored.SessionID)
	}
}

func TestResumeSwitchReject(t *testing.T) {
	t.Setenv("SILA_ACTIVE_GOAL", "")

	t.Run("no_cross_branch_reuse_or_open_item_leak", func(t *testing.T) {
		dir := initSwitchGitRepo(t, "branch-a")
		st, err := store.Open(filepath.Join(t.TempDir(), "branch.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		p, err := st.EnsureProject(dir)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
		withAutoHandoffClock(t, func() time.Time { return now })

		// Seed branch-a with a pending sila-hook handoff carrying an open item.
		if err := st.InsertHandoff(store.Handoff{
			ID:        store.HandoffID(p.ID, "c1\x00branch-a\x00work-a", now.Format(time.RFC3339)),
			ProjectID: p.ID,
			Agent:     "sila-hook",
			Branch:    "branch-a",
			Summary:   "work-a",
			OpenItems: []string{"obsolete branch-a action"},
			CreatedAt: now.Format(time.RFC3339),
			Status:    string(store.HandoffPending),
			SessionID: "c1",
		}); err != nil {
			t.Fatal(err)
		}

		// Switch to branch-b and close with the SAME session ID within 10s.
		runSwitchGit(t, dir, "checkout", "-b", "branch-b")
		now = now.Add(10 * time.Second)
		resB, err := BuildAutoHandoff(st, p.ID, dir, "c1", "work-b", false)
		if err != nil {
			t.Fatalf("branch-b close: %v", err)
		}
		if !resB.Written || resB.Existing {
			t.Fatalf("must not reuse branch-a handoff on branch-b: %+v", resB)
		}
		hB, err := st.LatestHandoffForBranch(p.ID, "branch-b")
		if err != nil || hB == nil {
			t.Fatalf("LatestHandoffForBranch(branch-b): %v %v", hB, err)
		}
		if hB.Branch != "branch-b" || len(hB.OpenItems) != 0 {
			t.Fatalf("unexpected branch-b handoff (branch=%q open=%v)", hB.Branch, hB.OpenItems)
		}
		// branch-a handoff must still be intact.
		hA, err := st.LatestHandoffForBranch(p.ID, "branch-a")
		if err != nil || hA == nil || hA.Branch != "branch-a" || hA.Summary != "work-a" {
			t.Fatalf("branch-a handoff was clobbered: %+v err=%v", hA, err)
		}
	})

	t.Run("unknown_session_never_reuses_or_imports_obsolete_items", func(t *testing.T) {
		dir := initSwitchGitRepo(t, "main")
		st, err := store.Open(filepath.Join(t.TempDir(), "anon.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		p, err := st.EnsureProject(dir)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
		withAutoHandoffClock(t, func() time.Time { return now })

		// Seed a prior pending handoff with an obsolete open item.
		if err := st.InsertHandoff(store.Handoff{
			ID:        "hoff_prior_stale",
			ProjectID: p.ID,
			Agent:     "sila-hook",
			Branch:    "main",
			Summary:   "prior summary",
			OpenItems: []string{"stale action from prior session"},
			CreatedAt: now.Format(time.RFC3339),
			Status:    string(store.HandoffPending),
			SessionID: "sess-old",
		}); err != nil {
			t.Fatal(err)
		}

		firstAnon, err := BuildAutoHandoff(st, p.ID, dir, "", "same summary", false)
		if err != nil {
			t.Fatalf("first anon close: %v", err)
		}
		if !firstAnon.Written || firstAnon.Existing || firstAnon.HandoffID == "hoff_prior_stale" {
			t.Fatalf("unknown session must write new handoff: %+v", firstAnon)
		}
		if firstAnon.OpenItems != 0 {
			t.Fatalf("unknown session must not import obsolete open items: %+v", firstAnon)
		}

		// Second omitted-session call at the exact same timestamp must also not reuse.
		secondAnon, err := BuildAutoHandoff(st, p.ID, dir, "", "same summary", false)
		if err != nil {
			t.Fatalf("second anon close: %v", err)
		}
		if !secondAnon.Written || secondAnon.Existing || secondAnon.HandoffID == firstAnon.HandoffID {
			t.Fatalf("unknown session must never reuse prior unknown-session record: first=%+v second=%+v", firstAnon, secondAnon)
		}
	})

	t.Run("preserve_human_pending_and_existing_claim_ownership", func(t *testing.T) {
		dir := initSwitchGitRepo(t, "main")
		st, err := store.Open(filepath.Join(t.TempDir(), "protect.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		p, err := st.EnsureProject(dir)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
		withAutoHandoffClock(t, func() time.Time { return now })

		// 1. Human pending handoff on same branch must be preserved.
		if err := st.InsertHandoff(store.Handoff{
			ID:        "hoff_human_1",
			ProjectID: p.ID,
			Agent:     "human",
			Branch:    "main",
			Summary:   "human explicit handoff",
			CreatedAt: now.Format(time.RFC3339),
			Status:    string(store.HandoffPending),
		}); err != nil {
			t.Fatal(err)
		}
		res, err := BuildAutoHandoff(st, p.ID, dir, "c2", "auto override attempt", false)
		if err != nil {
			t.Fatalf("auto close with human pending: %v", err)
		}
		if res.Written || !res.Existing || res.HandoffID != "hoff_human_1" {
			t.Fatalf("human pending handoff must be preserved: %+v", res)
		}

		// 2. Claim the human handoff as codex (session c2); unrelated session c3 must preserve claim ownership.
		if _, err := st.ClaimHandoff(context.Background(), "hoff_human_1", "codex", "c2"); err != nil {
			t.Fatalf("ClaimHandoff: %v", err)
		}
		resOther, err := BuildAutoHandoff(st, p.ID, dir, "c3", "unrelated auto close", false)
		if err != nil {
			t.Fatalf("unrelated session close while claimed: %v", err)
		}
		if resOther.Written || !resOther.Existing || resOther.HandoffID != "hoff_human_1" {
			t.Fatalf("claimed handoff must be preserved for unrelated session: %+v", resOther)
		}
		claimed, err := st.GetHandoff(context.Background(), "hoff_human_1")
		if err != nil || claimed.Status != string(store.HandoffClaimed) || claimed.ClaimedBy != "codex" {
			t.Fatalf("claim ownership altered: %+v err=%v", claimed, err)
		}

		// 3. When the claim holder (c2) closes, c2 writes a new handoff while the claimed row stays claimed.
		now = now.Add(30 * time.Second)
		resHolder, err := BuildAutoHandoff(st, p.ID, dir, "c2", "codex finished work", false)
		if err != nil {
			t.Fatalf("claim holder close: %v", err)
		}
		if !resHolder.Written || resHolder.Existing || resHolder.HandoffID == "hoff_human_1" {
			t.Fatalf("claim holder c2 should write next handoff: %+v", resHolder)
		}
		claimedAfter, err := st.GetHandoff(context.Background(), "hoff_human_1")
		if err != nil || claimedAfter.Status != string(store.HandoffClaimed) || claimedAfter.ClaimedBy != "codex" {
			t.Fatalf("claim ownership must survive holder close: %+v err=%v", claimedAfter, err)
		}
	})

	t.Run("dry_run_changes_zero_rows", func(t *testing.T) {
		dir := initSwitchGitRepo(t, "main")
		st, err := store.Open(filepath.Join(t.TempDir(), "dryrun.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		p, err := st.EnsureProject(dir)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
		withAutoHandoffClock(t, func() time.Time { return now })

		before, err := st.HandoffsByProject(p.ID, 50)
		if err != nil {
			t.Fatal(err)
		}
		res, err := BuildAutoHandoff(st, p.ID, dir, "c1", "dry-run summary", true)
		if err != nil {
			t.Fatalf("dry-run close: %v", err)
		}
		if res.Written || res.Existing || res.HandoffID == "" {
			t.Fatalf("unexpected dry-run result: %+v", res)
		}
		after, err := st.HandoffsByProject(p.ID, 50)
		if err != nil {
			t.Fatal(err)
		}
		if len(after) != len(before) {
			t.Fatalf("dry-run changed handoff rows: before=%d after=%d", len(before), len(after))
		}
	})
}
