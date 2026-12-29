package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jadmadi/sila/internal/store"
)

func seedSyntheticGoPkg(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	goMod := "module example.com/sample\n\ngo 1.24\n"
	mainGo := `package sample

func ComputeTotal(x int) int {
	return x * 2
}

func CallerFunc() int {
	return ComputeTotal(21)
}

func UnusedHelper() string {
	return "orphan"
}
`
	testGo := `package sample

import "testing"

func TestComputeTotal(t *testing.T) {
	if got := ComputeTotal(3); got != 6 {
		t.Fatalf("got %d", got)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sample.go"), []byte(mainGo), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sample_test.go"), []byte(testGo), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestUIGraphBlastRadiusPositiveAndNegative(t *testing.T) {
	srv, st, _ := revisionServer(t)
	srv.SetUIApps(true)
	repo := seedSyntheticGoPkg(t)
	proj, err := st.EnsureProject(repo)
	if err != nil {
		t.Fatal(err)
	}
	// Pin a symbol note to ComputeTotal
	if err := st.InsertSymbolNote(&store.SymbolNote{
		ProjectID:   proj.ID,
		CanonicalID: "sample::ComputeTotal",
		SymbolName:  "ComputeTotal",
		FilePath:    "sample.go",
		SymbolKind:  "func",
		NoteText:    "Double-check overflow before changing ComputeTotal arity",
		NoteKind:    "invariant",
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Referenced symbol -> safe_to_delete=false, callers non-empty, targeted test found, note attached
	refResp := callUITool(t, srv, "show_blast_radius_card", map[string]any{
		"symbol":      "ComputeTotal",
		"mode":        "delete",
		"project_dir": repo,
	})
	refRes := refResp["result"].(map[string]any)
	if refRes["isError"] == true {
		t.Fatalf("show_blast_radius_card failed: %+v", refRes)
	}
	refSC := refRes["structuredContent"].(map[string]any)
	if refSC["card_type"] != "blast_radius" {
		t.Fatalf("card_type = %v, want blast_radius", refSC["card_type"])
	}
	if refSC["safe_to_delete"] != false {
		t.Fatalf("expected safe_to_delete=false for ComputeTotal, got %+v", refSC)
	}
	callers := refSC["callers"].([]any)
	if len(callers) == 0 {
		t.Fatalf("expected non-empty callers for ComputeTotal, got %+v", refSC)
	}
	notes := refSC["symbol_notes"].([]any)
	if len(notes) == 0 || !strings.Contains(notes[0].(string), "overflow") {
		t.Fatalf("expected pinned symbol note, got %+v", notes)
	}

	// 2. Unreferenced helper -> safe_to_delete=true, callers empty
	unusedResp := callUITool(t, srv, "show_blast_radius_card", map[string]any{
		"symbol":      "UnusedHelper",
		"mode":        "delete",
		"project_dir": repo,
	})
	unusedSC := unusedResp["result"].(map[string]any)["structuredContent"].(map[string]any)
	if unusedSC["safe_to_delete"] != true {
		t.Fatalf("expected safe_to_delete=true for UnusedHelper, got %+v", unusedSC)
	}

	// 3. Negative: empty symbol returns isError:true
	emptySym := callUITool(t, srv, "show_blast_radius_card", map[string]any{
		"symbol":      "",
		"project_dir": repo,
	})
	if emptySym["result"].(map[string]any)["isError"] != true {
		t.Fatalf("expected isError:true for empty symbol, got %+v", emptySym)
	}

	// 4. Negative: non-Go directory returns valid structured card with isError=false (no panic)
	nonGoDir := t.TempDir()
	nonGoResp := callUITool(t, srv, "show_blast_radius_card", map[string]any{
		"symbol":      "NonExistentFunc",
		"project_dir": nonGoDir,
	})
	nonGoRes := nonGoResp["result"].(map[string]any)
	if nonGoRes["isError"] == true {
		t.Fatalf("non-Go dir should not return isError:true, got %+v", nonGoRes)
	}
	nonGoSC := nonGoRes["structuredContent"].(map[string]any)
	if nonGoSC["note"] != "no Go AST matches" {
		t.Fatalf("expected 'no Go AST matches', got %+v", nonGoSC)
	}
}

func TestUIGraphAndDriftDetectsMissingFileRefsAndDefaultsDryRun(t *testing.T) {
	srv, st, _ := revisionServer(t)
	srv.SetUIApps(true)
	repo := seedSyntheticGoPkg(t)
	proj, err := st.EnsureProject(repo)
	if err != nil {
		t.Fatal(err)
	}

	// Record one grounded memo (sample.go exists) and one drifted memo (missing.go absent)
	if _, err := st.InsertMemoWithProvenance(proj.ID, "Grounded memo on sample.go", "test", repo, []string{"sample.go"}, "", store.Provenance{}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertMemoWithProvenance(proj.ID, "Drifted memo referencing deleted file", "test", repo, []string{"deleted_missing.go"}, "", store.Provenance{}); err != nil {
		t.Fatal(err)
	}

	driftResp := callUITool(t, srv, "ui_graph_and_drift", map[string]any{
		"project_dir": repo,
	})
	driftRes := driftResp["result"].(map[string]any)
	if driftRes["isError"] == true {
		t.Fatalf("ui_graph_and_drift failed: %+v", driftRes)
	}
	driftSC := driftRes["structuredContent"].(map[string]any)
	if driftSC["chain_valid"] != true {
		t.Fatalf("expected chain_valid=true on clean store, got %+v", driftSC)
	}
	broken := driftSC["broken_file_refs"].([]any)
	foundMissing := false
	for _, raw := range broken {
		if strings.Contains(raw.(string), "deleted_missing.go") {
			foundMissing = true
		}
	}
	if !foundMissing {
		t.Fatalf("expected deleted_missing.go in broken_file_refs, got %+v", driftSC)
	}

	// ui_reconcile_drift defaults to dry_run: true when omitted
	recResp := callUITool(t, srv, "ui_reconcile_drift", map[string]any{
		"project_dir": repo,
	})
	recRes := recResp["result"].(map[string]any)
	if recRes["isError"] == true {
		t.Fatalf("ui_reconcile_drift failed: %+v", recRes)
	}
	recSC := recRes["structuredContent"].(map[string]any)
	if recSC["dry_run"] != true {
		t.Fatalf("expected dry_run default true, got %+v", recSC)
	}
}
