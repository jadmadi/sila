package onboard

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestMCPProvisionPlanMuseOptIn(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".config", "muse"), 0o755); err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()

	for _, p := range MCPProvisionPlanWithOptions(cwd, home, MCPProvisionOptions{}) {
		if p.Agent == "muse" {
			t.Fatalf("muse must not be included by default: %+v", p)
		}
	}
	wantPath := filepath.Join(home, ".config", "muse", "settings.json")
	found := false
	for _, p := range MCPProvisionPlanWithOptions(cwd, home, MCPProvisionOptions{IncludeMuse: true}) {
		if p.Agent == "muse" {
			found = true
			if p.Path != wantPath || p.Kind != "json" {
				t.Fatalf("muse provision = %+v, want path %s", p, wantPath)
			}
		}
	}
	if !found {
		t.Fatal("muse provision missing from the opt-in plan")
	}
}

func TestRegisterMCPServerMuseAgent(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".config", "muse", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	initial := `{"theme":"light","mcpServers":{"foreign":{"command":"foreign"}}}`
	if err := os.WriteFile(path, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RegisterMCPServer(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatal(err)
	}
	servers := root["mcpServers"].(map[string]any)
	if servers["foreign"] == nil {
		t.Fatalf("foreign server lost: %#v", servers)
	}
	sila := servers["sila"].(map[string]any)
	env := sila["env"].(map[string]any)
	if env["SILA_AGENT"] != "muse" {
		t.Fatalf("SILA_AGENT = %v, want muse", env["SILA_AGENT"])
	}
	if root["theme"] != "light" {
		t.Fatalf("unrelated key lost: %#v", root)
	}
}
