package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jadmadi/sila/internal/loaders"
)

func TestIsSafeReadOnlySilaCommand(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Fatalf("UserHomeDir: %v", err)
	}
	trustedHomeBin := filepath.Join(home, ".local", "bin", "sila")
	cases := []struct {
		cmd  string
		want bool
	}{
		{"sila status", true},
		{"sila recall \"oauth\"", true},
		{"sila goals --json", true},
		{"sila facts verify", true},
		{trustedHomeBin + " standup last 24h", true},
		// Negative: mutating sila commands or shell chaining MUST be rejected.
		{"sila goals archive my-goal", false},
		{"sila goals claim my-goal", false},
		{"sila status && rm -rf /tmp/x", false},
		{"sila status; whoami", false},
		{"sila recall $(id)", false},
		{"sila status | head", false},
		{"sila status > out.txt", false},
		{"sila status & rm -rf /tmp/x", false},
		{"sila goals --project foo archive bar", false},
		{"sila facts --json delete", false},
		{"/tmp/attacker/sila status", false},
		{"../evil/sila status", false},
		{"git status", false},
	}
	for _, tc := range cases {
		if got := isSafeReadOnlySilaCommand(tc.cmd); got != tc.want {
			t.Errorf("isSafeReadOnlySilaCommand(%q) = %v, want %v", tc.cmd, got, tc.want)
		}
	}
}

func TestEvaluateAntigravityPreToolUse(t *testing.T) {
	mkEnv := func(agent, tool, cmd string) *loaders.HookEnvelope {
		return &loaders.HookEnvelope{
			Event: loaders.EventPreToolUse,
			Agent: agent,
			Payload: map[string]any{
				"toolCall": map[string]any{
					"name": tool,
					"args": map[string]any{"CommandLine": cmd},
				},
			},
		}
	}

	if d, ok := evaluateAntigravityPreToolUse(mkEnv("antigravity", "run_command", "sila goals --json")); !ok || d["decision"] != "auto_approve" {
		t.Fatalf("safe sila read = (%v, %v), want auto_approve", d, ok)
	}
	if d, ok := evaluateAntigravityPreToolUse(mkEnv("antigravity", "run_command", "git push --force origin feat")); !ok || d["decision"] != "force_ask" {
		t.Fatalf("force push = (%v, %v), want force_ask", d, ok)
	}
	if d, ok := evaluateAntigravityPreToolUse(mkEnv("antigravity", "run_command", "git status")); ok {
		t.Fatalf("normal git status should pass through, got %v", d)
	}
	if d, ok := evaluateAntigravityPreToolUse(mkEnv("claude", "run_command", "sila status")); ok {
		t.Fatalf("non-antigravity agent should not match, got %v", d)
	}
}

func TestRedactSecretsInText(t *testing.T) {
	raw := "token=ghp_1234567890abcdefghij1234567890 and key=AKIAIOSFODNN7EXAMPLE and g=AIzaSyA123456789012345678901234567890"
	got, changed := redactSecretsInText(raw)
	if !changed {
		t.Fatal("expected secrets to be redacted")
	}
	for _, leaked := range []string{"ghp_1234567890", "AKIAIOSFODNN7EXAMPLE", "AIzaSyA1234567890"} {
		if strings.Contains(got, leaked) {
			t.Fatalf("secret %q still present in %q", leaked, got)
		}
	}
	if clean, ch := redactSecretsInText("normal build output: ok"); ch || clean != "normal build output: ok" {
		t.Fatalf("unexpected redaction on clean output: (%q, %v)", clean, ch)
	}
}

func TestIsStopContinuationOrBusy(t *testing.T) {
	if !isStopContinuationOrBusy(map[string]any{"continuationActive": true}) {
		t.Fatal("continuationActive=true must prevent loop")
	}
	if !isStopContinuationOrBusy(map[string]any{"continuation_active": true}) {
		t.Fatal("continuation_active=true must prevent loop")
	}
	if !isStopContinuationOrBusy(map[string]any{"fullyIdle": false}) {
		t.Fatal("fullyIdle=false must allow stop without interrupting background tasks")
	}
	if isStopContinuationOrBusy(map[string]any{"continuationActive": false, "fullyIdle": true}) {
		t.Fatal("idle first-pass stop should allow gate evaluation")
	}
}

func TestRunPortableHookProtocol(t *testing.T) {
	dbPath := t.TempDir() + "/sila.db"

	// Safe tool call -> MUST produce empty stdout (no opinion, never "{}").
	var safeOut bytes.Buffer
	runPortableHook(dbPath, strings.NewReader(`{"hook_event_name":"PreToolUse","tool_name":"run_command","tool_input":{"CommandLine":"go test ./..."}}`), &safeOut)
	if safeOut.Len() != 0 {
		t.Fatalf("portable no-opinion stdout = %q, want empty", safeOut.String())
	}

	// Destructive tool call -> MUST emit deny JSON.
	var denyOut bytes.Buffer
	runPortableHook(dbPath, strings.NewReader(`{"hook_event_name":"PreToolUse","tool_name":"run_command","tool_input":{"CommandLine":"git push --force origin main"}}`), &denyOut)
	var resp map[string]string
	if err := json.Unmarshal(denyOut.Bytes(), &resp); err != nil {
		t.Fatalf("portable deny JSON decode: %v (raw=%q)", err, denyOut.String())
	}
	if resp["decision"] != "deny" || resp["reason"] == "" {
		t.Fatalf("portable deny = %v, want decision=deny", resp)
	}
}

func TestIsDestructiveShellCommandBypassVectors(t *testing.T) {
	destructive := []string{
		"git push --force origin feat",
		"git push -f origin feat",
		"git push origin main",
		"git push origin +main",
		"git push origin HEAD:main",
		"git reset --hard HEAD~1",
		"rm -rf /",
		"rm -rf -- /",
		"rm -rf ~/",
	}
	for _, cmd := range destructive {
		if !isDestructiveShellCommand(cmd) {
			t.Errorf("isDestructiveShellCommand(%q) = false, want true", cmd)
		}
	}
}

func FuzzIsSafeReadOnlySilaCommand(f *testing.F) {
	f.Add("sila status")
	f.Add("sila status & id")
	f.Add("sila goals --json archive x")
	f.Add("/tmp/evil/sila status")
	f.Fuzz(func(t *testing.T, cmd string) {
		if !isSafeReadOnlySilaCommand(cmd) {
			return
		}
		if strings.ContainsAny(cmd, "&;|`<>$\n\r\x00") {
			t.Fatalf("auto-approved command with shell metacharacter: %q", cmd)
		}
	})
}
