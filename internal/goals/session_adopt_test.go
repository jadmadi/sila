package goals

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveSessionActiveGoal(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("# Agents\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := AdoptSessionGoal(AdoptGoalParams{
		RootDir:      root,
		Title:        "Fix Webhook Signature",
		FilesToTouch: []string{"AGENTS.md"},
		Agent:        "codex",
		SessionID:    "sess-webhook-1",
	}); err != nil {
		t.Fatalf("AdoptSessionGoal failed: %v", err)
	}

	if got := ResolveSessionActiveGoal(root, "sess-webhook-1"); got != "fix-webhook-signature" {
		t.Fatalf("ResolveSessionActiveGoal = %q, want fix-webhook-signature", got)
	}
	if got := ResolveSessionActiveGoal(root, "sess-other"); got != "" {
		t.Fatalf("ResolveSessionActiveGoal(sess-other) = %q, want empty", got)
	}
	if got := ResolveSessionActiveGoal(root, ""); got != "" {
		t.Fatalf("ResolveSessionActiveGoal(empty) = %q, want empty", got)
	}
}

func TestAdoptSessionGoalRequiresEvidenceBeforeCertify(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("# Agents\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	adopted, err := AdoptSessionGoal(AdoptGoalParams{
		RootDir:      root,
		Title:        "Harden Session Timeout",
		FilesToTouch: []string{"AGENTS.md"},
		Agent:        "codex",
		SessionID:    "sess-timeout-42",
	})
	if err != nil {
		t.Fatalf("AdoptSessionGoal failed: %v", err)
	}
	if adopted.Claim == nil || adopted.Claim.SessionID != "sess-timeout-42" {
		t.Fatalf("expected claim bound to session, got %+v", adopted.Claim)
	}

	prev := markdownEvidenceVerifier
	t.Cleanup(func() { SetMarkdownEvidenceVerifier(prev) })
	SetMarkdownEvidenceVerifier(func(rootDir, slug, evidencePath string, data []byte) error {
		if !strings.Contains(string(data), "Verdict: PASS") {
			return errors.New("EVIDENCE_VERDICT_REQUIRED: missing verdict declaration in markdown evidence")
		}
		return nil
	})

	missingEv := filepath.Join(adopted.GoalDir, "evidence.md")
	if _, err := CertifyGoalWithOptions(root, adopted.Slug, missingEv, "auditor", "", CertifyOptions{NoMemory: true, Reason: "session adopt test"}); err == nil {
		t.Fatal("expected CertifyGoal without evidence.md to fail")
	}

	evContent := "# Evidence\n\nRan tests.\n\nVerdict: PASS\n"
	if err := os.WriteFile(missingEv, []byte(evContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := CertifyGoalWithOptions(root, adopted.Slug, missingEv, "auditor", "verified", CertifyOptions{NoMemory: true, Reason: "session adopt test"}); err != nil {
		t.Fatalf("CertifyGoalWithOptions with PASS evidence failed: %v", err)
	}
}
