package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestLatestPendingHandoffForBranchIsExact(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "exact.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	p, err := st.EnsureProject("/tmp/handoff-exact")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.InsertHandoff(Handoff{
		ID:        "hoff_exact_one",
		ProjectID: p.ID,
		Agent:     "agent",
		Branch:    "feature/one",
		Summary:   "one",
		CreatedAt: "2026-12-21T10:00:00Z",
		Status:    string(HandoffPending),
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertHandoff(Handoff{
		ID:        "hoff_exact_two",
		ProjectID: p.ID,
		Agent:     "agent",
		Branch:    "feature/two",
		Summary:   "two",
		CreatedAt: "2026-12-21T11:00:00Z",
		Status:    string(HandoffPending),
	}); err != nil {
		t.Fatal(err)
	}

	none, err := st.LatestPendingHandoffForBranch(p.ID, "feature/three")
	if err != nil {
		t.Fatal(err)
	}
	if none != nil {
		t.Fatalf("missing branch must not fall back to another branch, got %+v", none)
	}
	one, err := st.LatestPendingHandoffForBranch(p.ID, "feature/one")
	if err != nil || one == nil || one.ID != "hoff_exact_one" {
		t.Fatalf("feature/one lookup = %+v, err=%v", one, err)
	}
	two, err := st.LatestPendingHandoffForBranch(p.ID, "feature/two")
	if err != nil || two == nil || two.ID != "hoff_exact_two" {
		t.Fatalf("feature/two lookup = %+v, err=%v", two, err)
	}
}

