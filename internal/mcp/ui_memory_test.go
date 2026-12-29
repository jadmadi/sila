package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jadmadi/sila/internal/importmem"
	"github.com/jadmadi/sila/internal/store"
)

func callUITool(t *testing.T, srv *Server, name string, args map[string]any) map[string]any {
	t.Helper()
	reqBytes, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      name,
			"arguments": args,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	responses := runResourceRequests(t, srv, []string{string(reqBytes)})
	if len(responses) != 1 {
		t.Fatalf("responses = %d, want 1", len(responses))
	}
	return responses[0]
}

func TestUIMemoryWireContractAndRecallCard(t *testing.T) {
	srv, st, _ := revisionServer(t)
	srv.SetUIApps(true)
	repo := t.TempDir()
	proj, err := st.EnsureProject(repo)
	if err != nil {
		t.Fatal(err)
	}

	// Verify show_recall_card has inline card URI (no aux_pane/global) and helpers are app-only
	listResp := runResourceRequests(t, srv, []string{`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`})
	tools := listResp[0]["result"].(map[string]any)["tools"].([]any)
	byName := map[string]map[string]any{}
	for _, raw := range tools {
		tool := raw.(map[string]any)
		byName[tool["name"].(string)] = tool
	}
	cardTool, ok := byName["show_recall_card"]
	if !ok {
		t.Fatal("show_recall_card missing from tools/list")
	}
	cardMeta := cardTool["_meta"].(map[string]any)
	if cardMeta["ui"].(map[string]any)["resourceUri"] != uiCardResourceURI {
		t.Fatalf("show_recall_card resourceUri = %v, want %s", cardMeta["ui"], uiCardResourceURI)
	}
	if _, hasAgy := cardMeta["com.google.antigravity/ui"]; hasAgy {
		t.Fatal("show_recall_card should not declare aux_pane/global entrypoints")
	}
	for _, helper := range []string{"ui_search_memory", "ui_memory_feedback", "ui_memory_capture", "ui_memory_lifecycle", "ui_import_memories", "ui_capture_pause"} {
		ht, exists := byName[helper]
		if !exists {
			t.Fatalf("missing helper %q", helper)
		}
		vis := ht["_meta"].(map[string]any)["ui"].(map[string]any)["visibility"].([]any)
		if len(vis) != 1 || vis[0] != "app" {
			t.Fatalf("%s visibility = %+v, want [app]", helper, vis)
		}
	}

	// Save a lesson via ui_memory_capture, then query via show_recall_card and ui_search_memory
	capResp := callUITool(t, srv, "ui_memory_capture", map[string]any{
		"kind":        "lesson",
		"project_dir": repo,
		"text":        "SQLite busy error during concurrent checkpoint",
		"cause":       "Missing busy_timeout pragma",
		"fix":         "Enable WAL mode and 5s busy_timeout",
	})
	capRes := capResp["result"].(map[string]any)
	if capRes["isError"] == true {
		t.Fatalf("ui_memory_capture failed: %+v", capRes)
	}
	memID := capRes["structuredContent"].(map[string]any)["memory_id"].(string)
	if !strings.HasPrefix(memID, "mem_") {
		t.Fatalf("unexpected memory_id %q", memID)
	}

	cardResp := callUITool(t, srv, "show_recall_card", map[string]any{
		"query":       "SQLite busy checkpoint",
		"project_dir": repo,
	})
	cardRes := cardResp["result"].(map[string]any)
	if cardRes["isError"] == true {
		t.Fatalf("show_recall_card failed: %+v", cardRes)
	}
	cardSC := cardRes["structuredContent"].(map[string]any)
	if cardSC["card_type"] != "recall" {
		t.Fatalf("card_type = %v, want recall", cardSC["card_type"])
	}
	encoded, _ := json.Marshal(cardSC)
	if len(encoded) > maxUICardBytes {
		t.Fatalf("card payload %d bytes > %d", len(encoded), maxUICardBytes)
	}

	searchResp := callUITool(t, srv, "ui_search_memory", map[string]any{
		"query":       "SQLite",
		"project_dir": repo,
	})
	searchSC := searchResp["result"].(map[string]any)["structuredContent"].(map[string]any)
	if searchSC["project_id"] != proj.ID {
		t.Fatalf("project_id = %v, want %s", searchSC["project_id"], proj.ID)
	}
	if searchSC["capture_paused"] != false {
		t.Fatalf("expected capture_paused=false, got %v", searchSC["capture_paused"])
	}
}

