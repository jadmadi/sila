package main

import (
	"strings"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/store"
)

func TestGateFreshnessIgnoresOtherBranchHandoff(t *testing.T) {
	repo, dbPath, st, projID := initGateFreshnessRepo(t)
	defer st.Close()
	t.Setenv("SILA_DB", dbPath)

	// A stale pending handoff on another branch must not block the current branch.
	if err := st.InsertHandoff(store.Handoff{
		ProjectID: projID,
		Agent:     "agent",
		Branch:    "feature/other",
		Summary:   "Stale work on another branch",
		CreatedAt: time.Now().UTC().Add(-48 * time.Hour).Format(time.RFC3339),
		Status:    string(store.HandoffPending),
	}); err != nil {
		t.Fatal(err)
	}
	if got := gateFreshnessSentry(repo); got.Status != "pass" {
		t.Fatalf("other-branch stale handoff must not fail gate, got %+v", got)
	}

	// A stale pending handoff on the current branch still fails with remediation.
	if err := st.InsertHandoff(store.Handoff{
		ProjectID: projID,
		Agent:     "agent",
		Branch:    "main",
		Summary:   "Stale work on main",
		CreatedAt: time.Now().UTC().Add(-48 * time.Hour).Format(time.RFC3339),
		Status:    string(store.HandoffPending),
	}); err != nil {
		t.Fatal(err)
	}
	got := gateFreshnessSentry(repo)
	if got.Status != "fail" || !strings.Contains(got.Detail, "stale") {
		t.Fatalf("current-branch stale handoff must fail gate, got %+v", got)
	}
	if !strings.Contains(got.Remediation, "sila handoff resolve") {
		t.Fatalf("expected resolve remediation, got %+v", got)
	}
}
