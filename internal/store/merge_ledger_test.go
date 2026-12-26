package store

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestMergeProjectsResealsIntactFactLedger(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "merge-ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	keep, err := st.EnsureProject(filepath.Join(dir, "keep"))
	if err != nil {
		t.Fatal(err)
	}
	drop, err := st.EnsureProject(filepath.Join(dir, "drop"))
	if err != nil {
		t.Fatal(err)
	}
	other, err := st.EnsureProject(filepath.Join(dir, "other"))
	if err != nil {
		t.Fatal(err)
	}

	// Build a multi-block ledger spanning keep, drop (repointed + duplicate), and other.
	if _, err := st.InsertMemo(keep.ID, "shared duplicate claim", "agent", "", nil); err != nil {
		t.Fatal(err)
	}
	moved, err := st.InsertMemo(drop.ID, "unique drop memo", "agent", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertMemo(drop.ID, "shared duplicate claim", "agent", "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertMemo(other.ID, "trailing other project memo", "agent", "", nil); err != nil {
		t.Fatal(err)
	}

	before, err := st.VerifyChain("")
	if err != nil || !before.Intact {
		t.Fatalf("pre-merge chain not intact: intact=%v violations=%v err=%v", before.Intact, before.Violations, err)
	}

	if err := st.MergeProjects(keep.ID, drop.ID); err != nil {
		t.Fatalf("MergeProjects: %v", err)
	}

	after, err := st.VerifyChain("")
	if err != nil {
		t.Fatalf("post-merge VerifyChain: %v", err)
	}
	if !after.Intact || len(after.Violations) != 0 {
		t.Fatalf("expected intact ledger after clean MergeProjects, got intact=%v violations=%v", after.Intact, after.Violations)
	}

	reloaded, err := st.FactByID(moved.ID)
	if err != nil || reloaded == nil {
		t.Fatalf("reload moved fact: %v", err)
	}
	if reloaded.ProjectID != keep.ID {
		t.Fatalf("moved fact project_id = %q, want %q", reloaded.ProjectID, keep.ID)
	}

	incidents, err := st.FactIncidents()
	if err != nil {
		t.Fatalf("FactIncidents: %v", err)
	}
	foundMergeProvenance := false
	for _, inc := range incidents {
		if inc.FactID == moved.ID && inc.IncidentType == "rebaseline_merge" && strings.Contains(inc.Details, drop.ID+" -> "+keep.ID) {
			foundMergeProvenance = true
			break
		}
	}
	if !foundMergeProvenance {
		t.Fatalf("expected rebaseline_merge provenance for %s in fact_incidents, got %+v", moved.ID, incidents)
	}
}

func TestMergeProjectsDoesNotErasePreExistingTampering(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "merge-tampered.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	keep, err := st.EnsureProject(filepath.Join(dir, "keep"))
	if err != nil {
		t.Fatal(err)
	}
	drop, err := st.EnsureProject(filepath.Join(dir, "drop"))
	if err != nil {
		t.Fatal(err)
	}

	tampered, err := st.InsertMemo(keep.ID, "original claim", "agent", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertMemo(drop.ID, "drop claim", "agent", "", nil); err != nil {
		t.Fatal(err)
	}

	// Tamper with keep's fact directly in SQLite before merging.
	if _, err := st.DB.Exec(`UPDATE facts SET claim = 'tampered claim' WHERE id = ?`, tampered.ID); err != nil {
		t.Fatal(err)
	}

	if err := st.MergeProjects(keep.ID, drop.ID); err != nil {
		t.Fatalf("MergeProjects: %v", err)
	}

	audit, err := st.VerifyChain("")
	if err != nil {
		t.Fatalf("VerifyChain: %v", err)
	}
	if audit.Intact || len(audit.Violations) == 0 {
		t.Fatalf("MergeProjects silently erased pre-existing tampering! audit=%+v", audit)
	}
}
