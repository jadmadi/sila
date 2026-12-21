package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/render"
	"github.com/jadmadi/sila/internal/store"
)

func TestHandoffLifecycleCLIListResolvePrune(t *testing.T) {
	resetOutputModes(t)
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "handoff-lifecycle.db")
	ui := render.New(os.Stdout, true)

	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	p1, err := st.EnsureProject(filepath.Join(tmp, "repo-one"))
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	p2, err := st.EnsureProject(filepath.Join(tmp, "repo-two"))
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	now := time.Now().UTC()
	old := now.Add(-48 * time.Hour).Format(time.RFC3339)
	fresh := now.Add(-time.Minute).Format(time.RFC3339)
	if err := st.InsertHandoff(store.Handoff{
		ID: "hoff_cli_p1", ProjectID: p1.ID, Agent: "agent", Branch: "main",
		Summary: "p1 pending", CreatedAt: fresh, Status: string(store.HandoffPending),
	}); err != nil {
		st.Close()
		t.Fatal(err)
	}
	if err := st.InsertHandoff(store.Handoff{
		ID: "hoff_cli_p2_old", ProjectID: p2.ID, Agent: "agent", Branch: "main",
		Summary: "p2 stale", CreatedAt: old, Status: string(store.HandoffPending),
	}); err != nil {
		st.Close()
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	statusOf := func(id string) string {
		t.Helper()
		q, err := store.OpenRO(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		defer q.Close()
		h, err := q.GetHandoff(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		return h.Status
	}

	// list --all-projects includes records from both projects.
	out := captureStdout(t, func() {
		runHandoffWithOptions(ui, dbPath, "", "", "", "", "", "", true, false, handoffRunOptions{
			allProjects: true,
			status:      "all",
		}, []string{"list"})
	})
	var listed []store.Handoff
	if err := json.Unmarshal([]byte(out), &listed); err != nil {
		t.Fatalf("list json: %v\n%s", err, out)
	}
	if len(listed) != 2 {
		t.Fatalf("all-projects list len=%d, want 2\n%s", len(listed), out)
	}
	seen := map[string]bool{}
	for _, h := range listed {
		seen[h.ProjectID] = true
	}
	if !seen[p1.ID] || !seen[p2.ID] {
		t.Fatalf("all-projects list missing project rows: %+v", listed)
	}

	// resolve --all --dry-run --project=p1 previews without mutating.
	out = captureStdout(t, func() {
		runHandoffWithOptions(ui, dbPath, p1.ID, "", "", "", "", "", true, false, handoffRunOptions{
			all:    true,
			dryRun: true,
		}, []string{"resolve"})
	})
	var resolveDry map[string]any
	if err := json.Unmarshal([]byte(out), &resolveDry); err != nil {
		t.Fatalf("resolve dry-run json: %v\n%s", err, out)
	}
	if resolveDry["dry_run"] != true || resolveDry["matched"].(float64) != 1 || resolveDry["resolved"].(float64) != 0 {
		t.Fatalf("unexpected resolve dry-run payload: %s", out)
	}
	if got := statusOf("hoff_cli_p1"); got != string(store.HandoffPending) {
		t.Fatalf("resolve dry-run mutated status to %q", got)
	}

	// resolve --all resolves only the requested project scope.
	out = captureStdout(t, func() {
		runHandoffWithOptions(ui, dbPath, p1.ID, "", "", "", "", "", true, false, handoffRunOptions{
			all: true,
		}, []string{"resolve"})
	})
	if err := json.Unmarshal([]byte(out), &resolveDry); err != nil {
		t.Fatalf("resolve json: %v\n%s", err, out)
	}
	if resolveDry["resolved"].(float64) != 1 {
		t.Fatalf("expected one resolved row: %s", out)
	}
	if got := statusOf("hoff_cli_p1"); got != string(store.HandoffResolved) {
		t.Fatalf("hoff_cli_p1 status=%q, want resolved", got)
	}
	if got := statusOf("hoff_cli_p2_old"); got != string(store.HandoffPending) {
		t.Fatalf("project-scoped resolve touched p2 status=%q", got)
	}

	// resolve --all --stale resolves only expired active handoffs.
	out = captureStdout(t, func() {
		runHandoffWithOptions(ui, dbPath, "", "", "", "", "", "", true, false, handoffRunOptions{
			all:   true,
			stale: true,
		}, []string{"resolve"})
	})
	if err := json.Unmarshal([]byte(out), &resolveDry); err != nil {
		t.Fatalf("resolve stale json: %v\n%s", err, out)
	}
	if resolveDry["matched"].(float64) != 1 || resolveDry["resolved"].(float64) != 1 {
		t.Fatalf("expected one stale resolve: %s", out)
	}
	if got := statusOf("hoff_cli_p2_old"); got != string(store.HandoffResolved) {
		t.Fatalf("hoff_cli_p2_old status=%q, want resolved", got)
	}

	// Seed expired and fresh pending handoffs for prune.
	st, err = store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.InsertHandoff(store.Handoff{
		ID: "hoff_cli_prune_old", ProjectID: p1.ID, Agent: "agent", Branch: "old",
		Summary: "old pending", CreatedAt: old, Status: string(store.HandoffPending),
	}); err != nil {
		st.Close()
		t.Fatal(err)
	}
	if err := st.InsertHandoff(store.Handoff{
		ID: "hoff_cli_prune_fresh", ProjectID: p2.ID, Agent: "agent", Branch: "fresh",
		Summary: "fresh pending", CreatedAt: fresh, Status: string(store.HandoffPending),
	}); err != nil {
		st.Close()
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	out = captureStdout(t, func() {
		runHandoffWithOptions(ui, dbPath, "", "", "", "", "", "", true, false, handoffRunOptions{
			dryRun: true,
		}, []string{"prune"})
	})
	var prunePayload map[string]any
	if err := json.Unmarshal([]byte(out), &prunePayload); err != nil {
		t.Fatalf("prune dry-run json: %v\n%s", err, out)
	}
	if prunePayload["dry_run"] != true || prunePayload["matched"].(float64) != 1 || prunePayload["pruned"].(float64) != 0 {
		t.Fatalf("unexpected prune dry-run payload: %s", out)
	}

	out = captureStdout(t, func() {
		runHandoffWithOptions(ui, dbPath, "", "", "", "", "", "", true, false, handoffRunOptions{}, []string{"prune"})
	})
	if err := json.Unmarshal([]byte(out), &prunePayload); err != nil {
		t.Fatalf("prune json: %v\n%s", err, out)
	}
	if prunePayload["matched"].(float64) != 1 || prunePayload["pruned"].(float64) != 1 {
		t.Fatalf("expected one pruned handoff: %s", out)
	}
	if got := statusOf("hoff_cli_prune_old"); got != string(store.HandoffSuperseded) {
		t.Fatalf("expired prune status=%q, want superseded", got)
	}
	if got := statusOf("hoff_cli_prune_fresh"); got != string(store.HandoffPending) {
		t.Fatalf("fresh prune status=%q, want pending", got)
	}
}
