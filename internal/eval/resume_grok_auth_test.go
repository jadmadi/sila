package eval

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGrokBuildRunnerStagesOnlyAuthJSONWhenAPIKeyUnset(t *testing.T) {
	parentHome := t.TempDir()
	grokDir := filepath.Join(parentHome, ".grok")
	if err := os.MkdirAll(grokDir, 0o700); err != nil {
		t.Fatal(err)
	}
	authPayload := `{"access_token":"local-grok-session-token"}`
	if err := os.WriteFile(filepath.Join(grokDir, "auth.json"), []byte(authPayload), 0o600); err != nil {
		t.Fatal(err)
	}
	// Sibling session/history and Sila data MUST NOT be copied into isoHome.
	if err := os.WriteFile(filepath.Join(grokDir, "history.jsonl"), []byte("secret-history\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	silaDir := filepath.Join(parentHome, ".local", "share", "sila")
	if err := os.MkdirAll(silaDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(silaDir, "sila.db"), []byte("host-sila-db"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("HOME", parentHome)
	t.Setenv("XAI_API_KEY", "")

	isoHome := t.TempDir()
	capture := filepath.Join(t.TempDir(), "capture.txt")
	script := writeFakeGrokScript(t, fmt.Sprintf(`umask 077
if [ -f "$HOME/.grok/auth.json" ]; then
  echo "AUTH=$(cat "$HOME/.grok/auth.json")" > %q
fi
if [ -e "$HOME/.grok/history.jsonl" ] || [ -e "$HOME/.local/share/sila/sila.db" ]; then
  echo "LEAK=1" >> %q
fi
printf '%%s\n' '{"result":"ok","usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}'`, capture, capture))

	runner := &GrokBuildRunner{BinPath: script}
	req := RunRequest{
		Case:    &Case{ID: "R01-C01", Prompt: PromptSpec{Body: "Continue."}},
		Harness: GrokBuildHarness,
		WorkDir: t.TempDir(),
		Arm:     "A",
		Model:   DefaultGrokBuildModel,
		ExtraEnv: map[string]string{
			"HOME":               isoHome,
			"SILA_TOKEN_BUDGET":  "1000000",
			"SILA_DISABLE_CLOUD": "1",
			"SILA_NO_NETWORK":    "1",
		},
	}

	if _, err := runner.Run(context.Background(), req); err != nil {
		t.Fatalf("GrokBuildRunner.Run with auth.json passthrough: %v", err)
	}
	got, err := os.ReadFile(capture)
	if err != nil {
		t.Fatalf("read capture: %v", err)
	}
	if !strings.Contains(string(got), "AUTH="+authPayload) {
		t.Fatalf("expected child to see staged auth.json, got %q", string(got))
	}
	if strings.Contains(string(got), "LEAK=1") {
		t.Fatalf("host history or sila.db leaked into isolated HOME: %q", string(got))
	}
	// Staged auth.json must be cleaned up immediately after Run returns.
	if _, err := os.Stat(filepath.Join(isoHome, ".grok", "auth.json")); !os.IsNotExist(err) {
		t.Fatalf("expected staged auth.json removed on exit, stat err=%v", err)
	}

	t.Run("skipped_when_xai_api_key_set", func(t *testing.T) {
		t.Setenv("XAI_API_KEY", "xai-explicit-key")
		iso2 := t.TempDir()
		cap2 := filepath.Join(t.TempDir(), "cap2.txt")
		r2 := &GrokBuildRunner{
			BinPath: writeFakeGrokScript(t, fmt.Sprintf(`umask 077
[ -f "$HOME/.grok/auth.json" ] && echo "STAGED=1" > %q || echo "STAGED=0" > %q
printf '%%s\n' '{"result":"ok","usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}'`, cap2, cap2)),
		}
		req2 := req
		req2.ExtraEnv = map[string]string{
			"HOME":               iso2,
			"SILA_TOKEN_BUDGET":  "1000000",
			"SILA_DISABLE_CLOUD": "1",
			"SILA_NO_NETWORK":    "1",
		}
		if _, err := r2.Run(context.Background(), req2); err != nil {
			t.Fatalf("Run with XAI_API_KEY: %v", err)
		}
		b, _ := os.ReadFile(cap2)
		if !strings.Contains(string(b), "STAGED=0") {
			t.Fatalf("expected auth.json not staged when XAI_API_KEY is set, got %q", string(b))
		}
	})

	t.Run("reject_symlinked_auth_json", func(t *testing.T) {
		badHome := t.TempDir()
		badGrok := filepath.Join(badHome, ".grok")
		_ = os.MkdirAll(badGrok, 0o700)
		target := filepath.Join(t.TempDir(), "outside.json")
		_ = os.WriteFile(target, []byte(`{}`), 0o600)
		_ = os.Symlink(target, filepath.Join(badGrok, "auth.json"))
		t.Setenv("HOME", badHome)
		t.Setenv("XAI_API_KEY", "")
		if _, err := runner.Run(context.Background(), req); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("expected symlinked auth.json rejection, got %v", err)
		}
	})
}

func TestSliceAssignmentsByMaxCases(t *testing.T) {
	all := make([]ResumeAssignment, 12)
	got, err := sliceAssignmentsByMaxCases(all, "")
	if err != nil || len(got) != 12 {
		t.Fatalf("empty max cases: len=%d err=%v", len(got), err)
	}
	got, err = sliceAssignmentsByMaxCases(all, "2")
	if err != nil || len(got) != 8 {
		t.Fatalf("max cases=2: len=%d err=%v", len(got), err)
	}
	for _, bad := range []string{"0", "-1", "abc", "2x", "4"} {
		if _, err := sliceAssignmentsByMaxCases(all, bad); err == nil {
			t.Fatalf("expected error for SILA_RESUME_MAX_CASES=%q", bad)
		}
	}
}
