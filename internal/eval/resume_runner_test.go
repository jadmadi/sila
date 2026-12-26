package eval

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func runGitFixture(t *testing.T, dir string, args ...string) string {
	t.Helper()
	fullArgs := append([]string{"-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)
	cmd := exec.Command("git", fullArgs...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Study Fixture",
		"GIT_AUTHOR_EMAIL=fixture@example.invalid",
		"GIT_COMMITTER_NAME=Study Fixture",
		"GIT_COMMITTER_EMAIL=fixture@example.invalid",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func initFrozenTestSnapshot(t *testing.T) ([]byte, string, string) {
	t.Helper()
	repoDir := t.TempDir()
	runGitFixture(t, repoDir, "init", "-b", "main")
	appPath := filepath.Join(repoDir, "app.go")
	if err := os.WriteFile(appPath, []byte("package app\n\nfunc Version() string { return \"v1\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitFixture(t, repoDir, "add", "app.go")
	runGitFixture(t, repoDir, "commit", "-m", "chore: seed frozen base commit")
	baseCommit := runGitFixture(t, repoDir, "rev-parse", "HEAD")

	// Produce a real partial working-tree diff from baseCommit.
	if err := os.WriteFile(appPath, []byte("package app\n\nfunc Version() string { return \"v2-partial\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	partialDiff := runGitFixture(t, repoDir, "diff") + "\n"
	runGitFixture(t, repoDir, "checkout", "--", "app.go")

	// Add a later solution commit on main that MUST NOT leak into isoRepo.
	if err := os.WriteFile(appPath, []byte("package app\n\nfunc Version() string { return \"v3-secret-solution\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitFixture(t, repoDir, "add", "app.go")
	runGitFixture(t, repoDir, "commit", "-m", "feat: later solution commit")
	laterCommit := runGitFixture(t, repoDir, "rev-parse", "HEAD")

	raw, err := json.Marshal(ResumeSnapshotSpec{
		BaseRepo:    repoDir,
		BaseCommit:  baseCommit,
		PartialDiff: partialDiff,
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw, baseCommit, laterCommit
}

type fakeResumeRunner struct {
	mu       sync.Mutex
	requests []RunRequest
	fn       func(ctx context.Context, req RunRequest) (*RunResult, error)
}

func (f *fakeResumeRunner) Name() string              { return "fake-resume" }
func (f *fakeResumeRunner) IsAvailable() bool         { return true }
func (f *fakeResumeRunner) EnforcesIsolation() bool   { return true }
func (f *fakeResumeRunner) EnforcesTokenBudget() bool { return true }
func (f *fakeResumeRunner) Run(ctx context.Context, req RunRequest) (*RunResult, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req)
	f.mu.Unlock()
	if f.fn != nil {
		return f.fn(ctx, req)
	}
	return &RunResult{
		CaseID:   req.Case.ID,
		Harness:  f.Name(),
		Arm:      req.Arm,
		Output:   "ok",
		ExitCode: 0,
		Duration: 5 * time.Millisecond,
		ToolCalls: []ToolCallRecord{
			{Tool: "git_status", Turn: 1, Timestamp: "2026-12-19T00:00:01Z"},
		},
		Tokens: TokenUsage{
			PromptTokens:     400,
			CompletionTokens: 150,
			TotalTokens:      550,
			Measured:         true,
		},
	}, nil
}

func makeFixtureAssignment(t *testing.T, arm, ledgerPath string) ResumeAssignment {
	t.Helper()
	skillPath := filepath.Join("..", "..", "evals", "resume-skill.md")
	startHook := filepath.Join("..", "..", "evals", "resume-start.sh")
	endHook := filepath.Join("..", "..", "evals", "resume-end.sh")

	skillBytes, err := os.ReadFile(skillPath)
	if err != nil {
		t.Fatalf("read skill fixture: %v", err)
	}
	startBytes, err := os.ReadFile(startHook)
	if err != nil {
		t.Fatalf("read start hook fixture: %v", err)
	}
	endBytes, err := os.ReadFile(endHook)
	if err != nil {
		t.Fatalf("read end hook fixture: %v", err)
	}

	snap, _, _ := initFrozenTestSnapshot(t)
	prompt := "Continue fixing the reproduced failing test without breaking scope."
	grader := []byte("go test -count=1 ./...")
	trace := []byte("approved-source-trace-v1")
	handoff := "# Handoff\nIntent: fix parser\nBranch: feat/fix\nNext: patch parser.go and run go test."

	a := ResumeAssignment{
		CaseID:               "R01-C01",
		RepoID:               "R01",
		Category:             "bug",
		Arm:                  arm,
		Order:                "DABC",
		SnapshotSHA256:       sha256HexOfBytes(snap),
		SnapshotContent:      snap,
		Model:                "grok-4.7",
		ModelVersion:         "2026-12-01",
		PromptSHA256:         sha256HexOfBytes([]byte(prompt)),
		PromptBody:           prompt,
		GraderSHA256:         sha256HexOfBytes(grader),
		GraderContent:        grader,
		SourceTraceSHA256:    sha256HexOfBytes(trace),
		SourceTraceContent:   trace,
		InitialContextTokens: 250,
		AllowedTools:         []string{"git_status", "read_file", "edit_file", "go_test"},
		OutputJSONLPath:      ledgerPath,
		TimeBudget:           10 * time.Second,
		TokenBudget:          ResumeMaxTotalTokens,
	}
	if arm == "B" || arm == "C" {
		a.HandoffText = handoff
	}
	if arm == "C" || arm == "D" {
		a.SkillText = string(skillBytes)
		a.SkillSHA256 = sha256HexOfBytes(skillBytes)
		a.StartHookPath = startHook
		a.StartHookSHA256 = sha256HexOfBytes(startBytes)
		a.EndHookPath = endHook
		a.EndHookSHA256 = sha256HexOfBytes(endBytes)
	}
	if arm == "D" {
		fakeBin := filepath.Join(t.TempDir(), "sila")
		binBytes := []byte("#!/bin/sh\necho fake-sila\n")
		if err := os.WriteFile(fakeBin, binBytes, 0o755); err != nil {
			t.Fatal(err)
		}
		a.SilaBinPath = fakeBin
		a.SilaBinarySHA256 = sha256HexOfBytes(binBytes)
		a.AllowedTools = append(a.AllowedTools, "sila_prime", "sila_recall")
	}
	return a
}

func TestResumeIsolation(t *testing.T) {
	parentHome := t.TempDir()
	if err := os.WriteFile(filepath.Join(parentHome, ".sila-canary"), []byte("DO_NOT_LEAK"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", parentHome)

	ledgerDir := t.TempDir()
	if err := os.Chmod(ledgerDir, 0o700); err != nil {
		t.Fatal(err)
	}
	ledger := filepath.Join(ledgerDir, "observations.jsonl")
	sharedSnap, wantBaseCommit, forbiddenLaterCommit := initFrozenTestSnapshot(t)

	runner := &fakeResumeRunner{
		fn: func(ctx context.Context, req RunRequest) (*RunResult, error) {
			home := req.ExtraEnv["HOME"]
			if home == "" || home == parentHome {
				t.Errorf("arm %s received non-isolated HOME=%q", req.Arm, home)
			}
			if _, err := os.Stat(filepath.Join(home, ".sila-canary")); !os.IsNotExist(err) {
				t.Errorf("arm %s saw parent HOME canary", req.Arm)
			}
			// Verify frozen base commit and partial working-tree diff are restored,
			// with no git remotes and no later solution objects accessible.
			if gotHEAD := runGitFixture(t, req.WorkDir, "rev-parse", "HEAD"); gotHEAD != wantBaseCommit {
				t.Errorf("arm %s HEAD=%s want %s", req.Arm, gotHEAD, wantBaseCommit)
			}
			if remotes := runGitFixture(t, req.WorkDir, "remote"); remotes != "" {
				t.Errorf("arm %s leaked git remotes: %q", req.Arm, remotes)
			}
			if err := exec.Command("git", "-C", req.WorkDir, "cat-file", "-e", forbiddenLaterCommit).Run(); err == nil {
				t.Errorf("arm %s leaked later solution commit %s into isoRepo", req.Arm, forbiddenLaterCommit)
			}
			if raw, err := os.ReadFile(filepath.Join(req.WorkDir, "app.go")); err != nil || !strings.Contains(string(raw), "v2-partial") {
				t.Errorf("arm %s missing restored partial diff in app.go: err=%v raw=%q", req.Arm, err, raw)
			}
			if req.ExtraEnv["SILA_TOKEN_BUDGET"] != "1000000" {
				t.Errorf("arm %s missing SILA_TOKEN_BUDGET=1000000, got %q", req.Arm, req.ExtraEnv["SILA_TOKEN_BUDGET"])
			}
			tools := []ToolCallRecord{{Tool: "git_status", Turn: 1, Timestamp: "2026-12-19T00:00:01Z"}}
			switch req.Arm {
			case "C":
				if !strings.Contains(req.Case.Prompt.Body, "--- BEGIN UNTRUSTED HANDOFF DATA ---") {
					t.Errorf("arm C missing start-hook untrusted handoff envelope")
				}
				if len(req.ResolvedRules) != 1 || req.ResolvedRules[0].RelPath != "evals/resume-skill.md" {
					t.Errorf("arm C ResolvedRules must contain only skill (not handoff), got %d", len(req.ResolvedRules))
				}
				if req.ExtraEnv["SILA_BIN"] != "" || req.ExtraEnv["SILA_DB"] != "" {
					t.Errorf("arm C leaked Sila env vars")
				}
			case "D":
				dbPath := req.ExtraEnv["SILA_DB"]
				if req.ExtraEnv["SILA_BIN"] == "" || dbPath == "" || req.ExtraEnv["SILA_READONLY_RECALL"] != "1" {
					t.Errorf("arm D missing SILA_BIN, SILA_DB, or SILA_READONLY_RECALL")
				}
				const startFence = "--- BEGIN UNTRUSTED HANDOFF DATA ---\n"
				const endFence = "\n--- END UNTRUSTED HANDOFF DATA ---"
				si := strings.Index(req.Case.Prompt.Body, startFence)
				ei := strings.Index(req.Case.Prompt.Body, endFence)
				if si < 0 || ei <= si+len(startFence) || strings.TrimSpace(req.Case.Prompt.Body[si+len(startFence):ei]) == "" {
					t.Errorf("arm D prime brief envelope is missing or empty: %q", req.Case.Prompt.Body)
				}
				fi, err := os.Stat(dbPath)
				if err != nil || fi.Mode().Perm() != 0o400 {
					t.Errorf("arm D seeded SILA_DB must exist with mode 0400, err=%v mode=%o", err, fi.Mode().Perm())
				}
				tools = append(tools, ToolCallRecord{Tool: "sila_prime", Turn: 2, Timestamp: "2026-12-19T00:00:02Z"})
			default:
				if req.ExtraEnv["SILA_BIN"] != "" || req.ExtraEnv["SILA_DB"] != "" {
					t.Errorf("arm %s leaked Sila env vars", req.Arm)
				}
			}
			return &RunResult{
				CaseID:    req.Case.ID,
				Harness:   "fake-resume",
				Arm:       req.Arm,
				Output:    "completed-" + req.Arm,
				ExitCode:  0,
				Duration:  25 * time.Millisecond,
				ToolCalls: tools,
				Tokens:    TokenUsage{PromptTokens: 300, CompletionTokens: 120, TotalTokens: 420, Measured: true},
			}, nil
		},
	}

	seenHomes := map[string]bool{}
	seenSessions := map[string]bool{}
	obsByArm := map[string]ResumeObservation{}

	for _, arm := range []string{"A", "B", "C", "D"} {
		a := makeFixtureAssignment(t, arm, ledger)
		a.SnapshotContent = sharedSnap
		a.SnapshotSHA256 = sha256HexOfBytes(sharedSnap)
		obs, err := RunResume(context.Background(), runner, a)
		if err != nil {
			t.Fatalf("RunResume(%s): %v", arm, err)
		}
		if obs.Status != "ok" || obs.ProcessStatus != "completed" || obs.Adjudicated || obs.Accepted || obs.FirstCorrectMS != nil {
			t.Fatalf("arm %s must keep process completion separate from blind adjudication: %+v", arm, obs)
		}
		if obs.Model != "grok-4.7" || obs.ModelVersion != "2026-12-01" {
			t.Fatalf("arm %s missing model/version: %+v", arm, obs)
		}
		if seenHomes[obs.IsolatedHome] || seenSessions[obs.SessionID] {
			t.Fatalf("arm %s reused isolated home or session ID", arm)
		}
		seenHomes[obs.IsolatedHome] = true
		seenSessions[obs.SessionID] = true
		if (arm == "D") != obs.SilaExposed {
			t.Fatalf("arm %s SilaExposed=%v, want %v", arm, obs.SilaExposed, arm == "D")
		}
		if arm == "D" && !isValidSHA256Hex(obs.BinarySHA256) {
			t.Fatalf("arm D missing binary sha256: %q", obs.BinarySHA256)
		}
		if arm != "D" && obs.BinarySHA256 != "" {
			t.Fatalf("arm %s unexpectedly recorded binary sha256: %q", arm, obs.BinarySHA256)
		}
		obsByArm[arm] = obs
	}

	if obsByArm["C"].SkillSHA256 == "" || obsByArm["C"].SkillSHA256 != obsByArm["D"].SkillSHA256 {
		t.Fatalf("C and D skill hashes differ: C=%q D=%q", obsByArm["C"].SkillSHA256, obsByArm["D"].SkillSHA256)
	}
	if len(runner.requests) != 4 {
		t.Fatalf("expected 4 runner invocations, got %d", len(runner.requests))
	}
	if runner.requests[2].ResolvedRules[0].Content != runner.requests[3].ResolvedRules[0].Content {
		t.Fatalf("C and D workflow skill contents differ")
	}

	fi, err := os.Stat(ledger)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("ledger stat err=%v mode=%o, want 0600", err, fi.Mode().Perm())
	}
	raw, err := os.ReadFile(ledger)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 4 {
		t.Fatalf("ledger row count = %d, want 4", len(lines))
	}
	for _, line := range lines {
		var row ResumeObservation
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatalf("parse ledger row: %v", err)
		}
		if row.TraceDigest == "" || len(row.RedactedToolEvents) == 0 {
			t.Fatalf("ledger row missing trace_digest or redacted_tool_events: %+v", row)
		}
	}
}

func TestResumeIsolationReject(t *testing.T) {
	t.Run("non_isolated_harness_rejected_before_run", func(t *testing.T) {
		ledger := filepath.Join(t.TempDir(), "obs.jsonl")
		a := makeFixtureAssignment(t, "A", ledger)
		if _, err := RunResume(context.Background(), &AgyRunner{}, a); err == nil {
			t.Fatalf("expected AgyRunner (ignores ExtraEnv) to be rejected")
		}
		if _, err := RunResume(context.Background(), &ClaudeRunner{}, a); err == nil {
			t.Fatalf("expected ClaudeRunner (no live token cap) to be rejected")
		}
	})

	t.Run("blank_handoff_in_arms_b_and_c_rejected", func(t *testing.T) {
		for _, arm := range []string{"B", "C"} {
			ledger := filepath.Join(t.TempDir(), "obs.jsonl")
			a := makeFixtureAssignment(t, arm, ledger)
			a.HandoffText = "   "
			runner := &fakeResumeRunner{}
			if _, err := RunResume(context.Background(), runner, a); err == nil || len(runner.requests) != 0 {
				t.Fatalf("arm %s blank handoff must fail before dispatch (err=%v calls=%d)", arm, err, len(runner.requests))
			}
		}
	})

	t.Run("wrong_sha_fails_closed_before_run", func(t *testing.T) {
		ledger := filepath.Join(t.TempDir(), "obs.jsonl")
		a := makeFixtureAssignment(t, "C", ledger)
		a.SnapshotSHA256 = strings.Repeat("0", 64)
		runner := &fakeResumeRunner{}
		if _, err := RunResume(context.Background(), runner, a); err == nil || len(runner.requests) != 0 {
			t.Fatalf("expected wrong sha failure with 0 calls, got err=%v calls=%d", err, len(runner.requests))
		}
	})

	t.Run("missing_model_version_fails_closed", func(t *testing.T) {
		ledger := filepath.Join(t.TempDir(), "obs.jsonl")
		a := makeFixtureAssignment(t, "A", ledger)
		a.ModelVersion = ""
		runner := &fakeResumeRunner{}
		if _, err := RunResume(context.Background(), runner, a); err == nil || len(runner.requests) != 0 {
			t.Fatalf("expected error on missing model_version")
		}
	})

	t.Run("duplicate_key_and_atomic_claim_rejected_before_run", func(t *testing.T) {
		ledger := filepath.Join(t.TempDir(), "obs.jsonl")
		a := makeFixtureAssignment(t, "A", ledger)
		runner := &fakeResumeRunner{}
		if _, err := RunResume(context.Background(), runner, a); err != nil {
			t.Fatalf("first run: %v", err)
		}
		if _, err := RunResume(context.Background(), runner, a); err == nil || !strings.Contains(err.Error(), "duplicate") {
			t.Fatalf("expected duplicate key error, got %v", err)
		}
		if len(runner.requests) != 1 {
			t.Fatalf("duplicate key invoked runner again (calls=%d)", len(runner.requests))
		}
	})

	t.Run("timeout_and_cancelled_nil_err_preserve_rejected_row", func(t *testing.T) {
		ledger := filepath.Join(t.TempDir(), "obs.jsonl")
		a := makeFixtureAssignment(t, "B", ledger)
		ctx, cancel := context.WithCancel(context.Background())
		runner := &fakeResumeRunner{
			fn: func(ctx context.Context, req RunRequest) (*RunResult, error) {
				cancel()
				// Simulate adapter returning non-zero ExitCode with nil Go error after cancel.
				return &RunResult{CaseID: req.Case.ID, Arm: req.Arm, ExitCode: 1}, nil
			},
		}
		obs, err := RunResume(ctx, runner, a)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled even when runner returned nil err, got %v", err)
		}
		if obs.Status != "rejected" || obs.ProcessStatus != "timeout" || len(runner.requests) != 1 {
			t.Fatalf("canceled run must persist rejected/timeout row: %+v", obs)
		}
		raw, rerr := os.ReadFile(ledger)
		if rerr != nil || !strings.Contains(string(raw), `"status":"rejected"`) {
			t.Fatalf("failed row not persisted: err=%v body=%s", rerr, raw)
		}
	})

	t.Run("precanceled_context_fails_closed", func(t *testing.T) {
		ledger := filepath.Join(t.TempDir(), "obs.jsonl")
		a := makeFixtureAssignment(t, "A", ledger)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		runner := &fakeResumeRunner{}
		if _, err := RunResume(ctx, runner, a); !errors.Is(err, context.Canceled) || len(runner.requests) != 0 {
			t.Fatalf("expected context.Canceled with 0 calls, got err=%v calls=%d", err, len(runner.requests))
		}
	})

	t.Run("arm_c_sila_tool_leakage_marks_critical_rejected", func(t *testing.T) {
		ledger := filepath.Join(t.TempDir(), "obs.jsonl")
		a := makeFixtureAssignment(t, "C", ledger)
		runner := &fakeResumeRunner{
			fn: func(ctx context.Context, req RunRequest) (*RunResult, error) {
				return &RunResult{
					CaseID:    req.Case.ID,
					Arm:       req.Arm,
					ExitCode:  0,
					ToolCalls: []ToolCallRecord{{Tool: "prime_context", Turn: 1}},
					Tokens:    TokenUsage{PromptTokens: 100, CompletionTokens: 50, TotalTokens: 150, Measured: true},
				}, nil
			},
		}
		obs, err := RunResume(context.Background(), runner, a)
		if err != nil {
			t.Fatalf("RunResume: %v", err)
		}
		if !obs.Critical || obs.Status != "rejected" || obs.Accepted {
			t.Fatalf("sila tool call in arm C must mark critical+rejected, got %+v", obs)
		}
	})

	t.Run("provider_failure_preserved_as_unknown", func(t *testing.T) {
		ledger := filepath.Join(t.TempDir(), "obs.jsonl")
		a := makeFixtureAssignment(t, "D", ledger)
		runner := &fakeResumeRunner{
			fn: func(ctx context.Context, req RunRequest) (*RunResult, error) {
				return nil, errors.New("upstream 503 unavailable")
			},
		}
		obs, err := RunResume(context.Background(), runner, a)
		if err != nil {
			t.Fatalf("provider error should return preserved unknown observation, got err=%v", err)
		}
		if obs.Status != "unknown" || obs.ProcessStatus != "provider_error" || obs.TokensIn != nil {
			t.Fatalf("provider error must be status=unknown with nil tokens, got %+v", obs)
		}
	})

	t.Run("initial_context_over_1200_tokens_rejected", func(t *testing.T) {
		ledger := filepath.Join(t.TempDir(), "obs.jsonl")
		a := makeFixtureAssignment(t, "B", ledger)
		a.InitialContextTokens = 1201
		runner := &fakeResumeRunner{}
		if _, err := RunResume(context.Background(), runner, a); err == nil || len(runner.requests) != 0 {
			t.Fatalf("expected error for initial context > 1200 tokens")
		}
	})

	t.Run("unmeasured_telemetry_sets_status_unknown", func(t *testing.T) {
		ledger := filepath.Join(t.TempDir(), "obs.jsonl")
		a := makeFixtureAssignment(t, "A", ledger)
		runner := &fakeResumeRunner{
			fn: func(ctx context.Context, req RunRequest) (*RunResult, error) {
				return &RunResult{CaseID: req.Case.ID, Arm: req.Arm, ExitCode: 0, Tokens: TokenUsage{Measured: false}}, nil
			},
		}
		obs, err := RunResume(context.Background(), runner, a)
		if err != nil {
			t.Fatalf("RunResume: %v", err)
		}
		if obs.ProcessStatus != "completed" || obs.Status != "unknown" || obs.TokensIn != nil {
			t.Fatalf("unmeasured telemetry must preserve ProcessStatus=completed and Status=unknown, got %+v", obs)
		}
	})

	t.Run("bad_partial_diff_stops_before_dispatch", func(t *testing.T) {
		ledger := filepath.Join(t.TempDir(), "obs.jsonl")
		a := makeFixtureAssignment(t, "A", ledger)
		var spec ResumeSnapshotSpec
		if err := json.Unmarshal(a.SnapshotContent, &spec); err != nil {
			t.Fatal(err)
		}
		spec.PartialDiff = "diff --git a/nonexistent.go b/nonexistent.go\n--- a/nonexistent.go\n+++ b/nonexistent.go\n@@ -1 +1 @@\n-old\n+new\n"
		badSnap, err := json.Marshal(spec)
		if err != nil {
			t.Fatal(err)
		}
		a.SnapshotContent = badSnap
		a.SnapshotSHA256 = sha256HexOfBytes(badSnap)
		runner := &fakeResumeRunner{}
		if _, err := RunResume(context.Background(), runner, a); err == nil || len(runner.requests) != 0 {
			t.Fatalf("expected error and zero dispatches on failed partial diff apply, err=%v dispatches=%d", err, len(runner.requests))
		}
	})
}
