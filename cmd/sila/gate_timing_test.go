package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/render"
)

func initGateTimingRepo(t *testing.T, dir string) {
	t.Helper()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", "main")
	runGit("config", "user.name", "Tester")
	runGit("config", "user.email", "tester@example.com")
	runGit("config", "commit.gpgsign", "false")
}

func TestEvaluateGatePreCommitRecordsTimingsAndCachesAcrossReceiptWrites(t *testing.T) {
	repo := t.TempDir()
	initGateTimingRepo(t, repo)

	binDir := t.TempDir()
	pytestShim := filepath.Join(binDir, "pytest")
	if err := os.WriteFile(pytestShim, []byte("#!/bin/sh\necho ok\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("# Agents\n\nRun `pytest` before committing.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "app.py"), []byte("def f():\n    return 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "-C", repo, "add", ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, string(out))
	}
	cmd = exec.Command("git", "-C", repo, "commit", "-m", "init")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, string(out))
	}

	// Modify a Python source file so external tests execute.
	if err := os.WriteFile(filepath.Join(repo, "app.py"), []byte("def f():\n    return 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("SILA_NO_GATE_CACHE", "")
	t.Setenv("SILA_GATE_NO_CACHE", "")

	rep1, _ := evaluateGatePreCommit(repo, true, false, false)
	if rep1.DurationMS <= 0 {
		t.Fatalf("expected positive total DurationMS, got %d", rep1.DurationMS)
	}
	if len(rep1.SlowestChecks) == 0 {
		t.Fatalf("expected SlowestChecks to be populated")
	}
	for i := 1; i < len(rep1.SlowestChecks); i++ {
		if rep1.SlowestChecks[i].DurationMS > rep1.SlowestChecks[i-1].DurationMS {
			t.Fatalf("SlowestChecks not sorted descending: %+v", rep1.SlowestChecks)
		}
	}
	for _, c := range rep1.Checks {
		if c.Name == "prime-canary" {
			t.Fatalf("prime-canary must not run in pre-commit fast path")
		}
		if c.DurationMS <= 0 {
			t.Errorf("check %q recorded DurationMS=%d, want >0", c.Name, c.DurationMS)
		}
	}
	if rep1.ReceiptPath == "" {
		t.Fatal("expected ReceiptPath to be written")
	}
	rawReceipt, err := os.ReadFile(rep1.ReceiptPath)
	if err != nil {
		t.Fatalf("read receipt: %v", err)
	}
	if !strings.Contains(string(rawReceipt), "slowest checks:") {
		t.Fatalf("receipt missing slowest checks header:\n%s", string(rawReceipt))
	}

	// Running pre-commit again without source edits must hit GATE_SKIPPED even
	// though .sila/gate/last-run.log was created as an untracked file.
	rep2, _ := evaluateGatePreCommit(repo, true, false, false)
	var testsDetail string
	for _, c := range rep2.Checks {
		if c.Name == "tests" {
			testsDetail = c.Detail
			break
		}
	}
	if !strings.Contains(testsDetail, "GATE_SKIPPED:") {
		t.Fatalf("expected second pre-commit run to reuse cached green receipt despite .sila/gate logs, got tests detail=%q", testsDetail)
	}
}

func TestGateJustfileChecksUseGreenReceiptCacheAndSkipDocsOnly(t *testing.T) {
	repo := t.TempDir()
	initGateTimingRepo(t, repo)

	binDir := t.TempDir()
	counterFile := filepath.Join(t.TempDir(), "just.count")
	justShim := filepath.Join(binDir, "just")
	script := "#!/bin/sh\necho \"$1\" >> \"" + counterFile + "\"\nsleep 0.01\nexit 0\n"
	if err := os.WriteFile(justShim, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("SILA_NO_GATE_CACHE", "")
	t.Setenv("SILA_GATE_NO_CACHE", "")

	if err := os.WriteFile(filepath.Join(repo, "justfile"), []byte("check:\n\t@echo ok\nlint:\n\t@echo ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "app.py"), []byte("x = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# Readme\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "-C", repo, "add", ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, string(out))
	}
	cmd = exec.Command("git", "-C", repo, "commit", "-m", "init")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, string(out))
	}

	// Modify source file -> first pre-commit run executes both recipes and records timings.
	if err := os.WriteFile(filepath.Join(repo, "app.py"), []byte("x = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	first := gateJustfileChecksForTier(repo, true)
	if len(first) != 2 || first[0].Name != "just-check" || first[1].Name != "just-lint" {
		t.Fatalf("unexpected justfile checks: %+v", first)
	}
	for _, c := range first {
		if c.Status != "pass" || c.DurationMS <= 0 {
			t.Fatalf("expected passing timed check, got %+v", c)
		}
	}

	// Second pre-commit run on identical tree hits cached green receipts without re-running just.
	second := gateJustfileChecksForTier(repo, true)
	for _, c := range second {
		if c.Status != "pass" || !strings.Contains(c.Detail, "GATE_SKIPPED:") {
			t.Fatalf("expected cached GATE_SKIPPED for %s, got %+v", c.Name, c)
		}
	}
	rawCount, err := os.ReadFile(counterFile)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(rawCount)), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected just shim to run exactly 2 times (cached on 2nd run), got %d: %v", len(lines), lines)
	}

	// Commit source change and make a docs-only edit -> pre-commit skips just recipes.
	cmd = exec.Command("git", "-C", repo, "add", "app.py")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git add app.py: %v\n%s", err, string(out))
	}
	cmd = exec.Command("git", "-C", repo, "commit", "-m", "update app")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit app.py: %v\n%s", err, string(out))
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# Updated\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	docsOnly := gateJustfileChecksForTier(repo, true)
	for _, c := range docsOnly {
		if c.Status != "pass" || !strings.Contains(c.Detail, "skipped just") {
			t.Fatalf("expected docs-only skip for %s, got %+v", c.Name, c)
		}
	}
	rawCount2, _ := os.ReadFile(counterFile)
	lines2 := strings.Split(strings.TrimSpace(string(rawCount2)), "\n")
	if len(lines2) != 2 {
		t.Fatalf("docs-only diff must not invoke just, count grew to %d", len(lines2))
	}
}

func TestGateCompactFoldedLineShowsSlowestChecks(t *testing.T) {
	ui := render.New(os.Stdout, true)
	checks := make([]gateCheck, 15)
	for i := range checks {
		checks[i] = gateCheck{Name: "fast-" + string(rune('a'+i)), Status: "pass", DurationMS: 5}
	}
	checks[13] = gateCheck{Name: "just-check", Status: "pass", DurationMS: 2400}
	checks[14] = gateCheck{Name: "just-lint", Status: "pass", DurationMS: 900}

	out := captureStdout(t, func() {
		renderGateCompact(ui, checks, gateVerdict{Clean: true}, "/tmp/r.log", 3400*time.Millisecond)
	})
	if lines := strings.Count(out, "\n"); lines > 12 {
		t.Fatalf("compact output exceeded 12 lines (%d):\n%s", lines, out)
	}
	if !strings.Contains(out, "PASS 5 more checks (slowest: just-check 2.4s, just-lint 900ms") {
		t.Fatalf("expected folded line to surface hidden slow checks:\n%s", out)
	}
}
