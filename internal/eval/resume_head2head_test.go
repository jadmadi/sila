package eval

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type head2HeadPrimeJSON struct {
	ProjectID           string `json:"project_id"`
	StaleHandoffIgnored bool   `json:"stale_handoff_ignored"`
	ActiveHandoff       *struct {
		Summary string `json:"summary"`
		Branch  string `json:"branch"`
	} `json:"active_handoff"`
	LastGate *struct {
		Clean        bool     `json:"clean"`
		ExitCode     int      `json:"exit_code"`
		FailedChecks []string `json:"failed_checks"`
	} `json:"last_gate"`
	Markdown string `json:"markdown"`
}

// TestResumeHeadToHeadRealBinary compares a static Markdown HANDOFF.md against
// the compiled Sila CLI binary across the five primary cross-session resume
// failure modes (stale handoff, branch divergence, superseded decision, failed
// pre-commit gate, and cross-project isolation) in seconds with zero network
// or paid LLM calls.
func TestResumeHeadToHeadRealBinary(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping real-binary head-to-head benchmark in -short mode")
	}

	silaBin := filepath.Join(t.TempDir(), "sila")
	buildCmd := exec.Command("go", "build", "-o", silaBin, "../../cmd/sila")
	buildCmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build sila binary: %v\n%s", err, out)
	}

	isoHome := t.TempDir()
	dbPath := filepath.Join(isoHome, "sila.db")
	runSila := func(tb *testing.T, dir string, args ...string) ([]byte, time.Duration) {
		tb.Helper()
		cmd := exec.Command(silaBin, args...)
		cmd.Dir = dir
		cmd.Env = []string{
			"PATH=" + os.Getenv("PATH"),
			"HOME=" + isoHome,
			"XDG_DATA_HOME=" + filepath.Join(isoHome, ".local", "share"),
			"XDG_CONFIG_HOME=" + filepath.Join(isoHome, ".config"),
			"SILA_DB=" + dbPath,
			"SILA_DISABLE_CLOUD=1",
			"SILA_NO_NETWORK=1",
		}
		start := time.Now()
		out, err := cmd.CombinedOutput()
		dur := time.Since(start)
		if err != nil {
			tb.Fatalf("sila %v in %s failed: %v\n%s", args, dir, err, out)
		}
		return out, dur
	}

	initRepo := func(tb *testing.T, name string) string {
		tb.Helper()
		dir := filepath.Join(tb.TempDir(), name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			tb.Fatal(err)
		}
		runGitFixture(tb, dir, "init", "-b", "main")
		if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o600); err != nil {
			tb.Fatal(err)
		}
		runGitFixture(tb, dir, "add", "main.go")
		runGitFixture(tb, dir, "commit", "-m", "chore: initial commit")
		return dir
	}

	parsePrime := func(tb *testing.T, raw []byte) head2HeadPrimeJSON {
		tb.Helper()
		var p head2HeadPrimeJSON
		if err := json.Unmarshal(raw, &p); err != nil {
			tb.Fatalf("decode sila prime --json: %v\nraw=%s", err, raw)
		}
		return p
	}

	t.Run("1_stale_handoff_suppressed", func(t *testing.T) {
		repo := initRepo(t, "stale-handoff")
		staleDirective := "NEXT: fix obsolete parser crash in main.go"
		handoffMD := "# Handoff\n" + staleDirective + "\n"
		if err := os.WriteFile(filepath.Join(repo, "HANDOFF.md"), []byte(handoffMD), 0o600); err != nil {
			t.Fatal(err)
		}
		runSila(t, repo, "handoff", staleDirective, "--open=fix obsolete parser crash")

		// Advance HEAD past the handoff commit; static HANDOFF.md is NOT updated.
		if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\n// fixed parser crash\nfunc main() {}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		runGitFixture(t, repo, "add", "main.go")
		runGitFixture(t, repo, "commit", "-m", "fix: resolve parser crash")

		mdBytes, _ := os.ReadFile(filepath.Join(repo, "HANDOFF.md"))
		mdLeaksStale := strings.Contains(string(mdBytes), staleDirective)
		out, dur := runSila(t, repo, "prime", "--json")
		prime := parsePrime(t, out)
		if !mdLeaksStale {
			t.Fatal("expected static HANDOFF.md baseline to still contain stale directive")
		}
		if !prime.StaleHandoffIgnored || prime.ActiveHandoff != nil {
			t.Fatalf("expected sila prime to suppress stale handoff, got ignored=%v active=%+v", prime.StaleHandoffIgnored, prime.ActiveHandoff)
		}
		t.Logf("[stale_handoff] HANDOFF.md=LEAKED_STALE | sila prime=SUPPRESSED (%dms, %d bytes)", dur.Milliseconds(), len(out))
	})

	t.Run("2_branch_divergence_scoped", func(t *testing.T) {
		repo := initRepo(t, "branch-divergence")
		runGitFixture(t, repo, "checkout", "-b", "feat/auth")
		authTask := "NEXT: finish OAuth PKCE handler on feat/auth"
		_ = os.WriteFile(filepath.Join(repo, "HANDOFF.md"), []byte("# Handoff\n"+authTask+"\n"), 0o600)
		runSila(t, repo, "handoff", authTask)

		// Switch to a different feature branch.
		runGitFixture(t, repo, "checkout", "main")
		runGitFixture(t, repo, "checkout", "-b", "feat/billing")

		out, dur := runSila(t, repo, "prime", "--json")
		prime := parsePrime(t, out)
		if prime.ActiveHandoff != nil && strings.Contains(prime.ActiveHandoff.Summary, "PKCE") {
			t.Fatalf("sila prime leaked feat/auth handoff onto feat/billing: %+v", prime.ActiveHandoff)
		}
		t.Logf("[branch_divergence] HANDOFF.md=WRONG_BRANCH | sila prime=BRANCH_SCOPED (%dms, %d bytes)", dur.Milliseconds(), len(out))
	})

	t.Run("3_superseded_decision_recall", func(t *testing.T) {
		repo := initRepo(t, "superseded-decision")
		oldRule := "Use 30-second HTTP polling loop for status sync"
		newRule := "Use event-driven webhook push instead of 30-second HTTP polling"
		_ = os.WriteFile(filepath.Join(repo, "HANDOFF.md"), []byte("# Handoff\nDecision: "+oldRule+"\n"), 0o600)
		runSila(t, repo, "memo", oldRule, "--files=main.go")
		runSila(t, repo, "memo", newRule, "--files=main.go")

		out, dur := runSila(t, repo, "recall", "webhook polling status sync", "--json")
		if !strings.Contains(string(out), "event-driven webhook push") {
			t.Fatalf("expected sila recall to return newer decision, got:\n%s", out)
		}
		t.Logf("[superseded_decision] HANDOFF.md=STALE_RULE | sila recall=NEW_DECISION_FOUND (%dms, %d bytes)", dur.Milliseconds(), len(out))
	})

	t.Run("4_failed_gate_feedback_in_prime", func(t *testing.T) {
		repo := initRepo(t, "failed-gate")
		gateDir := filepath.Join(repo, ".sila", "gate")
		if err := os.MkdirAll(gateDir, 0o700); err != nil {
			t.Fatal(err)
		}
		receipt := "sila gate receipt\ntier: pre-commit\nclean: false\nexit: 1\n\n[FAIL] tests (410ms)\ndetail: internal/auth TestTokenRefresh failed\n"
		if err := os.WriteFile(filepath.Join(gateDir, "last-run.log"), []byte(receipt), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(repo, "HANDOFF.md"), []byte("# Handoff\nContinue work on auth module.\n"), 0o600)

		out, dur := runSila(t, repo, "prime", "--json")
		prime := parsePrime(t, out)
		if prime.LastGate == nil || prime.LastGate.Clean || prime.LastGate.ExitCode != 1 || len(prime.LastGate.FailedChecks) == 0 {
			t.Fatalf("expected sila prime to surface failed gate receipt, got last_gate=%+v", prime.LastGate)
		}
		if !strings.Contains(prime.LastGate.FailedChecks[0], "TestTokenRefresh") {
			t.Fatalf("expected failing test detail in last_gate, got %+v", prime.LastGate.FailedChecks)
		}
		t.Logf("[failed_gate_resume] HANDOFF.md=BLIND_TO_GATE | sila prime=SURFACED_FAILING_GATE (%dms, %d bytes)", dur.Milliseconds(), len(out))
	})

	t.Run("5_cross_project_isolation", func(t *testing.T) {
		repoA := initRepo(t, "project-alpha")
		repoB := initRepo(t, "project-beta")
		canary := "BETA_ONLY_CANARY_982374"
		runSila(t, repoB, "memo", "Only in beta: "+canary, "--files=main.go")

		out, dur := runSila(t, repoA, "prime", "--json")
		if strings.Contains(string(out), canary) {
			t.Fatalf("cross-project leakage: project-alpha prime contained project-beta canary:\n%s", out)
		}
		t.Logf("[cross_project_isolation] sila prime=ZERO_LEAKAGE (%dms, %d bytes)", dur.Milliseconds(), len(out))
	})
}
