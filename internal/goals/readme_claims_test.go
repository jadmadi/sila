package goals

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/render"
)

func TestSyncReadmeUsesDeterministicUTCClaimTimestamp(t *testing.T) {
	root := t.TempDir()
	goalDir := filepath.Join(root, "goals", "alpha-claim")
	if err := os.MkdirAll(goalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte("# Goal: Alpha Claim\n\n## Files to Touch\n- alpha.go\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	claimedAt := time.Date(2026, 12, 17, 20, 51, 30, 0, time.UTC)
	res := &AuditResult{
		Project:    "demo",
		ProjectDir: root,
		Goals: []Goal{
			{
				Slug:        "alpha-claim",
				Title:       "Alpha Claim",
				Status:      "claimed",
				Independent: true,
				Tier:        "immediate",
				Claim: &GoalClaim{
					GoalSlug:    "alpha-claim",
					ClaimedBy:   "agent-a",
					Status:      "in_progress",
					Note:        "working on parser",
					ClaimedAt:   claimedAt,
					Stale:       true,
					StaleReason: "inactive for >42m0s",
				},
			},
		},
	}

	if err := SyncReadmeWithOpts(root, res, SyncReadmeOptions{}); err != nil {
		t.Fatalf("SyncReadmeWithOpts failed: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(root, "goals", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	readme := string(data)

	if strings.Contains(readme, " ago") {
		t.Fatalf("goals/README.md must not contain relative 'ago' durations:\n%s", readme)
	}
	if strings.Contains(readme, "42m0s") {
		t.Fatalf("goals/README.md must not contain ticking StaleReason durations:\n%s", readme)
	}
	if !strings.Contains(readme, "2026-12-17 20:51Z") {
		t.Fatalf("goals/README.md missing deterministic UTC timestamp '2026-12-17 20:51Z':\n%s", readme)
	}
	if !strings.Contains(readme, "⚠️ (stale)") {
		t.Fatalf("goals/README.md missing static stale marker:\n%s", readme)
	}

	// Changing only the ticking StaleReason string (simulating time passing) must
	// still pass CheckReadmeSync with zero diff.
	res.Goals[0].Claim.StaleReason = "inactive for >99m0s"
	if err := CheckReadmeSync(root, res); err != nil {
		t.Fatalf("CheckReadmeSync drifted when only elapsed time changed: %v", err)
	}

	// Terminal output still shows human-friendly relative "ago" durations.
	origStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	ui := render.New(w, true)
	PrintAuditTable(ui, res, "")
	_ = w.Close()
	os.Stdout = origStdout
	termOut, err := io.ReadAll(r)
	_ = r.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(termOut), "ago") {
		t.Fatalf("expected terminal output to retain relative 'ago' duration:\n%s", string(termOut))
	}
}
