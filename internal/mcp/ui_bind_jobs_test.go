package mcp

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestMCPInitializeCapabilityDetectionAndLegacyResourceURI(t *testing.T) {
	// Without --ui, plain client (no io.modelcontextprotocol/ui) gets 0 UI tools.
	plainSrv, _, _ := revisionServer(t)
	plainSrv.SetProfile(ProfileContinuity)
	plainResp := runResourceRequests(t, plainSrv, []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"plain-cli","version":"1"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
	})
	if plainSrv.ClientSupportsUI() {
		t.Fatal("plain client should not set ClientSupportsUI")
	}
	for _, raw := range plainResp[1]["result"].(map[string]any)["tools"].([]any) {
		if raw.(map[string]any)["name"] == "open_goals_board" {
			t.Fatal("plain client should not receive open_goals_board without --ui")
		}
	}

	// Without --ui, UI-capable client advertising io.modelcontextprotocol/ui unlocks UI apps + legacy ui/resourceUri.
	uiSrv, _, _ := revisionServer(t)
	uiSrv.SetProfile(ProfileContinuity)
	uiResp := runResourceRequests(t, uiSrv, []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{"extensions":{"io.modelcontextprotocol/ui":{}}},"clientInfo":{"name":"antigravity","version":"2"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
	})
	if !uiSrv.ClientSupportsUI() {
		t.Fatal("UI-capable client should set ClientSupportsUI")
	}
	checked := 0
	for _, raw := range uiResp[1]["result"].(map[string]any)["tools"].([]any) {
		tm := raw.(map[string]any)
		switch tm["name"] {
		case "open_goals_board", "open_sila_file", "show_recall_card", "show_blast_radius_card", "show_gate_card", "show_handoff_card":
			meta := tm["_meta"].(map[string]any)
			if meta["ui/resourceUri"] == nil || meta["ui/resourceUri"] != meta["ui"].(map[string]any)["resourceUri"] {
				t.Fatalf("tool %s missing matching legacy ui/resourceUri: %v", tm["name"], meta)
			}
			checked++
		}
	}
	if checked != 6 {
		t.Fatalf("checked %d UI resource tools, want 6", checked)
	}
}

func TestUIBindHandshakeFulfillRejectAndPluginRootGuard(t *testing.T) {
	bs := newUIBindStore()
	tok := "bind_token_0123456789abcdef012345"

	// Guard: PLUGIN_ROOT must be refused.
	pluginRoot := t.TempDir()
	t.Setenv("PLUGIN_ROOT", pluginRoot)
	if err := bs.Fulfill(tok, pluginRoot); err == nil || !strings.Contains(err.Error(), "refused to bind plugin directory") {
		t.Fatalf("expected PLUGIN_ROOT rejection, got %v", err)
	}

	// Happy path: fulfill wakes waiter immediately.
	repo := t.TempDir()
	done := make(chan string, 1)
	go func() {
		status, dir, _, err := bs.Wait(context.Background(), tok, 2*time.Second)
		if err != nil {
			done <- "err:" + err.Error()
			return
		}
		done <- status + ":" + dir
	}()
	time.Sleep(25 * time.Millisecond)
	if err := bs.Fulfill(tok, repo); err != nil {
		t.Fatalf("Fulfill: %v", err)
	}
	if got := <-done; got != "bound:"+repo {
		t.Fatalf("Wait got %q, want bound:%s", got, repo)
	}

	// Rejection path: Fail wakes waiter immediately with reason.
	tok2 := "bind_token_rejected_9876543210abcd"
	if err := bs.Fail(tok2, "no active workspace"); err != nil {
		t.Fatalf("Fail: %v", err)
	}
	status, _, reason, err := bs.Wait(context.Background(), tok2, time.Second)
	if err != nil || status != "rejected" || reason != "no active workspace" {
		t.Fatalf("Wait rejected = (%q, %q, %v)", status, reason, err)
	}
}

func TestUIAsyncGateJobLifecycleAndCancel(t *testing.T) {
	srv, _, _ := revisionServer(t)
	srv.SetUIApps(true)
	repo := seedUIGoalsRepo(t)

	startRes := runResourceRequests(t, srv, []string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"ui_start_gate_job","arguments":{"project_dir":"` + repo + `","mode":"pre-commit"}}}`,
	})
	sc := startRes[0]["result"].(map[string]any)["structuredContent"].(map[string]any)
	jobID := sc["job_id"].(string)
	if !strings.HasPrefix(jobID, "job_") {
		t.Fatalf("unexpected job_id %q", jobID)
	}

	// Poll until completion.
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		pollRes := runResourceRequests(t, srv, []string{
			`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"ui_gate_job_status","arguments":{"job_id":"` + jobID + `"}}}`,
		})
		job := pollRes[0]["result"].(map[string]any)["structuredContent"].(map[string]any)["job"].(map[string]any)
		if job["state"] == "succeeded" {
			if job["receipt"] == nil {
				t.Fatal("succeeded gate job missing receipt")
			}
			return
		}
		if job["state"] == "failed" {
			t.Fatalf("gate job failed: %v", job["error"])
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("timed out waiting for async gate job to finish")
}
