package goals

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestGoalCharter_ModelAndIntersection(t *testing.T) {
	tempDir := t.TempDir()

	// 1. Inviolable deny path intersection violation
	_, err := CreateCharter(tempDir, "test-goal", "agent-1", "sess-1", []string{"research/notes.md"}, nil, nil, time.Hour)
	if err == nil {
		t.Fatalf("expected capability intersection error when allow path overlaps with default inviolable deny path 'research/*'")
	}
	if !strings.Contains(err.Error(), "capability intersection violation") {
		t.Fatalf("unexpected error message: %v", err)
	}

	// 2. Custom deny path intersection violation
	_, err = CreateCharter(tempDir, "test-goal", "agent-1", "sess-1", []string{"worker/routes.ts"}, []string{"worker/*"}, nil, time.Hour)
	if err == nil {
		t.Fatalf("expected capability intersection error when allow path overlaps with custom deny path 'worker/*'")
	}

	// 3. Valid capability narrowing
	charter, err := CreateCharter(tempDir, "test-goal", "@devin", "sess-123", []string{"cli/cmd/sila/main.go", "cli/internal/goals/claim.go"}, []string{"cli/docs/*"}, nil, 30*time.Minute)
	if err != nil {
		t.Fatalf("unexpected error creating valid charter: %v", err)
	}
	if charter.Agent != "devin" {
		t.Errorf("expected agent 'devin', got %q", charter.Agent)
	}
	if charter.SessionID != "sess-123" {
		t.Errorf("expected session 'sess-123', got %q", charter.SessionID)
	}
	if len(charter.AllowPaths) != 2 {
		t.Errorf("expected 2 allow paths, got %d", len(charter.AllowPaths))
	}
	if charter.MaxDuration != 30*time.Minute {
		t.Errorf("expected 30m duration, got %v", charter.MaxDuration)
	}
	// Verify default inviolable boundaries included in deny paths
	hasResearch := false
	for _, d := range charter.DenyPaths {
		if d == "research/*" {
			hasResearch = true
			break
		}
	}
	if !hasResearch {
		t.Errorf("expected deny paths to contain default inviolable 'research/*', got %v", charter.DenyPaths)
	}
}

func TestGoalCharter_PersistenceAndLifecycle(t *testing.T) {
	tempDir := t.TempDir()

	charter, err := CreateCharter(tempDir, "persist-goal", "claude-code", "", []string{"cli/cmd/sila/*"}, nil, nil, time.Hour)
	if err != nil {
		t.Fatalf("create charter failed: %v", err)
	}

	// Save
	if err := SaveCharter(tempDir, charter); err != nil {
		t.Fatalf("save charter failed: %v", err)
	}

	// Load
	loaded, err := LoadCharter(tempDir, "persist-goal")
	if err != nil {
		t.Fatalf("load charter failed: %v", err)
	}
	if loaded.GoalSlug != "persist-goal" || loaded.Agent != "claude-code" {
		t.Fatalf("loaded charter mismatch: %+v", loaded)
	}

	// List active
	list, err := ListActiveCharters(tempDir)
	if err != nil {
		t.Fatalf("list active charters failed: %v", err)
	}
	if len(list) != 1 || list[0].GoalSlug != "persist-goal" {
		t.Fatalf("unexpected active charters list: %v", list)
	}

	// Expired charter test
	charterExpired, err := CreateCharter(tempDir, "expired-goal", "agent-old", "", []string{"cli/*"}, nil, nil, 10*time.Millisecond)
	if err != nil {
		t.Fatalf("create expired charter failed: %v", err)
	}
	charterExpired.CreatedAt = time.Now().UTC().Add(-1 * time.Hour)
	if err := SaveCharter(tempDir, charterExpired); err != nil {
		t.Fatalf("save expired charter failed: %v", err)
	}

	activeAfter, err := ListActiveCharters(tempDir)
	if err != nil {
		t.Fatalf("list active charters failed: %v", err)
	}
	if len(activeAfter) != 1 || activeAfter[0].GoalSlug != "persist-goal" {
		t.Fatalf("expired charter should not appear in active charters, got: %d", len(activeAfter))
	}

	// Remove
	if err := RemoveCharter(tempDir, "persist-goal"); err != nil {
		t.Fatalf("remove charter failed: %v", err)
	}
	afterRemove, err := ListActiveCharters(tempDir)
	if err != nil {
		t.Fatalf("list active charters failed: %v", err)
	}
	if len(afterRemove) != 0 {
		t.Fatalf("expected 0 active charters after remove, got %d", len(afterRemove))
	}
}