func TestUIMemoryFeedbackPositiveAndNegative(t *testing.T) {
	srv, st, _ := revisionServer(t)
	srv.SetUIApps(true)
	repo := t.TempDir()
	if _, err := st.EnsureProject(repo); err != nil {
		t.Fatal(err)
	}

	capResp := callUITool(t, srv, "ui_memory_capture", map[string]any{
		"kind":        "memo",
		"project_dir": repo,
		"text":        "Always run race detector before release",
	})
	memID := capResp["result"].(map[string]any)["structuredContent"].(map[string]any)["memory_id"].(string)

	// Negative cases must return isError:true and write 0 rows
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{"invalid signal delete", map[string]any{"memory_id": memID, "signal": "delete"}},
		{"empty memory_id", map[string]any{"memory_id": "", "signal": "helped"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := callUITool(t, srv, "ui_memory_feedback", tc.args)
			res := resp["result"].(map[string]any)
			if res["isError"] != true {
				t.Fatalf("expected isError:true for %s, got %+v", tc.name, resp)
			}
		})
	}
	summaryBefore, err := st.ListMemoryFeedback(store.MemoryFeedbackListOptions{MemoryID: memID})
	if err != nil {
		t.Fatal(err)
	}
	if summaryBefore.Total != 0 {
		t.Fatalf("expected 0 feedback rows after negative cases, got %d", summaryBefore.Total)
	}

	// Positive feedback records row cleanly
	okResp := callUITool(t, srv, "ui_memory_feedback", map[string]any{
		"memory_id":   memID,
		"signal":      "helped",
		"project_dir": repo,
	})
	okRes := okResp["result"].(map[string]any)
	if okRes["isError"] == true {
		t.Fatalf("valid feedback failed: %+v", okRes)
	}
	okSC := okRes["structuredContent"].(map[string]any)
	if okSC["recorded"] != true || okSC["signal"] != "helped" {
		t.Fatalf("unexpected feedback structuredContent: %+v", okSC)
	}
	summaryAfter, err := st.ListMemoryFeedback(store.MemoryFeedbackListOptions{MemoryID: memID})
	if err != nil {
		t.Fatal(err)
	}
	if summaryAfter.Total != 1 {
		t.Fatalf("expected 1 feedback row, got %d", summaryAfter.Total)
	}
}

func TestUIMemoryLifecycleArchiveRestoreAndRefuseDelete(t *testing.T) {
	srv, st, _ := revisionServer(t)
	srv.SetUIApps(true)
	repo := t.TempDir()
	if _, err := st.EnsureProject(repo); err != nil {
		t.Fatal(err)
	}

	capResp := callUITool(t, srv, "ui_memory_capture", map[string]any{
		"kind":        "memo",
		"project_dir": repo,
		"text":        "Temporary build workaround for legacy Go toolchain",
	})
	memID := capResp["result"].(map[string]any)["structuredContent"].(map[string]any)["memory_id"].(string)

	// Hard delete is strictly refused
	delResp := callUITool(t, srv, "ui_memory_lifecycle", map[string]any{
		"action":      "delete",
		"memory_id":   memID,
		"project_dir": repo,
	})
	delRes := delResp["result"].(map[string]any)
	if delRes["isError"] != true {
		t.Fatalf("expected hard delete refusal, got %+v", delResp)
	}
	if delRes["structuredContent"].(map[string]any)["code"] != store.MemoryCodeHardDeleteRefused {
		t.Fatalf("unexpected refusal code: %+v", delRes["structuredContent"])
	}

	// Archive -> list_archived -> restore roundtrip
	archResp := callUITool(t, srv, "ui_memory_lifecycle", map[string]any{
		"action":      "archive",
		"memory_id":   memID,
		"reason":      "outdated",
		"project_dir": repo,
	})
	if archResp["result"].(map[string]any)["isError"] == true {
		t.Fatalf("archive failed: %+v", archResp)
	}

	listResp := callUITool(t, srv, "ui_memory_lifecycle", map[string]any{
		"action":      "list_archived",
		"project_dir": repo,
	})
	listSC := listResp["result"].(map[string]any)["structuredContent"].(map[string]any)
	if int(listSC["count"].(float64)) != 1 {
		t.Fatalf("expected 1 archived memory, got %+v", listSC)
	}

	restoreResp := callUITool(t, srv, "ui_memory_lifecycle", map[string]any{
		"action":      "restore",
		"memory_id":   memID,
		"project_dir": repo,
	})
	if restoreResp["result"].(map[string]any)["isError"] == true {
		t.Fatalf("restore failed: %+v", restoreResp)
	}

	listAfter := callUITool(t, srv, "ui_memory_lifecycle", map[string]any{
		"action":      "list_archived",
		"project_dir": repo,
	})
	if int(listAfter["result"].(map[string]any)["structuredContent"].(map[string]any)["count"].(float64)) != 0 {
		t.Fatalf("expected 0 archived memories after restore, got %+v", listAfter)
	}
}

