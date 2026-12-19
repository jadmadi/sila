package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jadmadi/sila/internal/adoption"
	"github.com/jadmadi/sila/internal/store"
)

func buildCandidateSilaForAdoption(t *testing.T) (binDir, binPath string) {
	t.Helper()
	binDir = t.TempDir()
	binPath = filepath.Join(binDir, "sila")
	cmd := exec.Command("go", "build", "-o", binPath, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build candidate sila: %v\n%s", err, string(out))
	}
	return binDir, binPath
}

func isolatedAdoptionEnv(t *testing.T, binDir string) []string {
	t.Helper()
	home := t.TempDir()
	return []string{
		"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HOME=" + home,
		"XDG_DATA_HOME=" + filepath.Join(home, ".local", "share"),
		"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
		"XDG_CACHE_HOME=" + filepath.Join(home, ".cache"),
		"SILA_NO_DAEMON=1",
	}
}

func runAdoptionSubprocess(t *testing.T, binPath, workDir string, env []string, args ...string) (stdout, stderr string, exitCode int) {
	t.Helper()
	cmd := exec.Command(binPath, args...)
	cmd.Dir = workDir
	cmd.Env = env
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			t.Fatalf("exec %s %v: %v", binPath, args, err)
		}
	}
	return outBuf.String(), errBuf.String(), exitCode
}

func TestResumeAdoption(t *testing.T) {
	// AC-001: Twelve passing scripted cases are labeled scripted_contract even at 100%,
	// schema/mode/numeric values/TOON column order are preserved, and a captured live call
	// is labeled live_observation without claiming completed work.
	binDir, binPath := buildCandidateSilaForAdoption(t)
	env := isolatedAdoptionEnv(t, binDir)
	repoRoot := filepath.Clean(filepath.Join("..", ".."))

	// 1. Subprocess JSON check with candidate on PATH across all 12 canonical cases.
	stdout, stderr, code := runAdoptionSubprocess(t, binPath, repoRoot, env,
		"eval", "adoption", "--offline", "--cases=evals/adoption/cases.json", "--json")
	if code != 0 {
		t.Fatalf("sila eval adoption --offline --json exit=%d, want 0\nstderr=%s\nstdout=%s", code, stderr, stdout)
	}
	var rep adoption.EvalReport
	if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
		t.Fatalf("unmarshal adoption report: %v\nraw=%s", err, stdout)
	}
	if rep.Schema != adoption.EvalReportSchemaVersion {
		t.Fatalf("schema = %q, want %q", rep.Schema, adoption.EvalReportSchemaVersion)
	}
	if rep.Mode != "offline" {
		t.Fatalf("mode = %q, want offline", rep.Mode)
	}
	if rep.EvidenceKind != adoption.EvidenceKindScriptedContract {
		t.Fatalf("evidence_kind = %q, want %q even at 100%% pass", rep.EvidenceKind, adoption.EvidenceKindScriptedContract)
	}
	if rep.Summary.Total != 12 || rep.Summary.Pass != 12 || rep.Summary.Fail != 0 || rep.Summary.Unknown != 0 {
		t.Fatalf("unexpected 12-case summary: %+v", rep.Summary)
	}
	if rep.Verdict != "pass" {
		t.Fatalf("verdict = %q, want pass", rep.Verdict)
	}

	// 2. Human output prefixes evidence_kind clearly.
	humanOut, humanErr, humanCode := runAdoptionSubprocess(t, binPath, repoRoot, env,
		"eval", "adoption", "--offline", "--cases=evals/adoption/cases.json", "--no-color")
	if humanCode != 0 {
		t.Fatalf("human eval adoption exit=%d, want 0\nstderr=%s", humanCode, humanErr)
	}
	if !strings.Contains(humanOut, "Evidence: scripted_contract") {
		t.Fatalf("human output missing scripted_contract prefix:\n%s", humanOut)
	}

	// 3. TOON preserves exact column ordering.
	toonOut, toonErr, toonCode := runAdoptionSubprocess(t, binPath, repoRoot, env,
		"eval", "adoption", "--offline", "--cases=evals/adoption/cases.json", "--toon")
	if toonCode != 0 {
		t.Fatalf("toon eval adoption exit=%d, want 0\nstderr=%s", toonCode, toonErr)
	}
	wantHeader := "adoption_eval{schema,mode,total,pass,fail,unknown,verdict}:"
	if !strings.HasPrefix(toonOut, wantHeader) {
		t.Fatalf("TOON header changed; got:\n%s\nwant prefix:\n%s", toonOut, wantHeader)
	}

	// 4. Local fake runner live observation reports evidence_kind=live_observation.
	cases, err := adoption.LoadAdoptionCases(filepath.Join(repoRoot, "evals", "adoption", "cases.json"))
	if err != nil {
		t.Fatalf("load cases: %v", err)
	}
	liveRep, err := adoption.RunLiveEval(context.Background(), cases[:1], adoption.LiveEvalOptions{
		Harness: "fake-local",
		Driver: func(_ context.Context, c adoption.AdoptionCase) ([]adoption.LiveTurnEvent, error) {
			return []adoption.LiveTurnEvent{{ToolName: c.ExpectedFirstTool, Turn: 1}}, nil
		},
	})
	if err != nil {
		t.Fatalf("RunLiveEval fake runner: %v", err)
	}
	if liveRep.EvidenceKind != adoption.EvidenceKindLiveObservation {
		t.Fatalf("live evidence_kind = %q, want %q", liveRep.EvidenceKind, adoption.EvidenceKindLiveObservation)
	}
	if liveRep.Mode != "live" || liveRep.Summary.Pass != 1 {
		t.Fatalf("unexpected fake-runner live report: mode=%q summary=%+v", liveRep.Mode, liveRep.Summary)
	}
}

