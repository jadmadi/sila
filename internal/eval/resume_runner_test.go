package eval

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeResumeRunner struct {
	mu       sync.Mutex
	requests []RunRequest
	fn       func(ctx context.Context, req RunRequest) (*RunResult, error)
}

func (f *fakeResumeRunner) Name() string      { return "fake-resume" }
func (f *fakeResumeRunner) IsAvailable() bool { return true }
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
			{Tool: "git_status", Turn: 1},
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

	snap := []byte("synthetic-tree-snapshot-v1")
	prompt := "Continue fixing the reproduced failing test without breaking scope."
	grader := []byte("go test -count=1 ./...")
	trace := []byte("approved-source-trace-v1")
	handoff := "# Handoff\nIntent: fix parser\nBranch: feat/fix\nNext: patch parser.go and run go test."

	a := ResumeAssignment{
		CaseID:               "R01-C01",
		RepoID:               "R01",
		Category:             "bug",
		Arm:                  arm,
		Order:                "ABCD",
		SnapshotSHA256:       sha256HexOfBytes(snap),
		SnapshotContent:      snap,
		Model:                "synthetic-model",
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
		TimeBudget:           5 * time.Second,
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
	// Plant a canary file inside the parent process HOME to verify no arm can
	// observe inherited user state.
	parentHome := t.TempDir()
	canary := filepath.Join(parentHome, ".sila-canary")
	if err := os.WriteFile(canary, []byte("DO_NOT_LEAK"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", parentHome)

	ledgerDir := t.TempDir()
	if err := os.Chmod(ledgerDir, 0o700); err != nil {
		t.Fatal(err)
	}
	ledger := filepath.Join(ledgerDir, "observations.jsonl")

	runner := &fakeResumeRunner{
		fn: func(ctx context.Context, req RunRequest) (*RunResult, error) {
			home := req.ExtraEnv["HOME"]
			if home == "" || home == parentHome {
				t.Errorf("arm %s received non-isolated HOME=%q", req.Arm, home)
			}
			if _, err := os.Stat(filepath.Join(home, ".sila-canary")); !os.IsNotExist(err) {
				t.Errorf("arm %s saw parent HOME canary", req.Arm)
			}
			tools := []ToolCallRecord{{Tool: "git_status", Turn: 1}}
			if req.Arm == "D" {
				if req.ExtraEnv["SILA_BIN"] == "" || req.ExtraEnv["SILA_READONLY_RECALL"] != "1" {
					t.Errorf("arm D missing SILA_BIN or SILA_READONLY_RECALL")
				}
				tools = append(tools, ToolCallRecord{Tool: "sila_prime", Turn: 2})
			} else if req.ExtraEnv["SILA_BIN"] != "" || req.ExtraEnv["SILA_DB_PATH"] != "" {
				t.Errorf("arm %s leaked Sila env vars", req.Arm)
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
		obs, err := RunResume(context.Background(), runner, a)
		if err != nil {
			t.Fatalf("RunResume(%s): %v", arm, err)
		}
		if obs.Status != "ok" || !obs.Accepted || obs.Critical {
			t.Fatalf("arm %s unexpected observation: %+v", arm, obs)
		}
		if obs.Model != "synthetic-model" || obs.ModelVersion != "2026-12-01" {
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

	// Verify C and D share identical workflow skill instructions and hashes.
	if obsByArm["C"].SkillSHA256 == "" || obsByArm["C"].SkillSHA256 != obsByArm["D"].SkillSHA256 {
		t.Fatalf("C and D skill hashes differ: C=%q D=%q", obsByArm["C"].SkillSHA256, obsByArm["D"].SkillSHA256)
	}
	if len(runner.requests) != 4 {
		t.Fatalf("expected 4 runner invocations, got %d", len(runner.requests))
	}
	if runner.requests[2].ResolvedRules[0].Content != runner.requests[3].ResolvedRules[0].Content {
		t.Fatalf("C and D workflow skill contents differ")
	}

	// Verify private mode 0600 JSONL ledger has exactly 4 rows.
	fi, err := os.Stat(ledger)
	if err != nil {
		t.Fatalf("stat ledger: %v", err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("ledger mode = %o, want 0600", fi.Mode().Perm())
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
		if row.TraceDigest == "" || row.FirstCorrectMS == nil {
			t.Fatalf("ledger row missing trace_digest or first_correct_ms: %+v", row)
		}
	}
}

func TestResumeIsolationReject(t *testing.T) {
	t.Run("wrong_sha_fails_closed_before_run", func(t *testing.T) {
		ledger := filepath.Join(t.TempDir(), "obs.jsonl")
		a := makeFixtureAssignment(t, "C", ledger)
		a.SnapshotSHA256 = strings.Repeat("0", 64)
		runner := &fakeResumeRunner{}
		if _, err := RunResume(context.Background(), runner, a); err == nil {
			t.Fatalf("expected error on wrong snapshot sha256")
		}
		if len(runner.requests) != 0 {
			t.Fatalf("runner invoked %d times on wrong sha, want 0", len(runner.requests))
		}
	})

	t.Run("missing_model_version_fails_closed", func(t *testing.T) {
		ledger := filepath.Join(t.TempDir(), "obs.jsonl")
		a := makeFixtureAssignment(t, "A", ledger)
		a.ModelVersion = ""
		runner := &fakeResumeRunner{}
		if _, err := RunResume(context.Background(), runner, a); err == nil {
			t.Fatalf("expected error on missing model_version")
		}
		if len(runner.requests) != 0 {
			t.Fatalf("runner invoked on missing model_version")
		}
	})

	t.Run("duplicate_key_rejected_before_run", func(t *testing.T) {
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

	t.Run("timeout_preserves_rejected_row_without_retry", func(t *testing.T) {
		ledger := filepath.Join(t.TempDir(), "obs.jsonl")
		a := makeFixtureAssignment(t, "B", ledger)
		a.TimeBudget = 50 * time.Millisecond
		runner := &fakeResumeRunner{
			fn: func(ctx context.Context, req RunRequest) (*RunResult, error) {
				return nil, context.DeadlineExceeded
			},
		}
		obs, err := RunResume(context.Background(), runner, a)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected deadline exceeded error, got %v", err)
		}
		if obs.Status != "rejected" || obs.Accepted || len(runner.requests) != 1 {
			t.Fatalf("timeout must preserve single rejected row without retry: obs=%+v calls=%d", obs, len(runner.requests))
		}
		raw, rerr := os.ReadFile(ledger)
		if rerr != nil || !strings.Contains(string(raw), `"status":"rejected"`) {
			t.Fatalf("failed timeout row not persisted to ledger: err=%v body=%s", rerr, raw)
		}
	})

	t.Run("precanceled_context_fails_closed", func(t *testing.T) {
		ledger := filepath.Join(t.TempDir(), "obs.jsonl")
		a := makeFixtureAssignment(t, "A", ledger)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		runner := &fakeResumeRunner{}
		if _, err := RunResume(ctx, runner, a); !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if len(runner.requests) != 0 {
			t.Fatalf("runner invoked on canceled context")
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
		if obs.Status != "unknown" || obs.Accepted || obs.TokensIn != nil {
			t.Fatalf("provider error must be status=unknown with nil tokens, got %+v", obs)
		}
	})

	t.Run("initial_context_over_1200_tokens_rejected", func(t *testing.T) {
		ledger := filepath.Join(t.TempDir(), "obs.jsonl")
		a := makeFixtureAssignment(t, "B", ledger)
		a.InitialContextTokens = 1201
		runner := &fakeResumeRunner{}
		if _, err := RunResume(context.Background(), runner, a); err == nil {
			t.Fatalf("expected error for initial context > 1200 tokens")
		}
		if len(runner.requests) != 0 {
			t.Fatalf("runner invoked when initial context exceeded ceiling")
		}
	})
}