func TestResolveHandoffsBulkScopesAndIdempotent(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "resolve-bulk.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	p1, err := st.EnsureProject("/tmp/handoff-bulk-p1")
	if err != nil {
		t.Fatal(err)
	}
	p2, err := st.EnsureProject("/tmp/handoff-bulk-p2")
	if err != nil {
		t.Fatal(err)
	}
	p3, err := st.EnsureProject("/tmp/handoff-bulk-p3")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	fresh := now.Add(-time.Minute).Format(time.RFC3339)
	expired := now.Add(-48 * time.Hour).Format(time.RFC3339)

	seed := func(id, project, branch, created, status string) Handoff {
		t.Helper()
		h := Handoff{
			ID:        id,
			ProjectID: project,
			Agent:     "agent",
			Branch:    branch,
			Summary:   id,
			CreatedAt: created,
			Status:    status,
		}
		if err := st.InsertHandoff(h); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
		return h
	}
	seed("hoff_res_a", p1.ID, "a", fresh, string(HandoffPending))
	seed("hoff_res_b", p1.ID, "b", fresh, string(HandoffPending))
	seed("hoff_res_p2a", p2.ID, "a", fresh, string(HandoffPending))
	seed("hoff_res_claimed", p2.ID, "claimed", fresh, string(HandoffPending))
	if _, err := st.ClaimHandoff(context.Background(), "hoff_res_claimed", "claimer", "sess-1"); err != nil {
		t.Fatal(err)
	}
	seed("hoff_res_done", p2.ID, "done", fresh, string(HandoffPending))
	if err := st.ResolveHandoff(context.Background(), "hoff_res_done"); err != nil {
		t.Fatal(err)
	}

	// Dry-run narrows to project+branch without mutating.
	dry, err := st.ResolveHandoffs(context.Background(), HandoffBulkFilter{
		ProjectSel: p1.ID,
		Branch:     "a",
		DryRun:     true,
		Now:        now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if dry.Matched != 1 || dry.Updated != 0 || len(dry.IDs) != 1 || dry.IDs[0] != "hoff_res_a" {
		t.Fatalf("dry-run result = %+v", dry)
	}
	h, _ := st.GetHandoff(context.Background(), "hoff_res_a")
	if h.Status != string(HandoffPending) {
		t.Fatalf("dry-run mutated status to %q", h.Status)
	}

	// Actual run resolves only the requested project+branch.
	got, err := st.ResolveHandoffs(context.Background(), HandoffBulkFilter{
		ProjectSel: p1.ID,
		Branch:     "a",
		Now:        now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Matched != 1 || got.Updated != 1 {
		t.Fatalf("project+branch result = %+v", got)
	}
	assertStatus := func(id string, want HandoffStatus) {
		t.Helper()
		item, err := st.GetHandoff(context.Background(), id)
		if err != nil {
			t.Fatalf("get %s: %v", id, err)
		}
		if item.Status != string(want) {
			t.Fatalf("%s status = %q, want %q", id, item.Status, want)
		}
	}
	assertStatus("hoff_res_a", HandoffResolved)
	assertStatus("hoff_res_b", HandoffPending)
	assertStatus("hoff_res_p2a", HandoffPending)
	assertStatus("hoff_res_claimed", HandoffClaimed)
	assertStatus("hoff_res_done", HandoffResolved)

	// Branch scope across all projects resolves the remaining branch-a record.
	got, err = st.ResolveHandoffs(context.Background(), HandoffBulkFilter{Branch: "a", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if got.Matched != 1 || got.Updated != 1 || len(got.IDs) != 1 || got.IDs[0] != "hoff_res_p2a" {
		t.Fatalf("branch-global result = %+v", got)
	}
	assertStatus("hoff_res_b", HandoffPending)
	assertStatus("hoff_res_p2a", HandoffResolved)

	// Stale-only resolves expired records but not fresh ones, and is idempotent.
	seed("hoff_res_old", p3.ID, "old", expired, string(HandoffPending))
	seed("hoff_res_fresh", p3.ID, "fresh", fresh, string(HandoffPending))
	staleRun, err := st.ResolveHandoffs(context.Background(), HandoffBulkFilter{
		ProjectSel: p3.ID,
		StaleOnly:  true,
		Now:        now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if staleRun.Matched != 1 || staleRun.Updated != 1 || len(staleRun.IDs) != 1 || staleRun.IDs[0] != "hoff_res_old" {
		t.Fatalf("stale result = %+v", staleRun)
	}
	assertStatus("hoff_res_old", HandoffResolved)
	assertStatus("hoff_res_fresh", HandoffPending)

	again, err := st.ResolveHandoffs(context.Background(), HandoffBulkFilter{
		ProjectSel: p3.ID,
		StaleOnly:  true,
		Now:        now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if again.Matched != 0 || again.Updated != 0 || len(again.IDs) != 0 || again.IDs == nil {
		t.Fatalf("idempotent stale result = %+v", again)
	}

	missing, err := st.ResolveHandoffs(context.Background(), HandoffBulkFilter{
		ProjectSel: "no-such-project",
		Now:        now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if missing.Matched != 0 || missing.Updated != 0 || missing.IDs == nil {
		t.Fatalf("missing project result = %+v", missing)
	}
}

func TestPruneExpiredHandoffsIdempotent(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "prune.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	p1, err := st.EnsureProject("/tmp/handoff-prune-p1")
	if err != nil {
		t.Fatal(err)
	}
	p2, err := st.EnsureProject("/tmp/handoff-prune-p2")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	old := now.Add(-48 * time.Hour).Format(time.RFC3339)
	shortAgo := now.Add(-2 * time.Hour).Format(time.RFC3339)
	fresh := now.Add(-time.Minute).Format(time.RFC3339)

	insert := func(id, project, branch, created string, ttl int64, status string) {
		t.Helper()
		if err := st.InsertHandoff(Handoff{
			ID:         id,
			ProjectID:  project,
			Agent:      "agent",
			Branch:     branch,
			Summary:    id,
			CreatedAt:  created,
			Status:     status,
			TTLSeconds: ttl,
		}); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	insert("hoff_prune_old", p1.ID, "old", old, 0, string(HandoffPending))
	insert("hoff_prune_short", p1.ID, "short", shortAgo, 3600, string(HandoffPending))
	insert("hoff_prune_fresh", p1.ID, "fresh", fresh, 0, string(HandoffPending))
	insert("hoff_prune_claimed", p1.ID, "claimed", old, 0, string(HandoffPending))
	if _, err := st.ClaimHandoff(context.Background(), "hoff_prune_claimed", "claimer", "sess-2"); err != nil {
		t.Fatal(err)
	}
	insert("hoff_prune_resolved", p1.ID, "resolved", old, 0, string(HandoffPending))
	if err := st.ResolveHandoff(context.Background(), "hoff_prune_resolved"); err != nil {
		t.Fatal(err)
	}
	insert("hoff_prune_p2_old", p2.ID, "old", old, 0, string(HandoffPending))

	// Dry-run does not mutate.
	dry, err := st.PruneExpiredHandoffs(context.Background(), HandoffBulkFilter{ProjectSel: p1.ID, DryRun: true, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if dry.Matched != 2 || dry.Updated != 0 || len(dry.IDs) != 2 {
		t.Fatalf("dry-run prune = %+v", dry)
	}
	h, _ := st.GetHandoff(context.Background(), "hoff_prune_old")
	if h.Status != string(HandoffPending) {
		t.Fatalf("dry-run prune mutated status to %q", h.Status)
	}

	// Project-scoped prune only expires p1's pending records.
	got, err := st.PruneExpiredHandoffs(context.Background(), HandoffBulkFilter{ProjectSel: p1.ID, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if got.Matched != 2 || got.Updated != 2 {
		t.Fatalf("prune result = %+v", got)
	}
	assert := func(id string, want HandoffStatus) {
		t.Helper()
		item, err := st.GetHandoff(context.Background(), id)
		if err != nil {
			t.Fatalf("get %s: %v", id, err)
		}
		if item.Status != string(want) {
			t.Fatalf("%s status = %q, want %q", id, item.Status, want)
		}
	}
	assert("hoff_prune_old", HandoffSuperseded)
	assert("hoff_prune_short", HandoffSuperseded)
	assert("hoff_prune_fresh", HandoffPending)
	assert("hoff_prune_claimed", HandoffClaimed)
	assert("hoff_prune_resolved", HandoffResolved)
	assert("hoff_prune_p2_old", HandoffPending)

	// Global prune catches p2's expired pending record.
	global, err := st.PruneExpiredHandoffs(context.Background(), HandoffBulkFilter{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if global.Matched != 1 || global.Updated != 1 || len(global.IDs) != 1 || global.IDs[0] != "hoff_prune_p2_old" {
		t.Fatalf("global prune = %+v", global)
	}
	assert("hoff_prune_p2_old", HandoffSuperseded)

	// Re-running is idempotent and preserves total history.
	again, err := st.PruneExpiredHandoffs(context.Background(), HandoffBulkFilter{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if again.Matched != 0 || again.Updated != 0 || len(again.IDs) != 0 || again.IDs == nil {
		t.Fatalf("idempotent prune = %+v", again)
	}
	all, err := st.ListHandoffs(context.Background(), "", "all", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 6 {
		t.Fatalf("history rows = %d, want 6", len(all))
	}
}
