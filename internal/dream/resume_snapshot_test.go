package dream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/goals"
	"github.com/jadmadi/sila/internal/store"
)

func seedSnapshotRepo(t *testing.T, name string, goalCount int) (repoDir string, subDir string, st *store.Store, projID string, headSHA string, readyCount int, completedCount int) {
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
	subDir = filepath.Join(repoDir, "pkg", "nested", "worker")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "worker.go"), []byte("package worker\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	gitEnv := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + homeDir,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + filepath.Join(homeDir, ".gitconfig"),
		"GIT_AUTHOR_NAME=Snap Test",
		"GIT_AUTHOR_EMAIL=snap@sila.local",
		"GIT_COMMITTER_NAME=Snap Test",
		"GIT_COMMITTER_EMAIL=snap@sila.local",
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
	runGit("init", "-b", "feat/snapshot")
	runGit("add", ".")
	runGit("commit", "-m", "feat: seed snapshot repo")
	headSHA = runGit("rev-parse", "HEAD")

	if goalCount > 0 {
		goalsDir := filepath.Join(repoDir, "goals")
		if err := os.MkdirAll(goalsDir, 0o755); err != nil {
			t.Fatal(err)
		}
		for i := 1; i <= goalCount; i++ {
			slug := fmt.Sprintf("snap-goal-%04d", i)
			gDir := filepath.Join(goalsDir, slug)
			if err := os.MkdirAll(gDir, 0o755); err != nil {
				t.Fatal(err)
			}
			var body string
			switch {
			case i%3 == 0:
				completedCount++
				body = fmt.Sprintf("# Goal: Snap %04d\n\n- **Status**: implemented\n- **Commit**: %s\n", i, headSHA[:12])
				ret := fmt.Sprintf(`{"goal_slug":"%s","status":"implemented","commit":"%s"}`, slug, headSHA[:12])
				if err := os.WriteFile(filepath.Join(gDir, "retrospective.json"), []byte(ret), 0o644); err != nil {
					t.Fatal(err)
				}
			case i%5 == 0 && i > 1:
				body = fmt.Sprintf("# Goal: Snap %04d\n\n- **Status**: pending\n- **Depends On**: snap-goal-0001\n", i)
			default:
				readyCount++
				body = fmt.Sprintf("# Goal: Snap %04d\n\n- **Status**: pending\n", i)
			}
			if err := os.WriteFile(filepath.Join(gDir, "goal.md"), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			if i%3 != 0 {
				if err := os.WriteFile(filepath.Join(gDir, "plan.md"), []byte("# Plan\n\n- [ ] Task\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(gDir, "facts.md"), []byte("# Facts\n\n- Fact\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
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

	if _, err := st.InsertMemo(projID, "Keep goal snapshot strictly request-local", "claude", repoDir, []string{"pkg/nested/worker/worker.go"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := st.SaveSessionCard(context.Background(), store.SessionCard{
		ProjectID:  projID,
		SessionID:  "snap-sess-1",
		Agent:      "claude-code",
		CreatedAt:  now.Add(-10 * time.Minute),
		Outcome:    "Verified snapshot fixture",
		NextAction: store.CardNextAction{Text: "Continue snapshot handoff for " + name},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertHandoff(store.Handoff{
		ID:        "handoff-" + name,
		ProjectID: projID,
		Agent:     "claude-code",
		Branch:    "feat/snapshot",
		HeadSHA:   headSHA,
		Summary:   "Active handoff for " + name,
		OpenItems: []string{"Continue snapshot handoff for " + name},
		RepoFiles: []string{"pkg/nested/worker/worker.go"},
		CreatedAt: now.Add(-5 * time.Minute).Format(time.RFC3339),
		Status:    "open",
	}); err != nil {
		t.Fatal(err)
	}

	return repoDir, subDir, st, projID, headSHA, readyCount, completedCount
}

func TestResumeSnapshot(t *testing.T) {
	// AC-001: One request for a subdirectory with 600 goals -> one underlying scan;
	// summary and block use the same revision and count.
	_, subDir, st, projID, headSHA, wantReady, wantCompleted := seedSnapshotRepo(t, "snapshot-600", 600)

	var scanCount atomic.Int32
	var scannedRoot string
	snap := NewGoalSnapshotWithScanner(func(rootDir string) (*goals.AuditResult, error) {
		scanCount.Add(1)
		scannedRoot = rootDir
		return goals.ScanGoalsReadOnly(rootDir)
	})

	summary, err := BuildPrimeBriefWithOptions(st, PrimeOptions{
		ProjectDir:   subDir,
		MaxFacts:     5,
		MaxTokens:    3000,
		GoalSnapshot: snap,
	})
	if err != nil {
		t.Fatalf("BuildPrimeBriefWithOptions: %v", err)
	}
	if summary.ProjectID != projID {
		t.Fatalf("ProjectID = %q, want %q", summary.ProjectID, projID)
	}
	if summary.Git.Commit != headSHA[:7] && !strings.HasPrefix(headSHA, summary.Git.Commit) {
		t.Fatalf("Git.Commit = %q, expected prefix of %q", summary.Git.Commit, headSHA)
	}
	if summary.CompletedGoalsCount != wantCompleted {
		t.Fatalf("CompletedGoalsCount = %d, want %d", summary.CompletedGoalsCount, wantCompleted)
	}

	// Pass the subdirectory again to LoadStateBlockWithSnapshot to verify
	// root normalization maps both summary and block onto the exact same snapshot entry.
	now := time.Now().UTC()
	block := LoadStateBlockWithSnapshot(context.Background(), st, summary.ProjectID, subDir, now, 6*time.Hour, StateBlockBudget, snap)
	summary.StateBlock = block
	FinalizePrimeBudget(summary, 3000)

	if got := scanCount.Load(); got != 1 {
		t.Fatalf("underlying goal scan count = %d, want 1 (scannedRoot=%q)", got, scannedRoot)
	}
	wantReadyStr := fmt.Sprintf("; %d ready", wantReady)
	if !strings.Contains(block, wantReadyStr) {
		t.Fatalf("state block missing ready count %q:\n%s", wantReadyStr, block)
	}
	raw, err := json.Marshal(summary)
	if err != nil {
		t.Fatalf("marshal summary: %v", err)
	}
	if summary.BudgetMetrics == nil || !summary.BudgetMetrics.FitsBudget {
		t.Fatalf("expected finalized budget to fit, got %+v", summary.BudgetMetrics)
	}
	if gotToks := store.EstimateTokens(len(raw)); gotToks != summary.BudgetMetrics.SerializedTotalTokens {
		t.Fatalf("finalized SerializedTotalTokens = %d, actual JSON tokens = %d", summary.BudgetMetrics.SerializedTotalTokens, gotToks)
	}
}

func TestResumeSnapshotReject(t *testing.T) {
	t.Run("rescan_after_dependency_change", func(t *testing.T) {
		repoDir, subDir, st, _, _, _, _ := seedSnapshotRepo(t, "dep-change", 0)
		goalsDir := filepath.Join(repoDir, "goals")
		for _, g := range []struct {
			slug string
			dep  string
		}{
			{slug: "goal-alpha", dep: ""},
			{slug: "goal-beta", dep: "goal-alpha"},
		} {
			gDir := filepath.Join(goalsDir, g.slug)
			if err := os.MkdirAll(gDir, 0o755); err != nil {
				t.Fatal(err)
			}
			body := fmt.Sprintf("# Goal: %s\n\n- **Status**: pending\n", g.slug)
			if g.dep != "" {
				body += fmt.Sprintf("- **Depends On**: %s\n", g.dep)
			}
			if err := os.WriteFile(filepath.Join(gDir, "goal.md"), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(gDir, "plan.md"), []byte("# Plan\n\n- [ ] Task\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(gDir, "facts.md"), []byte("# Facts\n\n- Fact\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}

		var totalScans atomic.Int32
		countingScanner := func(rootDir string) (*goals.AuditResult, error) {
			totalScans.Add(1)
			return goals.ScanGoalsReadOnly(rootDir)
		}

		// Request 1: goal-beta depends on goal-alpha -> 1 ready.
		snap1 := NewGoalSnapshotWithScanner(countingScanner)
		s1, err := BuildPrimeBriefWithOptions(st, PrimeOptions{ProjectDir: subDir, MaxTokens: 3000, GoalSnapshot: snap1})
		if err != nil {
			t.Fatal(err)
		}
		b1 := LoadStateBlockWithSnapshot(context.Background(), st, s1.ProjectID, subDir, time.Now().UTC(), 6*time.Hour, StateBlockBudget, snap1)
		if !strings.Contains(b1, "; 1 ready") {
			t.Fatalf("request 1 expected '; 1 ready', got:\n%s", b1)
		}
		if got := totalScans.Load(); got != 1 {
			t.Fatalf("request 1 scan count = %d, want 1", got)
		}

		// Remove dependency on goal-beta -> now 2 ready.
		betaGoalPath := filepath.Join(goalsDir, "goal-beta", "goal.md")
		if err := os.WriteFile(betaGoalPath, []byte("# Goal: goal-beta\n\n- **Status**: pending\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		// Request 2 with a new request-local snapshot MUST rescan and reflect 2 ready.
		snap2 := NewGoalSnapshotWithScanner(countingScanner)
		s2, err := BuildPrimeBriefWithOptions(st, PrimeOptions{ProjectDir: subDir, MaxTokens: 3000, GoalSnapshot: snap2})
		if err != nil {
			t.Fatal(err)
		}
		b2 := LoadStateBlockWithSnapshot(context.Background(), st, s2.ProjectID, subDir, time.Now().UTC(), 6*time.Hour, StateBlockBudget, snap2)
		if !strings.Contains(b2, "; 2 ready") {
			t.Fatalf("request 2 expected '; 2 ready' after dependency change, got:\n%s", b2)
		}
		if got := totalScans.Load(); got != 2 {
			t.Fatalf("request 2 total scan count = %d, want 2 (no stale global cache)", got)
		}
	})

	t.Run("concurrent_roots_isolated", func(t *testing.T) {
		_, subA, stA, projA, _, readyA, compA := seedSnapshotRepo(t, "root-a", 12)
		_, subB, stB, projB, _, readyB, compB := seedSnapshotRepo(t, "root-b", 27)

		var wg sync.WaitGroup
		errCh := make(chan error, 8)
		for i := 0; i < 4; i++ {
			wg.Add(2)
			go func() {
				defer wg.Done()
				var scans atomic.Int32
				snap := NewGoalSnapshotWithScanner(func(rootDir string) (*goals.AuditResult, error) {
					scans.Add(1)
					return goals.ScanGoalsReadOnly(rootDir)
				})
				s, err := BuildPrimeBriefWithOptions(stA, PrimeOptions{ProjectDir: subA, MaxTokens: 3000, GoalSnapshot: snap})
				if err != nil {
					errCh <- fmt.Errorf("rootA prime: %w", err)
					return
				}
				b := LoadStateBlockWithSnapshot(context.Background(), stA, s.ProjectID, subA, time.Now().UTC(), 6*time.Hour, StateBlockBudget, snap)
				if s.ProjectID != projA || s.CompletedGoalsCount != compA || !strings.Contains(b, fmt.Sprintf("; %d ready", readyA)) || scans.Load() != 1 {
					errCh <- fmt.Errorf("rootA mismatch: proj=%s comp=%d scans=%d block=%q", s.ProjectID, s.CompletedGoalsCount, scans.Load(), b)
				}
			}()
			go func() {
				defer wg.Done()
				var scans atomic.Int32
				snap := NewGoalSnapshotWithScanner(func(rootDir string) (*goals.AuditResult, error) {
					scans.Add(1)
					return goals.ScanGoalsReadOnly(rootDir)
				})
				s, err := BuildPrimeBriefWithOptions(stB, PrimeOptions{ProjectDir: subB, MaxTokens: 3000, GoalSnapshot: snap})
				if err != nil {
					errCh <- fmt.Errorf("rootB prime: %w", err)
					return
				}
				b := LoadStateBlockWithSnapshot(context.Background(), stB, s.ProjectID, subB, time.Now().UTC(), 6*time.Hour, StateBlockBudget, snap)
				if s.ProjectID != projB || s.CompletedGoalsCount != compB || !strings.Contains(b, fmt.Sprintf("; %d ready", readyB)) || scans.Load() != 1 {
					errCh <- fmt.Errorf("rootB mismatch: proj=%s comp=%d scans=%d block=%q", s.ProjectID, s.CompletedGoalsCount, scans.Load(), b)
				}
			}()
		}
		wg.Wait()
		close(errCh)
		for err := range errCh {
			t.Fatal(err)
		}
	})

	t.Run("scan_error_omits_totals_preserves_handoff", func(t *testing.T) {
		_, subDir, st, projID, _, _, _ := seedSnapshotRepo(t, "scan-err", 10)
		var scans atomic.Int32
		simErr := errors.New("simulated goals directory permission error")
		snap := NewGoalSnapshotWithScanner(func(rootDir string) (*goals.AuditResult, error) {
			scans.Add(1)
			return nil, simErr
		})

		summary, err := BuildPrimeBriefWithOptions(st, PrimeOptions{
			ProjectDir:   subDir,
			MaxFacts:     5,
			MaxTokens:    3000,
			GoalSnapshot: snap,
		})
		if err != nil {
			t.Fatalf("prime should degrade gracefully on goal scan error, got: %v", err)
		}
		if summary.ActiveHandoff == nil || !strings.Contains(summary.ActiveHandoff.Summary, "scan-err") {
			t.Fatalf("expected active handoff to be preserved on goal scan error, got %+v", summary.ActiveHandoff)
		}
		if summary.CompletedGoalsCount != 0 || len(summary.CompletedGoals) != 0 {
			t.Fatalf("expected unavailable goal totals omitted, got count=%d len=%d", summary.CompletedGoalsCount, len(summary.CompletedGoals))
		}

		block := LoadStateBlockWithSnapshot(context.Background(), st, projID, subDir, time.Now().UTC(), 6*time.Hour, StateBlockBudget, snap)
		if strings.Contains(block, "- Goals:") {
			t.Fatalf("state block must omit unavailable goal totals on scan error, got:\n%s", block)
		}
		if !strings.Contains(block, "Continue snapshot handoff for scan-err") {
			t.Fatalf("state block must preserve unrelated session history on scan error, got:\n%s", block)
		}
		if got := scans.Load(); got != 1 {
			t.Fatalf("expected failed scan result to be cached within single request (1 scan), got %d", got)
		}

		// Verify snapshot explicitly distinguishes unavailable (non-nil error) from empty.
		_, audit, loadErr := snap.Load(subDir, false)
		if !errors.Is(loadErr, simErr) || audit != nil {
			t.Fatalf("expected snapshot to retain scan error (unavailable != empty), got audit=%v err=%v", audit, loadErr)
		}
	})
}
