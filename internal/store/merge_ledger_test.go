package store

import (
	"os"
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
	deletedDup, err := st.InsertMemo(drop.ID, "shared duplicate claim", "agent", "", nil)
	if err != nil {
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
	foundMoved, foundDeleted := false, false
	for _, inc := range incidents {
		if inc.FactID == moved.ID && inc.IncidentType == "rebaseline_merge" && strings.Contains(inc.Details, drop.ID+" -> "+keep.ID) {
			foundMoved = true
		}
		if inc.FactID == deletedDup.ID && inc.IncidentType == "rebaseline_merge" && inc.StoredHash == deletedDup.FactHash && strings.Contains(inc.Details, "deleted duplicate fact") {
			foundDeleted = true
		}
	}
	if !foundMoved {
		t.Fatalf("expected rebaseline_merge provenance for moved fact %s, got %+v", moved.ID, incidents)
	}
	if !foundDeleted {
		t.Fatalf("expected rebaseline_merge provenance for deleted duplicate %s, got %+v", deletedDup.ID, incidents)
	}
}

func TestMergeProjectsRecordsProvenanceForTailDuplicateDeletion(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "merge-tail-dup.db"))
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

	if _, err := st.InsertMemo(keep.ID, "tail duplicate claim", "agent", "", nil); err != nil {
		t.Fatal(err)
	}
	tailDup, err := st.InsertMemo(drop.ID, "tail duplicate claim", "agent", "", nil)
	if err != nil {
		t.Fatal(err)
	}

	if err := st.MergeProjects(keep.ID, drop.ID); err != nil {
		t.Fatalf("MergeProjects: %v", err)
	}

	after, err := st.VerifyChain("")
	if err != nil || !after.Intact {
		t.Fatalf("post-merge VerifyChain: intact=%v violations=%v err=%v", after.Intact, after.Violations, err)
	}

	incidents, err := st.FactIncidents()
	if err != nil {
		t.Fatalf("FactIncidents: %v", err)
	}
	found := false
	for _, inc := range incidents {
		if inc.FactID == tailDup.ID && inc.IncidentType == "rebaseline_merge" && inc.StoredHash == tailDup.FactHash {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected durable provenance for deleted tail duplicate %s, got %+v", tailDup.ID, incidents)
	}
}

func TestMergeProjectsRejectsPreExistingTampering(t *testing.T) {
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
	dropFact, err := st.InsertMemo(drop.ID, "drop claim", "agent", "", nil)
	if err != nil {
		t.Fatal(err)
	}

	// Tamper with keep's fact directly in SQLite before merging.
	if _, err := st.DB.Exec(`UPDATE facts SET claim = 'tampered claim' WHERE id = ?`, tampered.ID); err != nil {
		t.Fatal(err)
	}

	mergeErr := st.MergeProjects(keep.ID, drop.ID)
	if mergeErr == nil || !strings.Contains(mergeErr.Error(), "sila facts verify") {
		t.Fatalf("expected merge rejection mentioning sila facts verify, got %v", mergeErr)
	}

	// Rollback must preserve drop registration and drop's untouched fact.
	if _, err := st.ResolveProject(drop.ID); err != nil {
		t.Fatalf("expected drop project %s preserved after rejected merge: %v", drop.ID, err)
	}
	reloadedDrop, err := st.FactByID(dropFact.ID)
	if err != nil || reloadedDrop == nil || reloadedDrop.ProjectID != drop.ID {
		t.Fatalf("expected drop fact %s untouched after rejected merge, got %+v err=%v", dropFact.ID, reloadedDrop, err)
	}

	audit, err := st.VerifyChain("")
	if err != nil {
		t.Fatalf("VerifyChain: %v", err)
	}
	if audit.Intact || len(audit.Violations) == 0 {
		t.Fatalf("expected pre-existing tampering preserved, audit=%+v", audit)
	}
}

func TestMergeAliasDuplicatesStopsOnPreExistingTampering(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "alias-tampered.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	real := filepath.Join(dir, "repo")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(dir, "repo-alias")
	if err := os.Symlink(real, alias); err != nil {
		t.Fatal(err)
	}
	keep, err := st.EnsureProject(real)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.Exec(`INSERT INTO projects (path, id, created_at) VALUES (?,?,?)`, alias, "repo-alias-legacy", "2026-01-02T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	tampered, err := st.InsertMemo(keep.ID, "keep claim", "agent", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertMemo("repo-alias-legacy", "alias claim", "agent", "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.Exec(`UPDATE facts SET claim = 'tampered keep claim' WHERE id = ?`, tampered.ID); err != nil {
		t.Fatal(err)
	}

	_, err = st.MergeAliasDuplicates()
	if err == nil || !strings.Contains(err.Error(), "sila facts verify") {
		t.Fatalf("expected MergeAliasDuplicates to stop on tampering, got %v", err)
	}
}
