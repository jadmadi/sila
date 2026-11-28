package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jadmadi/sila/internal/dream"
	"github.com/jadmadi/sila/internal/goals"
	"github.com/jadmadi/sila/internal/render"
	"github.com/jadmadi/sila/internal/store"
)

func TestGoalsAdoptAndSessionAutoBinding(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "sila.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.EnsureProject(dir)
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("# Agents\n"), 0o644); err != nil {
		st.Close()
		t.Fatal(err)
	}

	origWD, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		st.Close()
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	t.Setenv("SILA_ACTIVE_GOAL", "")
	gc := &goalsContext{
		ui:        render.New(os.Stdout, true),
		dbPath:    dbPath,
		st:        st,
		agent:     "codex",
		sessionID: "sess-cli-adopt-9",
	}
	out := captureStdout(t, func() {
		gc.handleAdopt(dir, []string{"adopt", "Fix Token Refresh", "--files=AGENTS.md"})
	})
	if !strings.Contains(out, "fix-token-refresh") || !strings.Contains(out, "evidence.md") {
		t.Fatalf("unexpected adopt output:\n%s", out)
	}

	brief, err := dream.BuildSessionStartBrief(st, p.ID, dir, "sess-cli-adopt-9", 2048)
	st.Close()
	if err != nil {
		t.Fatal(err)
	}
	if brief.ActiveGoal != "fix-token-refresh" {
		t.Fatalf("brief.ActiveGoal = %q, want fix-token-refresh", brief.ActiveGoal)
	}

	t.Setenv("SILA_SESSION_ID", "sess-cli-adopt-9")
	if got := gateActiveGoal(dir, nil); got != "fix-token-refresh" {
		t.Fatalf("gateActiveGoal = %q, want fix-token-refresh", got)
	}
	if resolved := goals.ResolveSessionActiveGoal(dir, "sess-cli-adopt-9"); resolved != "fix-token-refresh" {
		t.Fatalf("ResolveSessionActiveGoal = %q, want fix-token-refresh", resolved)
	}

	// End-to-end root FlagSet parsing preserves --files / --touch on adopt.
	if err := os.WriteFile(filepath.Join(dir, "worker.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st2, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	ui := render.New(os.Stdout, true)
	_ = captureStdout(t, func() {
		runGoals(ui, dbPath, "", "codex", "", "", "", false, false, "", "", "", "", "worker.go", 0, false, false, false, false, false, false, false, false, false, false, false, false, false, "", "", "", false, []string{"adopt", "Audit Worker Limits"}, goalsRunOptions{session: "sess-cli-adopt-10"})
	})
	goalBytes, err := os.ReadFile(filepath.Join(dir, "goals", "audit-worker-limits", "goal.md"))
	if err != nil {
		t.Fatalf("read adopted goal.md: %v", err)
	}
	if !strings.Contains(string(goalBytes), "worker.go") {
		t.Fatalf("root FlagSet --files=worker.go was dropped on adopt:\n%s", string(goalBytes))
	}
}

func TestGoalsAdoptFromDocsPlan(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "sila.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.EnsureProject(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	plan := "# Readiness Plan\n\n- [ ] Ship alpha\n- [ ] Ship beta\n- [ ] Ship gamma\n"
	if err := os.WriteFile(filepath.Join(dir, "docs", "readiness.md"), []byte(plan), 0o644); err != nil {
		t.Fatal(err)
	}
	origWD, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	gc := &goalsContext{
		ui:        render.New(os.Stdout, true),
		dbPath:    dbPath,
		st:        st,
		agent:     "codex",
		sessionID: "sess-adopt-from-docs",
	}
	out := captureStdout(t, func() {
		gc.handleAdopt(dir, []string{"adopt", "--from=docs/readiness.md", "--defer=legacy-subscription-pilot"})
	})
	if !strings.Contains(out, "readiness") {
		t.Fatalf("unexpected adopt output:\n%s", out)
	}
	planData, err := os.ReadFile(filepath.Join(dir, "goals", "readiness", "plan.md"))
	if err != nil {
		t.Fatal(err)
	}
	body := string(planData)
	for _, want := range []string{"- [ ] Ship alpha", "- [ ] Ship beta", "- [ ] Ship gamma", "## Excluded", "legacy-subscription-pilot"} {
		if !strings.Contains(body, want) {
			t.Fatalf("adopted plan missing %q:\n%s", want, body)
		}
	}
	audit, err := goals.ScanGoals(dir)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, g := range audit.Goals {
		if g.Slug == "readiness" {
			found = true
		}
	}
	if !found {
		t.Fatalf("adopted goal not registered: %+v", audit.Goals)
	}
	deferrals, err := os.ReadFile(filepath.Join(dir, ".sila", "deferrals.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(deferrals), "legacy-subscription-pilot") {
		t.Fatalf("deferral not recorded:\n%s", deferrals)
	}
}
