package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jadmadi/sila/internal/store"
)

func TestUILoadHandoffsSeparatesProjectAndGlobal(t *testing.T) {
	srv, st, _ := revisionServer(t)
	srv.SetUIApps(true)

	repoA := t.TempDir()
	repoB := t.TempDir()
	if _, err := st.EnsureProjectWithID(repoA, "proj-alpha"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.EnsureProjectWithID(repoB, "proj-beta"); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertHandoff(store.Handoff{
		ID:        "hoff_alpha_1",
		ProjectID: "proj-alpha",
		Summary:   "Alpha task in progress",
		Agent:     "antigravity",
		Status:    "open",
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertHandoff(store.Handoff{
		ID:        "hoff_beta_1",
		ProjectID: "proj-beta",
		Summary:   "Beta task in progress",
		Agent:     "claude",
		Status:    "open",
	}); err != nil {
		t.Fatal(err)
	}

	resp := runResourceRequests(t, srv, []string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"ui_load_handoffs","arguments":{"project_dir":"` + repoA + `"}}}`,
	})
	sc := resp[0]["result"].(map[string]any)["structuredContent"].(map[string]any)
	if sc["project_id"] != "proj-alpha" {
		t.Fatalf("project_id = %v, want proj-alpha", sc["project_id"])
	}
	if int(sc["project_total"].(float64)) != 1 {
		t.Fatalf("project_total = %v, want 1", sc["project_total"])
	}
	if int(sc["global_total"].(float64)) != 2 {
		t.Fatalf("global_total = %v, want 2", sc["global_total"])
	}
}

func TestUICloudConfigAdapterSaveTestAndSecretRedaction(t *testing.T) {
	srv, _, _ := revisionServer(t)
	srv.SetUIApps(true)
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	srv.uiConfigPath = cfgPath

	mockEdge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer super-secret-edge-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/api/inbound/drain" {
			_ = json.NewEncoder(w).Encode(map[string]any{"count": 3})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":  "ok",
			"service": "sila-edge-bridge",
		})
	}))
	defer mockEdge.Close()

	// Negative case: reject insecure non-loopback http:// endpoint.
	badResp := runResourceRequests(t, srv, []string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"ui_cloud_config","arguments":{"action":"save","endpoint":"http://remote.example.com"}}}`,
	})
	if badResp[0]["result"].(map[string]any)["isError"] != true {
		t.Fatalf("expected insecure remote http endpoint to be rejected, got %v", badResp[0])
	}

	// Save valid Cloudflare D1 + Edge settings with write-only secret token.
	saveResp := runResourceRequests(t, srv, []string{
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"ui_cloud_config","arguments":{"action":"save","provider_id":"cloudflare-d1","enabled":true,"endpoint":"` + mockEdge.URL + `","account_id":"acct-123","database_id":"db-456","scopes":["facts","handoffs"],"scopes_set":true,"cloud_token":"super-secret-edge-token"}}}`,
	})
	rawJSON, _ := json.Marshal(saveResp[0])
	if strings.Contains(string(rawJSON), "super-secret-edge-token") {
		t.Fatal("save response leaked raw cloud_token")
	}

	// Verify file exists and is readable, and GET never echoes secrets.
	if _, err := os.Stat(cfgPath); err != nil {
		t.Fatalf("config file not created: %v", err)
	}
	getResp := runResourceRequests(t, srv, []string{
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"ui_cloud_config","arguments":{"action":"get"}}}`,
	})
	getRaw, _ := json.Marshal(getResp[0])
	if strings.Contains(string(getRaw), "super-secret-edge-token") {
		t.Fatal("get response leaked raw cloud_token")
	}
	cfgMap := getResp[0]["result"].(map[string]any)["structuredContent"].(map[string]any)["config"].(map[string]any)
	if cfgMap["has_cloud_token"] != true || cfgMap["account_id"] != "acct-123" || cfgMap["database_id"] != "db-456" {
		t.Fatalf("unexpected cloud config state: %v", cfgMap)
	}

	// Test live connection against mock loopback worker.
	testResp := runResourceRequests(t, srv, []string{
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"ui_cloud_config","arguments":{"action":"test"}}}`,
	})
	testObj := testResp[0]["result"].(map[string]any)["structuredContent"].(map[string]any)["test"].(map[string]any)
	if testObj["ok"] != true || int(testObj["pending_count"].(float64)) != 3 {
		t.Fatalf("unexpected cloud test result: %v", testObj)
	}
}

func TestValidateCloudEndpointURLSecurityHardening(t *testing.T) {
	bad := []string{
		"http://remote.example.com",
		"https://user:secret@worker.example.com",
		"https://user@worker.example.com",
		"https://worker.example.com?token=abc",
		"https://worker.example.com#frag",
		"https://worker.example.com/\r\nX-Inject: 1",
		"https://worker.example.com/\tpath",
		"javascript:alert(1)",
	}
	for _, raw := range bad {
		if got, err := validateCloudEndpointURL(raw); err == nil {
			t.Errorf("validateCloudEndpointURL(%q) = %q, want error", raw, got)
		}
	}
	good := map[string]string{
		"":                       "",
		"https://edge.sila.dev/": "https://edge.sila.dev",
		"http://127.0.0.1:8787/": "http://127.0.0.1:8787",
		"http://localhost:8787":  "http://localhost:8787",
		"http://[::1]:8787/":     "http://[::1]:8787",
	}
	for in, want := range good {
		got, err := validateCloudEndpointURL(in)
		if err != nil || got != want {
			t.Errorf("validateCloudEndpointURL(%q) = (%q, %v), want (%q, nil)", in, got, err, want)
		}
	}
}

func FuzzValidateCloudEndpointURL(f *testing.F) {
	f.Add("https://worker.example.com")
	f.Add("https://user:pass@worker.example.com")
	f.Add("http://127.0.0.1:8787")
	f.Add("https://worker.example.com/\t/evil")
	f.Add("https://worker.example.com?a=1")
	f.Fuzz(func(t *testing.T, raw string) {
		got, err := validateCloudEndpointURL(raw)
		if err != nil || got == "" {
			return
		}
		if strings.ContainsAny(got, "\r\n\t\x00?#@") {
			t.Fatalf("accepted unsafe chars in %q -> %q", raw, got)
		}
	})
}
