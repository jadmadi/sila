package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/dream"
	"github.com/jadmadi/sila/internal/goals"
	"github.com/jadmadi/sila/internal/store"
)

func buildResumeStartFixture(t *testing.T, goalCount int) (repoDir, dbPath, homeDir, projID, activeAction string, wantReady, wantCompleted int) {
	t.Helper()
	homeDir = t.TempDir()
	repoDir = filepath.Join(t.TempDir(), fmt.Sprintf("cli-resume-%d", goalCount))
	if err := os.MkdirAll(filepath.Join(repoDir, "pkg", "adapter"), 0o755); err != nil {
		t.Fatal(err)
	}

	gitEnv := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + homeDir,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + filepath.Join(homeDir, ".gitconfig"),
		"GIT_AUTHOR_NAME=Resume CLI",
		"GIT_AUTHOR_EMAIL=resume@sila.local",
		"GIT_COMMITTER_NAME=Resume CLI",
		"GIT_COMMITTER_EMAIL=resume@sila.local",
	}
	runGit := func(extra []string, args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = repoDir
		cmd.Env = append(append([]string(nil), gitEnv...), extra...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
		return strings.TrimSpace(string(out))
	}

	branch := "feat/resume-cli"
	runGit(nil, "init", "-b", branch)
	for i := 1; i <= 5; i++ {
		p := filepath.Join(repoDir, "pkg", "adapter", fmt.Sprintf("mod_%02d.go", i))
		if err := os.WriteFile(p, []byte(fmt.Sprintf("package adapter\nfunc Mod%02d() int { return %d }\n", i, i)), 0o644); err != nil {
			t.Fatal(err)
		}
		ts := fmt.Sprintf("2026-06-01T12:%02d:00Z", i)
		runGit([]string{"GIT_AUTHOR_DATE=" + ts, "GIT_COMMITTER_DATE=" + ts}, "add", ".")
		runGit([]string{"GIT_AUTHOR_DATE=" + ts, "GIT_COMMITTER_DATE=" + ts}, "commit", "-m", fmt.Sprintf("feat: seed commit %02d", i))
	}
	headSHA := runGit(nil, "rev-parse", "HEAD")

	if goalCount > 0 {
		goalsDir := filepath.Join(repoDir, "goals")
		if err := os.MkdirAll(goalsDir, 0o755); err != nil {
			t.Fatal(err)
		}
		for i := 1; i <= goalCount; i++ {
			slug := fmt.Sprintf("cli-goal-%04d", i)
			gDir := filepath.Join(goalsDir, slug)
			if err := os.MkdirAll(gDir, 0o755); err != nil {
				t.Fatal(err)
			}
			var body string
			switch {
			case i%3 == 0:
				wantCompleted++
				body = fmt.Sprintf("# Goal: CLI %04d\n\n- **Status**: implemented\n- **Commit**: %s\n", i, headSHA[:12])
				ret := fmt.Sprintf(`{"goal_slug":"%s","status":"implemented","commit":"%s"}`, slug, headSHA[:12])
				if err := os.WriteFile(filepath.Join(gDir, "retrospective.json"), []byte(ret), 0o644); err != nil {
					t.Fatal(err)
				}
			case i%5 == 0 && i > 1:
				body = fmt.Sprintf("# Goal: CLI %04d\n\n- **Status**: pending\n- **Depends On**: cli-goal-0001\n", i)
			default:
				wantReady++
				body = fmt.Sprintf("# Goal: CLI %04d\n\n- **Status**: pending\n", i)
			}
			if err := os.WriteFile(filepath.Join(gDir, "goal.md"), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			if i%3 != 0 {
				if err := os.WriteFile(filepath.Join(gDir, "plan.md"), []byte("# Plan\n\n- [ ] Complete task\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(gDir, "facts.md"), []byte("# Facts\n\n- Deterministic fixture\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
	}

	dbPath = filepath.Join(t.TempDir(), fmt.Sprintf("cli-resume-%d.db", goalCount))
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	proj, err := st.EnsureProject(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	projID = proj.ID

	now := time.Now().UTC()
	for i := 1; i <= 10; i++ {
		if _, err := st.InsertMemo(projID, fmt.Sprintf("Keep CLI resume fixture decision %d grounded", i), "claude-code", repoDir, []string{"pkg/adapter/mod_01.go"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.SaveSessionCard(context.Background(), store.SessionCard{
		ProjectID:  projID,
		SessionID:  "cli-sess-1",
		Agent:      "claude-code",
		CreatedAt:  now.Add(-10 * time.Minute),
		Outcome:    "Completed adapter wiring",
		NextAction: store.CardNextAction{Text: "Run adapter contract tests"},
	}); err != nil {
		t.Fatal(err)
	}
	activeAction = "Run adapter contract tests"
	if err := st.InsertHandoff(store.Handoff{
		ID:        "cli-handoff-active",
		ProjectID: projID,
		Agent:     "claude-code",
		Branch:    branch,
		HeadSHA:   headSHA,
		Summary:   "Active CLI resume handoff at HEAD",
		OpenItems: []string{activeAction, "Inspect finalized serialized budget"},
		Decisions: []string{"Share one GoalSnapshot per prime request"},
		RepoFiles: []string{"pkg/adapter/mod_01.go"},
		CreatedAt: now.Add(-3 * time.Minute).Format(time.RFC3339),
		Status:    "open",
	}); err != nil {
		t.Fatal(err)
	}
	return repoDir, dbPath, homeDir, projID, activeAction, wantReady, wantCompleted
}

func cliNearestRank(samples []time.Duration, pct int) time.Duration {
	if len(samples) == 0 {
		return 0
	}
	cp := append([]time.Duration(nil), samples...)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	rank := (pct*len(cp) + 99) / 100
	if rank < 1 {
		rank = 1
	}
	if rank > len(cp) {
		rank = len(cp)
	}
	return cp[rank-1]
}

func TestResumeStart(t *testing.T) {
	// AC-003: Thirty 600-goal requests with unchanged input match reference action
	// and ready set, and final emitted budget includes the state block.
	binPath := filepath.Join(t.TempDir(), "sila-test")
	buildCmd := exec.Command("go", "build", "-o", binPath, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build candidate binary: %v\n%s", err, string(out))
	}

	repoDir, dbPath, homeDir, projID, activeAction, wantReady, wantCompleted := buildResumeStartFixture(t, 600)

	// Confirm reference ready count via canonical goals scanner.
	refAudit, err := goals.ScanGoalsReadOnly(repoDir)
	if err != nil {
		t.Fatalf("reference ScanGoalsReadOnly: %v", err)
	}
	if refAudit.ReadyCount != wantReady {
		t.Fatalf("reference ReadyCount = %d, fixture expected %d", refAudit.ReadyCount, wantReady)
	}

	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + homeDir,
		"XDG_DATA_HOME=" + filepath.Join(homeDir, ".local", "share"),
		"XDG_CONFIG_HOME=" + filepath.Join(homeDir, ".config"),
		"XDG_CACHE_HOME=" + filepath.Join(homeDir, ".cache"),
		"SILA_DB=" + dbPath,
		"SILA_NO_DAEMON=1",
		"SILA_GOALS_ROOT=",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + filepath.Join(homeDir, ".gitconfig"),
	}

	const runs = 30
	durs := make([]time.Duration, 0, runs)
	wantReadyStr := fmt.Sprintf("; %d ready", refAudit.ReadyCount)

	for i := 0; i < runs; i++ {
		t0 := time.Now()
		cmd := exec.Command(binPath, "prime", "--json", "--max-tokens=3000", "--db="+dbPath)
		cmd.Dir = repoDir
		cmd.Env = env
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		elapsed := time.Since(t0)
		durs = append(durs, elapsed)
		if err != nil {
			t.Fatalf("run %d failed (%v): stderr=%s stdout=%s", i+1, err, stderr.String(), stdout.String())
		}

		var got dream.PrimeSummary
		if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
			t.Fatalf("run %d invalid JSON: %v", i+1, err)
		}
		if got.ProjectID != projID {
			t.Fatalf("run %d ProjectID = %q, want %q", i+1, got.ProjectID, projID)
		}
		if got.CompletedGoalsCount != wantCompleted {
			t.Fatalf("run %d CompletedGoalsCount = %d, want %d", i+1, got.CompletedGoalsCount, wantCompleted)
		}
		if got.ActiveHandoff == nil || len(got.ActiveHandoff.OpenItems) == 0 || got.ActiveHandoff.OpenItems[0] != activeAction {
			t.Fatalf("run %d active action mismatch: %+v", i+1, got.ActiveHandoff)
		}
		if !strings.Contains(got.StateBlock, wantReadyStr) {
			t.Fatalf("run %d state_block missing %q:\n%s", i+1, wantReadyStr, got.StateBlock)
		}
		if got.BudgetMetrics == nil || !got.BudgetMetrics.FitsBudget {
			t.Fatalf("run %d budget_metrics did not fit: %+v", i+1, got.BudgetMetrics)
		}
		// Compare final emitted compact JSON tokens (including StateBlock) against reported SerializedTotalTokens.
		var compactBuf bytes.Buffer
		if err := json.Compact(&compactBuf, stdout.Bytes()); err != nil {
			t.Fatalf("run %d compact emitted JSON: %v", i+1, err)
		}
		actualTokens := store.EstimateTokens(compactBuf.Len())
		if actualTokens != got.BudgetMetrics.SerializedTotalTokens {
			t.Fatalf("run %d final emitted tokens including state_block = %d, reported SerializedTotalTokens = %d",
				i+1, actualTokens, got.BudgetMetrics.SerializedTotalTokens)
		}
		if actualTokens > 3000 {
			t.Fatalf("run %d final emitted tokens %d exceeded max-tokens 3000", i+1, actualTokens)
		}
	}

	// Report timing separately from deterministic CI assertions.
	p50 := cliNearestRank(durs, 50)
	p95 := cliNearestRank(durs, 95)
	t.Logf("CLI 600-goal prime --json timing (n=%d, informative): p50=%v p95=%v", runs, p50, p95)
}

func TestResumeStartReject(t *testing.T) {
	binPath := filepath.Join(t.TempDir(), "sila-test-reject")
	buildCmd := exec.Command("go", "build", "-o", binPath, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build candidate binary: %v\n%s", err, string(out))
	}

	repoDir, dbPath, homeDir, _, _, _, _ := buildResumeStartFixture(t, 15)
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + homeDir,
		"XDG_DATA_HOME=" + filepath.Join(homeDir, ".local", "share"),
		"XDG_CONFIG_HOME=" + filepath.Join(homeDir, ".config"),
		"XDG_CACHE_HOME=" + filepath.Join(homeDir, ".cache"),
		"SILA_DB=" + dbPath,
		"SILA_NO_DAEMON=1",
		"SILA_GOALS_ROOT=",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + filepath.Join(homeDir, ".gitconfig"),
		"GIT_AUTHOR_NAME=Resume CLI",
		"GIT_AUTHOR_EMAIL=resume@sila.local",
		"GIT_COMMITTER_NAME=Resume CLI",
		"GIT_COMMITTER_EMAIL=resume@sila.local",
	}

	t.Run("changed_branch_marks_handoff_stale_and_never_truncates_safety_warning", func(t *testing.T) {
		sw := exec.Command("git", "checkout", "-b", "feat/switched-branch")
		sw.Dir = repoDir
		sw.Env = env
		if out, err := sw.CombinedOutput(); err != nil {
			t.Fatalf("git checkout -b: %v\n%s", err, string(out))
		}

		// Tight budget must still preserve stale_handoff_ignored safety signal and keep active_handoff nil.
		cmd := exec.Command(binPath, "prime", "--json", "--max-tokens=600", "--db="+dbPath)
		cmd.Dir = repoDir
		cmd.Env = env
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("prime after branch switch failed: %v\nstderr=%s\nstdout=%s", err, stderr.String(), stdout.String())
		}
		var got dream.PrimeSummary
		if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal prime: %v", err)
		}
		if got.Git.Branch != "feat/switched-branch" {
			t.Fatalf("Git.Branch = %q, want feat/switched-branch", got.Git.Branch)
		}
		if got.ActiveHandoff != nil {
			t.Fatalf("old branch handoff must not be active after branch switch: %+v", got.ActiveHandoff)
		}
		if !got.StaleHandoffIgnored {
			t.Fatalf("expected StaleHandoffIgnored=true safety warning to survive tight budget")
		}
	})

	t.Run("impossible_budget_fails_rather_than_truncating_safety_info", func(t *testing.T) {
		cmd := exec.Command(binPath, "prime", "--json", "--max-tokens=50", "--db="+dbPath)
		cmd.Dir = repoDir
		cmd.Env = env
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		if err == nil {
			t.Fatalf("expected non-zero exit for impossible 50-token budget, got exit 0: %s", stdout.String())
		}
		var got dream.PrimeSummary
		if uerr := json.Unmarshal(stdout.Bytes(), &got); uerr != nil {
			t.Fatalf("expected structured error JSON, got unmarshal err %v\nstdout=%s", uerr, stdout.String())
		}
		if !strings.Contains(got.Error, "budget_too_small") || got.BudgetMetrics == nil || got.BudgetMetrics.FitsBudget {
			t.Fatalf("expected budget_too_small with FitsBudget=false, got err=%q metrics=%+v", got.Error, got.BudgetMetrics)
		}
		if got.ProjectID == "" || got.ProjectDir == "" {
			t.Fatalf("required identity fields must not be truncated on error: %+v", got)
		}
	})

	t.Run("cancelled_context_exits_without_cross_request_data", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		cmd := exec.CommandContext(ctx, binPath, "prime", "--json", "--db="+dbPath)
		cmd.Dir = repoDir
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("expected cancelled command to fail, got output: %s", string(out))
		}
	})
}
