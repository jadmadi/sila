package store

import (
	"context"
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func saveContradictionTestMemory(t *testing.T, st *Store, projectID, title, summary string, rels []MemoryRelation) *MemoryRecord {
	t.Helper()
	env := testMemoryEnvelope(projectID, title, summary)
	env.Relations = rels
	rec, created, err := st.SaveMemoryEnvelope(context.Background(), projectID, env, Provenance{})
	if err != nil {
		t.Fatalf("save %q: %v", title, err)
	}
	if !created {
		t.Fatalf("expected created=true for %q", title)
	}
	return rec
}

func TestMemoryContradictedByProjectionAndRetrieval(t *testing.T) {
	st := openMemoryStore(t)
	ctx := context.Background()

	envA := testMemoryEnvelope("proj", "Cache TTL policy A", "Use 5 minute cache TTL for shared index.")
	envA.IdempotencyKey = "contradict-policy-a-key"
	recA, createdA, err := st.SaveMemoryEnvelope(ctx, "proj", envA, Provenance{})
	if err != nil || !createdA {
		t.Fatalf("save A: created=%v err=%v", createdA, err)
	}
	recB := saveContradictionTestMemory(t, st, "proj", "Cache TTL policy B", "Use 60 minute cache TTL for shared index.", []MemoryRelation{
		{Type: MemoryRelationContradicts, TargetMemoryID: recA.ID},
	})
	recC := saveContradictionTestMemory(t, st, "proj", "Cache TTL policy C", "Disable shared index cache TTL altogether.", []MemoryRelation{
		{Type: MemoryRelationContradicts, TargetMemoryID: recA.ID},
	})

	expectedBy := []string{recB.ID, recC.ID}
	sort.Strings(expectedBy)

	// 1. MemoryRecordByID computes sorted reverse contradicted_by on target, omits on source.
	loadedA, err := st.MemoryRecordByID(recA.ID)
	if err != nil {
		t.Fatalf("load A: %v", err)
	}
	if !reflect.DeepEqual(loadedA.ContradictedBy, expectedBy) {
		t.Fatalf("A.ContradictedBy = %v, want %v", loadedA.ContradictedBy, expectedBy)
	}
	loadedB, err := st.MemoryRecordByID(recB.ID)
	if err != nil {
		t.Fatalf("load B: %v", err)
	}
	if len(loadedB.ContradictedBy) != 0 {
		t.Fatalf("B.ContradictedBy = %v, want empty", loadedB.ContradictedBy)
	}

	// Idempotent save replay must also project active contradicted_by IDs.
	replayEnv := testMemoryEnvelope("proj", "Cache TTL policy A", "Use 5 minute cache TTL for shared index.")
	replayEnv.IdempotencyKey = "contradict-policy-a-key"
	replayedA, created, err := st.SaveMemoryEnvelope(ctx, "proj", replayEnv, Provenance{})
	if err != nil {
		t.Fatalf("idempotent replay A: %v", err)
	}
	if created {
		t.Fatalf("expected created=false on replay")
	}
	if !reflect.DeepEqual(replayedA.ContradictedBy, expectedBy) {
		t.Fatalf("replayedA.ContradictedBy = %v, want %v", replayedA.ContradictedBy, expectedBy)
	}
	rawB, err := json.Marshal(loadedB)
	if err != nil {
		t.Fatalf("marshal B: %v", err)
	}
	if strings.Contains(string(rawB), "contradicted_by") {
		t.Fatalf("expected contradicted_by omitted when empty, got %s", string(rawB))
	}

	// 2. Both sides remain visible in default ListMemoryRecords and SearchMemoryRecords.
	listed, err := st.ListMemoryRecords(MemoryListOptions{ProjectID: "proj", Limit: 20})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(listed) != 3 {
		t.Fatalf("expected all 3 contradicting records visible in list, got %d", len(listed))
	}
	listByID := make(map[string]MemoryRecord, len(listed))
	for _, r := range listed {
		listByID[r.ID] = r
	}
	if !reflect.DeepEqual(listByID[recA.ID].ContradictedBy, expectedBy) {
		t.Fatalf("list A.ContradictedBy = %v, want %v", listByID[recA.ID].ContradictedBy, expectedBy)
	}
	stats := ComputeMemoryStats(listed)
	if stats.Contradicted != 1 {
		t.Fatalf("stats.Contradicted = %d, want 1", stats.Contradicted)
	}

	searched, err := st.SearchMemoryRecords("cache TTL", "proj", 20)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(searched) != 3 {
		t.Fatalf("expected all 3 contradicting records visible in search, got %d", len(searched))
	}
	var searchA *MemoryRecord
	for i := range searched {
		if searched[i].ID == recA.ID {
			searchA = &searched[i]
		}
	}
	if searchA == nil || !reflect.DeepEqual(searchA.ContradictedBy, expectedBy) {
		t.Fatalf("search A.ContradictedBy = %+v, want %v", searchA, expectedBy)
	}

	// 3. Archiving C removes C from A.ContradictedBy while B remains active.
	if _, err := st.ArchiveMemory(ctx, "proj", recC.ID, ArchiveAuthorityUserRequest, ArchiveReasonOutdated, "retired in test", "tester", ""); err != nil {
		t.Fatalf("archive C: %v", err)
	}
	loadedA, err = st.MemoryRecordByID(recA.ID)
	if err != nil {
		t.Fatalf("reload A after archive C: %v", err)
	}
	if !reflect.DeepEqual(loadedA.ContradictedBy, []string{recB.ID}) {
		t.Fatalf("A.ContradictedBy after archive C = %v, want [%s]", loadedA.ContradictedBy, recB.ID)
	}

	// 4. Superseding B clears A.ContradictedBy completely.
	recD := saveContradictionTestMemory(t, st, "proj", "Cache TTL ruling D", "Keep 5 minute cache TTL confirmed by benchmark.", []MemoryRelation{
		{Type: MemoryRelationSupersedes, TargetMemoryID: recB.ID},
	})
	if _, err := st.SupersedeMemory(ctx, "proj", recB.ID, recD.ID, "tester"); err != nil {
		t.Fatalf("supersede B: %v", err)
	}
	loadedA, err = st.MemoryRecordByID(recA.ID)
	if err != nil {
		t.Fatalf("reload A after supersede B: %v", err)
	}
	if len(loadedA.ContradictedBy) != 0 {
		t.Fatalf("A.ContradictedBy after supersede B = %v, want empty", loadedA.ContradictedBy)
	}
}

func TestListActiveMemoryContradictionsDeduplicationAndDoctor(t *testing.T) {
	st := openMemoryStore(t)
	ctx := context.Background()

	// Clean store passes Memory Contradictions check.
	cleanReport, err := st.Doctor(false)
	if err != nil {
		t.Fatalf("clean doctor: %v", err)
	}
	check := findDoctorCheck(t, cleanReport, "Memory Contradictions")
	if check.Status != StatusPass {
		t.Fatalf("clean Memory Contradictions status = %s, want pass (%s)", check.Status, check.Message)
	}

	// Add contradicting pair in proj-a (symmetric edges must deduplicate to 1 pair)
	// and another pair in proj-b to verify project scoping.
	a1 := saveContradictionTestMemory(t, st, "proj-a", "Secret Title Alpha", "Secret summary alpha.", nil)
	a2 := saveContradictionTestMemory(t, st, "proj-a", "Secret Title Beta", "Secret summary beta.", []MemoryRelation{
		{Type: MemoryRelationContradicts, TargetMemoryID: a1.ID},
	})
	// Insert symmetric reverse edge directly to confirm deduplication.
	if _, err := st.DB.Exec(`INSERT INTO memory_relations(memory_id, relation_type, target_memory_id, evidence_json) VALUES(?, ?, ?, '[]')`,
		a1.ID, MemoryRelationContradicts, a2.ID); err != nil {
		t.Fatalf("insert reverse contradicts edge: %v", err)
	}
	b1 := saveContradictionTestMemory(t, st, "proj-b", "Other Project One", "Summary one.", nil)
	_ = saveContradictionTestMemory(t, st, "proj-b", "Other Project Two", "Summary two.", []MemoryRelation{
		{Type: MemoryRelationContradicts, TargetMemoryID: b1.ID},
	})

	cases := []struct {
		name      string
		projectID string
		wantCount int
	}{
		{name: "all projects", projectID: "", wantCount: 2},
		{name: "wildcard", projectID: "*", wantCount: 2},
		{name: "proj-a only", projectID: "proj-a", wantCount: 1},
		{name: "proj-b only", projectID: "proj-b", wantCount: 1},
		{name: "unknown project", projectID: "proj-none", wantCount: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pairs, err := st.ListActiveMemoryContradictions(tc.projectID)
			if err != nil {
				t.Fatalf("list active contradictions: %v", err)
			}
			if len(pairs) != tc.wantCount {
				t.Fatalf("len(pairs) = %d, want %d (%+v)", len(pairs), tc.wantCount, pairs)
			}
		})
	}

	diags, err := st.MemoryDiagnostics()
	if err != nil {
		t.Fatalf("memory diagnostics: %v", err)
	}
	if diags.ActiveContradictions != 2 {
		t.Fatalf("ActiveContradictions = %d, want 2", diags.ActiveContradictions)
	}

	// Doctor warns without exposing memory titles or summaries, and --repair never deletes them.
	warnReport, err := st.Doctor(true)
	if err != nil {
		t.Fatalf("doctor repair: %v", err)
	}
	warnCheck := findDoctorCheck(t, warnReport, "Memory Contradictions")
	if warnCheck.Status != StatusWarn {
		t.Fatalf("Memory Contradictions status = %s, want warn", warnCheck.Status)
	}
	if !strings.Contains(warnCheck.Message, "2 unresolved contradiction(s)") {
		t.Fatalf("unexpected message: %q", warnCheck.Message)
	}
	if strings.Contains(warnCheck.Detail, "Secret Title") || strings.Contains(warnCheck.Detail, "Secret summary") {
		t.Fatalf("doctor detail leaked memory content: %q", warnCheck.Detail)
	}
	if !strings.Contains(warnCheck.Detail, a1.ID) || !strings.Contains(warnCheck.Detail, a2.ID) {
		t.Fatalf("doctor detail missing contradicting IDs: %q", warnCheck.Detail)
	}

	// Resolving both pairs returns Doctor to StatusPass.
	for _, target := range []struct {
		id      string
		project string
	}{
		{id: a2.ID, project: "proj-a"},
		{id: b1.ID, project: "proj-b"},
	} {
		if _, err := st.ArchiveMemory(ctx, target.project, target.id, ArchiveAuthorityUserRequest, ArchiveReasonOutdated, "resolved in test", "tester", ""); err != nil {
			t.Fatalf("archive %s: %v", target.id, err)
		}
	}
	resolvedReport, err := st.Doctor(false)
	if err != nil {
		t.Fatalf("resolved doctor: %v", err)
	}
	resolvedCheck := findDoctorCheck(t, resolvedReport, "Memory Contradictions")
	if resolvedCheck.Status != StatusPass {
		t.Fatalf("resolved Memory Contradictions status = %s, want pass (%s)", resolvedCheck.Status, resolvedCheck.Message)
	}
}

