package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/dream"
	"github.com/jadmadi/sila/internal/goals"
	"github.com/jadmadi/sila/internal/store"
)

func seedMCPLatencyRepo(t *testing.T, name string, goalCount int) (repoDir string, st *store.Store, projID string, readyCount int) {
	t.Helper()
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("XDG_DATA_HOME", filepath.Join(homeDir, ".local", "share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(homeDir, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(homeDir, ".cache"))
	t.Setenv("SILA_GOALS_ROOT", "")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(homeDir, ".gitconfig"))

	repoDir = filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitEnv := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + homeDir,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + filepath.Join(homeDir, ".gitconfig"),
		"GIT_AUTHOR_NAME=MCP Bench",
		"GIT_AUTHOR_EMAIL=mcp@sila.local",
		"GIT_COMMITTER_NAME=MCP Bench",
		"GIT_COMMITTER_EMAIL=mcp@sila.local",
		"GIT_AUTHOR_DATE=2026-06-01T12:00:00Z",
		"GIT_COMMITTER_DATE=2026-06-01T12:00:00Z",
	}
	runGit := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = repoDir
		cmd.Env = gitEnv
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init", "-b", "feat/mcp-start")
	runGit("add", ".")
	runGit("commit", "-m", "feat: seed mcp latency fixture")
	headSHA := runGit("rev-parse", "HEAD")

	goalsDir := filepath.Join(repoDir, "goals")
	if err := os.MkdirAll(goalsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= goalCount; i++ {
		slug := fmt.Sprintf("mcp-goal-%04d", i)
		gDir := filepath.Join(goalsDir, slug)
		if err := os.MkdirAll(gDir, 0o755); err != nil {
			t.Fatal(err)
		}
		var body string
		if i%3 == 0 {
			body = fmt.Sprintf("# Goal: MCP %04d\n\n- **Status**: implemented\n- **Commit**: %s\n", i, headSHA[:12])
			ret := fmt.Sprintf(`{"goal_slug":"%s","status":"implemented","commit":"%s"}`, slug, headSHA[:12])
			if err := os.WriteFile(filepath.Join(gDir, "retrospective.json"), []byte(ret), 0o644); err != nil {
				t.Fatal(err)
			}
		} else {
			readyCount++
			body = fmt.Sprintf("# Goal: MCP %04d\n\n- **Status**: pending\n", i)
			if err := os.WriteFile(filepath.Join(gDir, "plan.md"), []byte("# Plan\n\n- [ ] Task\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(gDir, "facts.md"), []byte("# Facts\n\n- Fact\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(gDir, "goal.md"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	st, err := store.Open(filepath.Join(t.TempDir(), name+".db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	proj, err := st.EnsureProject(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	projID = proj.ID

	now := time.Now().UTC()
	if _, err := st.SaveSessionCard(context.Background(), store.SessionCard{
		ProjectID:  projID,
		SessionID:  "mcp-sess-1",
		Agent:      "codex",
		CreatedAt:  now.Add(-5 * time.Minute),
		Outcome:    "Seeded MCP test card",
		NextAction: store.CardNextAction{Text: "Continue MCP work for " + name},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertHandoff(store.Handoff{
		ID:        "mcp-handoff-" + name,
		ProjectID: projID,
		Agent:     "codex",
		Branch:    "feat/mcp-start",
		HeadSHA:   headSHA,
		Summary:   "Active MCP handoff for " + name,
		OpenItems: []string{"Continue MCP work for " + name},
		RepoFiles: []string{"main.go"},
		CreatedAt: now.Add(-2 * time.Minute).Format(time.RFC3339),
		Status:    "open",
	}); err != nil {
		t.Fatal(err)
	}
	return repoDir, st, projID, readyCount
}

func TestResumeMCPStart(t *testing.T) {
	t.Run("single_scan_and_final_budget", func(t *testing.T) {
		repoDir, st, projID, wantReady := seedMCPLatencyRepo(t, "mcp-single", 45)
		var out bytes.Buffer
		srv := NewServer(st, strings.NewReader(""), &out)

		var scanCount atomic.Int32
		snap := dream.NewGoalSnapshotWithScanner(func(rootDir string) (*goals.AuditResult, error) {
			scanCount.Add(1)
			return goals.ScanGoalsReadOnly(rootDir)
		})
		rawArgs, _ := json.Marshal(map[string]any{
			"project":    repoDir,
			"max_tokens": 3000,
		})
		srv.handlePrimeContextWithContext(context.Background(), JSONRPCRequest{
			JSONRPC: "2.0",
			ID:      1,
			Method:  "tools/call",
		}, rawArgs, snap)

		if got := scanCount.Load(); got != 1 {
			t.Fatalf("MCP prime_context scan count = %d, want 1", got)
		}

		var resp struct {
			Error  *JSONRPCError `json:"error"`
			Result struct {
				IsError        bool            `json:"isError"`
				StructuredData json.RawMessage `json:"structuredData"`
			} `json:"result"`
		}
		if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
			t.Fatalf("decode MCP response: %v\nraw: %s", err, out.String())
		}
		if resp.Error != nil || resp.Result.IsError {
			t.Fatalf("unexpected MCP error: err=%+v isError=%v", resp.Error, resp.Result.IsError)
		}
		var got dream.PrimeSummary
		if err := json.Unmarshal(resp.Result.StructuredData, &got); err != nil {
			t.Fatalf("decode structuredData: %v", err)
		}
		if got.ProjectID != projID {
			t.Fatalf("ProjectID = %q, want %q", got.ProjectID, projID)
		}
		if got.ActiveHandoff == nil || len(got.ActiveHandoff.OpenItems) == 0 || !strings.Contains(got.ActiveHandoff.OpenItems[0], "Continue MCP work for mcp-single") {
			t.Fatalf("missing active handoff action: %+v", got.ActiveHandoff)
		}
		wantReadyStr := fmt.Sprintf("; %d ready", wantReady)
		if !strings.Contains(got.StateBlock, wantReadyStr) {
			t.Fatalf("state_block missing %q:\n%s", wantReadyStr, got.StateBlock)
		}
		if got.BudgetMetrics == nil || !got.BudgetMetrics.FitsBudget {
			t.Fatalf("expected finalized budget metrics to fit, got %+v", got.BudgetMetrics)
		}
		var compactBuf bytes.Buffer
		if err := json.Compact(&compactBuf, resp.Result.StructuredData); err != nil {
			t.Fatalf("compact structuredData: %v", err)
		}
		if emittedToks := store.EstimateTokens(compactBuf.Len()); emittedToks > 3000 {
			t.Fatalf("emitted structuredData tokens = %d, exceeded max_tokens 3000", emittedToks)
		}
		withoutBlock := got
		withoutBlock.StateBlock = ""
		withoutBlockRaw, _ := json.Marshal(&withoutBlock)
		withBlockRaw, _ := json.Marshal(&got)
		if got.BudgetMetrics.SerializedTotalTokens <= store.EstimateTokens(len(withoutBlockRaw)) {
			t.Fatalf("SerializedTotalTokens (%d) did not account for attached StateBlock (without block=%d)",
				got.BudgetMetrics.SerializedTotalTokens, store.EstimateTokens(len(withoutBlockRaw)))
		}
		if diff := got.BudgetMetrics.SerializedTotalTokens - store.EstimateTokens(len(withBlockRaw)); diff < -2 || diff > 2 {
			t.Fatalf("final emitted SerializedTotalTokens = %d, re-marshaled v1 tokens = %d",
				got.BudgetMetrics.SerializedTotalTokens, store.EstimateTokens(len(withBlockRaw)))
		}
	})

	t.Run("cancelled_request_no_shared_state", func(t *testing.T) {
		repoDir, st, projID, wantReady := seedMCPLatencyRepo(t, "mcp-cancel", 15)
		var out bytes.Buffer
		srv := NewServer(st, strings.NewReader(""), &out)

		var scanCount atomic.Int32
		snap := dream.NewGoalSnapshotWithScanner(func(rootDir string) (*goals.AuditResult, error) {
			scanCount.Add(1)
			return goals.ScanGoalsReadOnly(rootDir)
		})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		rawArgs, _ := json.Marshal(map[string]any{
			"project":    repoDir,
			"max_tokens": 3000,
		})
		srv.handlePrimeContextWithContext(ctx, JSONRPCRequest{
			JSONRPC: "2.0",
			ID:      2,
			Method:  "tools/call",
		}, rawArgs, snap)

		if scanCount.Load() != 0 {
			t.Fatalf("cancelled request must not scan goals, got %d scans", scanCount.Load())
		}
		var cancelResp struct {
			Error *JSONRPCError `json:"error"`
		}
		if err := json.Unmarshal(out.Bytes(), &cancelResp); err != nil {
			t.Fatalf("decode cancelled response: %v", err)
		}
		if cancelResp.Error == nil || cancelResp.Error.Code != -32800 {
			t.Fatalf("expected JSON-RPC -32800 cancellation error, got %+v", cancelResp.Error)
		}

		// Subsequent live request on the same server must succeed cleanly without stale state.
		out.Reset()
		srv.handlePrimeContextWithContext(context.Background(), JSONRPCRequest{
			JSONRPC: "2.0",
			ID:      3,
			Method:  "tools/call",
		}, rawArgs, nil)
		var okResp struct {
			Error  *JSONRPCError `json:"error"`
			Result struct {
				StructuredContent dream.PrimeSummary `json:"structuredData"`
			} `json:"result"`
		}
		if err := json.Unmarshal(out.Bytes(), &okResp); err != nil {
			t.Fatalf("decode follow-up response: %v", err)
		}
		if okResp.Error != nil || okResp.Result.StructuredContent.ProjectID != projID {
			t.Fatalf("unexpected follow-up response: err=%+v proj=%q", okResp.Error, okResp.Result.StructuredContent.ProjectID)
		}
		if !strings.Contains(okResp.Result.StructuredContent.StateBlock, fmt.Sprintf("; %d ready", wantReady)) {
			t.Fatalf("follow-up state block missing ready count %d: %s", wantReady, okResp.Result.StructuredContent.StateBlock)
		}
	})

	t.Run("concurrent_requests_isolated", func(t *testing.T) {
		repoA, stA, projA, readyA := seedMCPLatencyRepo(t, "mcp-conc-a", 12)
		repoB, stB, projB, readyB := seedMCPLatencyRepo(t, "mcp-conc-b", 24)

		var wg sync.WaitGroup
		errCh := make(chan error, 6)
		for i := 0; i < 3; i++ {
			wg.Add(2)
			go func() {
				defer wg.Done()
				var out bytes.Buffer
				srv := NewServer(stA, strings.NewReader(""), &out)
				reqLine, _ := json.Marshal(map[string]any{
					"jsonrpc": "2.0",
					"id":      10,
					"method":  "tools/call",
					"params":  map[string]any{"name": "prime_context", "arguments": map[string]any{"project": repoA, "max_tokens": 3000}},
				})
				raw := srv.ProcessFrame(reqLine)
				var resp struct {
					Result struct {
						StructuredContent dream.PrimeSummary `json:"structuredData"`
					} `json:"result"`
				}
				if err := json.Unmarshal(raw, &resp); err != nil {
					errCh <- err
					return
				}
				if resp.Result.StructuredContent.ProjectID != projA || !strings.Contains(resp.Result.StructuredContent.StateBlock, fmt.Sprintf("; %d ready", readyA)) {
					errCh <- fmt.Errorf("concA mismatch: %+v", resp.Result.StructuredContent.ProjectID)
				}
			}()
			go func() {
				defer wg.Done()
				var out bytes.Buffer
				srv := NewServer(stB, strings.NewReader(""), &out)
				reqLine, _ := json.Marshal(map[string]any{
					"jsonrpc": "2.0",
					"id":      11,
					"method":  "tools/call",
					"params":  map[string]any{"name": "prime_context", "arguments": map[string]any{"project": repoB, "max_tokens": 3000}},
				})
				raw := srv.ProcessFrame(reqLine)
				var resp struct {
					Result struct {
						StructuredContent dream.PrimeSummary `json:"structuredData"`
					} `json:"result"`
				}
				if err := json.Unmarshal(raw, &resp); err != nil {
					errCh <- err
					return
				}
				if resp.Result.StructuredContent.ProjectID != projB || !strings.Contains(resp.Result.StructuredContent.StateBlock, fmt.Sprintf("; %d ready", readyB)) {
					errCh <- fmt.Errorf("concB mismatch: %+v", resp.Result.StructuredContent.ProjectID)
				}
			}()
		}
		wg.Wait()
		close(errCh)
		for err := range errCh {
			t.Fatal(err)
		}
	})
}