func TestGoalCharter_CollisionDetection(t *testing.T) {
	tempDir := t.TempDir()

	c1, err := CreateCharter(tempDir, "goal-1", "agent-1", "", []string{"cli/cmd/sila/main.go"}, nil, nil, time.Hour)
	if err != nil {
		t.Fatalf("create c1: %v", err)
	}
	if err := SaveCharter(tempDir, c1); err != nil {
		t.Fatalf("save c1: %v", err)
	}

	// Disjoint goal: no collision
	cDisjoint, err := CreateCharter(tempDir, "goal-disjoint", "agent-2", "", []string{"worker/src/index.ts"}, nil, nil, time.Hour)
	if err != nil {
		t.Fatalf("create cDisjoint: %v", err)
	}
	if err := EvaluateCharterCollisions(tempDir, cDisjoint, false); err != nil {
		t.Fatalf("expected no collision for disjoint goal, got: %v", err)
	}

	// Overlapping goal: collision detected
	cOverlap, err := CreateCharter(tempDir, "goal-overlap", "agent-3", "", []string{"cli/cmd/sila/main.go", "cli/internal/goals/view.go"}, nil, nil, time.Hour)
	if err != nil {
		t.Fatalf("create cOverlap: %v", err)
	}
	err = EvaluateCharterCollisions(tempDir, cOverlap, false)
	if err == nil {
		t.Fatalf("expected collision error for overlapping goal, got nil")
	}
	colErr, ok := err.(*CollisionError)
	if !ok {
		t.Fatalf("expected *CollisionError, got %T: %v", err, err)
	}
	if colErr.ConflictingGoal != "goal-1" || colErr.HolderAgent != "agent-1" {
		t.Fatalf("unexpected collision error fields: %+v", colErr)
	}

	// Force override: collision bypassed
	if err := EvaluateCharterCollisions(tempDir, cOverlap, true); err != nil {
		t.Fatalf("expected force=true to bypass collision, got: %v", err)
	}
}

func TestSilaOnboardingCharterAllowsGitattributes(t *testing.T) {
	root := t.TempDir()
	charter, err := CreateCharter(root, "sila-onboarding", "agent-x", "", nil, nil, nil, time.Hour)
	if err != nil {
		t.Fatalf("create charter: %v", err)
	}
	allowed := false
	for _, p := range charter.AllowPaths {
		if p == ".gitattributes" {
			allowed = true
			break
		}
	}
	if !allowed {
		t.Fatalf(".gitattributes missing from allow paths: %+v", charter.AllowPaths)
	}
	for _, f := range []string{".gitattributes", "AGENTS.md", ".gitignore"} {
		if err := ValidateStagedFilesAgainstCharter(charter, []string{f}); err != nil {
			t.Fatalf("sila-created %s rejected: %v", f, err)
		}
	}
}

