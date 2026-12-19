package dream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/store"
)

var frozenResumeBenchNow = time.Date(2026, 6, 1, 12, 30, 0, 0, time.UTC)

// nearestRankPercentile returns the nearest-rank percentile (pct in 1..100)
// without mutating the caller's slice.
// Formula: rank = ceil((pct / 100) * N), 1-indexed -> index = rank - 1.
func nearestRankPercentile(samples []time.Duration, pct int) time.Duration {
	if len(samples) == 0 {
		return 0
	}
	if pct <= 0 {
		pct = 1
	}
	if pct > 100 {
		pct = 100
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

type resumeLatencySample struct {
	SummaryDuration  time.Duration
	BlockDuration    time.Duration
	CombinedDuration time.Duration
	Failed           bool
	Reason           string
}

type resumeLatencyReport struct {
	Scale             string
	TotalSamples      int
	FailedSamples     int
	Passed            bool
	SummaryP50        time.Duration
	SummaryP95        time.Duration
	BlockP50          time.Duration
	BlockP95          time.Duration
	CombinedP50       time.Duration
	CombinedP95       time.Duration
	CombinedDurations []time.Duration
	FailureReasons    []string
}

func summarizeResumeSamples(scale string, samples []resumeLatencySample) resumeLatencyReport {
	rep := resumeLatencyReport{
		Scale:             scale,
		TotalSamples:      len(samples),
		CombinedDurations: make([]time.Duration, 0, len(samples)),
	}
	if len(samples) == 0 {
		rep.Passed = false
		return rep
	}
	summaryDurs := make([]time.Duration, 0, len(samples))
	blockDurs := make([]time.Duration, 0, len(samples))
	for _, s := range samples {
		summaryDurs = append(summaryDurs, s.SummaryDuration)
		blockDurs = append(blockDurs, s.BlockDuration)
		rep.CombinedDurations = append(rep.CombinedDurations, s.CombinedDuration)
		if s.Failed {
			rep.FailedSamples++
			if s.Reason != "" {
				rep.FailureReasons = append(rep.FailureReasons, s.Reason)
			}
		}
	}
	rep.SummaryP50 = nearestRankPercentile(summaryDurs, 50)
	rep.SummaryP95 = nearestRankPercentile(summaryDurs, 95)
	rep.BlockP50 = nearestRankPercentile(blockDurs, 50)
	rep.BlockP95 = nearestRankPercentile(blockDurs, 95)
	rep.CombinedP50 = nearestRankPercentile(rep.CombinedDurations, 50)
	rep.CombinedP95 = nearestRankPercentile(rep.CombinedDurations, 95)
	rep.Passed = rep.FailedSamples == 0
	return rep
}

type resumeLatencyExpectation struct {
	ExpectedProjectID    string
	ExpectedBranch       string
	ExpectedActiveAction string
	ExpectedReadyGoals   int
	ExpectedCompleted    int
}

func validateResumePayload(rawJSON []byte, stateBlock string, exp resumeLatencyExpectation) error {
	var summary PrimeSummary
	if err := json.Unmarshal(rawJSON, &summary); err != nil {
		return fmt.Errorf("invalid_json: %w", err)
	}
	if summary.Error != "" {
		return fmt.Errorf("prime_error: %s", summary.Error)
	}
	if exp.ExpectedProjectID != "" && summary.ProjectID != exp.ExpectedProjectID {
		return fmt.Errorf("wrong_project: got %q want %q", summary.ProjectID, exp.ExpectedProjectID)
	}
	if exp.ExpectedBranch != "" && summary.Git.Branch != exp.ExpectedBranch {
		return fmt.Errorf("wrong_branch: got %q want %q", summary.Git.Branch, exp.ExpectedBranch)
	}
	if summary.ActiveHandoff == nil {
		return errors.New("missing_active_handoff")
	}
	if exp.ExpectedActiveAction != "" {
		found := false
		for _, item := range summary.ActiveHandoff.OpenItems {
			if strings.Contains(item, exp.ExpectedActiveAction) {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("missing_active_action: %q not found", exp.ExpectedActiveAction)
		}
	}
	if summary.CompletedGoalsCount != exp.ExpectedCompleted {
		return fmt.Errorf("completed_goals_mismatch: got %d want %d", summary.CompletedGoalsCount, exp.ExpectedCompleted)
	}
	if exp.ExpectedReadyGoals > 0 {
		wantReady := fmt.Sprintf("; %d ready", exp.ExpectedReadyGoals)
		if !strings.Contains(stateBlock, wantReady) {
			return fmt.Errorf("missing_goal_ready_count: expected %q in state block %q", wantReady, stateBlock)
		}
	}
	return nil
}

type resumeLatencyFixture struct {
	RepoDir        string
	DBPath         string
	Store          *store.Store
	ProjectID      string
	Branch         string
	HeadSHA        string
	GoalCount      int
	CompletedCount int
	ReadyCount     int
	ActiveAction   string
}

func runGitDeterministic(tb testing.TB, dir string, env []string, args ...string) string {
	tb.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		tb.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

// buildResumeLatencyFixture builds a deterministic isolated Git repo with:
// - 10 commits on branch feat/resume-bench with frozen dates and deterministic SHA
// - 500 facts (mix of memos and lessons)
// - 3 session cards
// - 50 handoffs (49 historical + 1 active on feat/resume-bench at HEAD)
// - goalCount goals (implemented, blocked pending, and ready pending)
func buildResumeLatencyFixture(tb testing.TB, goalCount int) *resumeLatencyFixture {
	tb.Helper()

	homeDir := tb.TempDir()
	tb.Setenv("HOME", homeDir)
	tb.Setenv("XDG_DATA_HOME", filepath.Join(homeDir, ".local", "share"))
	tb.Setenv("XDG_CONFIG_HOME", filepath.Join(homeDir, ".config"))
	tb.Setenv("XDG_CACHE_HOME", filepath.Join(homeDir, ".cache"))
	tb.Setenv("SILA_GOALS_ROOT", "")
	tb.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	tb.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(homeDir, ".gitconfig"))

	repoDir := filepath.Join(tb.TempDir(), fmt.Sprintf("resume-bench-%d", goalCount))
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		tb.Fatal(err)
	}

	baseEnv := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + homeDir,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + filepath.Join(homeDir, ".gitconfig"),
		"GIT_AUTHOR_NAME=Resume Bench",
		"GIT_AUTHOR_EMAIL=bench@sila.local",
		"GIT_COMMITTER_NAME=Resume Bench",
		"GIT_COMMITTER_EMAIL=bench@sila.local",
	}

	branch := "feat/resume-bench"
	runGitDeterministic(tb, repoDir, baseEnv, "init", "-b", branch)

	// Create 10 deterministic commits with frozen timestamps.
	srcDir := filepath.Join(repoDir, "pkg", "adapter")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		tb.Fatal(err)
	}
	for i := 1; i <= 10; i++ {
		fName := filepath.Join(srcDir, fmt.Sprintf("module_%02d.go", i))
		content := fmt.Sprintf("package adapter\n\n// Module%02d deterministic benchmark fixture file.\nfunc Module%02d() int { return %d }\n", i, i, i)
		if err := os.WriteFile(fName, []byte(content), 0o644); err != nil {
			tb.Fatal(err)
		}
		commitTime := frozenResumeBenchNow.Add(-time.Duration(11-i) * 10 * time.Minute).Format(time.RFC3339)
		cEnv := append(append([]string(nil), baseEnv...),
			"GIT_AUTHOR_DATE="+commitTime,
			"GIT_COMMITTER_DATE="+commitTime,
		)
		runGitDeterministic(tb, repoDir, cEnv, "add", ".")
		runGitDeterministic(tb, repoDir, cEnv, "commit", "-m", fmt.Sprintf("feat(bench): deterministic fixture commit %02d", i))
	}
	headSHA := runGitDeterministic(tb, repoDir, baseEnv, "rev-parse", "HEAD")

	// Seed deterministic goals structure.
	completedCount := 0
	readyCount := 0
	if goalCount > 0 {
		goalsDir := filepath.Join(repoDir, "goals")
		if err := os.MkdirAll(goalsDir, 0o755); err != nil {
			tb.Fatal(err)
		}
		for i := 1; i <= goalCount; i++ {
			slug := fmt.Sprintf("bench-goal-%04d", i)
			gDir := filepath.Join(goalsDir, slug)
			if err := os.MkdirAll(gDir, 0o755); err != nil {
				tb.Fatal(err)
			}
			var body string
			switch {
			case i%3 == 0:
				// Implemented goal
				completedCount++
				body = fmt.Sprintf("# Goal: Bench Goal %04d\n\n- **Status**: implemented\n- **Commit**: %s\n", i, headSHA[:12])
				ret := fmt.Sprintf(`{"goal_slug":"%s","status":"implemented","commit":"%s"}`, slug, headSHA[:12])
				if err := os.WriteFile(filepath.Join(gDir, "retrospective.json"), []byte(ret), 0o644); err != nil {
					tb.Fatal(err)
				}
			case i%5 == 0 && i > 1:
				// Pending goal blocked on bench-goal-0001 (which is pending)
				body = fmt.Sprintf("# Goal: Bench Goal %04d\n\n- **Status**: pending\n- **Depends On**: bench-goal-0001\n", i)
			default:
				// Ready pending goal
				readyCount++
				body = fmt.Sprintf("# Goal: Bench Goal %04d\n\n- **Status**: pending\n", i)
			}
			if err := os.WriteFile(filepath.Join(gDir, "goal.md"), []byte(body), 0o644); err != nil {
				tb.Fatal(err)
			}
			if i%3 != 0 {
				if err := os.WriteFile(filepath.Join(gDir, "plan.md"), []byte("# Plan\n\n- [ ] Complete benchmark task\n"), 0o644); err != nil {
					tb.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(gDir, "facts.md"), []byte("# Facts\n\n- Deterministic benchmark fixture.\n"), 0o644); err != nil {
					tb.Fatal(err)
				}
			}
		}
	}

	dbPath := filepath.Join(tb.TempDir(), fmt.Sprintf("resume-bench-%d.db", goalCount))
	st, err := store.Open(dbPath)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = st.Close() })

	proj, err := st.EnsureProject(repoDir)
	if err != nil {
		tb.Fatal(err)
	}

	// Seed 500 facts (memos and lessons) with frozen timestamps.
	for i := 1; i <= 500; i++ {
		kind := "memo"
		if i%2 == 0 {
			kind = "lesson"
		}
		ts := frozenResumeBenchNow.Add(-time.Duration(501-i) * time.Minute).Format(time.RFC3339)
		if err := st.UpsertFact(store.Fact{
			ID:            fmt.Sprintf("bench-fact-%04d", i),
			ProjectID:     proj.ID,
			Kind:          kind,
			Claim:         fmt.Sprintf("Benchmark %s %04d: keep pkg/adapter/module_%02d.go pure Go and deterministic", kind, i, (i%10)+1),
			Confidence:    "grounded",
			Corroboration: "grounded",
			FirstSeen:     ts,
			RepoFiles:     []string{fmt.Sprintf("pkg/adapter/module_%02d.go", (i%10)+1)},
			Tools:         []string{"bench-agent"},
			FileRefsExist: true,
			Verified:      true,
			ReviewStatus:  "approved",
		}); err != nil {
			tb.Fatalf("upsert fact %d: %v", i, err)
		}
	}

	// Seed 3 session cards with frozen timestamps relative to frozenResumeBenchNow.
	for i := 1; i <= 3; i++ {
		cardTime := frozenResumeBenchNow.Add(-time.Duration(4-i) * 15 * time.Minute)
		if _, err := st.SaveSessionCard(context.Background(), store.SessionCard{
			ProjectID:  proj.ID,
			SessionID:  fmt.Sprintf("bench-sess-%02d", i),
			Agent:      "claude-code",
			CreatedAt:  cardTime,
			Intent:     fmt.Sprintf("Bench session %d intent", i),
			Outcome:    fmt.Sprintf("Completed deterministic stage %d", i),
			NextAction: store.CardNextAction{Text: "Run adapter benchmark verification"},
		}); err != nil {
			tb.Fatalf("save session card %d: %v", i, err)
		}
	}

	// Seed 50 handoffs: 49 historical + 1 active open handoff on active branch at HEAD.
	for i := 1; i <= 49; i++ {
		ts := frozenResumeBenchNow.Add(-time.Duration(51-i) * time.Hour).Format(time.RFC3339)
		if err := st.InsertHandoff(store.Handoff{
			ID:        fmt.Sprintf("bench-handoff-%03d", i),
			ProjectID: proj.ID,
			Agent:     "codex",
			Branch:    "feat/older-work",
			Summary:   fmt.Sprintf("Historical handoff %03d", i),
			OpenItems: []string{fmt.Sprintf("Historical step %03d", i)},
			RepoFiles: []string{"pkg/adapter/module_01.go"},
			CreatedAt: ts,
			Status:    string(store.HandoffResolved),
		}); err != nil {
			tb.Fatalf("insert historical handoff %d: %v", i, err)
		}
	}
	activeAction := "Run adapter benchmark verification"
	if err := st.InsertHandoff(store.Handoff{
		ID:        "bench-handoff-active",
		ProjectID: proj.ID,
		Agent:     "claude-code",
		Branch:    branch,
		HeadSHA:   headSHA,
		Summary:   "Active benchmark handoff at deterministic HEAD.",
		OpenItems: []string{activeAction, "Confirm single goal scan across prime and state block"},
		Decisions: []string{"Keep request-local snapshot without global cache"},
		RepoFiles: []string{"pkg/adapter/module_01.go"},
		CreatedAt: time.Now().UTC().Add(-5 * time.Minute).Format(time.RFC3339),
		Status:    "open",
	}); err != nil {
		tb.Fatalf("insert active handoff: %v", err)
	}

	return &resumeLatencyFixture{
		RepoDir:        repoDir,
		DBPath:         dbPath,
		Store:          st,
		ProjectID:      proj.ID,
		Branch:         branch,
		HeadSHA:        headSHA,
		GoalCount:      goalCount,
		CompletedCount: completedCount,
		ReadyCount:     readyCount,
		ActiveAction:   activeAction,
	}
}

