package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractEvidenceErrorCode_NoImplementationCommit(t *testing.T) {
	err := errors.New("NO_IMPLEMENTATION_COMMIT: goal \"demo\" has no attributed implementation commit")
	if got := extractEvidenceErrorCode(err); got != "NO_IMPLEMENTATION_COMMIT" {
		t.Fatalf("extractEvidenceErrorCode = %q, want NO_IMPLEMENTATION_COMMIT", got)
	}
}

func TestCertifyCLI_RequiresAttributedCommitAndSupportsAllowUncommitted(t *testing.T) {
	if os.Getenv("SILA_CERTIFY_CLI_PROBE") != "" {
		TestCertifyCLIProbe(t)
		return
	}

	tmp := t.TempDir()
	slug := "cli-commit-guard"
	goalDir := setupFixtureGoal(t, tmp, slug, "producer")

	evFile := filepath.Join(goalDir, "facts-result.json")
	if err := os.WriteFile(evFile, []byte(`{"facts":[{"id":"f1","passed":true,"verified":true}]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = tmp
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
		return strings.TrimSpace(string(out))
	}

	runGit("init", "-q")
	runGit("config", "user.email", "tester@example.com")
	runGit("config", "user.name", "Tester")
	runGit("add", ".")
	runGit("commit", "-qm", "docs(goals): register "+slug+" (goals/"+slug+"/goal.md)")

	// 1. Default certify fails closed with NO_IMPLEMENTATION_COMMIT in --json mode and writes no receipts.
	args := []string{"goals", "--project=" + tmp, "certify", slug, "--evidence=" + evFile, "--agent=auditor", "--json"}
	stdout, stderr, code := runCertifyCLI(t, tmp, args)
	if code != 1 {
		t.Fatalf("expected exit 1, got %d, stdout=%s, stderr=%s", code, stdout, stderr)
	}
	var resp map[string]any
	if err := json.Unmarshal(stdout, &resp); err != nil {
		t.Fatalf("invalid JSON output: %v, stdout=%s, stderr=%s", err, stdout, stderr)
	}
	if resp["code"] != "NO_IMPLEMENTATION_COMMIT" {
		t.Fatalf("resp[code] = %v, want NO_IMPLEMENTATION_COMMIT (stdout=%s)", resp["code"], stdout)
	}
	if resp["accepted"] != false {
		t.Fatalf("resp[accepted] = %v, want false", resp["accepted"])
	}
	if _, err := os.Stat(filepath.Join(goalDir, "certification.json")); !os.IsNotExist(err) {
		t.Fatalf("certification.json must not exist after rejection")
	}
	if _, err := os.Stat(filepath.Join(goalDir, "verification.json")); !os.IsNotExist(err) {
		t.Fatalf("verification.json must not exist after rejection")
	}

	// 2. Opt-in --allow-uncommitted succeeds and records commit_sha="pending".
	optArgs := []string{"goals", "--project=" + tmp, "certify", slug, "--evidence=" + evFile, "--allow-uncommitted", "--agent=auditor", "--json"}
	stdout, stderr, code = runCertifyCLI(t, tmp, optArgs)
	if code != 0 {
		t.Fatalf("expected exit 0 with --allow-uncommitted, got %d, stdout=%s, stderr=%s", code, stdout, stderr)
	}
	var optResp struct {
		Accepted      bool `json:"accepted"`
		Certification struct {
			CommitSHA string `json:"commit_sha"`
		} `json:"certification"`
	}
	if err := json.Unmarshal(stdout, &optResp); err != nil {
		t.Fatalf("invalid JSON output: %v, stdout=%s", err, stdout)
	}
	if !optResp.Accepted || optResp.Certification.CommitSHA != "pending" {
		t.Fatalf("unexpected opt-in response: %+v (stdout=%s)", optResp, stdout)
	}

	// 3. After an attributed feat: commit (even followed by an unrelated commit), certify stamps the attributed commit SHA.
	if err := os.WriteFile(filepath.Join(tmp, "pkg", "demo.go"), []byte("package demo\nfunc Run() int { return 2 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "pkg/demo.go")
	runGit("commit", "-qm", "feat: implement "+slug+" (goals/"+slug+"/goal.md)")
	attributedSHA := runGit("rev-parse", "HEAD")

	if err := os.WriteFile(filepath.Join(tmp, "README.md"), []byte("# unrelated\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "-qm", "chore: unrelated note")

	stdout, stderr, code = runCertifyCLI(t, tmp, args)
	if code != 0 {
		t.Fatalf("expected exit 0 after attributed commit, got %d, stdout=%s, stderr=%s", code, stdout, stderr)
	}
	var posResp struct {
		Accepted      bool `json:"accepted"`
		Certification struct {
			CommitSHA string `json:"commit_sha"`
		} `json:"certification"`
	}
	if err := json.Unmarshal(stdout, &posResp); err != nil {
		t.Fatalf("invalid JSON output: %v, stdout=%s", err, stdout)
	}
	if !posResp.Accepted || posResp.Certification.CommitSHA != attributedSHA {
		t.Fatalf("CommitSHA = %q, want attributed SHA %q (stdout=%s)", posResp.Certification.CommitSHA, attributedSHA, stdout)
	}
}