func TestGoalCharter_ValidateStagedFiles(t *testing.T) {
	tempDir := t.TempDir()

	charter, err := CreateCharter(tempDir, "test-gate-goal", "agent-x", "", []string{"cli/cmd/sila/*", "cli/internal/goals/*"}, []string{"research/*", "worker/*"}, nil, time.Hour)
	if err != nil {
		t.Fatalf("create charter: %v", err)
	}

	// 1. Staged clean files within allow_paths
	cleanFiles := []string{
		"cli/cmd/sila/main.go",
		"cli/internal/goals/charter.go",
	}
	if err := ValidateStagedFilesAgainstCharter(charter, cleanFiles); err != nil {
		t.Fatalf("expected clean validation, got: %v", err)
	}

	// 2. Deny path violation
	deniedFiles := []string{
		"cli/cmd/sila/main.go",
		"research/secret_memo.md",
	}
	err = ValidateStagedFilesAgainstCharter(charter, deniedFiles)
	if err == nil {
		t.Fatalf("expected error for denied path, got nil")
	}
	if !strings.Contains(err.Error(), "denied path") || !strings.Contains(err.Error(), "research/secret_memo.md") {
		t.Fatalf("unexpected error message: %v", err)
	}

	// 3. Outside allow_paths violation (documentation is shared and exempt)
	outsideFiles := []string{
		"internal/unrelated/thing.go",
	}
	err = ValidateStagedFilesAgainstCharter(charter, outsideFiles)
	if err == nil {
		t.Fatalf("expected error for outside allow_paths, got nil")
	}
	if !strings.Contains(err.Error(), "outside authorized allow_paths") {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestGoalCharter_ConcurrencyStress(t *testing.T) {
	tempDir := t.TempDir()
	goalsDir := filepath.Join(tempDir, "goals")
	if err := os.MkdirAll(goalsDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Setup 20 goal packages on disk
	const agentCount = 20
	for i := 1; i <= agentCount; i++ {
		slug := fmt.Sprintf("stress-goal-%02d", i)
		gDir := filepath.Join(goalsDir, slug)
		if err := os.MkdirAll(gDir, 0755); err != nil {
			t.Fatal(err)
		}
		// All 20 goals intentionally target the exact same shared file to force collisions
		goalContent := fmt.Sprintf("# Goal: %s\n\n## Tasks To Touch\n- `cli/internal/shared/hot_path.go`\n", slug)
		if err := os.WriteFile(filepath.Join(gDir, "goal.md"), []byte(goalContent), 0644); err != nil {
			t.Fatal(err)
		}
	}

	var wg sync.WaitGroup
	var successCount atomic.Int32
	var collisionCount atomic.Int32

	startSignal := make(chan struct{})

	for i := 1; i <= agentCount; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-startSignal

			slug := fmt.Sprintf("stress-goal-%02d", idx)
			agent := fmt.Sprintf("worker-%02d", idx)

			opts := ClaimOptions{
				AllowPaths: []string{"cli/internal/shared/hot_path.go"},
			}
			_, _, err := ClaimGoalWithCharter(tempDir, slug, agent, "stress testing", "", false, opts)
			if err == nil {
				successCount.Add(1)
			} else {
				if strings.Contains(err.Error(), "collision") || strings.Contains(err.Error(), "conflict") {
					collisionCount.Add(1)
				}
			}
		}(i)
	}

	// Unleash all 20 agents concurrently
	close(startSignal)
	wg.Wait()

	// Exactly 1 agent must succeed, and 19 must fail closed with collision errors
	if successCount.Load() != 1 {
		t.Fatalf("expected exactly 1 successful claim without --force, got %d", successCount.Load())
	}
	if collisionCount.Load() != agentCount-1 {
		t.Fatalf("expected %d collision rejections, got %d", agentCount-1, collisionCount.Load())
	}

	// Verify active charters list has exactly 1 entry
	activeList, err := ListActiveCharters(tempDir)
	if err != nil {
		t.Fatalf("list active charters failed: %v", err)
	}
	if len(activeList) != 1 {
		t.Fatalf("expected 1 active charter, got %d", len(activeList))
	}
}

func TestExtractFactsContractPaths(t *testing.T) {
	factsContent := `# Facts: Sila Component Engine

## Architectural Invariants & Constraints
- Immutable log
- Contract files prose mentioning ` + "`" + `handoff.deferred` + "`" + ` and ` + "`" + `isDeferredHandoff(mw.Handoff` + "`" + ` must be ignored

## File & Interface Contracts
- Relevant files:
  - ` + "`" + `internal/goals/charter.go` + "`" + `
  - ` + "`" + `internal/goals/charter_test.go` + "`" + `
- Loaders: ` + "`" + `internal/loaders/zcode.go` + "`" + `, ` + "`" + `internal/loaders/claude.go` + "`" + `
- Helper function ` + "`" + `NewLoader(path) Loader` + "`" + ` is exported
- Bogus dotted fields ` + "`" + `handoff.deferred` + "`" + ` and ` + "`" + `isDeferredHandoff(mw.Handoff` + "`" + `

## Accepted Facts
- Valid
`

	paths := ExtractFactsContractPaths(factsContent)
	expected := []string{
		"internal/goals/charter.go",
		"internal/goals/charter_test.go",
		"internal/loaders/zcode.go",
		"internal/loaders/claude.go",
	}

	if len(paths) != len(expected) {
		t.Fatalf("expected %d paths %v, got %d: %v", len(expected), expected, len(paths), paths)
	}
	for _, exp := range expected {
		found := false
		for _, p := range paths {
			if p == exp {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected path %q in extracted paths, got %v", exp, paths)
		}
	}
}

func TestGoalCharter_ExtractFactsContractPathsHardened(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    []string
	}{
		{
			name: "rejects dotted Go identifiers and expression punctuation inside contracts section",
			content: "# Facts\n\n## File & Interface Contracts\n" +
				"- `internal/goals/charter.go`\n" +
				"- `internal/goals/`\n" +
				"- `goals/*/verification.json`\n" +
				"- `CHANGELOG.md`\n" +
				"- `Makefile`\n" +
				"- `.gitignore`\n" +
				"- `handoff.deferred`\n" +
				"- `mw.Handoff`\n" +
				"- `isDeferredHandoff(mw.Handoff`\n" +
				"- `items[0]`\n" +
				"- `status=open`\n" +
				"- `key:value`\n" +
				"- `https://example.com/file.go`\n",
			want: []string{
				"internal/goals/charter.go",
				"internal/goals",
				"goals/*/verification.json",
				"CHANGELOG.md",
				"Makefile",
				".gitignore",
			},
		},
		{
			name: "no whole-document prose fallback when contracts section is absent",
			content: "# Facts\n\n## Observed Defect\n" +
				"- The files contract broke on `handoff.deferred` and `isDeferredHandoff(mw.Handoff` and `cmd/sila/main.go`.\n",
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ExtractFactsContractPaths(tc.content)
			if len(got) != len(tc.want) {
				t.Fatalf("ExtractFactsContractPaths() = %v, want %v", got, tc.want)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Errorf("path[%d] = %q, want %q (all=%v)", i, got[i], tc.want[i], got)
				}
			}
		})
	}
}