func runTimedResumeStart(ctx context.Context, fix *resumeLatencyFixture) resumeLatencySample {
	startCombined := time.Now()
	if err := ctx.Err(); err != nil {
		return resumeLatencySample{
			CombinedDuration: time.Since(startCombined),
			Failed:           true,
			Reason:           "timeout: " + err.Error(),
		}
	}

	snap := NewGoalSnapshot()
	tSummary := time.Now()
	summary, err := BuildPrimeBriefWithOptions(fix.Store, PrimeOptions{
		ProjectDir:   fix.RepoDir,
		MaxFacts:     5,
		MaxTokens:    3000,
		Ctx:          ctx,
		GoalSnapshot: snap,
	})
	dSummary := time.Since(tSummary)
	if err != nil {
		return resumeLatencySample{
			SummaryDuration:  dSummary,
			CombinedDuration: time.Since(startCombined),
			Failed:           true,
			Reason:           "summary_error: " + err.Error(),
		}
	}

	tBlock := time.Now()
	stateBlock := LoadStateBlockWithSnapshot(ctx, fix.Store, summary.ProjectID, summary.ProjectDir, frozenResumeBenchNow, 6*time.Hour, StateBlockBudget, snap)
	dBlock := time.Since(tBlock)
	summary.StateBlock = stateBlock
	FinalizePrimeBudget(summary, 3000)

	raw, marshalErr := json.Marshal(summary)
	dCombined := time.Since(startCombined)
	if marshalErr != nil {
		return resumeLatencySample{
			SummaryDuration:  dSummary,
			BlockDuration:    dBlock,
			CombinedDuration: dCombined,
			Failed:           true,
			Reason:           "marshal_error: " + marshalErr.Error(),
		}
	}

	if err := ctx.Err(); err != nil {
		return resumeLatencySample{
			SummaryDuration:  dSummary,
			BlockDuration:    dBlock,
			CombinedDuration: dCombined,
			Failed:           true,
			Reason:           "timeout: " + err.Error(),
		}
	}

	exp := resumeLatencyExpectation{
		ExpectedProjectID:    fix.ProjectID,
		ExpectedBranch:       fix.Branch,
		ExpectedActiveAction: fix.ActiveAction,
		ExpectedReadyGoals:   fix.ReadyCount,
		ExpectedCompleted:    fix.CompletedCount,
	}
	if err := validateResumePayload(raw, stateBlock, exp); err != nil {
		return resumeLatencySample{
			SummaryDuration:  dSummary,
			BlockDuration:    dBlock,
			CombinedDuration: dCombined,
			Failed:           true,
			Reason:           err.Error(),
		}
	}
	return resumeLatencySample{
		SummaryDuration:  dSummary,
		BlockDuration:    dBlock,
		CombinedDuration: dCombined,
	}
}

