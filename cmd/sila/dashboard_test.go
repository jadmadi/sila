package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/dashboard"
	"github.com/jadmadi/sila/internal/goals"
	"github.com/jadmadi/sila/internal/render"
)

func runGitDashboardCLITest(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, string(out))
	}
}

func sameResolvedDir(a, b string) bool {
	if evalA, err := filepath.EvalSymlinks(a); err == nil {
		a = evalA
	}
	if evalB, err := filepath.EvalSymlinks(b); err == nil {
		b = evalB
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func TestDashboardSnapshotAndServeJSON(t *testing.T) {
	base := t.TempDir()
	repo := filepath.Join(base, "proj")
	if err := os.MkdirAll(filepath.Join(repo, "goals", "g-one"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "goals", "g-one", "goal.md"), []byte("# Goal: g-one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(base, "missing.db")
	ui := render.New(os.Stdout, true)

	// 1. One-shot snapshot JSON without touching or creating missing.db.
	out := captureStdout(t, func() {
		runDashboard(ui, dbPath, repo, 0, "127.0.0.1", true, false, true, false, false, []string{"snapshot"})
	})
	var snap dashboard.Snapshot
	if err := json.Unmarshal([]byte(out), &snap); err != nil {
		t.Fatalf("unmarshal snapshot json: %v\n%s", err, out)
	}
	if !snap.ReadOnly || snap.Counts.Total != 1 || !sameResolvedDir(snap.GoalsRoot, filepath.Join(repo, "goals")) {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatalf("read-only dashboard created missing db file at %s", dbPath)
	}

	// 2. Non-loopback host binding without --expose is refused before opening a listener.
	if err := runDashboardServeContext(context.Background(), ui, dbPath, repo, 0, "0.0.0.0", true, false, true); err == nil || !strings.Contains(err.Error(), "--expose") {
		t.Fatalf("expected non-loopback refusal without --expose, got %v", err)
	}

	// 3. HTTP serve mode starts cleanly on ephemeral port and shuts down on ctx cancel.
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	serveOut := captureStdout(t, func() {
		if err := runDashboardServeContext(ctx, ui, dbPath, repo, 0, "127.0.0.1", true, false, true); err != nil {
			t.Fatalf("runDashboardServeContext: %v", err)
		}
	})
	var servePayload map[string]any
	if err := json.Unmarshal([]byte(serveOut), &servePayload); err != nil {
		t.Fatalf("unmarshal serve json: %v\n%s", err, serveOut)
	}
	gotServeRoot, _ := servePayload["goals_root"].(string)
	if servePayload["status"] != "serving" || !sameResolvedDir(gotServeRoot, filepath.Join(repo, "goals")) {
		t.Fatalf("unexpected serve payload: %+v", servePayload)
	}
}

func TestSilaGoalsJSONReportsCanonicalGoalsRootFromWorktree(t *testing.T) {
	base := t.TempDir()
	mainRepo := filepath.Join(base, "main-repo")
	if err := os.MkdirAll(filepath.Join(mainRepo, "goals", "canon-goal"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mainRepo, "goals", "canon-goal", "goal.md"), []byte("# Goal: canon-goal\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mainRepo, "goals", "canon-goal", "plan.md"), []byte("# Plan\n- [ ] Task\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mainRepo, "goals", "canon-goal", "facts.md"), []byte("# Facts\n- Baseline\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	runGitDashboardCLITest(t, mainRepo, "init", "-b", "main")
	runGitDashboardCLITest(t, mainRepo, "add", "-A")
	runGitDashboardCLITest(t, mainRepo, "commit", "-m", "chore: seed main goals")

	wt := filepath.Join(base, "wt-1")
	runGitDashboardCLITest(t, mainRepo, "worktree", "add", "--detach", wt, "HEAD")
	if err := os.MkdirAll(filepath.Join(wt, "goals", "forked-only"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "goals", "forked-only", "goal.md"), []byte("# Goal: forked-only\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ui := render.New(os.Stdout, true)
	out := captureStdout(t, func() {
		runGoals(ui, filepath.Join(base, "sila.db"), wt, "", "", "", "", false, false, "", "", "", "", "", 0, false, false, false, false, false, false, false, false, true, false, false, false, true, "", "", "", false, nil)
	})
	var res map[string]any
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("unmarshal sila goals --json: %v\n%s", err, out)
	}
	wantGoalsRoot := filepath.Join(mainRepo, "goals")
	got, _ := res["goals_root"].(string)
	if !sameResolvedDir(got, wantGoalsRoot) || !goals.SameWorktreePath(filepath.Dir(got), mainRepo) {
		t.Fatalf("sila goals --json goals_root = %q, want %q", got, wantGoalsRoot)
	}
	if total, _ := res["total"].(float64); int(total) != 1 {
		t.Fatalf("sila goals --json total = %v, want 1 canonical goal", res["total"])
	}
}
