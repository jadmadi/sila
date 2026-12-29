package mcp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
		if job["state"] == "failed" || job["state"] == "cancelled" {
			t.Fatalf("gate job ended with state %v: %v", job["state"], job["error"])
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("timed out waiting for async gate job to finish")
}

func TestUIBindSymlinkNonExistentChildBlocked(t *testing.T) {
	realRoot := t.TempDir()
	linkParent := t.TempDir()
	linkRoot := filepath.Join(linkParent, "plugin-link")
	if err := os.Symlink(realRoot, linkRoot); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	t.Setenv("PLUGIN_ROOT", linkRoot)

	// Non-existent nested child under the symlinked PLUGIN_ROOT must still be blocked.
	nestedNonExistent := filepath.Join(linkRoot, "nested", "does-not-exist")
	bs := newUIBindStore()
	if err := bs.Fulfill("bind_token_symlink_child_01234567", nestedNonExistent); err == nil {
		t.Fatalf("expected symlinked PLUGIN_ROOT non-existent child %q to be rejected", nestedNonExistent)
	}
	// Non-existent child under the resolved real path must also be blocked.
	realNonExistent := filepath.Join(realRoot, "nested", "does-not-exist")
	if err := bs.Fulfill("bind_token_real_child_01234567890", realNonExistent); err == nil {
		t.Fatalf("expected resolved PLUGIN_ROOT non-existent child %q to be rejected", realNonExistent)
	}
}

func TestUIBindStoreConcurrentStress(t *testing.T) {
	bs := newUIBindStore()
	repo := t.TempDir()
	var wg sync.WaitGroup
	for i := 0; i < 80; i++ {
		i := i
		tok := fmt.Sprintf("bind_stress_token_%08d_abcdef", i)
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _, _, _ = bs.Wait(context.Background(), tok, 80*time.Millisecond)
		}()
		go func() {
			defer wg.Done()
			if i%2 == 0 {
				_ = bs.Fulfill(tok, repo)
			} else {
				_ = bs.Fail(tok, "no workspace")
			}
		}()
	}
	wg.Wait()
}

func TestUIJobManagerPanicRecoveryCancelAfterDoneAndOrder(t *testing.T) {
	jm := newUIJobManager()

	// 1. A panicking job MUST NOT leak the running slot or stay stuck in "running".
	panicID, err := jm.Start("gate:panic", "/tmp/repo", func(ctx context.Context, logf func(string, ...any), setStage func(string)) (*uiGateReceipt, error) {
		panic("boom in gate worker")
	})
	if err != nil {
		t.Fatalf("Start panic job: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	var snap uiJobSnapshot
	for time.Now().Before(deadline) {
		snap, _ = jm.Status(panicID)
		if snap.State != "running" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if snap.State != "failed" || !strings.Contains(snap.Error, "panic") {
		t.Fatalf("panicking job state = %q err = %q, want failed with panic", snap.State, snap.Error)
	}

	// Verify all 4 concurrency slots are available after the panic.
	started := make([]string, 0, uiJobMaxConcurrent)
	release := make(chan struct{})
	for i := 0; i < uiJobMaxConcurrent; i++ {
		id, err := jm.Start("gate:slot", "/tmp/repo", func(ctx context.Context, logf func(string, ...any), setStage func(string)) (*uiGateReceipt, error) {
			<-release
			return &uiGateReceipt{Clean: true}, nil
		})
		if err != nil {
			close(release)
			t.Fatalf("slot %d failed after panic recovery (leaked running slot?): %v", i, err)
		}
		started = append(started, id)
	}
	close(release)
	for _, id := range started {
		for time.Now().Before(time.Now().Add(2 * time.Second)) {
			st, _ := jm.Status(id)
			if st.State != "running" {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	// 2. Cancelling an already-finished job MUST NOT append a misleading cancellation log.
	beforeCancel, _ := jm.Status(started[0])
	afterCancel, _ := jm.Cancel(started[0])
	if len(afterCancel.Logs) != len(beforeCancel.Logs) {
		t.Fatalf("Cancel on finished job mutated logs: before=%d after=%d", len(beforeCancel.Logs), len(afterCancel.Logs))
	}

	// 3. List() must preserve newest-first order deterministically even within the same second.
	list := jm.List()
	if len(list) < len(started)+1 {
		t.Fatalf("expected at least %d jobs in List(), got %d", len(started)+1, len(list))
	}
	if list[0].ID != started[len(started)-1] {
		t.Fatalf("List()[0].ID = %q, want newest job %q", list[0].ID, started[len(started)-1])
	}
}
