package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStatusCacheRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "status-cache.json")
	payload := []byte(`{"store_exists":true,"facts":3}`)
	if err := writeStatusCache(path, payload); err != nil {
		t.Fatal(err)
	}
	got, ok := readStatusCache(path, time.Minute)
	if !ok || string(got) != string(payload) {
		t.Fatalf("cache read = %q ok=%v", got, ok)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("cache mode = %o, want 600", info.Mode().Perm())
	}

	old := statusCacheEntry{GeneratedAt: time.Now().UTC().Add(-time.Minute), Payload: payload}
	data, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := readStatusCache(path, 5*time.Second); ok {
		t.Fatal("stale cache must not be served")
	}
	if _, ok := readStatusCache(filepath.Join(dir, "missing.json"), time.Minute); ok {
		t.Fatal("missing cache must not be served")
	}
}

func TestCLIToolEventSourceTagging(t *testing.T) {
	t.Setenv("SILA_TOOL_SOURCE", "")
	t.Setenv("SILA_STATUSLINE", "")
	if got := cliToolEventSource(); got != "cli" {
		t.Fatalf("default source = %q, want cli", got)
	}
	t.Setenv("SILA_STATUSLINE", "1")
	if got := cliToolEventSource(); got != "statusline" {
		t.Fatalf("statusline source = %q", got)
	}
	t.Setenv("SILA_STATUSLINE", "")
	t.Setenv("SILA_TOOL_SOURCE", "hook")
	if got := cliToolEventSource(); got != "hook" {
		t.Fatalf("explicit source = %q", got)
	}
}