func TestGoalCharter_StrictSeedingFromGoalAndWorkPackage(t *testing.T) {
	t.Run("ignores facts.md prose and seeds only from goal.md Files to Touch", func(t *testing.T) {
		tempDir := t.TempDir()
		slug := "strict-seed-goal"
		goalDir := filepath.Join(tempDir, "goals", slug)
		if err := os.MkdirAll(goalDir, 0755); err != nil {
			t.Fatalf("create goal dir: %v", err)
		}

		goalMD := `# Goal: Strict Seed

## Goal Description
Rejects ` + "`handoff.deferred`" + ` and ` + "`isDeferredHandoff(mw.Handoff`" + ` from prose.

## Files to Touch
- internal/goals/charter.go
- internal/goals/
- goals/*/verification.json
`
		factsMD := `# Facts: Strict Seed

## Observed Defect
Prose mentions ` + "`handoff.deferred`" + ` and ` + "`isDeferredHandoff(mw.Handoff`" + `.

## File & Interface Contracts
- ` + "`cmd/sila/from_facts_only.go`" + `
- ` + "`handoff.deferred`" + `
- ` + "`isDeferredHandoff(mw.Handoff`" + `
`
		if err := os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte(goalMD), 0644); err != nil {
			t.Fatalf("write goal.md: %v", err)
		}
		if err := os.WriteFile(filepath.Join(goalDir, "facts.md"), []byte(factsMD), 0644); err != nil {
			t.Fatalf("write facts.md: %v", err)
		}

		charter, err := CreateCharter(tempDir, slug, "agent", "", nil, nil, nil, 0)
		if err != nil {
			t.Fatalf("CreateCharter failed: %v", err)
		}

		expected := []string{
			"internal/goals/charter.go",
			"internal/goals",
			"goals/*/verification.json",
			"goals/" + slug + "/*",
		}
		if len(charter.AllowPaths) != len(expected) {
			t.Fatalf("AllowPaths = %v, want %v", charter.AllowPaths, expected)
		}
		for i, exp := range expected {
			if charter.AllowPaths[i] != exp {
				t.Errorf("AllowPaths[%d] = %q, want %q", i, charter.AllowPaths[i], exp)
			}
		}
	})

	t.Run("seeds from work-package.json and frontmatter while ignoring facts.md", func(t *testing.T) {
		tempDir := t.TempDir()
		slug := "wp-seed-goal"
		goalDir := filepath.Join(tempDir, "goals", slug)
		if err := os.MkdirAll(goalDir, 0755); err != nil {
			t.Fatalf("create goal dir: %v", err)
		}
		if err := os.MkdirAll(filepath.Join(tempDir, "internal", "goals"), 0755); err != nil {
			t.Fatalf("create internal/goals dir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(tempDir, "internal", "goals", "charter.go"), []byte("package goals\n"), 0644); err != nil {
			t.Fatalf("write charter.go: %v", err)
		}
		if err := os.MkdirAll(filepath.Join(tempDir, "research"), 0755); err != nil {
			t.Fatalf("create research dir: %v", err)
		}

		goalMD := `---
title: Frontmatter Goal
files_to_touch:
  - internal/assess/completion.go
---
# Goal: Frontmatter Goal
`
		wp := &WorkPackage{
			SchemaVersion: WorkPackageSchemaVersion,
			GoalSlug:      slug,
			Revision:      1,
			Purpose:       "Verify strict charter seeding from work-package.json",
			Tasks: []TaskContract{
				{
					ID:            "T-001",
					Title:         "Seed edit and create paths",
					Context:       "Test charter seeding",
					Why:           "Ensure work-package paths seed allow_paths while deny paths are excluded",
					Files:         TaskFiles{Edit: []string{"internal/goals/charter.go"}, Create: []string{"internal/goals/charter_extra_test.go", "research/secret.md"}},
					AcceptanceIDs: []string{"AC-001"},
					Checks: []Check{
						{
							ID:               "C-001",
							Executable:       "go",
							Args:             []string{"test"},
							TimeoutSeconds:   10,
							ExpectedExitCode: 0,
							Scope:            "unit",
							Capability:       "local",
							Assertions:       []Assertion{{Kind: "go_test_pass", Target: "test", Expected: true}},
						},
					},
					ReturnFormat: TaskResultReturnFormat,
				},
			},
			Acceptance: []AcceptanceCase{
				{
					ID:            "AC-001",
					Requirement:   "Charter includes work-package edit and create paths",
					Given:         "Valid work-package.json",
					Action:        "CreateCharter",
					Expected:      "AllowPaths includes edit and create paths",
					RequiredScope: "unit",
					Mandatory:     true,
					CheckIDs:      []string{"C-001"},
				},
			},
		}
		factsMD := "# Facts\n## File & Interface Contracts\n- `cmd/sila/ignored.go`\n- `handoff.deferred`\n"
		if err := os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte(goalMD), 0644); err != nil {
			t.Fatalf("write goal.md: %v", err)
		}
		if err := SaveWorkPackage(tempDir, slug, wp); err != nil {
			t.Fatalf("SaveWorkPackage failed: %v", err)
		}
		if err := os.WriteFile(filepath.Join(goalDir, "facts.md"), []byte(factsMD), 0644); err != nil {
			t.Fatalf("write facts.md: %v", err)
		}

		charter, err := CreateCharter(tempDir, slug, "agent", "", nil, nil, nil, 0)
		if err != nil {
			t.Fatalf("CreateCharter failed: %v", err)
		}

		expected := []string{
			"internal/assess/completion.go",
			"internal/goals/charter.go",
			"internal/goals/charter_extra_test.go",
			"goals/" + slug + "/*",
		}
		if len(charter.AllowPaths) != len(expected) {
			t.Fatalf("AllowPaths = %v, want %v", charter.AllowPaths, expected)
		}
		for i, exp := range expected {
			if charter.AllowPaths[i] != exp {
				t.Errorf("AllowPaths[%d] = %q, want %q", i, charter.AllowPaths[i], exp)
			}
		}
	})

	t.Run("falls back to goal self directory when only facts.md exists", func(t *testing.T) {
		tempDir := t.TempDir()
		slug := "facts-only-goal"
		goalDir := filepath.Join(tempDir, "goals", slug)
		_ = os.MkdirAll(goalDir, 0755)
		_ = os.WriteFile(filepath.Join(goalDir, "facts.md"), []byte("# Facts\n## File & Interface Contracts\n- `cmd/sila/main.go`\n- `handoff.deferred`\n"), 0644)

		charter, err := CreateCharter(tempDir, slug, "agent", "", nil, nil, nil, 0)
		if err != nil {
			t.Fatalf("CreateCharter failed: %v", err)
		}
		if len(charter.AllowPaths) != 1 || charter.AllowPaths[0] != "goals/"+slug+"/*" {
			t.Fatalf("expected only self allow path, got %v", charter.AllowPaths)
		}
	})
}