func TestMemoryContradictsValidationRejectsInvalidTargets(t *testing.T) {
	st := openMemoryStore(t)
	ctx := context.Background()

	other := saveContradictionTestMemory(t, st, "proj-other", "Other project record", "Belongs to another project.", nil)

	t.Run("missing target rejected", func(t *testing.T) {
		env := testMemoryEnvelope("proj", "Missing target", "Points to nonexistent memory.")
		env.Relations = []MemoryRelation{{Type: MemoryRelationContradicts, TargetMemoryID: "mem_missing"}}
		_, _, err := st.SaveMemoryEnvelope(ctx, "proj", env, Provenance{})
		if MemoryCode(err) != MemoryCodeRelationTarget {
			t.Fatalf("err = %v (code %q), want %q", err, MemoryCode(err), MemoryCodeRelationTarget)
		}
	})

	t.Run("cross-project target rejected", func(t *testing.T) {
		env := testMemoryEnvelope("proj", "Cross project", "Points across project boundary.")
		env.Relations = []MemoryRelation{{Type: MemoryRelationContradicts, TargetMemoryID: other.ID}}
		_, _, err := st.SaveMemoryEnvelope(ctx, "proj", env, Provenance{})
		if MemoryCode(err) != MemoryCodeRelationTarget {
			t.Fatalf("err = %v (code %q), want %q", err, MemoryCode(err), MemoryCodeRelationTarget)
		}
	})
}

func findDoctorCheck(t *testing.T, report *DoctorReport, name string) CheckResult {
	t.Helper()
	for _, c := range report.Checks {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("doctor check %q not found in %+v", name, report.Checks)
	return CheckResult{}
}
