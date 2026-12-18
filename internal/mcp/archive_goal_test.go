package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jadmadi/sila/internal/goals"
	"github.com/jadmadi/sila/internal/store"
)

func runGitForArchiveMCPTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, string(out))
	}
}

func callMCPToolForTest(t *testing.T, st *store.Store, toolName string, args map[string]any) JSONRPCResponse {
	t.Helper()
	reqObj := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      toolName,
			"arguments": args,
		},
	}
	payload, err := json.Marshal(reqObj)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	srv := NewServer(st, strings.NewReader(string(payload)+"\n"), &out)
	if err := srv.Run(); err != nil {
		t.Fatalf("srv.Run: %v", err)
	}
	var resp JSONRPCResponse
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response %q: %v", out.String(), err)
	}
	return resp
}

func TestGoalLifecycleMCPParity(t *testing.T) {
	defs := ToolDefinitions()
	byName := make(map[string]bool, len(defs))
	for _, d := range defs {
		byName[d.Name] = true
	}
	required := []string{
		"list_goals",
		"create_goal",
		"claim_goal",
		"report_goal",
		"update_goal",
		"certify_goal",
		"archive_goal",
		"supersede_goal",
	}
	for _, name := range required {
		if _, ok := byName[name]; !ok {
			t.Errorf("goal lifecycle MCP tool %q is missing from ToolDefinitions()", name)
		}
	}
	if cat := toolCategories["archive_goal"]; cat != ToolCategoryCollab {
		t.Errorf("archive_goal category = %q, want %q", cat, ToolCategoryCollab)
	}
	continuity := FilterToolsByProfile(defs, ProfileContinuity)
	if len(continuity) != ContinuityToolCount {
		t.Fatalf("continuity profile count = %d, want %d", len(continuity), ContinuityToolCount)
	}
	for _, d := range continuity {
		if d.Name == "archive_goal" {
			t.Errorf("archive_goal must not expand the default 10-tool continuity profile")
		}
	}
}

func TestArchiveGoalMCPDryRunLiveAndErrors(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "sila.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	repo := t.TempDir()
	runGitForArchiveMCPTest(t, repo, "init", "-b", "main")

	// Create an implemented, certified goal and a pending goal.
	doneSlug := "done-goal"
	doneDir := filepath.Join(repo, "goals", doneSlug)
	pendingDir := filepath.Join(repo, "goals", "pending-goal")
	if err := os.MkdirAll(doneDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(pendingDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(doneDir, "goal.md"), []byte("# Goal: Done Goal\n\n## Files to Touch\n- done.go\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(doneDir, "plan.md"), []byte("# Plan\n\n- [x] Done\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pendingDir, "goal.md"), []byte("# Goal: Pending Goal\n\n## Files to Touch\n- pending.go\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "done.go"), []byte("package demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitForArchiveMCPTest(t, repo, "add", ".")
	runGitForArchiveMCPTest(t, repo, "commit", "-m", fmt.Sprintf("feat: implement done goal (goals/%s/goal.md)", doneSlug))

	// Certify the done goal and commit certification receipts so git safety checks pass.
	evPath := filepath.Join(doneDir, "evidence.md")
	if err := os.WriteFile(evPath, []byte("# Evidence\n\nVerdict: PASS\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	goals.SetMarkdownEvidenceVerifier(func(_, _, _ string, _ []byte) error { return nil })
	t.Cleanup(func() { goals.SetMarkdownEvidenceVerifier(nil) })
	if _, err := goals.CertifyGoalWithOptions(repo, doneSlug, evPath, "reviewer", "ok", goals.CertifyOptions{
		NoMemory: true,
		Reason:   "unit test",
	}); err != nil {
		t.Fatalf("CertifyGoalWithOptions: %v", err)
	}
	runGitForArchiveMCPTest(t, repo, "add", ".")
	runGitForArchiveMCPTest(t, repo, "commit", "-m", "chore(goals): certify done-goal")

	// 1. Missing slugs returns -32602.
	respMissing := callMCPToolForTest(t, st, "archive_goal", map[string]any{"project": repo})
	if respMissing.Error == nil || respMissing.Error.Code != -32602 {
		t.Fatalf("expected -32602 for missing slugs, got %+v", respMissing)
	}

	// 2. Pending goal fails with -32603.
	respPending := callMCPToolForTest(t, st, "archive_goal", map[string]any{
		"slugs":   []string{"pending-goal"},
		"project": repo,
	})
	if respPending.Error == nil || respPending.Error.Code != -32603 {
		t.Fatalf("expected -32603 for pending goal, got %+v", respPending)
	}

	// 3. Dry run succeeds without deleting goal directory.
	respDry := callMCPToolForTest(t, st, "archive_goal", map[string]any{
		"slugs":   []string{doneSlug},
		"dry_run": true,
		"project": repo,
	})
	if respDry.Error != nil {
		t.Fatalf("dry_run archive_goal failed: %+v", respDry.Error)
	}
	if _, err := os.Stat(doneDir); err != nil {
		t.Fatalf("dry_run must keep %s on disk: %v", doneDir, err)
	}

	// 4. Live archive writes GOALS_LOG.md and removes goal directory.
	respLive := callMCPToolForTest(t, st, "archive_goal", map[string]any{
		"slugs":   []string{doneSlug},
		"project": repo,
	})
	if respLive.Error != nil {
		t.Fatalf("live archive_goal failed: %+v", respLive.Error)
	}
	if _, err := os.Stat(doneDir); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be removed after live archive, err=%v", doneDir, err)
	}
	logBytes, err := os.ReadFile(filepath.Join(repo, "goals", "GOALS_LOG.md"))
	if err != nil {
		t.Fatalf("read GOALS_LOG.md: %v", err)
	}
	if !strings.Contains(string(logBytes), doneSlug) {
		t.Fatalf("GOALS_LOG.md missing %q:\n%s", doneSlug, string(logBytes))
	}
}
