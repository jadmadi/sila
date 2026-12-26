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
	trailing, err := st.InsertMemo(other.ID, "trailing other project memo", "agent", "", nil)
	if err != nil {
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
	foundMoved, foundDeleted, foundTrailing := false, false, false
	for _, inc := range incidents {
		if inc.FactID == moved.ID && inc.IncidentType == "rebaseline_merge" && strings.Contains(inc.Details, drop.ID+" -> "+keep.ID) {
			foundMoved = true
		}
		if inc.FactID == deletedDup.ID && inc.IncidentType == "rebaseline_merge" && inc.StoredHash == deletedDup.FactHash && strings.Contains(inc.Details, "deleted duplicate fact") {
			foundDeleted = true
		}
		if inc.FactID == trailing.ID && inc.IncidentType == "rebaseline_merge" && inc.StoredHash == trailing.FactHash {
			foundTrailing = true
		}
	}
	if !foundMoved {
		t.Fatalf("expected rebaseline_merge provenance for moved fact %s, got %+v", moved.ID, incidents)
	}
	if !foundDeleted {
		t.Fatalf("expected rebaseline_merge provenance for deleted duplicate %s, got %+v", deletedDup.ID, incidents)
	}
	if !foundTrailing {
		t.Fatalf("expected rebaseline_merge provenance for re-linked trailing fact %s, got %+v", trailing.ID, incidents)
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

func TestMergeProjectDataPreHashSchemaCompatibility(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "prehash-v17.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Simulate a schema-v17 facts table before migration 19 adds fact_hash/prev_hash.
	stmts := []string{
		`DROP TABLE IF EXISTS facts_fts`,
		`DROP TABLE IF EXISTS facts`,
		`CREATE TABLE facts (id TEXT PRIMARY KEY, project_id TEXT NOT NULL, claim TEXT NOT NULL, repo_files TEXT NOT NULL DEFAULT '[]', tools TEXT NOT NULL DEFAULT '[]')`,
		`CREATE VIRTUAL TABLE facts_fts USING fts5(id UNINDEXED, project_id UNINDEXED, claim, repo_files, tools)`,
		`INSERT INTO projects(id, path, created_at) VALUES ('keep-v17', '/tmp/keep-v17', '2026-01-01T00:00:00Z')`,
		`INSERT INTO projects(id, path, created_at) VALUES ('drop-v17', '/tmp/drop-v17', '2026-01-01T00:00:00Z')`,
		`INSERT INTO facts(id, project_id, claim) VALUES ('f1', 'keep-v17', 'dup claim')`,
		`INSERT INTO facts(id, project_id, claim) VALUES ('f2', 'drop-v17', 'dup claim')`,
		`INSERT INTO facts(id, project_id, claim) VALUES ('f3', 'drop-v17', 'moved claim')`,
	}
	for _, q := range stmts {
		if _, err := st.DB.Exec(q); err != nil {
			t.Fatalf("setup %q: %v", q, err)
		}
	}

	tx, err := st.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mergeProjectData(tx, "drop-v17", "keep-v17"); err != nil {
		_ = tx.Rollback()
		t.Fatalf("mergeProjectData on pre-hash schema failed: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	var count int
	if err := st.DB.QueryRow(`SELECT COUNT(*) FROM facts WHERE project_id = 'keep-v17'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("keep-v17 facts after pre-hash merge = %d, want 2", count)
	}
}