func TestResumeAdoptionReject(t *testing.T) {
	// AC-002: Missing trigger fails, dry_run remains unobserved, and empty trace
	// cannot count as successful discovery.
	binDir, binPath := buildCandidateSilaForAdoption(t)
	env := isolatedAdoptionEnv(t, binDir)
	repoRoot := filepath.Clean(filepath.Join("..", ".."))

	t.Run("missing_trigger_fails_in_offline_and_subprocess", func(t *testing.T) {
		cases, err := adoption.LoadAdoptionCases(filepath.Join(repoRoot, "evals", "adoption", "cases.json"))
		if err != nil {
			t.Fatal(err)
		}
		emptyRulebook := "# AGENTS.md\nNo triggers here.\n"
		rep, err := adoption.RunOfflineEvalWithOptions(cases[:1], repoRoot, adoption.OfflineEvalOptions{
			RulebookContent: &emptyRulebook,
		})
		if err != nil {
			t.Fatalf("RunOfflineEvalWithOptions: %v", err)
		}
		if rep.Verdict != "fail" || rep.Summary.Fail != 1 {
			t.Fatalf("expected missing trigger to fail, got verdict=%q summary=%+v", rep.Verdict, rep.Summary)
		}
		if rep.EvidenceKind != adoption.EvidenceKindScriptedContract {
			t.Fatalf("evidence_kind = %q, want %q", rep.EvidenceKind, adoption.EvidenceKindScriptedContract)
		}

		// Subprocess check against a temp repo whose AGENTS.md omits the trigger.
		brokenRoot := t.TempDir()
		brokenCasesDir := filepath.Join(brokenRoot, "evals", "adoption")
		if err := os.MkdirAll(brokenCasesDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(brokenRoot, "AGENTS.md"), []byte(emptyRulebook), 0o644); err != nil {
			t.Fatal(err)
		}
		rawCases, err := os.ReadFile(filepath.Join(repoRoot, "evals", "adoption", "cases.json"))
		if err != nil {
			t.Fatal(err)
		}
		casesFile := filepath.Join(brokenCasesDir, "cases.json")
		if err := os.WriteFile(casesFile, rawCases, 0o644); err != nil {
			t.Fatal(err)
		}
		stdout, _, code := runAdoptionSubprocess(t, binPath, brokenRoot, env,
			"eval", "adoption", "--offline", "--cases="+casesFile, "--json")
		if code == 0 {
			t.Fatalf("expected non-zero exit when trigger is missing, got exit 0:\n%s", stdout)
		}
		var subRep adoption.EvalReport
		if err := json.Unmarshal([]byte(stdout), &subRep); err != nil {
			t.Fatalf("unmarshal broken report: %v\nraw=%s", err, stdout)
		}
		if subRep.Verdict != "fail" || subRep.EvidenceKind != adoption.EvidenceKindScriptedContract {
			t.Fatalf("unexpected broken subprocess report: verdict=%q evidence_kind=%q", subRep.Verdict, subRep.EvidenceKind)
		}
	})

	t.Run("simulated_live_dry_run_remains_unobserved", func(t *testing.T) {
		stdout, stderr, code := runAdoptionSubprocess(t, binPath, repoRoot, env,
			"eval", "adoption", "--live", "--harness=codex", "--cases=evals/adoption/cases.json", "--dry-run", "--json")
		if code != 0 {
			t.Fatalf("dry-run json exit=%d, want 0\nstderr=%s\nstdout=%s", code, stderr, stdout)
		}
		var rep adoption.EvalReport
		if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
			t.Fatalf("unmarshal dry-run report: %v", err)
		}
		if rep.EvidenceKind != adoption.EvidenceKindDryRun {
			t.Fatalf("dry-run evidence_kind = %q, want %q", rep.EvidenceKind, adoption.EvidenceKindDryRun)
		}
		if !rep.DryRun || rep.Verdict != "unknown" || rep.Summary.Pass != 0 || rep.Summary.Unknown != 12 {
			t.Fatalf("dry-run must remain unobserved: dryRun=%v verdict=%q summary=%+v", rep.DryRun, rep.Verdict, rep.Summary)
		}

		humanOut, humanErr, humanCode := runAdoptionSubprocess(t, binPath, repoRoot, env,
			"eval", "adoption", "--live", "--harness=codex", "--cases=evals/adoption/cases.json", "--dry-run", "--no-color")
		if humanCode != 0 {
			t.Fatalf("dry-run human exit=%d, want 0\nstderr=%s", humanCode, humanErr)
		}
		if !strings.Contains(humanOut, "Evidence: dry_run") || !strings.Contains(strings.ToLower(humanOut), "unobserved") {
			t.Fatalf("dry-run human output must state dry_run and unobserved:\n%s", humanOut)
		}
	})

	t.Run("empty_trace_cannot_count_as_successful_discovery", func(t *testing.T) {
		cases, err := adoption.LoadAdoptionCases(filepath.Join(repoRoot, "evals", "adoption", "cases.json"))
		if err != nil {
			t.Fatal(err)
		}
		emptyRep, err := adoption.RunLiveEval(context.Background(), cases, adoption.LiveEvalOptions{
			Harness: "fake-empty",
			Driver: func(_ context.Context, _ adoption.AdoptionCase) ([]adoption.LiveTurnEvent, error) {
				return nil, nil
			},
		})
		if err != nil {
			t.Fatalf("RunLiveEval empty trace: %v", err)
		}
		if emptyRep.EvidenceKind != adoption.EvidenceKindLiveObservation {
			t.Fatalf("empty live trace evidence_kind = %q, want %q", emptyRep.EvidenceKind, adoption.EvidenceKindLiveObservation)
		}
		if emptyRep.Verdict != "unknown" || emptyRep.Summary.Pass != 0 || emptyRep.Summary.Unknown != len(cases) {
			t.Fatalf("empty trace must never count as pass: verdict=%q summary=%+v", emptyRep.Verdict, emptyRep.Summary)
		}

		// Also verify subprocess --live against an empty isolated store.
		emptyDB := filepath.Join(t.TempDir(), "empty-adoption.db")
		st, err := store.Open(emptyDB)
		if err != nil {
			t.Fatal(err)
		}
		_ = st.Close()
		stdout, stderr, code := runAdoptionSubprocess(t, binPath, repoRoot, env,
			"eval", "adoption", "--live", "--harness=codex", "--cases=evals/adoption/cases.json", "--db="+emptyDB, "--json")
		if code != 0 {
			t.Fatalf("live empty-store subprocess exit=%d, want 0\nstderr=%s", code, stderr)
		}
		var subRep adoption.EvalReport
		if err := json.Unmarshal([]byte(stdout), &subRep); err != nil {
			t.Fatalf("unmarshal live empty-store report: %v\nraw=%s", err, stdout)
		}
		if subRep.EvidenceKind != adoption.EvidenceKindLiveObservation || subRep.Verdict != "unknown" || subRep.Summary.Pass != 0 {
			t.Fatalf("empty store live eval must stay unknown with 0 passes: evidence_kind=%q verdict=%q summary=%+v",
				subRep.EvidenceKind, subRep.Verdict, subRep.Summary)
		}
	})
}
