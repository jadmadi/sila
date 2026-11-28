package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jadmadi/sila/internal/assess"
	"github.com/jadmadi/sila/internal/goals"
	"github.com/jadmadi/sila/internal/store"
)

func runWorktreeGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func setupGateWorktreeFixture(t *testing.T) (wsRoot, mainRepo, wtA, wtB string) {
	t.Helper()
	wsRoot = t.TempDir()
	wsFile := `{"folders":[{"path":"cli"}]}`
	if err := os.WriteFile(filepath.Join(wsRoot, "sila.code-workspace"), []byte(wsFile), 0o644); err != nil {
		t.Fatal(err)
	}

	mainRepo = filepath.Join(wsRoot, "cli")
	if err := os.MkdirAll(mainRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	runWorktreeGit(t, mainRepo, "init", "-b", "main")

	seed := map[string]string{
		"go.mod":               "module example.com/testwt\n\ngo 1.24\n",
		"internal/foo/a.go":    "package foo\n\nfunc A() int { return 1 }\n",
		"internal/bar/b.go":    "package bar\n\nfunc B() int { return 2 }\n",
		"goals/goal-a/goal.md": "# Goal: Goal A\n\n## Files to Touch\n- internal/foo/a.go\n",
		"goals/goal-a/plan.md": "# Plan\n- [ ] Task A\n",
		"goals/goal-b/goal.md": "# Goal: Goal B\n\n## Files to Touch\n- internal/bar/b.go\n",
		"goals/goal-b/plan.md": "# Plan\n- [ ] Task B\n",
	}
	for rel, body := range seed {
		p := filepath.Join(mainRepo, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runWorktreeGit(t, mainRepo, "add", "-A")
	runWorktreeGit(t, mainRepo, "commit", "-m", "chore: initial commit")

	extBase := t.TempDir()
	wtA = filepath.Join(extBase, "ext-wt-a")
	wtB = filepath.Join(extBase, "ext-wt-b")
	runWorktreeGit(t, mainRepo, "worktree", "add", "-b", "feat/goal-a", wtA, "HEAD")
	runWorktreeGit(t, mainRepo, "worktree", "add", "-b", "feat/goal-b", wtB, "HEAD")
	return wsRoot, mainRepo, wtA, wtB
}

func TestGateWorktree_ActiveGoalAndJustLogAndRebaseScope(t *testing.T) {
	t.Setenv("SILA_ACTIVE_GOAL", "")
	t.Setenv("SILA_SESSION_ID", "")

	_, _, wtA, wtB := setupGateWorktreeFixture(t)

	if _, _, err := goals.ClaimGoalWithCharter(wtA, "goal-a", "agent-a", "wtA", "", false, goals.ClaimOptions{}); err != nil {
		t.Fatalf("claim goal-a in wtA: %v", err)
	}
	if _, _, err := goals.ClaimGoalWithCharter(wtB, "goal-b", "agent-b", "wtB", "", false, goals.ClaimOptions{}); err != nil {
		t.Fatalf("claim goal-b in wtB: %v", err)
	}

	charters, err := goals.ListActiveCharters(wtB)
	if err != nil {
		t.Fatalf("ListActiveCharters: %v", err)
	}
	if len(charters) != 2 {
		t.Fatalf("expected 2 shared charters, got %d", len(charters))
	}

	// 1. gateActiveGoal disambiguates per-worktree when multiple charters exist.
	if got := gateActiveGoal(wtA, charters); got != "goal-a" {
		t.Fatalf("gateActiveGoal(wtA) = %q, want goal-a", got)
	}
	if got := gateActiveGoal(wtB, charters); got != "goal-b" {
		t.Fatalf("gateActiveGoal(wtB) = %q, want goal-b", got)
	}

	// 2. Disjoint staged edits pass gateCharterSentry in each worktree independently.
	if err := os.WriteFile(filepath.Join(wtA, "internal", "foo", "a.go"), []byte("package foo\n\nfunc A() int { return 10 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runWorktreeGit(t, wtA, "add", "internal/foo/a.go")

	if err := os.WriteFile(filepath.Join(wtB, "internal", "bar", "b.go"), []byte("package bar\n\nfunc B() int { return 20 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runWorktreeGit(t, wtB, "add", "internal/bar/b.go")

	if chk := gateCharterSentry(wtA); chk.Status != "pass" {
		t.Fatalf("gateCharterSentry(wtA) = %+v, want pass", chk)
	}
	if chk := gateCharterSentry(wtB); chk.Status != "pass" {
		t.Fatalf("gateCharterSentry(wtB) = %+v, want pass", chk)
	}

	// 3. Rebase-drift scoping: write a corrupted/mismatched baseline for goal-a inside wtB
	// (simulating another worktree's charter) — gateRebaseDriftSentry(wtB) must ignore goal-a
	// because goal-a.WorktreePath == wtA, and pass cleanly for wtB's own goal-b.
	corruptBaseline := filepath.Join(wtB, "goals", "goal-a", "baseline.json")
	if err := os.WriteFile(corruptBaseline, []byte("{corrupt json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if chk := gateRebaseDriftSentry(wtB); chk.Status != "pass" {
		t.Fatalf("gateRebaseDriftSentry(wtB) = %+v, want pass (must ignore wtA's goal-a)", chk)
	}
	_ = os.Remove(corruptBaseline)

	// 4. Negative: staging wtA's file inside wtB must fail gateCharterSentry(wtB).
	if err := os.WriteFile(filepath.Join(wtB, "internal", "foo", "a.go"), []byte("package foo\n\nfunc A() int { return 99 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runWorktreeGit(t, wtB, "add", "internal/foo/a.go")
	if chk := gateCharterSentry(wtB); chk.Status != "fail" {
		t.Fatalf("expected gateCharterSentry(wtB) to fail when staging wtA's file, got %+v", chk)
	}

	// 5. saveGateJustLogInDir succeeds in linked worktree where .git is a regular file.
	logPath := saveGateJustLogInDir(wtB, "just/check", []byte("recipe failed output\n"))
	gotLog, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("saveGateJustLogInDir failed to create readable log at %q: %v", logPath, err)
	}
	if string(gotLog) != "recipe failed output\n" {
		t.Fatalf("log content = %q, want %q", string(gotLog), "recipe failed output\n")
	}
	if strings.HasPrefix(logPath, filepath.Join(wtB, ".git")+string(filepath.Separator)) {
		t.Fatalf("logPath %q attempted to treat worktree .git regular file as directory", logPath)
	}
}

func TestGateWorktree_CanonicalProjectIDReachesMainStoreRules(t *testing.T) {
	_, mainRepo, wtA, _ := setupGateWorktreeFixture(t)

	// Isolate Sila store in a temp XDG_DATA_HOME so DefaultDBPath() resolves cleanly.
	xdgData := t.TempDir()
	t.Setenv("XDG_DATA_HOME", xdgData)
	t.Setenv("SILA_DB", "")

	mainProj := store.ProjectID(mainRepo)
	wtProj := store.ProjectID(wtA)
	if mainProj != "sila-cli" || wtProj != "sila-cli" {
		t.Fatalf("store.ProjectID mismatch: main=%q wtA=%q, want both \"sila-cli\"", mainProj, wtProj)
	}

	dbPath := store.DefaultDBPath()
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open(%s): %v", dbPath, err)
	}
	if _, err := st.EnsureProject(mainRepo); err != nil {
		st.Close()
		t.Fatalf("EnsureProject: %v", err)
	}
	createdDec, err := st.CreateDecision(&store.Decision{
		ProjectID:      "sila-cli",
		Title:          "Shared Worktree Scope",
		Status:         "open",
		Recommendation: "A",
		CreatedBy:      "test-agent",
		Options: []store.DecisionOption{
			{Letter: "A", Title: "Store charters in git common dir"},
			{Letter: "B", Title: "Store charters per worktree"},
		},
	})
	if err != nil {
		st.Close()
		t.Fatalf("CreateDecision: %v", err)
	}
	if err := st.SaveFact(store.Fact{
		ID:           "fact-scar-wt",
		ProjectID:    "sila-cli",
		Kind:         "invariant",
		Confidence:   "invariant",
		ReviewStatus: "approved",
		Claim:        "Never use `FORBIDDEN_WT_TOKEN` in production code",
	}); err != nil {
		st.Close()
		t.Fatalf("SaveFact: %v", err)
	}
	st.Close()

	// 1. gateDecisionSentry run from external linked worktree queries "sila-cli" store decisions.
	decChk := gateDecisionSentry(wtA)
	if decChk.Status != "pass" || !strings.Contains(decChk.Detail, createdDec.Address) {
		t.Fatalf("gateDecisionSentry(wtA) did not reach main project decisions (%s): %+v", createdDec.Address, decChk)
	}

	// 2. Scar-tissue rule compilation & gateScarTissue run inside external linked worktree
	// enforce main project's "sila-cli" rules.
	stRO, ok, err := store.OpenInspection(dbPath)
	if err != nil || !ok || stRO == nil {
		t.Fatalf("OpenInspection: ok=%v err=%v", ok, err)
	}
	rules := assess.CompileProjectRules(wtA, stRO, store.ProjectID(wtA))
	stRO.Close()
	if len(rules) == 0 {
		t.Fatalf("expected CompileProjectRules for wtA to load main project sila-cli rules")
	}

	if err := os.WriteFile(filepath.Join(wtA, "internal", "foo", "a.go"), []byte("package foo\n\nconst bad = \"FORBIDDEN_WT_TOKEN\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(wtA); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	scarChk := gateScarTissue()
	if scarChk.Status != "fail" || !strings.Contains(scarChk.Detail, "FORBIDDEN_WT_TOKEN") {
		t.Fatalf("expected gateScarTissue in wtA to fail on main-project rule FORBIDDEN_WT_TOKEN, got %+v", scarChk)
	}
}
