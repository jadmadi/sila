package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/jadmadi/sila/internal/render"
)

func TestValidateInstallTools(t *testing.T) {
	valid := []string{
		"", "all", "t3", "t3-code", "claude", "claude-code", "opencode",
		"codex,opencode", "all,t3", "command-code", "commandcode",
		"antigravity", "zcode", "muse", "devin", "codewhale", "mimocode",
	}
	for _, flag := range valid {
		if got := validateInstallTools(flag); len(got) != 0 {
			t.Fatalf("validateInstallTools(%q) = %v, want no unknowns", flag, got)
		}
	}
	invalid := map[string]string{
		"bogus":          "bogus",
		"claude,bogus":   "bogus",
		"bogus,t3":       "bogus",
		"claude,t3,nope": "nope",
	}
	for flag, want := range invalid {
		got := validateInstallTools(flag)
		if len(got) != 1 || got[0] != want {
			t.Fatalf("validateInstallTools(%q) = %v, want [%q]", flag, got, want)
		}
	}
}

func TestShouldProvisionCursorMCPHonorsExplicitTools(t *testing.T) {
	cases := []struct {
		name     string
		explicit bool
		tools    string
		want     bool
	}{
		{"default", false, "", true},
		{"all", false, "all", true},
		{"t3 only", false, "t3", false},
		{"claude only", false, "claude", false},
		{"explicit cursor", true, "cursor", true},
	}
	for _, tc := range cases {
		if got := shouldProvisionCursorMCP(t.TempDir(), tc.explicit, tc.tools); got != tc.want {
			t.Fatalf("%s: shouldProvisionCursorMCP = %t, want %t", tc.name, got, tc.want)
		}
	}
	// A T3-only install must skip Cursor even when the workspace has a .cursor
	// directory. Other explicit lists keep the historical detected behaviour.
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".cursor"), 0o755); err != nil {
		t.Fatal(err)
	}
	if shouldProvisionCursorMCP(dir, false, "t3") {
		t.Fatal("t3-only install must not provision Cursor MCP")
	}
	if !shouldProvisionCursorMCP(dir, false, "claude") {
		t.Fatal("claude-only install keeps the detected Cursor behaviour")
	}
}

func TestInstallT3PreviewPlansSettings(t *testing.T) {
	repo := t.TempDir()
	t.Chdir(repo)
	t3home := t.TempDir()
	t.Setenv("T3CODE_HOME", t3home)
	if err := os.MkdirAll(filepath.Join(t3home, "userdata"), 0o755); err != nil {
		t.Fatal(err)
	}
	ui := render.New(os.Stdout, true)

	planJSON := captureStdout(t, func() {
		runInstall(ui, "preview-test", "t3", "", false, false, false, true, false, true)
	})
	var parsed struct {
		Plan []struct {
			Path string `json:"path"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(planJSON), &parsed); err != nil {
		t.Fatalf("dry-run --json did not emit a parseable plan: %v\n%s", err, planJSON)
	}
	want := filepath.Join(t3home, "userdata", "settings.json")
	for _, p := range parsed.Plan {
		if p.Path == want {
			return
		}
	}
	t.Fatalf("T3 settings path %q missing from plan: %+v", want, parsed.Plan)
}
