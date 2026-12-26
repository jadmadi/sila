package dream

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jadmadi/sila/internal/store"
)

func buildBudgetFixtureAtRoot(t *testing.T, repoDir string) (*store.Store, string) {
	t.Helper()
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "budget.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	p, err := st.EnsureProject(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	projID := p.ID

	goalsDir := filepath.Join(repoDir, "goals")
	if err := os.MkdirAll(goalsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 20; i++ {
		slug := fmt.Sprintf("completed-goal-%03d", i)
		gDir := filepath.Join(goalsDir, slug)
		if err := os.MkdirAll(gDir, 0o755); err != nil {
			t.Fatal(err)
		}
		content := fmt.Sprintf("# Goal: Completed Goal %03d\n\n- **Status**: implemented\n- **Commit**: %012x\n", i, i)
		if err := os.WriteFile(filepath.Join(gDir, "goal.md"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		ret := fmt.Sprintf(`{"goal_slug":"%s","status":"implemented","commit":"%012x"}`, slug, i)
		if err := os.WriteFile(filepath.Join(gDir, "retrospective.json"), []byte(ret), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for i := 1; i <= 5; i++ {
		if _, err := st.InsertMemo(projID, fmt.Sprintf("Architectural Decision %d: pure Go SQLite engine", i), "architect", "", []string{"cmd/sila/main.go"}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 1; i <= 3; i++ {
		if _, err := st.InsertLesson(projID, fmt.Sprintf("Build failed with exit code 127 in step %d: PATH isolation in sandbox", i), "antigravity", "", []string{"cmd/sila/main.go"}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 1; i <= 4; i++ {
		if err := st.InsertDoc(store.Doc{
			ProjectID: projID,
			Title:     fmt.Sprintf("Doc Specification %d", i),
			Content:   fmt.Sprintf("Detailed engineering spec content for module %d with extensive documentation.", i),
			URL:       fmt.Sprintf("https://example.com/spec-%d", i),
		}); err != nil {
			t.Fatal(err)
		}
	}
	openItems := make([]string, 8)
	for i := range openItems {
		openItems[i] = fmt.Sprintf("Task %d: verify isolated container sandbox", i+1)
	}
	decisions := make([]string, 4)
	for i := range decisions {
		decisions[i] = fmt.Sprintf("Design decision %d: Gobstopper cache-pinned architecture", i+1)
	}
	if err := st.InsertHandoff(store.Handoff{
		ProjectID: projID,
		Agent:     "antigravity",
		Branch:    "fix/budget",
		Summary:   "Comprehensive remediation pass with bounded serialized payload verification.",
		OpenItems: openItems,
		Decisions: decisions,
		RepoFiles: []string{"cmd/sila/main.go", "internal/dream/prime.go"},
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
		Status:    "open",
	}); err != nil {
		t.Fatal(err)
	}
	return st, projID
}

func makeRootOfApproxLength(t *testing.T, targetLen int) string {
	t.Helper()
	base, err := os.MkdirTemp("", "sb-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	cur := base
	for len(cur) < targetLen {
		rem := targetLen - len(cur) - 1
		if rem <= 0 {
			break
		}
		segLen := rem
		if segLen > 40 {
			segLen = 40
		}
		cur = filepath.Join(cur, strings.Repeat("a", segLen))
	}
	return cur
}

func TestResumeBudget(t *testing.T) {
	shortRoot := makeRootOfApproxLength(t, 24)
	medRoot := makeRootOfApproxLength(t, 128)
	longRoot := makeRootOfApproxLength(t, 240)
	utf8Base := t.TempDir()
	utf8Root := filepath.Join(utf8Base, "مشروع-صلة", "日本語-ワークスペース", "repo-é")

	roots := []struct {
		name string
		dir  string
	}{
		{name: "short_24B", dir: shortRoot},
		{name: "medium_128B", dir: medRoot},
		{name: "long_240B", dir: longRoot},
		{name: "utf8_path", dir: utf8Root},
	}

	for _, r := range roots {
		t.Run(r.name, func(t *testing.T) {
			st, projID := buildBudgetFixtureAtRoot(t, r.dir)
			for _, budget := range []int{600, 3000} {
				for rep := 1; rep <= 3; rep++ {
					brief, err := BuildPrimeBriefWithOptions(st, PrimeOptions{
						ProjectDir: r.dir,
						ProjectSel: projID,
						MaxFacts:   5,
						MaxTokens:  budget,
					})
					if err != nil {
						t.Fatalf("[%s budget=%d rep=%d] BuildPrimeBriefWithOptions: %v", r.name, budget, rep, err)
					}
					if brief.BudgetMetrics == nil {
						t.Fatalf("[%s budget=%d rep=%d] nil BudgetMetrics", r.name, budget, rep)
					}
					raw, err := json.Marshal(brief)
					if err != nil {
						t.Fatalf("[%s budget=%d rep=%d] json.Marshal: %v", r.name, budget, rep, err)
					}
					if !utf8.Valid(raw) {
						t.Fatalf("[%s budget=%d rep=%d] encoded JSON contains invalid UTF-8", r.name, budget, rep)
					}
					actualTokens := store.EstimateTokens(len(raw))
					if actualTokens != brief.BudgetMetrics.SerializedTotalTokens {
						t.Fatalf("[%s budget=%d rep=%d] final encoded tokens=%d != BudgetMetrics.SerializedTotalTokens=%d (bytes=%d)",
							r.name, budget, rep, actualTokens, brief.BudgetMetrics.SerializedTotalTokens, len(raw))
					}
					if !brief.BudgetMetrics.FitsBudget {
						t.Fatalf("[%s budget=%d rep=%d] expected FitsBudget=true, got false (actual=%d, err=%q)",
							r.name, budget, rep, actualTokens, brief.Error)
					}
					if actualTokens > budget {
						t.Fatalf("[%s budget=%d rep=%d] serialized payload %d tokens exceeds budget %d",
							r.name, budget, rep, actualTokens, budget)
					}
					if brief.ProjectID != projID {
						t.Fatalf("[%s budget=%d rep=%d] ProjectID clipped/altered: got %q want %q",
							r.name, budget, rep, brief.ProjectID, projID)
					}
					if brief.ProjectDir == "" {
						t.Fatalf("[%s budget=%d rep=%d] ProjectDir unexpectedly cleared", r.name, budget, rep)
					}
				}
			}
		})
	}
}

func TestResumeBudgetReject(t *testing.T) {
	t.Run("one_token_budget_reports_exact_unfit_cost", func(t *testing.T) {
		dir := makeRootOfApproxLength(t, 128)
		st, projID := buildBudgetFixtureAtRoot(t, dir)
		brief, err := BuildPrimeBriefWithOptions(st, PrimeOptions{
			ProjectDir: dir,
			ProjectSel: projID,
			MaxFacts:   5,
			MaxTokens:  1,
		})
		if err != nil {
			t.Fatalf("BuildPrimeBriefWithOptions(MaxTokens=1): %v", err)
		}
		if brief.BudgetMetrics == nil {
			t.Fatal("expected BudgetMetrics on 1-token request")
		}
		if brief.BudgetMetrics.FitsBudget {
			t.Fatalf("expected FitsBudget=false on 1-token request, got true")
		}
		if !brief.BudgetMetrics.BudgetTooSmall || !strings.Contains(brief.Error, "budget_too_small") {
			t.Fatalf("expected budget_too_small error, got BudgetTooSmall=%v err=%q", brief.BudgetMetrics.BudgetTooSmall, brief.Error)
		}
		raw, err := json.Marshal(brief)
		if err != nil {
			t.Fatalf("json.Marshal: %v", err)
		}
		if !json.Valid(raw) || !utf8.Valid(raw) {
			t.Fatalf("invalid JSON or UTF-8 on 1-token request")
		}
		actualTokens := store.EstimateTokens(len(raw))
		if actualTokens != brief.BudgetMetrics.SerializedTotalTokens {
			t.Fatalf("1-token actual=%d != BudgetMetrics.SerializedTotalTokens=%d", actualTokens, brief.BudgetMetrics.SerializedTotalTokens)
		}
		if brief.ProjectID != projID {
			t.Fatalf("ProjectID clipped on 1-token request: got %q want %q", brief.ProjectID, projID)
		}
	})

	t.Run("oversized_required_root_and_utf8_markdown_never_clips_id_or_breaks_utf8", func(t *testing.T) {
		dir := makeRootOfApproxLength(t, 240)
		st, projID := buildBudgetFixtureAtRoot(t, dir)
		// Request a tight budget just below the irreducible metadata + long root envelope.
		brief, err := BuildPrimeBriefWithOptions(st, PrimeOptions{
			ProjectDir:      dir,
			ProjectSel:      projID,
			MaxFacts:        5,
			MaxTokens:       180,
			IncludeMarkdown: true,
		})
		if err != nil {
			t.Fatalf("BuildPrimeBriefWithOptions(MaxTokens=180): %v", err)
		}
		if brief.BudgetMetrics == nil {
			t.Fatal("expected BudgetMetrics")
		}
		raw, err := json.Marshal(brief)
		if err != nil {
			t.Fatalf("json.Marshal: %v", err)
		}
		if !json.Valid(raw) || !utf8.Valid(raw) {
			t.Fatalf("invalid JSON or UTF-8 on oversized required envelope")
		}
		actualTokens := store.EstimateTokens(len(raw))
		if actualTokens != brief.BudgetMetrics.SerializedTotalTokens {
			t.Fatalf("actual=%d != BudgetMetrics.SerializedTotalTokens=%d", actualTokens, brief.BudgetMetrics.SerializedTotalTokens)
		}
		if brief.BudgetMetrics.FitsBudget {
			t.Fatalf("expected FitsBudget=false for 180-token budget with 240B root, got true (actual=%d)", actualTokens)
		}
		if brief.ProjectID != projID {
			t.Fatalf("ProjectID was clipped: got %q want %q", brief.ProjectID, projID)
		}
	})

	t.Run("truncateUTF8Bytes_never_splits_multibyte_rune", func(t *testing.T) {
		s := "مرحبا بالعالم — 日本語テスト"
		for limit := 0; limit <= len(s)+2; limit++ {
			got := truncateUTF8Bytes(s, limit)
			if !utf8.ValidString(got) {
				t.Fatalf("truncateUTF8Bytes(s, %d) produced invalid UTF-8: %q", limit, got)
			}
			if len(got) > limit {
				t.Fatalf("truncateUTF8Bytes(s, %d) exceeded byte limit: len=%d", limit, len(got))
			}
		}
	})
}
