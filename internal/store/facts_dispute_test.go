package store

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func openDisputeTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "dispute.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func insertDisputeFixtureFact(t *testing.T, st *Store, id, claim, scopeKey, branch, promotedAt, disputedBy string, isStale int, reviewStatus, supersedesID string) {
	t.Helper()
	_, err := st.DB.Exec(`INSERT INTO facts (
		id, project_id, claim, confidence, repo_files, tools, session_ref, kind, scope_key, branch,
		promoted_at, first_seen, refs_checked_at, file_refs_exist, is_stale, disputed_by,
		review_status, supersedes_id, fact_hash, prev_hash
	) VALUES (?, 'proj-1', ?, 'high', '[]', '["test"]', 'manual_memo', 'memo', ?, ?, ?, ?, ?, 1, ?, ?, ?, ?, ?, ?)`,
		id, claim, scopeKey, branch, promotedAt, promotedAt, promotedAt,
		isStale, disputedBy, reviewStatus, supersedesID, "hash-"+id, GenesisHash)
	if err != nil {
		t.Fatalf("insert %s: %v", id, err)
	}
}

func TestDisputedFactLineSeparatesActiveFromStaleAndOtherBranch(t *testing.T) {
	st := openDisputeTestStore(t)
	now := time.Now().UTC().Format(time.RFC3339)

	// Stale conflict pair on main + other-branch conflict pair on feat/old.
	insertDisputeFixtureFact(t, st, "f_stale_1", "old rule A", "sc1", "main", now, "f_stale_2", 1, "approved", "")
	insertDisputeFixtureFact(t, st, "f_stale_2", "old rule B", "sc1", "main", now, "f_stale_1", 1, "approved", "")
	insertDisputeFixtureFact(t, st, "f_other_1", "feat rule A", "sc2", "feat/old", now, "f_other_2", 0, "approved", "")
	insertDisputeFixtureFact(t, st, "f_other_2", "feat rule B", "sc2", "feat/old", now, "f_other_1", 0, "approved", "")

	// On main with zero active disputes, DisputedFactLineForBranch returns "".
	line, err := st.DisputedFactLineForBranch("proj-1", "main")
	if err != nil {
		t.Fatalf("DisputedFactLineForBranch: %v", err)
	}
	if line != "" {
		t.Fatalf("expected empty banner when only stale/other-branch disputes exist, got %q", line)
	}

	// Add an active current-branch pair on main.
	insertDisputeFixtureFact(t, st, "f_act_1", "use A", "sc3", "main", now, "f_act_2", 0, "approved", "")
	insertDisputeFixtureFact(t, st, "f_act_2", "use B", "sc3", "main", now, "f_act_1", 0, "approved", "")

	line, err = st.DisputedFactLineForBranch("proj-1", "main")
	if err != nil {
		t.Fatalf("DisputedFactLineForBranch: %v", err)
	}
	if !strings.Contains(line, "Disputed: 2 (f_act_1, f_act_2)") {
		t.Fatalf("expected active banner for main, got %q", line)
	}
	if !strings.Contains(line, "4 stale/other-branch hidden") {
		t.Fatalf("expected suppressed stale/other-branch count in banner, got %q", line)
	}
}

