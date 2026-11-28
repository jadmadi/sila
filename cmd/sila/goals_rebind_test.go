package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jadmadi/sila/internal/goals"
	"github.com/jadmadi/sila/internal/render"
)

func TestGoalsRebindSubprocess(t *testing.T) {
	if os.Getenv("GO_WANT_GOALS_REBIND_SUBPROCESS") != "1" {
		return
	}
	targetDir := os.Getenv("SUBPROCESS_TARGET_DIR")
	rawArgs := os.Getenv("SUBPROCESS_ARGS")
	var actionArgs []string
	if rawArgs != "" {
		actionArgs = strings.Split(rawArgs, "||")
	}
	jsonOut := os.Getenv("SUBPROCESS_JSON") == "1"
	noSync := os.Getenv("SUBPROCESS_NO_SYNC") == "1"
	ui := render.New(os.Stdout, true)
	runGoals(ui, "", targetDir, "", "", "", "", false, false, "", "", "", "", "", 0, false, false, false, false, false, false, false, false, jsonOut, false, false, false, noSync, "", "", "", false, actionArgs)
	os.Exit(0)
}

func runRebindCLI(t *testing.T, targetDir string, jsonOut, noSync bool, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestGoalsRebindSubprocess$")
	cmd.Env = append(os.Environ(),
		"GO_WANT_GOALS_REBIND_SUBPROCESS=1",
		"SUBPROCESS_TARGET_DIR="+targetDir,
		"SUBPROCESS_ARGS="+strings.Join(args, "||"),
	)
	if jsonOut {
		cmd.Env = append(cmd.Env, "SUBPROCESS_JSON=1")
	}
	if noSync {
		cmd.Env = append(cmd.Env, "SUBPROCESS_NO_SYNC=1")
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			t.Fatalf("runRebindCLI: %v", err)
		}
	}
	return stdout.String(), stderr.String(), exitCode
}

func setupRebindCLIFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.test",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.test")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	write("go.mod", "module example.test\n\ngo 1.27\n")
	write("internal/ok/a.go", "package ok\n")
	write("internal/bad/b.go", "package bad\n")
	write("goals/dep-only/goal.md", "# Goal: Dep Only\n\n- **Files To Touch**: internal/ok/a.go\n")
	write("goals/dep-only/facts.md", "# Facts\n")
	write("goals/dep-only/plan.md", "# Plan\n\n- [x] done\n")
	write("goals/mixed-drift/goal.md", "# Goal: Mixed Drift\n\n- **Files To Touch**: internal/bad/b.go\n")
	write("goals/mixed-drift/facts.md", "# Facts\n")
	write("goals/mixed-drift/plan.md", "# Plan\n\n- [x] done\n")
	git("init", "-q")
	git("add", ".")
	git("commit", "-q", "-m", "feat: ship goals (goals/dep-only/goal.md) (goals/mixed-drift/goal.md)")

	if _, err := goals.RecordVerification(dir, "dep-only", goals.LevelL3, "audit"); err != nil {
		t.Fatal(err)
	}
	if _, err := goals.RecordVerification(dir, "mixed-drift", goals.LevelL3, "audit"); err != nil {
		t.Fatal(err)
	}

	write("go.mod", "module example.test\n\ngo 1.27\n// dep refresh\n")
	write("internal/bad/b.go", "package bad\n\nfunc Changed() {}\n")
	git("add", "go.mod", "internal/bad/b.go")
	git("commit", "-q", "-m", "chore: bump deps and edit bad.go")
	return dir
}