func TestGoalCharter_MatchCharterPathDirectoryPrefixes(t *testing.T) {
	tests := []struct {
		name    string
		path    string
		pattern string
		want    bool
	}{
		{name: "dir prefix with trailing slash", path: "internal/goals/charter.go", pattern: "internal/goals/", want: true},
		{name: "dir prefix without trailing slash", path: "internal/goals/charter.go", pattern: "internal/goals", want: true},
		{name: "nested file under dir prefix with slash", path: "internal/goals/sub/file.go", pattern: "internal/goals/", want: true},
		{name: "sibling dir does not match trailing slash", path: "internal/goals-other/charter.go", pattern: "internal/goals/", want: false},
		{name: "sibling dir does not match bare prefix", path: "internal/goals_extra/charter.go", pattern: "internal/goals", want: false},
		{name: "cli prefixed dir pattern matches subrepo path", path: "internal/goals/charter.go", pattern: "cli/internal/goals/", want: true},
		{name: "glob verification pattern matches", path: "goals/my-goal/verification.json", pattern: "goals/*/verification.json", want: true},
		{name: "glob verification pattern rejects non-match", path: "goals/my-goal/other.json", pattern: "goals/*/verification.json", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := MatchCharterPath(tc.path, tc.pattern); got != tc.want {
				t.Errorf("MatchCharterPath(%q, %q) = %v, want %v", tc.path, tc.pattern, got, tc.want)
			}
		})
	}
}

