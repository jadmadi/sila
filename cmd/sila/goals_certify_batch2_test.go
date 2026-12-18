package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIGoalsCertifySelfAuditConsistencyAndReviewerOptIn(t *testing.T) {
	bin := buildSilaTestBinary(t)
	repoDir := t.TempDir()

	// Create a claimed goal owned by opencode (reproducing issue #42).
	goalDir := filepath.Join(repoDir, "goals", "async-await-trivial")
	if err := os.MkdirAll(goalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte("# Goal: Async Await Trivial\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goalDir, "facts.md"), []byte("# Facts\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goalDir, "plan.md"), []byte("# Plan\n- [x] Lower async/await\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goalDir, "claim.json"), []byte(`{"goal_slug":"async-await-trivial","claimed_by":"opencode","agent":"opencode","claimed_at":"2026-12-17T00:00:00Z"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	evPath := filepath.Join(goalDir, "evidence.md")
	if err := os.WriteFile(evPath, []byte("# Evidence\n\nVerdict: PASS\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	run := func(extraEnv []string, args ...string) (string, string, error) {
		cmd := exec.Command(bin, args...)
		cmd.Dir = repoDir
		env := make([]string, 0, len(os.Environ())+len(extraEnv))
		for _, kv := range os.Environ() {
			if strings.HasPrefix(kv, "SILA_AGENT=") || strings.HasPrefix(kv, "SILA_REVIEWER=") || strings.HasPrefix(kv, "SILA_SESSION_ID=") {
				continue
			}
			env = append(env, kv)
		}
		cmd.Env = append(env, extraEnv...)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		return stdout.String(), stderr.String(), err
	}

	// 1. `sila goals certify --help` documents --reviewer and --self-certify.
	stdout, stderr, err := run(nil, "goals", "certify", "--help")
	if err != nil {
		t.Fatalf("certify --help failed: %v\n%s%s", err, stdout, stderr)
	}
	for _, want := range []string{"sila goals certify", "--reviewer=<name>", "--self-certify", "--reason=<text>"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("`sila goals certify --help` missing %q:\n%s", want, stdout)
		}
	}

	// 2. Producer passing --agent=opencode is rejected with actionable guidance.
	_, stderr, err = run(nil, "goals", "certify", "async-await-trivial", "--evidence=goals/async-await-trivial/evidence.md", "--agent=opencode")
	if err == nil {
		t.Fatal("expected producer --agent=opencode to be rejected")
	}
	if !strings.Contains(stderr, "self-audit prohibited") || !strings.Contains(stderr, "--reviewer=<name>") || !strings.Contains(stderr, "--self-certify") {
		t.Fatalf("expected actionable self-audit error, got:\n%s", stderr)
	}

	// 3. Omitting --agent / --reviewer MUST NOT bypass the guard!
	_, stderr, err = run(nil, "goals", "certify", "async-await-trivial", "--evidence=goals/async-await-trivial/evidence.md")
	if err == nil {
		t.Fatal("expected omitted --agent/--reviewer to be rejected when goal has recorded producer")
	}
	if !strings.Contains(stderr, "self-audit prohibited") || !strings.Contains(stderr, "opencode") || !strings.Contains(stderr, "--reviewer=<name>") {
		t.Fatalf("expected self-audit error naming producer opencode and --reviewer, got:\n%s", stderr)
	}
	if _, statErr := os.Stat(filepath.Join(goalDir, "certification.json")); !os.IsNotExist(statErr) {
		t.Fatal("rejected omitted-agent certify must not write certification.json")
	}

	// 4. --self-certify without --reason is rejected.
	_, stderr, err = run(nil, "goals", "certify", "async-await-trivial", "--evidence=goals/async-await-trivial/evidence.md", "--self-certify")
	if err == nil || !strings.Contains(stderr, "--reason") {
		t.Fatalf("expected --self-certify without --reason to fail, err=%v stderr=%s", err, stderr)
	}

	// 5. Explicit --self-certify --reason=... succeeds and records real producer identity + self_certified: true.
	stdout, stderr, err = run(nil, "goals", "certify", "async-await-trivial", "--evidence=goals/async-await-trivial/evidence.md", "--self-certify", "--reason=solo local maintainer review", "--json")
	if err != nil {
		t.Fatalf("explicit --self-certify failed: %v\nstdout:\n%s\nstderr:\n%s", err, stdout, stderr)
	}
	var selfPayload struct {
		Accepted          bool   `json:"accepted"`
		CertifiedBy       string `json:"certified_by"`
		SelfCertified     bool   `json:"self_certified"`
		SelfCertifyReason string `json:"self_certify_reason"`
	}
	if err := json.Unmarshal([]byte(stdout), &selfPayload); err != nil {
		t.Fatalf("unmarshal self-certify JSON: %v\nraw:\n%s", err, stdout)
	}
	if !selfPayload.Accepted || selfPayload.CertifiedBy != "opencode" || !selfPayload.SelfCertified || selfPayload.SelfCertifyReason != "solo local maintainer review" {
		t.Fatalf("unexpected self-certify payload: %+v", selfPayload)
	}

	// 6. Independent --reviewer=codex-reviewer succeeds and records reviewer identity without self_certified.
	stdout, stderr, err = run(nil, "goals", "certify", "async-await-trivial", "--evidence=goals/async-await-trivial/evidence.md", "--reviewer=codex-reviewer", "--json")
	if err != nil {
		t.Fatalf("independent --reviewer failed: %v\nstdout:\n%s\nstderr:\n%s", err, stdout, stderr)
	}
	var revPayload struct {
		Accepted      bool   `json:"accepted"`
		CertifiedBy   string `json:"certified_by"`
		SelfCertified bool   `json:"self_certified"`
	}
	if err := json.Unmarshal([]byte(stdout), &revPayload); err != nil {
		t.Fatalf("unmarshal reviewer JSON: %v\nraw:\n%s", err, stdout)
	}
	if !revPayload.Accepted || revPayload.CertifiedBy != "codex-reviewer" || revPayload.SelfCertified {
		t.Fatalf("unexpected independent reviewer payload: %+v", revPayload)
	}
}
