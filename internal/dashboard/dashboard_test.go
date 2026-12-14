package dashboard

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/goals"
	"github.com/jadmadi/sila/internal/store"
)

func runGitDashTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, string(out))
	}
}

func TestDashboardCollectsCanonicalRootAcrossWorktreesAndRejectsMutations(t *testing.T) {
	base := t.TempDir()
	mainRepo := filepath.Join(base, "repo")
	if err := os.MkdirAll(mainRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	runGitDashTest(t, mainRepo, "init", "-b", "main")

	for _, slug := range []string{"ready-goal", "claimed-goal"} {
		gDir := filepath.Join(mainRepo, "goals", slug)
		if err := os.MkdirAll(gDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(gDir, "goal.md"), []byte("# Goal: "+slug+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(gDir, "plan.md"), []byte("# Plan\n- [x] Step 1\n- [ ] Step 2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(gDir, "facts.md"), []byte("# Facts\n- Verified baseline\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGitDashTest(t, mainRepo, "add", "-A")
	runGitDashTest(t, mainRepo, "commit", "-m", "chore: seed canonical goals")

	wtA := filepath.Join(base, "wt-a")
	wtB := filepath.Join(base, "wt-b")
	runGitDashTest(t, mainRepo, "worktree", "add", "--detach", wtA, "HEAD")
	runGitDashTest(t, mainRepo, "worktree", "add", "--detach", wtB, "HEAD")

	// Diverge wtA's local goals/ directory; canonical dashboard reads from wtA
	// and wtB must still report the primary checkout's 2 goals.
	if err := os.MkdirAll(filepath.Join(wtA, "goals", "unmerged-branch-goal"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtA, "goals", "unmerged-branch-goal", "goal.md"), []byte("# Goal: unmerged-branch-goal\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Claim a goal from wtB; shared common-dir claim mirror makes it visible on canonical root.
	if _, _, err := goals.ClaimGoalWithCharter(wtB, "claimed-goal", "codex-agent", "in progress", "sess-wtb", false, goals.ClaimOptions{}); err != nil {
		t.Fatalf("ClaimGoalWithCharter: %v", err)
	}

	dbPath := filepath.Join(base, "sila.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	proj, err := st.EnsureProject(mainRepo)
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 14, 2, 0, 0, 0, time.UTC)
	_, _, err = st.WriteRunScoped("", "t3", "t3", "2026-12-14T01:59:45.000Z", []store.LoadMessage{
		{
			ProjectID:      proj.ID,
			ContentHash:    store.ContentHash("user", "oc msg"),
			TS:             now.Add(-15 * time.Second).Format(time.RFC3339),
			Role:           "user",
			Content:        "oc msg",
			Tool:           "t3/opencode",
			SessionID:      "thread-1",
			SourceLocation: "statev2.sqlite",
			SourceOrder:    1,
		},
		{
			ProjectID:      proj.ID,
			ContentHash:    store.ContentHash("user", "cx msg"),
			TS:             now.Add(-10 * time.Second).Format(time.RFC3339),
			Role:           "user",
			Content:        "cx msg",
			Tool:           "t3/codex",
			SessionID:      "thread-2",
			SourceLocation: "statev2.sqlite",
			SourceOrder:    2,
		},
	})
	st.Close()
	if err != nil {
		t.Fatal(err)
	}

	snapA, err := Collect(dbPath, wtA, time.Now().UTC().Add(12*time.Second))
	if err != nil {
		t.Fatalf("Collect(wtA): %v", err)
	}
	snapB, err := Collect(dbPath, wtB, time.Now().UTC().Add(12*time.Second))
	if err != nil {
		t.Fatalf("Collect(wtB): %v", err)
	}
	if snapA.GoalsRoot != snapB.GoalsRoot {
		t.Fatalf("GoalsRoot diverged: %q vs %q", snapA.GoalsRoot, snapB.GoalsRoot)
	}
	if snapA.Counts.Total != 2 || snapA.Counts.Claimed != 1 || snapA.Counts.Ready != 1 {
		t.Fatalf("unexpected counts from canonical root: %+v", snapA.Counts)
	}
	if len(snapA.ClaimedGoals) != 1 || snapA.ClaimedGoals[0].Slug != "claimed-goal" || snapA.ClaimedGoals[0].Agent != "codex-agent" {
		t.Fatalf("claimed goals missing: %+v", snapA.ClaimedGoals)
	}
	if snapA.LastSync.LastSource != "t3" || snapA.LastSync.Age == "never" {
		t.Fatalf("last sync missing: %+v", snapA.LastSync)
	}

	byTool := map[string]int64{}
	for _, h := range snapA.Harnesses {
		byTool[h.Tool] = h.ProjectMessages
	}
	if byTool["t3"] != 2 || byTool["t3/opencode"] != 1 || byTool["t3/codex"] != 1 {
		t.Fatalf("unexpected harness breakdown: %v", byTool)
	}

	// Verify HTTP handler serves HTML, JSON snapshot, and rejects non-GET/HEAD writes.
	handler := NewHandler(dbPath, wtA)

	getHTML := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7452/", nil)
	recHTML := httptest.NewRecorder()
	handler.ServeHTTP(recHTML, getHTML)
	if recHTML.Code != http.StatusOK || !strings.Contains(recHTML.Body.String(), "sila · continuity dashboard") || !strings.Contains(recHTML.Body.String(), "t3/opencode") {
		t.Fatalf("GET / failed: code=%d body=%s", recHTML.Code, recHTML.Body.String())
	}

	getAPI := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7452/api/snapshot", nil)
	recAPI := httptest.NewRecorder()
	handler.ServeHTTP(recAPI, getAPI)
	if recAPI.Code != http.StatusOK {
		t.Fatalf("GET /api/snapshot code=%d", recAPI.Code)
	}
	var apiSnap Snapshot
	if err := json.Unmarshal(recAPI.Body.Bytes(), &apiSnap); err != nil {
		t.Fatalf("unmarshal /api/snapshot: %v", err)
	}
	if !apiSnap.ReadOnly || apiSnap.Counts.Total != 2 {
		t.Fatalf("unexpected /api/snapshot payload: %+v", apiSnap)
	}

	postReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7452/api/snapshot", strings.NewReader(`{}`))
	recPost := httptest.NewRecorder()
	handler.ServeHTTP(recPost, postReq)
	if recPost.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/snapshot code=%d, want 405 Method Not Allowed", recPost.Code)
	}

	// Verify DNS-rebinding defense: foreign Host headers are rejected with 403 Forbidden.
	rebindReq := httptest.NewRequest(http.MethodGet, "/api/snapshot", nil)
	rebindReq.Host = "evil.attacker.invalid:7452"
	recRebind := httptest.NewRecorder()
	handler.ServeHTTP(recRebind, rebindReq)
	if recRebind.Code != http.StatusForbidden {
		t.Fatalf("foreign Host /api/snapshot code=%d, want 403 Forbidden", recRebind.Code)
	}
}
