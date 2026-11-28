package mcp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jadmadi/sila/internal/store"
)

func TestMCPRecallProjectFirstAndGlobalFlag(t *testing.T) {
	st, dir := setupRecallContextMCP(t)
	otherDir := t.TempDir()
	otherProj, err := st.EnsureProject(otherDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertLesson(otherProj.ID, "symptom: deploy ordering cross-project issue; cause: shared lock; fix: use per-app lock", "agent", otherDir, nil); err != nil {
		t.Fatal(err)
	}

	// Default with registered project scopes to active project only.
	reqsScoped := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"recall","arguments":{"query":"deploy ordering","project":%q,"compact":false}}}`, dir),
	}
	resScoped := runCompatRequests(t, st, ProfileContinuity, reqsScoped)
	if resScoped[1].Error != nil {
		t.Fatalf("scoped recall failed: %+v", resScoped[1].Error)
	}
	structuredScoped, textScoped := toolResultMap(t, resScoped[1])
	if !strings.Contains(textScoped, "why:") {
		t.Fatalf("expected why: explanation in MCP recall text:\n%s", textScoped)
	}
	hitsScoped, _ := structuredScoped["hits"].([]any)
	for _, raw := range hitsScoped {
		h, _ := raw.(map[string]any)
		if h["project_id"] == otherProj.ID {
			t.Fatalf("project-scoped recall leaked cross-project hit %q", otherProj.ID)
		}
	}

	// With global: true, cross-project hits appear.
	reqsGlobal := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"recall","arguments":{"query":"deploy ordering","project":%q,"global":true,"compact":false}}}`, dir),
	}
	resGlobal := runCompatRequests(t, st, ProfileContinuity, reqsGlobal)
	if resGlobal[1].Error != nil {
		t.Fatalf("global recall failed: %+v", resGlobal[1].Error)
	}
	structuredGlobal, _ := toolResultMap(t, resGlobal[1])
	hitsGlobal, _ := structuredGlobal["hits"].([]any)
	foundOther := false
	for _, raw := range hitsGlobal {
		h, _ := raw.(map[string]any)
		if h["project_id"] == otherProj.ID {
			foundOther = true
		}
	}
	if !foundOther {
		t.Fatalf("global:true did not include cross-project hit from %q; hits=%v", otherProj.ID, hitsGlobal)
	}
}

func TestMCPReconcileDriftProjectFirstAndGlobalFlag(t *testing.T) {
	st, dir := setupRecallContextMCP(t)
	otherDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(otherDir, "other.go"), []byte("package other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	otherProj, err := st.EnsureProject(otherDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertMemoWithProvenanceAndVisibility(otherProj.ID, "other claim", "agent", otherDir, []string{"other.go"}, "", store.VisibilityProject, store.Provenance{}); err != nil {
		t.Fatal(err)
	}

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}

	reqs := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"reconcile_drift","arguments":{"dry_run":true}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"reconcile_drift","arguments":{"dry_run":true,"global":true}}}`,
	}
	res := runCompatRequests(t, st, ProfileContinuity, reqs)
	if res[1].Error != nil || res[2].Error != nil {
		t.Fatalf("reconcile_drift failed: scoped=%+v global=%+v", res[1].Error, res[2].Error)
	}
	scopedMap, _ := toolResultMap(t, res[1])
	globalMap, _ := toolResultMap(t, res[2])
	if scopedMap["project"] == "" {
		t.Fatalf("expected default reconcile_drift to resolve active workspace project, got %v", scopedMap)
	}
	scopedCount := int(scopedMap["total_checked"].(float64))
	globalCount := int(globalMap["total_checked"].(float64))
	if globalCount <= scopedCount {
		t.Fatalf("expected global reconcile_drift (%d) to check more claims than project-scoped (%d)", globalCount, scopedCount)
	}
}
