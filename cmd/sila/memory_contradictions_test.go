package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jadmadi/sila/internal/render"
	"github.com/jadmadi/sila/internal/store"
)

func TestMemoryCLIContradictedByShowAndList(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "contradict-cli.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	mkEnv := func(title, summary string, rels []store.MemoryRelation) *store.MemoryEnvelope {
		return &store.MemoryEnvelope{
			SchemaVersion: store.MemorySchemaVersion,
			ProjectID:     "cli-proj",
			Kind:          store.MemoryKindArchitectureDecision,
			Title:         title,
			Summary:       summary,
			Assertions: []store.MemoryAssertion{{
				ID:            "A-001",
				AssertionType: store.MemoryAssertionNormative,
				Predicate:     "recommends",
				Statement:     summary,
				Subject:       store.MemorySubject{ContextEntity: "project", Value: "cli-proj"},
				Object:        store.MemoryObject{Literal: &store.MemoryLiteral{Type: "string", Value: title}},
				Confidence:    0.8,
				Importance:    4,
				EvidenceRefs:  []string{"E-001"},
			}},
			Evidence: []store.MemoryEvidence{{
				ID:      "E-001",
				Kind:    store.MemoryEvidenceAgentInitiated,
				Locator: store.MemoryLocator{},
				Summary: "Recorded by CLI contradiction test.",
			}},
			Relations: rels,
		}
	}

	recA, _, err := st.SaveMemoryEnvelope(ctx, "cli-proj", mkEnv("Policy A", "Use option A.", nil), store.Provenance{})
	if err != nil {
		t.Fatalf("save A: %v", err)
	}
	recB, _, err := st.SaveMemoryEnvelope(ctx, "cli-proj", mkEnv("Policy B", "Use option B.", []store.MemoryRelation{
		{Type: store.MemoryRelationContradicts, TargetMemoryID: recA.ID},
	}), store.Provenance{})
	if err != nil {
		t.Fatalf("save B: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	ui := render.New(os.Stdout, true)

	// 1. memory show --json emits computed contradicted_by on target.
	showJSON := captureStdout(t, func() {
		runMemory(ui, dbPath, "cli-proj", "", "72h", "", "", "tester", 50, false, true, false, memoryLifecycleOptions{}, []string{"show", recA.ID})
	})
	var shown store.MemoryRecord
	if err := json.Unmarshal([]byte(showJSON), &shown); err != nil {
		t.Fatalf("decode show JSON: %v\n%s", err, showJSON)
	}
	if len(shown.ContradictedBy) != 1 || shown.ContradictedBy[0] != recB.ID {
		t.Fatalf("shown.ContradictedBy = %v, want [%s]", shown.ContradictedBy, recB.ID)
	}

	// 2. Human memory show renders contradicted_by line.
	showText := captureStdout(t, func() {
		runMemory(ui, dbPath, "cli-proj", "", "72h", "", "", "tester", 50, false, false, false, memoryLifecycleOptions{}, []string{"show", recA.ID})
	})
	if !strings.Contains(showText, "contradicted_by "+recB.ID) {
		t.Fatalf("show text missing contradicted_by line:\n%s", showText)
	}

	// 3. memory list --json includes contradicted_by and summary.contradicted.
	listJSON := captureStdout(t, func() {
		runMemory(ui, dbPath, "cli-proj", "", "72h", "", "", "tester", 50, false, true, false, memoryLifecycleOptions{}, []string{"list"})
	})
	var listed struct {
		Memories []store.MemoryRecord `json:"memories"`
		Summary  store.MemoryStats    `json:"summary"`
	}
	if err := json.Unmarshal([]byte(listJSON), &listed); err != nil {
		t.Fatalf("decode list JSON: %v\n%s", err, listJSON)
	}
	if len(listed.Memories) != 2 {
		t.Fatalf("expected 2 listed memories, got %d", len(listed.Memories))
	}
	byID := make(map[string]store.MemoryRecord, len(listed.Memories))
	for _, m := range listed.Memories {
		byID[m.ID] = m
	}
	if got := byID[recA.ID].ContradictedBy; len(got) != 1 || got[0] != recB.ID {
		t.Fatalf("list recA.ContradictedBy = %v, want [%s]", got, recB.ID)
	}
	if got := byID[recB.ID].ContradictedBy; len(got) != 0 {
		t.Fatalf("list recB.ContradictedBy = %v, want empty", got)
	}
	if listed.Summary.Contradicted != 1 {
		t.Fatalf("summary.contradicted = %d, want 1", listed.Summary.Contradicted)
	}

	// 4. Human memory list renders contradicted marker on recA's row and exact summary counter.
	listText := captureStdout(t, func() {
		runMemory(ui, dbPath, "cli-proj", "", "72h", "", "", "tester", 50, false, false, false, memoryLifecycleOptions{}, []string{"list"})
	})
	var recALine, recBLine, summaryLine string
	for _, line := range strings.Split(listText, "\n") {
		if strings.Contains(line, " "+recA.ID+" ") {
			recALine = line
		}
		if strings.Contains(line, " "+recB.ID+" ") {
			recBLine = line
		}
		if strings.Contains(line, "grounded=") {
			summaryLine = line
		}
	}
	if recALine == "" || recBLine == "" {
		t.Fatalf("missing expected rows in list output (recA=%q recB=%q):\n%s", recALine, recBLine, listText)
	}
	if !strings.Contains(recALine, "[contradicted_by:"+recB.ID+"]") {
		t.Fatalf("recA row missing contradiction marker: %q\nfull output:\n%s", recALine, listText)
	}
	if strings.Contains(recBLine, "[contradicted_by:") {
		t.Fatalf("recB row unexpectedly carried contradiction marker: %q", recBLine)
	}
	if !strings.HasSuffix(strings.TrimSpace(summaryLine), " contradicted=1") {
		t.Fatalf("summary line missing exact contradicted=1 counter: %q", summaryLine)
	}
}
