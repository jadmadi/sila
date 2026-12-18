package goals

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHeartbeatAndSessionClaimsAvoidFalseDeadPIDStaleWarnings(t *testing.T) {
	currHost, _ := os.Hostname()

	t.Run("CLI heartbeat claim ignores dead PID within inactivity window", func(t *testing.T) {
		prev := SetClaimHeartbeatLiveness(true)
		defer SetClaimHeartbeatLiveness(prev)

		dir := t.TempDir()
		if _, err := CreateGoal(CreateGoalParams{
			RootDir:      dir,
			Slug:         "cli-heartbeat-goal",
			Title:        "CLI Heartbeat Goal",
			FilesToTouch: []string{"main.go"},
		}); err != nil {
			t.Fatalf("CreateGoal: %v", err)
		}

		cl, err := ClaimGoal(dir, "cli-heartbeat-goal", "opencode", "implementing", false)
		if err != nil {
			t.Fatalf("ClaimGoal: %v", err)
		}
		if cl.PID != 0 || cl.LivenessMode != "heartbeat" {
			t.Fatalf("expected CLI claim to use PID=0 and LivenessMode=heartbeat, got pid=%d mode=%q", cl.PID, cl.LivenessMode)
		}

		// Simulate 30 minutes elapsed (past old 15m DeadPIDGracePeriod, well inside 2h inactivity window).
		cl.ClaimedAt = time.Now().UTC().Add(-30 * time.Minute)
		cl.UpdatedAt = time.Now().UTC().Add(-30 * time.Minute)
		if stale, reason, _ := cl.CheckStale(); stale {
			t.Fatalf("heartbeat claim must not be stale after 30m, got reason=%q", reason)
		}

		// Past 2h inactivity timeout, heartbeat claim properly expires.
		cl.UpdatedAt = time.Now().UTC().Add(-3 * time.Hour)
		if stale, reason, _ := cl.CheckStale(); !stale || !strings.Contains(reason, "inactive") {
			t.Fatalf("expected heartbeat claim stale after 3h inactivity, got stale=%v reason=%q", stale, reason)
		}
	})

	t.Run("session-bound claim with exited shell PID is not flagged dead after 30m", func(t *testing.T) {
		dir := t.TempDir()
		goalDir := filepath.Join(dir, "goals", "session-claim")
		if err := os.MkdirAll(goalDir, 0o755); err != nil {
			t.Fatal(err)
		}
		claim := GoalClaim{
			GoalSlug:  "session-claim",
			ClaimedBy: "opencode",
			Agent:     "opencode",
			ClaimedAt: time.Now().UTC().Add(-30 * time.Minute),
			UpdatedAt: time.Now().UTC().Add(-30 * time.Minute),
			Hostname:  currHost,
			PID:       9999999, // Dead short-lived shell wrapper PID
			SessionID: "sess-active-43",
			Status:    "in_progress",
		}
		data, _ := json.MarshalIndent(claim, "", "  ")
		claimPath := filepath.Join(goalDir, "claim.json")
		if err := os.WriteFile(claimPath, data, 0o644); err != nil {
			t.Fatal(err)
		}

		loaded, err := readClaim(claimPath)
		if err != nil {
			t.Fatalf("readClaim: %v", err)
		}
		if loaded.Stale {
			t.Fatalf("session-bound claim must not trigger dead-PID stale warning at 30m, got reason=%q", loaded.StaleReason)
		}
	})
}