func TestFindMemoConflictForBranchSkipsStaleSupersededOtherBranchAndIdentical(t *testing.T) {
	st := openDisputeTestStore(t)
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)

	insertDisputeFixtureFact(t, st, "f_stale", "stale claim", "sc-a", "main", nowStr, "", 1, "approved", "")
	insertDisputeFixtureFact(t, st, "f_sup_old", "old claim", "sc-b", "main", nowStr, "", 0, "approved", "")
	insertDisputeFixtureFact(t, st, "f_sup_new", "new claim", "sc-b-other", "main", nowStr, "", 0, "approved", "f_sup_old")
	insertDisputeFixtureFact(t, st, "f_branch", "branch claim", "sc-c", "feat/other", nowStr, "", 0, "approved", "")
	insertDisputeFixtureFact(t, st, "f_same", "Always use pure Go", "sc-d", "main", nowStr, "", 0, "approved", "")

	cases := []struct {
		name  string
		scope string
		claim string
		want  string
	}{
		{"skips stale fact", "sc-a", "different claim", ""},
		{"skips already superseded fact", "sc-b", "different claim", ""},
		{"skips other branch fact", "sc-c", "different claim", ""},
		{"skips identical corroborating claim", "sc-d", "  always   use pure go ", ""},
		{"detects genuine conflict on same branch and scope", "sc-d", "Never use pure Go", "f_same"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := st.FindMemoConflictForBranch("proj-1", tc.scope, "f_new", "main", tc.claim, now)
			if err != nil {
				t.Fatalf("FindMemoConflictForBranch: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAutoSupersedeStaleDisputesDeterministicAndPreservesActive(t *testing.T) {
	st := openDisputeTestStore(t)
	older := time.Now().UTC().Add(-2 * time.Hour).Format(time.RFC3339)
	newer := time.Now().UTC().Add(-10 * time.Minute).Format(time.RFC3339)

	// 1. Orphaned dispute (partner archived) -> cleared.
	insertDisputeFixtureFact(t, st, "f_arch", "archived peer", "sc-o", "main", older, "", 1, "archived", "")
	insertDisputeFixtureFact(t, st, "f_orphan", "surviving fact", "sc-o", "main", newer, "f_arch", 0, "approved", "")

	// 2. Stale vs active pair -> active wins, stale archived.
	insertDisputeFixtureFact(t, st, "f_old_stale", "old stale", "sc-mix", "main", older, "f_cur_active", 1, "approved", "")
	insertDisputeFixtureFact(t, st, "f_cur_active", "active rule", "sc-mix", "main", newer, "f_old_stale", 0, "approved", "")

	// 3. Both off-branch but FRESH -> hidden from main banner, NOT auto-archived!
	insertDisputeFixtureFact(t, st, "f_feat_old", "feat old", "sc-b", "feat/x", older, "f_feat_new", 0, "approved", "")
	insertDisputeFixtureFact(t, st, "f_feat_new", "feat new", "sc-b", "feat/x", newer, "f_feat_old", 0, "approved", "")

	// 4. Genuine active pair on main -> untouched!
	insertDisputeFixtureFact(t, st, "f_live_1", "live rule A", "sc-live", "main", older, "f_live_2", 0, "approved", "")
	insertDisputeFixtureFact(t, st, "f_live_2", "live rule B", "sc-live", "main", newer, "f_live_1", 0, "approved", "")

	// Dry run leaves DB intact.
	dry, err := st.AutoSupersedeStaleDisputes("proj-1", "main", time.Now().UTC(), true)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if dry.ResolvedCount != 2 || dry.RemainingActive != 2 {
		t.Fatalf("dry run = %+v, want resolved=2 remaining_active=2", dry)
	}

	// Apply for real.
	applied, err := st.AutoSupersedeStaleDisputes("proj-1", "main", time.Now().UTC(), false)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if applied.ResolvedCount != 2 || applied.RemainingActive != 2 {
		t.Fatalf("applied = %+v, want resolved=2 remaining_active=2", applied)
	}

	after, err := st.ListDisputedFacts("proj-1", "main", time.Now().UTC())
	if err != nil {
		t.Fatalf("ListDisputedFacts after: %v", err)
	}
	// The two fresh feat/x disputes stay preserved as hidden other_branch disputes on main.
	if after.StaleCount != 2 || after.ActiveCount != 2 {
		t.Fatalf("after = active=%d stale=%d, want active=2 stale=2 (fresh other-branch preserved)", after.ActiveCount, after.StaleCount)
	}
	// Switching back to feat/x shows both fresh feat/x disputes still active for triage.
	onFeat, err := st.ListDisputedFacts("proj-1", "feat/x", time.Now().UTC())
	if err != nil {
		t.Fatalf("ListDisputedFacts feat/x: %v", err)
	}
	if onFeat.ActiveCount != 2 {
		t.Fatalf("expected 2 preserved active disputes on feat/x, got %d", onFeat.ActiveCount)
	}
}
