package mcp

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jadmadi/sila/internal/store"
)

func findTool(tools []Tool, name string) *Tool {
	for i := range tools {
		if tools[i].Name == name {
			return &tools[i]
		}
	}
	return nil
}

func TestCuratedProfilesHideDeprecatedAliases(t *testing.T) {
	defs := ToolDefinitions()
	for _, profile := range []string{ProfileContinuity, ProfileGraph} {
		tools := FilterToolsByProfile(defs, profile)
		for name, aliases := range curatedHiddenAliases {
			tool := findTool(tools, name)
			if tool == nil {
				continue
			}
			for _, alias := range aliases {
				if _, ok := tool.InputSchema.Properties[alias]; ok {
					t.Errorf("%s profile advertises %s.%s", profile, name, alias)
				}
			}
			if files, ok := tool.InputSchema.Properties["files"]; ok && strings.Contains(files.Description, "(alias:") {
				t.Errorf("%s profile keeps alias text in %s.files: %q", profile, name, files.Description)
			}
		}
	}

	full := FilterToolsByProfile(defs, ProfileFull)
	for name, aliases := range curatedHiddenAliases {
		tool := findTool(full, name)
		if tool == nil {
			t.Fatalf("full profile lost %s", name)
		}
		for _, alias := range aliases {
			if _, ok := tool.InputSchema.Properties[alias]; !ok {
				t.Errorf("full profile lost backwards-compatible alias %s.%s", name, alias)
			}
		}
	}

	// Repeated curated calls must not mutate the shared definition table.
	_ = FilterToolsByProfile(defs, ProfileContinuity)
	for name, aliases := range curatedHiddenAliases {
		tool := findTool(ToolDefinitions(), name)
		for _, alias := range aliases {
			if _, ok := tool.InputSchema.Properties[alias]; !ok {
				t.Errorf("definition table mutated: %s.%s disappeared", name, alias)
			}
		}
	}
}

func TestCuratedProfileSchemaShrinks(t *testing.T) {
	defs := ToolDefinitions()
	for _, order := range [][]string{ContinuityToolOrder, GraphToolOrder} {
		raw, err := filterToolsByOrder(defs, order)
		if err != nil {
			t.Fatal(err)
		}
		stripped := stripDeprecatedSchemaAliases(raw)
		rawJSON, _ := json.Marshal(map[string]any{"tools": raw})
		strippedJSON, _ := json.Marshal(map[string]any{"tools": stripped})
		if len(strippedJSON) >= len(rawJSON) {
			t.Errorf("stripped schema = %d bytes, raw = %d", len(strippedJSON), len(rawJSON))
		}
	}
}

func TestCuratedProfileLegacyAliasHandlers(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "aliases.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	proj, err := st.EnsureProject(tmp)
	if err != nil {
		t.Fatal(err)
	}

	calls := []string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_goals","arguments":{"pending_only":true,"project":"` + proj.ID + `"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_project_facts","arguments":{"verified_only":true,"project":"` + proj.ID + `"}}}`,
	}
	var out bytes.Buffer
	srv := NewServer(st, strings.NewReader(strings.Join(calls, "\n")+"\n"), &out)
	srv.SetProfile(ProfileGraph)
	if err := srv.Run(); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var resp JSONRPCResponse
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Error != nil {
			t.Fatalf("legacy alias call failed: %+v", resp.Error)
		}
	}
}
