package dream

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadLatestGateSignal(t *testing.T) {
	t.Run("absent_returns_nil", func(t *testing.T) {
		if sig := ReadLatestGateSignal(t.TempDir()); sig != nil {
			t.Fatalf("expected nil when receipt absent, got %+v", sig)
		}
	})

	t.Run("clean_receipt_returns_nil_for_zero_noise", func(t *testing.T) {
		root := t.TempDir()
		dir := filepath.Join(root, ".sila", "gate")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		body := "sila gate receipt\ntier: pre-commit\nclean: true\nexit: 0\n\n[PASS] tests (120ms)\n"
		if err := os.WriteFile(filepath.Join(dir, "last-run.log"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if sig := ReadLatestGateSignal(root); sig != nil {
			t.Fatalf("expected nil for clean receipt, got %+v", sig)
		}
	})

	t.Run("failing_receipt_surfaces_in_prime_brief", func(t *testing.T) {
		root := t.TempDir()
		dir := filepath.Join(root, ".sila", "gate")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		body := strings.Join([]string{
			"sila gate receipt",
			"tier: pre-commit",
			"clean: false",
			"exit: 1",
			"",
			"[PASS] gofmt (12ms)",
			"",
			"[FAIL] tests (410ms)",
			"detail: internal/auth TestTokenRefresh failed",
			"",
			"[FAIL] vet (35ms)",
			"detail: unreachable code in cmd/sila/main.go",
			"",
		}, "\n")
		if err := os.WriteFile(filepath.Join(dir, "last-run.log"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		sig := ReadLatestGateSignal(root)
		if sig == nil || sig.Clean || sig.ExitCode != 1 || sig.Tier != "pre-commit" {
			t.Fatalf("unexpected failing gate signal: %+v", sig)
		}
		if len(sig.FailedChecks) != 2 || !strings.Contains(sig.FailedChecks[0], "tests: internal/auth TestTokenRefresh failed") {
			t.Fatalf("unexpected failed checks: %+v", sig.FailedChecks)
		}
		rendered := FormatPrimeMarkdown(&PrimeSummary{
			Initialized: true,
			ProjectID:   "demo",
			LastGate:    sig,
		})
		if !strings.Contains(rendered, "**Last Gate Failed**") || !strings.Contains(rendered, "tests: internal/auth TestTokenRefresh failed") {
			t.Fatalf("expected failing gate in FormatPrimeMarkdown output:\n%s", rendered)
		}
	})

	t.Run("symlinked_receipt_rejected", func(t *testing.T) {
		root := t.TempDir()
		dir := filepath.Join(root, ".sila", "gate")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(t.TempDir(), "fake.log")
		_ = os.WriteFile(outside, []byte("sila gate receipt\ntier: pre-commit\nclean: false\nexit: 1\n\n[FAIL] tests (1ms)\n"), 0o600)
		_ = os.Symlink(outside, filepath.Join(dir, "last-run.log"))
		if sig := ReadLatestGateSignal(root); sig != nil {
			t.Fatalf("expected symlinked last-run.log to be ignored, got %+v", sig)
		}
	})
}