func TestWorktreeDisjointChartersPassPreCommitIndependently(t *testing.T) {
	t.Setenv("SILA_ACTIVE_GOAL", "")
	_, wtA, wtB := setupGitRepoWithWorktrees(t, map[string][]string{
		"goal-a": {"internal/foo/a.go"},
		"goal-b": {"internal/bar/b.go"},
	})

	if _, _, err := ClaimGoalWithCharter(wtA, "goal-a", "agent-a", "worktree A", "", false, ClaimOptions{}); err != nil {
		t.Fatalf("claim goal-a in wtA: %v", err)
	}
	if _, _, err := ClaimGoalWithCharter(wtB, "goal-b", "agent-b", "worktree B", "", false, ClaimOptions{}); err != nil {
		t.Fatalf("claim goal-b in wtB: %v", err)
	}

	active, err := ListActiveCharters(wtA)
	if err != nil {
		t.Fatalf("ListActiveCharters: %v", err)
	}
	if len(active) != 2 {
		t.Fatalf("expected 2 shared active charters, got %d", len(active))
	}

	// Stage each worktree's own authorized file.
	if err := os.WriteFile(filepath.Join(wtA, "internal", "foo", "a.go"), []byte("package dummy\n// edited in wtA\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, wtA, "add", "internal/foo/a.go")

	if err := os.WriteFile(filepath.Join(wtB, "internal", "bar", "b.go"), []byte("package dummy\n// edited in wtB\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, wtB, "add", "internal/bar/b.go")

	if clean, err := RunCharterPreCommitAudit(wtA); !clean || err != nil {
		t.Fatalf("RunCharterPreCommitAudit(wtA) = (%v, %v), want (true, nil)", clean, err)
	}
	if clean, err := RunCharterPreCommitAudit(wtB); !clean || err != nil {
		t.Fatalf("RunCharterPreCommitAudit(wtB) = (%v, %v), want (true, nil)", clean, err)
	}

	// Negative: staging Worktree A's file inside Worktree B must fail closed.
	if err := os.WriteFile(filepath.Join(wtB, "internal", "foo", "a.go"), []byte("package dummy\n// illegal edit in wtB\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, wtB, "add", "internal/foo/a.go")

	if clean, err := RunCharterPreCommitAudit(wtB); clean || err == nil {
		t.Fatalf("expected RunCharterPreCommitAudit(wtB) to fail when staging wtA's file, got (%v, %v)", clean, err)
	}

	// Release goal-b so wtB has no charter of its own; staging goal-a's file must still fail collision check.
	if err := ReleaseGoal(wtB, "goal-b"); err != nil {
		t.Fatalf("ReleaseGoal(wtB, goal-b): %v", err)
	}
	clean, err := RunCharterPreCommitAudit(wtB)
	if clean || err == nil || !strings.Contains(err.Error(), "collides with active charter for goal \"goal-a\"") {
		t.Fatalf("expected collision error against goal-a, got (%v, %v)", clean, err)
	}
}