func TestGoalsStaleByReasonAndSharedRebindCLI(t *testing.T) {
	dir := setupRebindCLIFixture(t)

	// 1. `sila goals --json` reports stale_by_reason matching stale_count.
	stdout, stderr, code := runRebindCLI(t, dir, true, true)
	if code != 0 {
		t.Fatalf("goals --json exited %d: %s", code, stderr)
	}
	var audit goals.AuditResult
	if err := json.Unmarshal([]byte(stdout), &audit); err != nil {
		t.Fatalf("parse goals --json: %v\n%s", err, stdout)
	}
	sum := 0
	for _, n := range audit.StaleByReason {
		sum += n
	}
	if audit.StaleCount != 2 || sum != audit.StaleCount {
		t.Fatalf("stale_count=%d sum=%d stale_by_reason=%v", audit.StaleCount, sum, audit.StaleByReason)
	}
	if audit.StaleByReason["dependency"] != 1 || audit.StaleByReason["source"] != 1 {
		t.Fatalf("unexpected stale_by_reason: %v", audit.StaleByReason)
	}

	// 2. Human output displays compact stale-by-reason breakdown and rebind hint.
	humanOut, stderr, code := runRebindCLI(t, dir, false, true)
	if code != 0 {
		t.Fatalf("goals --no-sync exited %d: %s", code, stderr)
	}
	if !strings.Contains(humanOut, "Stale by reason (2):") || !strings.Contains(humanOut, "dependency=1") {
		t.Fatalf("human output missing stale-by-reason breakdown:\n%s", humanOut)
	}
	if !strings.Contains(humanOut, "--shared-only") {
		t.Fatalf("human output missing --shared-only hint:\n%s", humanOut)
	}

	// 3. Plain `sila goals reverify dep-only` (without --shared-only) stays fail-closed.
	if _, _, code := runRebindCLI(t, dir, false, true, "reverify", "dep-only"); code == 0 {
		t.Fatal("plain reverify without --shared-only must reject drifted content")
	}

	// 4. `reverify mixed-drift --shared-only` fails closed and leaves verification.json untouched.
	mixedBefore, _ := os.ReadFile(goals.VerificationPath(dir, "mixed-drift"))
	if _, stderr, code := runRebindCLI(t, dir, false, true, "reverify", "mixed-drift", "--shared-only"); code == 0 {
		t.Fatal("reverify --shared-only must reject mixed source drift")
	} else if !strings.Contains(stderr, "internal/bad/b.go") {
		t.Fatalf("expected stderr to list internal/bad/b.go, got: %s", stderr)
	}
	mixedAfter, _ := os.ReadFile(goals.VerificationPath(dir, "mixed-drift"))
	if string(mixedBefore) != string(mixedAfter) {
		t.Fatal("mixed-drift verification.json was modified on rejected CLI rebind")
	}

	// 5. `reverify --all --shared-only --dry-run --json` previews 1 would_rebind without mutation.
	depBefore, _ := os.ReadFile(goals.VerificationPath(dir, "dep-only"))
	dryOut, stderr, code := runRebindCLI(t, dir, true, true, "reverify", "--all", "--shared-only", "--dry-run")
	if code != 0 {
		t.Fatalf("reverify --all --shared-only --dry-run exited %d: %s", code, stderr)
	}
	var dryPayload map[string]any
	if err := json.Unmarshal([]byte(dryOut), &dryPayload); err != nil {
		t.Fatalf("parse dry-run json: %v\n%s", err, dryOut)
	}
	if dryPayload["dry_run"] != true || dryPayload["would_rebind"] != float64(1) || dryPayload["refused"] != float64(1) {
		t.Fatalf("unexpected dry-run payload: %v", dryPayload)
	}
	depAfterDry, _ := os.ReadFile(goals.VerificationPath(dir, "dep-only"))
	if string(depBefore) != string(depAfterDry) {
		t.Fatal("--dry-run mutated dep-only verification.json")
	}

	// 6. `reverify --all --shared-only --json` rebinds dep-only and refuses mixed-drift.
	allOut, stderr, code := runRebindCLI(t, dir, true, true, "reverify", "--all", "--shared-only")
	if code != 0 {
		t.Fatalf("reverify --all --shared-only exited %d: %s", code, stderr)
	}
	var rep goals.ReanchorReport
	if err := json.Unmarshal([]byte(allOut), &rep); err != nil {
		t.Fatalf("parse reverify --all json: %v\n%s", err, allOut)
	}
	if rep.Total != 2 || rep.Reanchored != 1 || rep.Refused != 1 {
		t.Fatalf("unexpected report: %+v", rep)
	}

	// 7. After rebind, `sila goals --json` shows 1 verified and 1 stale (source=1).
	afterOut, stderr, code := runRebindCLI(t, dir, true, true)
	if code != 0 {
		t.Fatalf("goals --json after rebind exited %d: %s", code, stderr)
	}
	var afterAudit goals.AuditResult
	if err := json.Unmarshal([]byte(afterOut), &afterAudit); err != nil {
		t.Fatalf("parse goals --json after rebind: %v", err)
	}
	if afterAudit.VerifiedCount != 1 || afterAudit.StaleCount != 1 || afterAudit.StaleByReason["source"] != 1 {
		t.Fatalf("after rebind audit = verified:%d stale:%d by_reason:%v", afterAudit.VerifiedCount, afterAudit.StaleCount, afterAudit.StaleByReason)
	}
}
