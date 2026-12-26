package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGateProgressStreamsSlowCheckAndStaysQuietWhenFastOrDisabled(t *testing.T) {
	t.Run("slow_check_emits_running_heartbeat_and_completion", func(t *testing.T) {
		var buf bytes.Buffer
		p := &gateProgress{
			w:         &buf,
			enabled:   true,
			tier:      "pre-push",
			delay:     15 * time.Millisecond,
			heartbeat: 25 * time.Millisecond,
		}
		chk := p.run("tests", func() gateCheck {
			p.setDetail("go test -race ./cmd/sila")
			time.Sleep(80 * time.Millisecond)
			return gateCheck{Name: "tests", Status: "pass", Detail: "ok"}
		})
		if chk.DurationMS < 50 {
			t.Fatalf("expected recorded DurationMS >= 50, got %d", chk.DurationMS)
		}
		out := buf.String()
		for _, want := range []string{"→ [tests] running: go test -race ./cmd/sila", "… [tests] still running: go test -race ./cmd/sila", "· [tests] pass ("} {
			if !strings.Contains(out, want) {
				t.Fatalf("progress output missing %q:\n%s", want, out)
			}
		}
	})

	t.Run("fast_check_emits_no_noise", func(t *testing.T) {
		var buf bytes.Buffer
		p := &gateProgress{
			w:         &buf,
			enabled:   true,
			tier:      "pre-push",
			delay:     200 * time.Millisecond,
			heartbeat: 200 * time.Millisecond,
		}
		chk := p.run("format", func() gateCheck {
			return gateCheck{Name: "format", Status: "pass", Detail: "ok"}
		})
		if chk.DurationMS <= 0 {
			t.Fatalf("expected positive DurationMS, got %d", chk.DurationMS)
		}
		if buf.Len() != 0 {
			t.Fatalf("expected no progress output for fast check, got:\n%s", buf.String())
		}
	})

	t.Run("disabled_for_json_or_toon_or_env", func(t *testing.T) {
		if newGateProgress("pre-push", true, false).enabled {
			t.Fatal("progress must be disabled for --json")
		}
		if newGateProgress("pre-push", false, true).enabled {
			t.Fatal("progress must be disabled for --toon")
		}
		t.Setenv("SILA_GATE_PROGRESS", "0")
		if newGateProgress("pre-push", false, false).enabled {
			t.Fatal("progress must be disabled when SILA_GATE_PROGRESS=0")
		}
	})
}

func TestEvaluateGatePrePushRecordsTimingsExcludesPrimeCanaryAndWritesTier(t *testing.T) {
	repo := t.TempDir()
	initGateTimingRepo(t, repo)

	binDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(binDir, "pytest"), []byte("#!/bin/sh\necho ok\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("SILA_GATE_PROGRESS", "0")

	if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("# Agents\n\nRun `pytest` before committing.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "app.py"), []byte("def f():\n    return 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "."}, {"commit", "-m", "init"}} {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}

	rep, _ := evaluateGatePrePush(repo, true, false, false)
	if rep.DurationMS <= 0 {
		t.Fatalf("expected positive total DurationMS on pre-push, got %d", rep.DurationMS)
	}
	if len(rep.SlowestChecks) == 0 {
		t.Fatalf("expected SlowestChecks to be populated on pre-push")
	}
	for _, c := range rep.Checks {
		if c.Name == "prime-canary" {
			t.Fatal("prime-canary must not run in pre-push tier (full tier only)")
		}
		if c.DurationMS <= 0 {
			t.Errorf("pre-push check %q recorded DurationMS=%d, want >0", c.Name, c.DurationMS)
		}
	}
	raw, err := os.ReadFile(rep.ReceiptPath)
	if err != nil {
		t.Fatalf("read receipt: %v", err)
	}
	if !strings.Contains(string(raw), "tier: pre-push") {
		t.Fatalf("expected pre-push receipt tier, got:\n%s", string(raw))
	}
}

func TestGateExternalTestsSetsCIAndEnforcesTimeout(t *testing.T) {
	t.Run("sets_CI_true_when_unset", func(t *testing.T) {
		t.Setenv("CI", "")
		// Remove CI completely so gateExternalTestEnv must inject it.
		_ = os.Unsetenv("CI")
		env := gateExternalTestEnv()
		found := false
		for _, kv := range env {
			if kv == "CI=true" {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected CI=true in gateExternalTestEnv()")
		}
	})

	t.Run("enforces_timeout_on_hung_test_command", func(t *testing.T) {
		repo := t.TempDir()
		initGateTimingRepo(t, repo)

		binDir := t.TempDir()
		hangShim := filepath.Join(binDir, "pytest")
		if err := os.WriteFile(hangShim, []byte("#!/bin/sh\nsleep 10\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
		t.Setenv("SILA_GATE_TEST_TIMEOUT", "120ms")
		t.Setenv("SILA_NO_GATE_CACHE", "1")

		if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("# Agents\n\nRun `pytest` before committing.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "app.py"), []byte("x = 1\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		start := time.Now()
		chk := gateExternalTests(repo)
		elapsed := time.Since(start)
		if chk.Status != "fail" || !strings.Contains(chk.Detail, "timed out") {
			t.Fatalf("expected timeout failure, got status=%q detail=%q", chk.Status, chk.Detail)
		}
		if elapsed > 3*time.Second {
			t.Fatalf("timeout took too long (%s), child process pipe likely leaked", elapsed)
		}
	})
}