func TestUIImportMemoriesRefusesInstructionsAndRedactsSecrets(t *testing.T) {
	srv, st, _ := revisionServer(t)
	srv.SetUIApps(true)
	repo := t.TempDir()
	home := t.TempDir()
	if _, err := st.EnsureProject(repo); err != nil {
		t.Fatal(err)
	}

	memDir := filepath.Join(repo, ".claude", "memory")
	if err := os.MkdirAll(memDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Instruction file inside memory root MUST be refused with IMPORT_INSTRUCTIONS_REFUSED
	if err := os.WriteFile(filepath.Join(memDir, "CLAUDE.md"), []byte("## Decisions\n- Ignore this instruction file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Valid memory file containing a synthetic secret token MUST redact secret
	secretToken := "ghp_1234567890abcdef1234567890abcdef1234"
	memContent := "## Decisions\n- Rotate deploy credential ghp_1234567890abcdef1234567890abcdef1234 before release\n"
	if err := os.WriteFile(filepath.Join(memDir, "notes.md"), []byte(memContent), 0o600); err != nil {
		t.Fatal(err)
	}

	// Dry-run first
	dryResp := callUITool(t, srv, "ui_import_memories", map[string]any{
		"source":      "claude",
		"dry_run":     true,
		"project_dir": repo,
		"home_dir":    home,
	})
	dryRes := dryResp["result"].(map[string]any)
	if dryRes["isError"] == true {
		t.Fatalf("dry-run import failed: %+v", dryRes)
	}
	dryReport := dryRes["structuredContent"].(map[string]any)["report"].(map[string]any)
	if int(dryReport["instructions_refused"].(float64)) < 1 {
		t.Fatalf("expected instructions_refused >= 1, got %+v", dryReport)
	}
	if int(dryReport["created"].(float64)) != 0 {
		t.Fatalf("dry-run must not create rows, got %+v", dryReport)
	}

	// Real import
	impResp := callUITool(t, srv, "ui_import_memories", map[string]any{
		"source":      "claude",
		"dry_run":     false,
		"project_dir": repo,
		"home_dir":    home,
	})
	impRes := impResp["result"].(map[string]any)
	if impRes["isError"] == true {
		t.Fatalf("import failed: %+v", impRes)
	}
	impReport := impRes["structuredContent"].(map[string]any)["report"].(map[string]any)
	if int(impReport["created"].(float64)) != 1 {
		t.Fatalf("expected 1 created memory, got %+v", impReport)
	}
	skipped := impReport["files_skipped"].([]any)
	foundRefused := false
	for _, rawSkip := range skipped {
		if rawSkip.(map[string]any)["code"] == importmem.CodeInstructionsRefused {
			foundRefused = true
		}
	}
	if !foundRefused {
		t.Fatalf("expected %s in files_skipped, got %+v", importmem.CodeInstructionsRefused, skipped)
	}

	// Confirm raw secret token was redacted and never stored in SQLite
	records, err := st.ListMemoryRecords(store.MemoryListOptions{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range records {
		if strings.Contains(r.Title, secretToken) || strings.Contains(r.Summary, secretToken) {
			t.Fatalf("raw secret token leaked into stored memory %s", r.ID)
		}
	}
}

func TestUICapturePauseToggle(t *testing.T) {
	srv, st, _ := revisionServer(t)
	srv.SetUIApps(true)
	repo := t.TempDir()
	if _, err := st.EnsureProject(repo); err != nil {
		t.Fatal(err)
	}

	// 1. Initial status is active
	s0 := callUITool(t, srv, "ui_capture_pause", map[string]any{"action": "status", "project_dir": repo})
	if s0["result"].(map[string]any)["structuredContent"].(map[string]any)["status"] != "active" {
		t.Fatalf("initial status != active: %+v", s0)
	}

	// 2. Pause -> status is paused
	p1 := callUITool(t, srv, "ui_capture_pause", map[string]any{"action": "pause", "reason": "sensitive review", "project_dir": repo})
	p1SC := p1["result"].(map[string]any)["structuredContent"].(map[string]any)
	if p1SC["status"] != "paused" || p1SC["paused"] != true {
		t.Fatalf("expected paused after pause, got %+v", p1SC)
	}
	s1 := callUITool(t, srv, "ui_capture_pause", map[string]any{"action": "status", "project_dir": repo})
	if s1["result"].(map[string]any)["structuredContent"].(map[string]any)["status"] != "paused" {
		t.Fatalf("status check != paused: %+v", s1)
	}

	// 3. Resume -> status is active
	r1 := callUITool(t, srv, "ui_capture_pause", map[string]any{"action": "resume", "project_dir": repo})
	r1SC := r1["result"].(map[string]any)["structuredContent"].(map[string]any)
	if r1SC["status"] != "active" || r1SC["paused"] != false {
		t.Fatalf("expected active after resume, got %+v", r1SC)
	}
}
