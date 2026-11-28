package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func initFreshnessGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	git("init", "-b", "main")
	git("config", "user.name", "Tester")
	git("config", "user.email", "tester@example.com")
	if err := os.WriteFile(filepath.Join(dir, "app.go"), []byte("package app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "other.go"), []byte("package app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "app.go", "other.go")
	git("commit", "-m", "init")
	return dir
}

func TestFreshnessRecordsHeadAndTTLPersistence(t *testing.T) {
	repo := initFreshnessGitRepo(t)
	dbPath := filepath.Join(t.TempDir(), "freshness.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	proj, err := st.EnsureProject(repo)
	if err != nil {
		t.Fatal(err)
	}

	head1, branch1 := DetectGitHeadBranch(repo)
	if head1 == "" || branch1 != "main" {
		t.Fatalf("DetectGitHeadBranch = (%q, %q), want non-empty sha and main", head1, branch1)
	}

	fact, err := st.InsertMemoWithProvenanceAndVisibility(proj.ID, "keep app.go pure", "agent", repo, []string{"app.go"}, "", VisibilityProject, Provenance{
		TTLSeconds: 3600,
	})
	if err != nil {
		t.Fatal(err)
	}
	if fact.HeadSHA != head1 || fact.Branch != "main" || fact.TTLSeconds != 3600 {
		t.Fatalf("inserted fact freshness = (%q, %q, %d), want (%q, main, 3600)", fact.HeadSHA, fact.Branch, fact.TTLSeconds, head1)
	}

	loaded, err := st.FactByID(fact.ID)
	if err != nil || loaded == nil {
		t.Fatalf("FactByID = (%v, %v)", loaded, err)
	}
	if loaded.HeadSHA != head1 || loaded.Branch != "main" || loaded.TTLSeconds != 3600 {
		t.Fatalf("loaded fact freshness = (%q, %q, %d)", loaded.HeadSHA, loaded.Branch, loaded.TTLSeconds)
	}

	// Same commit within TTL is fresh.
	now := time.Now().UTC()
	if stale, reason := CheckFactFreshness(*loaded, repo, head1, now, 0); stale {
		t.Fatalf("expected fresh fact, got stale: %s", reason)
	}

	// Past explicit 1h TTL is stale.
	if stale, reason := CheckFactFreshness(*loaded, repo, head1, now.Add(2*time.Hour), 0); !stale || !strings.Contains(reason, "expired") {
		t.Fatalf("expected TTL expiry, got (%v, %q)", stale, reason)
	}
	if got := ClassifyFact(*loaded, now.Add(2*time.Hour), 0); got != VerificationStale {
		t.Fatalf("ClassifyFact past TTLSeconds = %q, want stale", got)
	}

	// Unrelated commit keeps app.go fact fresh; commit touching app.go marks it stale.
	if err := os.WriteFile(filepath.Join(repo, "other.go"), []byte("package app\n// v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = exec.Command("git", "-C", repo, "add", "other.go").Run()
	_ = exec.Command("git", "-C", repo, "commit", "-m", "touch other").Run()
	head2, _ := DetectGitHeadBranch(repo)
	if stale, reason := CheckFactFreshness(*loaded, repo, head2, now, 0); stale {
		t.Fatalf("unrelated commit should not mark app.go stale, got: %s", reason)
	}

	if err := os.WriteFile(filepath.Join(repo, "app.go"), []byte("package app\n// v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = exec.Command("git", "-C", repo, "add", "app.go").Run()
	_ = exec.Command("git", "-C", repo, "commit", "-m", "touch app").Run()
	head3, _ := DetectGitHeadBranch(repo)
	if stale, reason := CheckFactFreshness(*loaded, repo, head3, now, 0); !stale || !strings.Contains(reason, "app.go") {
		t.Fatalf("expected app.go drift stale, got (%v, %q)", stale, reason)
	}
}

func TestHandoffFreshnessHeadAnd24hTTL(t *testing.T) {
	repo := initFreshnessGitRepo(t)
	dbPath := filepath.Join(t.TempDir(), "handoff_freshness.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	proj, err := st.EnsureProject(repo)
	if err != nil {
		t.Fatal(err)
	}
	head1, _ := DetectGitHeadBranch(repo)

	created := time.Now().UTC().Add(-2 * time.Hour)
	h := Handoff{
		ProjectID: proj.ID,
		Agent:     "agent",
		Summary:   "Observability is off",
		CreatedAt: created.Format(time.RFC3339),
		Status:    string(HandoffPending),
	}
	if err := st.InsertHandoff(h); err != nil {
		t.Fatal(err)
	}
	got, err := st.LatestHandoff(proj.ID)
	if err != nil || got == nil {
		t.Fatalf("LatestHandoff = (%v, %v)", got, err)
	}
	if got.HeadSHA != head1 || got.TTLSeconds != int64(DefaultHandoffTTL.Seconds()) {
		t.Fatalf("handoff freshness = (%q, %d), want (%q, 86400)", got.HeadSHA, got.TTLSeconds, head1)
	}

	// Same HEAD and 2h old (< 24h) -> fresh.
	if stale, reason := CheckHandoffFreshness(got, repo, head1, time.Now().UTC()); stale {
		t.Fatalf("expected fresh handoff, got stale: %s", reason)
	}

	// Older than 24h -> expired.
	if stale, reason := CheckHandoffFreshness(got, repo, head1, created.Add(25*time.Hour)); !stale || !strings.Contains(reason, "expired") {
		t.Fatalf("expected 24h TTL expiry, got (%v, %q)", stale, reason)
	}

	// New commit -> behind HEAD.
	if err := os.WriteFile(filepath.Join(repo, "app.go"), []byte("package app\n// deployed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = exec.Command("git", "-C", repo, "add", "app.go").Run()
	_ = exec.Command("git", "-C", repo, "commit", "-m", "enable observability").Run()
	head2, _ := DetectGitHeadBranch(repo)
	if stale, reason := CheckHandoffFreshness(got, repo, head2, time.Now().UTC()); !stale || !strings.Contains(reason, "behind HEAD") {
		t.Fatalf("expected behind HEAD stale, got (%v, %q)", stale, reason)
	}

	// SaveHandoffChecked preserves head_sha and ttl_seconds on update.
	rev0 := HandoffRevision(*got)
	got.Summary = "Updated handoff summary"
	got.HeadSHA = head2
	got.TTLSeconds = 3600
	if _, conflict, err := st.SaveHandoffChecked(t.Context(), *got, rev0); err != nil || conflict {
		t.Fatalf("SaveHandoffChecked = (conflict=%v, err=%v)", conflict, err)
	}
	reloaded, err := st.GetHandoff(t.Context(), got.ID)
	if err != nil || reloaded == nil {
		t.Fatalf("GetHandoff = (%v, %v)", reloaded, err)
	}
	if reloaded.HeadSHA != head2 || reloaded.TTLSeconds != 3600 {
		t.Fatalf("SaveHandoffChecked lost head_sha/ttl_seconds: (%q, %d), want (%q, 3600)", reloaded.HeadSHA, reloaded.TTLSeconds, head2)
	}

	// gitChangedBetween rejects non-hex option-injection strings cleanly.
	injTarget := filepath.Join(t.TempDir(), "pwned")
	if changed := gitChangedBetween(repo, "--output="+injTarget, head2, []string{"app.go"}); len(changed) != 0 {
		t.Fatalf("expected option-like SHA to be rejected, got %v", changed)
	}
	if _, statErr := os.Stat(injTarget); statErr == nil {
		t.Fatalf("git option injection wrote file %s", injTarget)
	}
}

func gitRunFreshness(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func TestHandoffFreshness_SameSessionReceiptAndGoalClosureRemainFresh(t *testing.T) {
	t.Run("same_session_commit_receipt", func(t *testing.T) {
		repo := initFreshnessGitRepo(t)
		dbPath := filepath.Join(t.TempDir(), "same_session.db")
		st, err := Open(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()

		proj, err := st.EnsureProject(repo)
		if err != nil {
			t.Fatal(err)
		}
		head0, _ := DetectGitHeadBranch(repo)
		now := time.Now().UTC()
		h := &Handoff{
			ID:         "ho_same_sess",
			ProjectID:  proj.ID,
			Agent:      "impl-worker",
			SessionID:  "sess-42",
			HeadSHA:    head0,
			CreatedAt:  now.Add(-5 * time.Minute).Format(time.RFC3339),
			TTLSeconds: int64(DefaultHandoffTTL.Seconds()),
			Status:     string(HandoffPending),
		}

		// Commit 1 recorded by the same session in commit_receipts.
		if err := os.WriteFile(filepath.Join(repo, "app.go"), []byte("package app\n// stage 1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitRunFreshness(t, repo, "add", "app.go")
		gitRunFreshness(t, repo, "commit", "-m", "feat: advance in same session")
		head1, _ := DetectGitHeadBranch(repo)

		if err := st.SaveCommitReceipt(CommitReceipt{
			CommitSHA: head1,
			ProjectID: proj.ID,
			SessionID: "sess-42",
			Agent:     "impl-worker",
			Source:    "test",
		}); err != nil {
			t.Fatal(err)
		}

		if stale, reason := CheckHandoffFreshnessWithStore(st, h, repo, head1, now); stale {
			t.Fatalf("expected same-session commit receipt to remain fresh, got stale=%v reason=%q", stale, reason)
		}

		// CheckHandoffFreshness wrapper picks up SILA_DB automatically when st is nil.
		t.Setenv("SILA_DB", dbPath)
		if stale, reason := CheckHandoffFreshness(h, repo, head1, now); stale {
			t.Fatalf("expected CheckHandoffFreshness via SILA_DB to remain fresh, got stale=%v reason=%q", stale, reason)
		}
	})

	t.Run("two_stage_goal_closure_bound_by_handoff_id", func(t *testing.T) {
		repo := initFreshnessGitRepo(t)
		head0, _ := DetectGitHeadBranch(repo)
		now := time.Now().UTC()
		h := &Handoff{
			ID:         "ho_999",
			ProjectID:  "proj-closure",
			Agent:      "impl-worker",
			SessionID:  "sess-42",
			HeadSHA:    head0,
			CreatedAt:  now.Add(-5 * time.Minute).Format(time.RFC3339),
			TTLSeconds: int64(DefaultHandoffTTL.Seconds()),
			Status:     string(HandoffPending),
		}

		goalDir := filepath.Join(repo, "goals", "my-goal")
		if err := os.MkdirAll(goalDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "app.go"), []byte("package app\n// my-goal\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte("# Goal: My Goal\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(goalDir, "evidence.md"), []byte("# Evidence\n\nHandoff: ho_999\nVerdict: PASS\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitRunFreshness(t, repo, "add", "app.go", "goals/my-goal/goal.md", "goals/my-goal/evidence.md")
		gitRunFreshness(t, repo, "commit", "-m", "feat: ship my-goal (goals/my-goal/goal.md)")
		head1, _ := DetectGitHeadBranch(repo)

		if stale, reason := CheckHandoffFreshnessWithStore(nil, h, repo, head1, now); stale {
			t.Fatalf("expected Stage 1 closure commit bound to h.ID to remain fresh, got stale=%v reason=%q", stale, reason)
		}

		// Stage 2 registry and receipt commit touching only goals/* artifacts.
		if err := os.WriteFile(filepath.Join(repo, "goals", "README.md"), []byte("# Goals\n- my-goal: verified\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(goalDir, "certification.json"), []byte(`{"verified":true}`), 0o644); err != nil {
			t.Fatal(err)
		}
		gitRunFreshness(t, repo, "add", "goals/README.md", "goals/my-goal/certification.json")
		gitRunFreshness(t, repo, "commit", "-m", "docs(goals): certify and sync goal registry for my-goal")
		head2, _ := DetectGitHeadBranch(repo)

		if stale, reason := CheckHandoffFreshnessWithStore(nil, h, repo, head2, now); stale {
			t.Fatalf("expected Stage 2 registry sync commit to remain fresh, got stale=%v reason=%q", stale, reason)
		}
	})

	t.Run("claim_session_binding_keeps_stage1_fresh", func(t *testing.T) {
		repo := initFreshnessGitRepo(t)
		head0, _ := DetectGitHeadBranch(repo)
		now := time.Now().UTC()
		h := &Handoff{
			ID:         "ho_claim_sess",
			ProjectID:  "proj-claim",
			SessionID:  "sess-claim-7",
			HeadSHA:    head0,
			CreatedAt:  now.Add(-2 * time.Minute).Format(time.RFC3339),
			TTLSeconds: int64(DefaultHandoffTTL.Seconds()),
			Status:     string(HandoffPending),
		}
		goalDir := filepath.Join(repo, "goals", "claim-goal")
		if err := os.MkdirAll(goalDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(goalDir, "claim.json"), []byte(`{"agent":"impl","session_id":"sess-claim-7"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "app.go"), []byte("package app\n// claim\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitRunFreshness(t, repo, "add", "app.go")
		gitRunFreshness(t, repo, "commit", "-m", "feat: implement claim goal [goal: claim-goal]")
		head1, _ := DetectGitHeadBranch(repo)

		if stale, reason := CheckHandoffFreshnessWithStore(nil, h, repo, head1, now); stale {
			t.Fatalf("expected claim-session bound Stage 1 commit to remain fresh, got stale=%v reason=%q", stale, reason)
		}
	})
}

func TestHandoffFreshness_RejectsForeignSessionAndUnrelatedCommits(t *testing.T) {
	t.Run("foreign_session_receipt_fails_closed_even_on_goals_commit", func(t *testing.T) {
		repo := initFreshnessGitRepo(t)
		dbPath := filepath.Join(t.TempDir(), "foreign.db")
		st, err := Open(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()

		proj, err := st.EnsureProject(repo)
		if err != nil {
			t.Fatal(err)
		}
		head0, _ := DetectGitHeadBranch(repo)
		now := time.Now().UTC()
		h := &Handoff{
			ID:         "ho_owner",
			ProjectID:  proj.ID,
			SessionID:  "sess-owner",
			HeadSHA:    head0,
			CreatedAt:  now.Add(-5 * time.Minute).Format(time.RFC3339),
			TTLSeconds: int64(DefaultHandoffTTL.Seconds()),
			Status:     string(HandoffPending),
		}

		goalDir := filepath.Join(repo, "goals", "hijack-goal")
		if err := os.MkdirAll(goalDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(goalDir, "evidence.md"), []byte("# Evidence\nho_owner\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitRunFreshness(t, repo, "add", "goals/hijack-goal/evidence.md")
		gitRunFreshness(t, repo, "commit", "-m", "feat: foreign commit (goals/hijack-goal/goal.md)")
		head1, _ := DetectGitHeadBranch(repo)

		if err := st.SaveCommitReceipt(CommitReceipt{
			CommitSHA: head1,
			ProjectID: proj.ID,
			SessionID: "sess-intruder",
			Agent:     "other-agent",
			Source:    "test",
		}); err != nil {
			t.Fatal(err)
		}

		stale, reason := CheckHandoffFreshnessWithStore(st, h, repo, head1, now)
		if !stale || !strings.Contains(reason, "behind HEAD") || !strings.Contains(reason, "foreign session commit") {
			t.Fatalf("expected foreign session stale rejection, got stale=%v reason=%q", stale, reason)
		}
	})

	t.Run("unattributed_app_commit_fails_closed", func(t *testing.T) {
		repo := initFreshnessGitRepo(t)
		head0, _ := DetectGitHeadBranch(repo)
		now := time.Now().UTC()
		h := &Handoff{
			ID:         "ho_unattr",
			ProjectID:  "proj-unattr",
			SessionID:  "sess-1",
			HeadSHA:    head0,
			CreatedAt:  now.Add(-5 * time.Minute).Format(time.RFC3339),
			TTLSeconds: int64(DefaultHandoffTTL.Seconds()),
			Status:     string(HandoffPending),
		}
		if err := os.WriteFile(filepath.Join(repo, "app.go"), []byte("package app\n// unrelated\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitRunFreshness(t, repo, "add", "app.go")
		gitRunFreshness(t, repo, "commit", "-m", "chore: unrelated edit")
		head1, _ := DetectGitHeadBranch(repo)

		stale, reason := CheckHandoffFreshnessWithStore(nil, h, repo, head1, now)
		if !stale || !strings.Contains(reason, "behind HEAD") {
			t.Fatalf("expected unrelated commit stale rejection, got stale=%v reason=%q", stale, reason)
		}
	})

	t.Run("non_ancestor_divergent_head_fails_closed", func(t *testing.T) {
		repo := initFreshnessGitRepo(t)
		gitRunFreshness(t, repo, "checkout", "-b", "branch-a")
		if err := os.WriteFile(filepath.Join(repo, "app.go"), []byte("package app\n// branch-a\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitRunFreshness(t, repo, "add", "app.go")
		gitRunFreshness(t, repo, "commit", "-m", "feat: branch-a")
		headA, _ := DetectGitHeadBranch(repo)

		gitRunFreshness(t, repo, "checkout", "main")
		if err := os.WriteFile(filepath.Join(repo, "other.go"), []byte("package app\n// main-diverge\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitRunFreshness(t, repo, "add", "other.go")
		gitRunFreshness(t, repo, "commit", "-m", "feat: main diverge")
		headMain, _ := DetectGitHeadBranch(repo)

		now := time.Now().UTC()
		h := &Handoff{
			ID:         "ho_diverge",
			ProjectID:  "proj-div",
			SessionID:  "sess-1",
			HeadSHA:    headA,
			CreatedAt:  now.Add(-5 * time.Minute).Format(time.RFC3339),
			TTLSeconds: int64(DefaultHandoffTTL.Seconds()),
			Status:     string(HandoffPending),
		}

		stale, reason := CheckHandoffFreshnessWithStore(nil, h, repo, headMain, now)
		if !stale || !strings.Contains(reason, "behind HEAD") {
			t.Fatalf("expected non-ancestor head rejection, got stale=%v reason=%q", stale, reason)
		}
	})

	t.Run("option_like_sha_rejected_safely", func(t *testing.T) {
		repo := initFreshnessGitRepo(t)
		head0, _ := DetectGitHeadBranch(repo)
		now := time.Now().UTC()
		injTarget := filepath.Join(t.TempDir(), "pwned-handoff")
		h := &Handoff{
			ID:         "ho_inj",
			ProjectID:  "proj-inj",
			SessionID:  "sess-1",
			HeadSHA:    "--output=" + injTarget,
			CreatedAt:  now.Add(-5 * time.Minute).Format(time.RFC3339),
			TTLSeconds: int64(DefaultHandoffTTL.Seconds()),
			Status:     string(HandoffPending),
		}

		stale, reason := CheckHandoffFreshnessWithStore(nil, h, repo, head0, now)
		if !stale || !strings.Contains(reason, "behind HEAD") {
			t.Fatalf("expected option-like SHA rejection, got stale=%v reason=%q", stale, reason)
		}
		if _, statErr := os.Stat(injTarget); statErr == nil {
			t.Fatalf("option injection wrote file %s", injTarget)
		}
	})
}