func TestResumeLatency(t *testing.T) {
	t.Run("nearest_rank_percentile", func(t *testing.T) {
		// AC-001: Given 30 values 1 through 30 milliseconds, nearest-rank p50=15 and p95=29.
		vals := make([]time.Duration, 30)
		for i := 0; i < 30; i++ {
			// Intentionally reversed to confirm sorting does not rely on pre-sorted input.
			vals[i] = time.Duration(30-i) * time.Millisecond
		}
		p50 := nearestRankPercentile(vals, 50)
		p95 := nearestRankPercentile(vals, 95)
		if p50 != 15*time.Millisecond {
			t.Fatalf("nearest-rank p50 for 1..30ms = %v, want 15ms", p50)
		}
		if p95 != 29*time.Millisecond {
			t.Fatalf("nearest-rank p95 for 1..30ms = %v, want 29ms", p95)
		}
		// Ensure input slice was not mutated.
		if vals[0] != 30*time.Millisecond {
			t.Fatalf("nearestRankPercentile mutated caller slice")
		}
	})

	scales := []struct {
		name      string
		goalCount int
	}{
		{name: "goals_0", goalCount: 0},
		{name: "goals_25", goalCount: 25},
		{name: "goals_600", goalCount: 600},
	}

	const sampleCount = 5
	for _, sc := range scales {
		t.Run(sc.name, func(t *testing.T) {
			fix := buildResumeLatencyFixture(t, sc.goalCount)
			samples := make([]resumeLatencySample, 0, sampleCount)
			for i := 0; i < sampleCount; i++ {
				samples = append(samples, runTimedResumeStart(context.Background(), fix))
			}
			rep := summarizeResumeSamples(sc.name, samples)
			if rep.TotalSamples != sampleCount {
				t.Fatalf("raw sample count = %d, want %d", rep.TotalSamples, sampleCount)
			}
			if !rep.Passed || rep.FailedSamples != 0 {
				t.Fatalf("scale %s failed (%d/%d): %v", sc.name, rep.FailedSamples, rep.TotalSamples, rep.FailureReasons)
			}
			if rep.CombinedP50 <= 0 || rep.CombinedP95 < rep.CombinedP50 {
				t.Fatalf("invalid monotonic durations: p50=%v p95=%v", rep.CombinedP50, rep.CombinedP95)
			}
			t.Logf("%s samples=%d summary(p50=%v p95=%v) block(p50=%v p95=%v) combined(p50=%v p95=%v)",
				sc.name, rep.TotalSamples, rep.SummaryP50, rep.SummaryP95, rep.BlockP50, rep.BlockP95, rep.CombinedP50, rep.CombinedP95)
		})
	}
}

