package onboard

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readT3Settings(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestT3HomeAndSettingsPath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("T3CODE_HOME", dir)
	if got := T3Home(); got != dir {
		t.Fatalf("T3Home = %q, want %q", got, dir)
	}
	want := filepath.Join(dir, "userdata", "settings.json")
	if got := T3SettingsPath(); got != want {
		t.Fatalf("T3SettingsPath = %q, want %q", got, want)
	}
	if T3Detected() {
		t.Fatal("T3Detected true before userdata exists")
	}
	if err := os.MkdirAll(filepath.Join(dir, "userdata"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !T3Detected() {
		t.Fatal("T3Detected false after userdata exists")
	}
}

func TestRegisterT3MCPServerPreservesForeignAndIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "userdata", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	foreign := `{
  "favorites": [{"provider": "grok", "model": "m"}],
  "providerModelPreferences": {"opencode": {"hiddenModels": ["x"]}},
  "projectSettingsOverrides": {"project-1": {"defaultModelSelection": {"instanceId": "opencode"}}},
  "mcpServers": {"other": {"command": "other-cmd", "args": ["serve"]}}
}`
	if err := os.WriteFile(path, []byte(foreign), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RegisterT3MCPServer(path, "/opt/sila"); err != nil {
		t.Fatalf("register: %v", err)
	}
	cfg := readT3Settings(t, path)
	for _, key := range []string{"favorites", "providerModelPreferences", "projectSettingsOverrides"} {
		if _, ok := cfg[key]; !ok {
			t.Fatalf("foreign key %q was lost", key)
		}
	}
	servers := cfg["mcpServers"].(map[string]any)
	if _, ok := servers["other"]; !ok {
		t.Fatal("foreign server was lost")
	}
	entry, _ := servers["sila"].(map[string]any)
	if entry == nil {
		t.Fatal("sila entry missing")
	}
	if entry["command"] != "/opt/sila" {
		t.Fatalf("command = %v, want /opt/sila", entry["command"])
	}
	args, _ := entry["args"].([]any)
	if len(args) != 2 || args[0] != "mcp" || args[1] != "--profile=continuity" {
		t.Fatalf("args = %v, want continuity profile", args)
	}

	first, _ := os.ReadFile(path)
	if err := RegisterT3MCPServer(path, "/opt/sila"); err != nil {
		t.Fatalf("second register: %v", err)
	}
	second, _ := os.ReadFile(path)
	if string(first) != string(second) {
		t.Fatalf("second registration changed the file:\n%s\n---\n%s", first, second)
	}
}

func TestRegisterT3MCPServerKeepsExistingEntry(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	before := `{"mcpServers":{"sila":{"command":"/custom/sila","args":["mcp","--profile=graph"],"enabled":false}}}`
	if err := os.WriteFile(path, []byte(before), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RegisterT3MCPServer(path, "/opt/sila"); err != nil {
		t.Fatal(err)
	}
	cfg := readT3Settings(t, path)
	entry := cfg["mcpServers"].(map[string]any)["sila"].(map[string]any)
	if entry["command"] != "/custom/sila" {
		t.Fatalf("existing command overwritten: %v", entry["command"])
	}
	args, _ := entry["args"].([]any)
	if len(args) != 2 || args[1] != "--profile=graph" {
		t.Fatalf("existing args overwritten: %v", entry["args"])
	}
	if entry["enabled"] != false {
		t.Fatalf("existing enabled flag lost: %v", entry["enabled"])
	}
}

func TestMCPConfiguredSeesT3(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("T3CODE_HOME", filepath.Join(home, ".t3"))
	path := T3SettingsPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"mcpServers":{"sila":{"command":"sila","args":["mcp"]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if !mcpConfigured(t.TempDir()) {
		t.Fatal("mcpConfigured did not see the T3 settings entry")
	}
}

func TestRegisterT3MCPServerFailsClosed(t *testing.T) {
	t.Run("malformed json", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "settings.json")
		before := `{"mcpServers": {`
		if err := os.WriteFile(path, []byte(before), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := RegisterT3MCPServer(path, "/opt/sila"); err == nil {
			t.Fatal("expected an error for malformed JSON")
		}
		after, _ := os.ReadFile(path)
		if string(after) != before {
			t.Fatalf("malformed file changed: %q", after)
		}
	})
	t.Run("non-object mcpServers", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "settings.json")
		before := `{"mcpServers":[1,2]}`
		if err := os.WriteFile(path, []byte(before), 0o644); err != nil {
			t.Fatal(err)
		}
		err := RegisterT3MCPServer(path, "/opt/sila")
		if err == nil {
			t.Fatal("expected an error for non-object mcpServers")
		}
		if !strings.Contains(err.Error(), "non-object") {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}
