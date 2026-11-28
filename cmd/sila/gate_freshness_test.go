package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/store"
)

func initGateFreshnessRepo(t *testing.T) (string, string, *store.Store, string) {
	t.Helper()
	repo := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	git("init", "-b", "main")
	git("config", "user.name", "Tester")
	git("config", "user.email", "tester@example.com")
	if err := os.WriteFile(filepath.Join(repo, "wrangler.jsonc"), []byte(`{"observability":{"enabled":false}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "wrangler.jsonc")
	git("commit", "-m", "init")

	dbPath := filepath.Join(t.TempDir(), "gate_fresh.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	proj, err := st.EnsureProject(repo)
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	return repo, dbPath, st, proj.ID
}

func TestGateFreshnessSentryBlocksStaleHandoffAndStagedFact(t *testing.T) {
	repo, dbPath, st, projID := initGateFreshnessRepo(t)
	defer st.Close()
	t.Setenv("SILA_DB", dbPath)

	// 1. Expired pending handoff fails gateFreshnessSentry.
	if err := st.InsertHandoff(store.Handoff{
		ProjectID: projID,
		Agent:     "agent",
		Branch:    "main",
		Summary:   "No observability changes",
		CreatedAt: time.Now().UTC().Add(-48 * time.Hour).Format(time.RFC3339),
		Status:    string(store.HandoffPending),
	}); err != nil {
		t.Fatal(err)
	}
	got := gateFreshnessSentry(repo)
	if got.Status != "fail" || !strings.Contains(got.Detail, "stale") {
		t.Fatalf("expected stale handoff failure, got %+v", got)
	}

	// 2. Fresh handoff passes.
	if err := st.InsertHandoff(store.Handoff{
		ProjectID: projID,
		Agent:     "agent",
		Branch:    "main",
		Summary:   "Observability verified",
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
		Status:    string(store.HandoffPending),
	}); err != nil {
		t.Fatal(err)
	}
	if got := gateFreshnessSentry(repo); got.Status != "pass" {
		t.Fatalf("expected pass with fresh handoff, got %+v", got)
	}

	// 2b. Durable memo without TTL recorded on a previous commit does NOT block future edits.
	if _, err := st.InsertMemoWithProvenanceAndVisibility(projID, "durable wrangler invariant", "agent", repo, []string{"wrangler.jsonc"}, "", store.VisibilityProject, store.Provenance{}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "wrangler.jsonc"), []byte(`{"observability":{"enabled":true,"head_sampling_rate":1}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = exec.Command("git", "-C", repo, "add", "wrangler.jsonc").Run()
	_ = exec.Command("git", "-C", repo, "commit", "-m", "chore: update wrangler").Run()
	// Refresh handoff to new HEAD so handoff check stays green.
	if err := st.InsertHandoff(store.Handoff{
		ProjectID: projID,
		Agent:     "agent",
		Branch:    "main",
		Summary:   "Updated wrangler",
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
		Status:    string(store.HandoffPending),
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "wrangler.jsonc"), []byte(`{"observability":{"enabled":true,"head_sampling_rate":0.5}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = exec.Command("git", "-C", repo, "add", "wrangler.jsonc").Run()
	if got := gateFreshnessSentry(repo); got.Status != "pass" {
		t.Fatalf("expected durable non-TTL memo not to block subsequent edit, got %+v", got)
	}

	// 3. Stale TTL-bound fact referencing staged file fails gateFreshnessSentry.
	if _, err := st.InsertMemoWithProvenanceAndVisibility(projID, "old wrangler claim", "agent", repo, []string{"wrangler.jsonc"}, "", store.VisibilityProject, store.Provenance{
		TTLSeconds: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.Exec(`UPDATE facts SET refs_checked_at = ?, first_seen = ? WHERE project_id = ?`,
		time.Now().UTC().Add(-2*time.Hour).Format(time.RFC3339),
		time.Now().UTC().Add(-2*time.Hour).Format(time.RFC3339),
		projID); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "wrangler.jsonc"), []byte(`{"observability":{"enabled":true}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = exec.Command("git", "-C", repo, "add", "wrangler.jsonc").Run()
	if got := gateFreshnessSentry(repo); got.Status != "fail" || !strings.Contains(got.Detail, "stale") {
		t.Fatalf("expected stale staged-file fact failure, got %+v", got)
	}
}
