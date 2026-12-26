package dream

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/store"
)

func runGitMatrix(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func TestBuildRecallMatchReasonsEmitsBranchHeadAndHistorical(t *testing.T) {
	cases := []struct {
		name      string
		curBranch string
		curHEAD   string
		branch    string
		head      string
		stale     bool
		hist      bool
		want      []string
		forbid    []string
	}{
		{
			name:      "matching branch and head",
			curBranch: "main",
			curHEAD:   "abcdef1234567890",
			branch:    "main",
			head:      "abcdef12",
			want:      []string{"project:sila", "current_branch", "current_head", "verified"},
			forbid:    []string{"stale", "historical"},
		},
		{
			name:      "other branch tagged explicitly",
			curBranch: "main",
			curHEAD:   "abcdef1234567890",
			branch:    "feat/old-work",
			head:      "11112222",
			want:      []string{"other_branch:feat/old-work"},
			forbid:    []string{"current_branch", "current_head"},
		},
		{
			name:      "stale historical hit suppresses current_branch/head",
			curBranch: "main",
			curHEAD:   "abcdef1234567890",
			branch:    "main",
			head:      "abcdef12",
			stale:     true,
			hist:      true,
			want:      []string{"stale", "historical"},
			forbid:    []string{"current_branch", "current_head", "verified"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reasons := buildRecallMatchReasons(2, "sila", true, tc.stale, true, nil)
			reasons = appendGitMatchReasons(reasons, tc.curBranch, tc.curHEAD, tc.branch, tc.head, tc.stale, tc.hist)
			for _, w := range tc.want {
				if !slices.Contains(reasons, w) {
					t.Errorf("reasons %v missing %q", reasons, w)
				}
			}
			for _, f := range tc.forbid {
				if slices.Contains(reasons, f) {
					t.Errorf("reasons %v should not contain %q", reasons, f)
				}
			}
		})
	}
}

func TestRecallAndPrimeBranchSwitchCompletedGoalsAndSupersededMatrix(t *testing.T) {
	repo := t.TempDir()
	runGitMatrix(t, repo, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "app.go"), []byte("package app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Create one completed goal and one archived goal entry in GOALS_LOG.md.
	doneGoalDir := filepath.Join(repo, "goals", "shipped-auth")
	if err := os.MkdirAll(doneGoalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(doneGoalDir, "goal.md"), []byte("# Goal: Shipped Auth\n\n## Files to Touch\n- app.go\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(doneGoalDir, "plan.md"), []byte("# Plan\n\n- [x] Shipped\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "goals", "GOALS_LOG.md"), []byte("# Archived Goals\n\n* archived-legacy: 2026-12-01 aaaa111, 2026-12-02 bbbb222, 2026-12-03 cccc333\n  * Archived legacy goal\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitMatrix(t, repo, "add", ".")
	runGitMatrix(t, repo, "commit", "-m", "feat(auth): ship auth (goals/shipped-auth/goal.md)")
	mainHead := runGitMatrix(t, repo, "rev-parse", "HEAD")

	st, err := store.Open(filepath.Join(t.TempDir(), "matrix.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	proj, err := st.EnsureProject(repo)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	insertFact := func(id, claim, branch, head, supersedesID, reviewStatus string) {
		t.Helper()
		_, err := st.DB.Exec(`INSERT INTO facts (
			id, project_id, claim, confidence, repo_files, tools, session_ref, kind,
			branch, head_sha, supersedes_id, review_status, promoted_at, first_seen, refs_checked_at,
			file_refs_exist, is_stale, fact_hash, prev_hash
		) VALUES (?, ?, ?, 'high', '["app.go"]', '["claude"]', 'sess-1', 'memo', ?, ?, ?, ?, ?, ?, ?, 1, 0, ?, ?)`,
			id, proj.ID, claim, branch, head, supersedesID, reviewStatus, now, now, now, "hash-"+id, store.GenesisHash)
		if err != nil {
			t.Fatalf("insertFact %s: %v", id, err)
		}
		_, _ = st.DB.Exec(`INSERT INTO facts_fts (fact_id, project_id, claim, distilled) VALUES (?, ?, ?, ?)`, id, proj.ID, claim, claim)
	}

	// Scenario data:
	// 1. Branch switch: active main decision vs feat/old decision + feat/old handoff.
	insertFact("fact_main_cur", "Token cache uses pure Go SQLite wal mode on main", "main", mainHead, "", "approved")
	insertFact("fact_other_branch", "Token cache uses redis cluster on feat branch", "feat/old", "deadbeef", "", "approved")
	err = st.InsertHandoff(store.Handoff{
		ID:        "hoff_old_branch",
		ProjectID: proj.ID,
		Agent:     "agent-a",
		Branch:    "feat/old",
		HeadSHA:   "deadbeef",
		Summary:   "Old branch work in progress",
		OpenItems: []string{"Continue feat/old experiment"},
	})
	if err != nil {
		t.Fatalf("InsertHandoff: %v", err)
	}

	// 2. Superseded decision: old decision superseded by new decision on main.
	insertFact("fact_dec_old", "Session cookie signing uses deprecated HS256 secret", "main", mainHead, "", "approved")
	insertFact("fact_dec_new", "Session cookie signing uses Ed25519 keys on main", "main", mainHead, "fact_dec_old", "approved")

	t.Run("branch switch ranks current branch and emits current_branch and current_head", func(t *testing.T) {
		res, err := RecallSolutions(st, "token cache", RecallOptions{
			Project:       proj.ID,
			ProjectDir:    repo,
			ProjectOnly:   true,
			SkipRetrieval: true,
		})
		if err != nil {
			t.Fatalf("RecallSolutions: %v", err)
		}
		if len(res.Hits) < 2 {
			t.Fatalf("expected >= 2 hits, got %d", len(res.Hits))
		}
		top := res.Hits[0]
		if top.ID != "fact_main_cur" {
			t.Fatalf("top hit = %q, want fact_main_cur (hits=%+v)", top.ID, res.Hits)
		}
		if !slices.Contains(top.MatchReasons, "current_branch") || !slices.Contains(top.MatchReasons, "current_head") {
			t.Fatalf("top hit MatchReasons %v missing current_branch/current_head", top.MatchReasons)
		}
		other := res.Hits[1]
		if other.ID != "fact_other_branch" || !slices.Contains(other.MatchReasons, "other_branch:feat/old") {
			t.Fatalf("second hit = %q reasons=%v, want fact_other_branch with other_branch:feat/old", other.ID, other.MatchReasons)
		}
	})

	t.Run("superseded decision excluded by default and marked historical under IncludeArchived", func(t *testing.T) {
		resDefault, err := RecallSolutions(st, "session cookie signing", RecallOptions{
			Project:       proj.ID,
			ProjectDir:    repo,
			ProjectOnly:   true,
			SkipRetrieval: true,
		})
		if err != nil {
			t.Fatalf("RecallSolutions default: %v", err)
		}
		if len(resDefault.Hits) != 1 || resDefault.Hits[0].ID != "fact_dec_new" {
			t.Fatalf("default recall must return only superseding fact_dec_new, got %+v", resDefault.Hits)
		}

		resAll, err := RecallSolutions(st, "session cookie signing", RecallOptions{
			Project:         proj.ID,
			ProjectDir:      repo,
			ProjectOnly:     true,
			IncludeArchived: true,
			SkipRetrieval:   true,
		})
		if err != nil {
			t.Fatalf("RecallSolutions IncludeArchived: %v", err)
		}
		if len(resAll.Hits) != 2 {
			t.Fatalf("IncludeArchived recall expected 2 hits, got %d", len(resAll.Hits))
		}
		if resAll.Hits[0].ID != "fact_dec_new" || resAll.Hits[1].ID != "fact_dec_old" {
			t.Fatalf("expected active decision first and superseded second, got %q then %q", resAll.Hits[0].ID, resAll.Hits[1].ID)
		}
		if !resAll.Hits[1].Stale || !slices.Contains(resAll.Hits[1].MatchReasons, "historical") {
			t.Fatalf("superseded hit under IncludeArchived must be stale + historical, got %+v", resAll.Hits[1])
		}
	})

	t.Run("prime hides off-branch handoff, separates completed/archived goals, and renders pack why rationale", func(t *testing.T) {
		summary, err := BuildPrimeBriefWithOptions(st, PrimeOptions{
			ProjectSel:      proj.ID,
			ProjectDir:      repo,
			MaxFacts:        5,
			IncludeMarkdown: true,
			Context: &RecallContext{
				Task:   "token cache",
				Paths:  []string{"app.go"},
				Branch: "main",
				Head:   mainHead,
			},
		})
		if err != nil {
			t.Fatalf("BuildPrimeBriefWithOptions: %v", err)
		}
		// Off-branch handoff is hidden from ActiveHandoff and moved to StaleHandoff.
		if summary.ActiveHandoff != nil {
			t.Fatalf("expected off-branch handoff hidden from ActiveHandoff, got %+v", summary.ActiveHandoff)
		}
		if summary.StaleHandoff == nil {
			t.Fatalf("expected off-branch handoff captured in StaleHandoff")
		}
		// Completed/archived goals never appear as ActiveGoal; superseded facts never appear in TopFacts.
		if summary.ActiveGoal != nil {
			t.Fatalf("completed goal must not appear as ActiveGoal: %+v", summary.ActiveGoal)
		}
		if summary.CompletedGoalsCount != 1 {
			t.Fatalf("CompletedGoalsCount = %d, want 1", summary.CompletedGoalsCount)
		}
		for _, f := range summary.TopFacts {
			if f.ID == "fact_dec_old" {
				t.Fatalf("superseded fact_dec_old leaked into prime TopFacts")
			}
		}
		// Prime markdown labels completed goals as historical and prints *(why: ...)* rationale in Context Recall Pack.
		if !strings.Contains(summary.Markdown, "Historical completed work") {
			t.Fatalf("prime markdown missing historical separation note:\n%s", summary.Markdown)
		}
		if !strings.Contains(summary.Markdown, "*(why:") || !strings.Contains(summary.Markdown, "current_branch") {
			t.Fatalf("prime markdown Context Recall Pack missing inclusion rationale:\n%s", summary.Markdown)
		}
	})
}