func TestResumeLatencyReject(t *testing.T) {
	fix := buildResumeLatencyFixture(t, 25)
	baseExp := resumeLatencyExpectation{
		ExpectedProjectID:    fix.ProjectID,
		ExpectedBranch:       fix.Branch,
		ExpectedActiveAction: fix.ActiveAction,
		ExpectedReadyGoals:   fix.ReadyCount,
		ExpectedCompleted:    fix.CompletedCount,
	}

	t.Run("timeout", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 1*time.Nanosecond)
		defer cancel()
		time.Sleep(2 * time.Millisecond)

		start := time.Now()
		time.Sleep(3 * time.Millisecond)
		s := runTimedResumeStart(ctx, fix)
		if s.CombinedDuration <= 0 {
			s.CombinedDuration = time.Since(start)
		}
		// Inject a slow timed-out sample alongside a normal passing sample to ensure
		// slow failed samples are preserved and never dropped or zero-substituted.
		okSample := runTimedResumeStart(context.Background(), fix)
		slowFail := resumeLatencySample{
			CombinedDuration: 42 * time.Millisecond,
			Failed:           true,
			Reason:           "timeout: " + ctx.Err().Error(),
		}
		rep := summarizeResumeSamples("timeout", []resumeLatencySample{okSample, slowFail})
		if !s.Failed {
			t.Fatalf("expected timed-out context to fail sample")
		}
		if rep.Passed {
			t.Fatalf("expected pass to be withheld when timeout occurred")
		}
		if rep.FailedSamples != 1 || rep.TotalSamples != 2 {
			t.Fatalf("got failed=%d total=%d, want 1/2", rep.FailedSamples, rep.TotalSamples)
		}
		if rep.CombinedDurations[1] != 42*time.Millisecond {
			t.Fatalf("elapsed time was not preserved for failed sample: got %v, want 42ms", rep.CombinedDurations[1])
		}
		if rep.CombinedP95 < 42*time.Millisecond {
			t.Fatalf("slow failed sample was dropped from percentiles: p95=%v", rep.CombinedP95)
		}
	})

	t.Run("missing_goal", func(t *testing.T) {
		start := time.Now()
		summary, err := BuildPrimeBriefWithOptions(fix.Store, PrimeOptions{ProjectDir: fix.RepoDir, MaxFacts: 5, MaxTokens: 3000})
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(summary)
		// Deliberately pass a state block missing the expected ready goal count.
		badBlock := "### Continuity state\n- Goals: 1 in flight; 0 ready\n"
		elapsed := time.Since(start)
		if elapsed <= 0 {
			elapsed = time.Microsecond
		}
		verr := validateResumePayload(raw, badBlock, baseExp)
		if verr == nil {
			t.Fatalf("expected missing goal ready count validation error")
		}
		rep := summarizeResumeSamples("missing_goal", []resumeLatencySample{{
			CombinedDuration: elapsed,
			Failed:           true,
			Reason:           verr.Error(),
		}})
		if rep.Passed || rep.FailedSamples != 1 || rep.CombinedDurations[0] != elapsed {
			t.Fatalf("unexpected missing_goal report: %+v", rep)
		}
	})

	t.Run("invalid_json", func(t *testing.T) {
		elapsed := 7 * time.Millisecond
		verr := validateResumePayload([]byte("{not valid json"), "", baseExp)
		if verr == nil || !strings.Contains(verr.Error(), "invalid_json") {
			t.Fatalf("expected invalid_json error, got %v", verr)
		}
		rep := summarizeResumeSamples("invalid_json", []resumeLatencySample{{
			CombinedDuration: elapsed,
			Failed:           true,
			Reason:           verr.Error(),
		}})
		if rep.Passed || rep.FailedSamples != 1 || rep.CombinedDurations[0] != elapsed {
			t.Fatalf("unexpected invalid_json report: %+v", rep)
		}
	})

	t.Run("wrong_project", func(t *testing.T) {
		start := time.Now()
		summary, err := BuildPrimeBriefWithOptions(fix.Store, PrimeOptions{ProjectDir: fix.RepoDir, MaxFacts: 5, MaxTokens: 3000})
		if err != nil {
			t.Fatal(err)
		}
		stateBlock := LoadStateBlock(context.Background(), fix.Store, summary.ProjectID, fix.RepoDir, frozenResumeBenchNow, 6*time.Hour, StateBlockBudget)
		raw, _ := json.Marshal(summary)
		elapsed := time.Since(start)
		if elapsed <= 0 {
			elapsed = time.Microsecond
		}
		wrongExp := baseExp
		wrongExp.ExpectedProjectID = "unrelated-project-id"
		verr := validateResumePayload(raw, stateBlock, wrongExp)
		if verr == nil || !strings.Contains(verr.Error(), "wrong_project") {
			t.Fatalf("expected wrong_project error, got %v", verr)
		}
		rep := summarizeResumeSamples("wrong_project", []resumeLatencySample{{
			CombinedDuration: elapsed,
			Failed:           true,
			Reason:           verr.Error(),
		}})
		if rep.Passed || rep.FailedSamples != 1 || rep.CombinedDurations[0] != elapsed {
			t.Fatalf("unexpected wrong_project report: %+v", rep)
		}
	})
}

func BenchmarkResumeStart(b *testing.B) {
	scales := []struct {
		name      string
		goalCount int
	}{
		{name: "goals_0", goalCount: 0},
		{name: "goals_25", goalCount: 25},
		{name: "goals_600", goalCount: 600},
	}

	for _, sc := range scales {
		b.Run(sc.name, func(b *testing.B) {
			fix := buildResumeLatencyFixture(b, sc.goalCount)
			var totalSummary, totalBlock time.Duration
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				s := runTimedResumeStart(context.Background(), fix)
				if s.Failed {
					b.Fatalf("benchmark sample %d failed: %s", i, s.Reason)
				}
				totalSummary += s.SummaryDuration
				totalBlock += s.BlockDuration
			}
			b.StopTimer()
			if b.N > 0 {
				b.ReportMetric(float64(totalSummary.Microseconds())/float64(b.N)/1000.0, "summary-ms/op")
				b.ReportMetric(float64(totalBlock.Microseconds())/float64(b.N)/1000.0, "block-ms/op")
			}
		})
	}
}
