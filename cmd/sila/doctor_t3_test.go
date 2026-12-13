package main

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/jadmadi/sila/internal/store"
)

func findT3Check(t *testing.T, rep *store.DoctorReport) store.CheckResult {
	t.Helper()
	for _, c := range rep.Checks {
		if c.Name == "T3 Code" {
			return c
		}
	}
	t.Fatalf("T3 Code check missing from report: %+v", rep.Checks)
	return store.CheckResult{}
}

func writeT3Settings(t *testing.T, home string, value any) {
	t.Helper()
	dir := filepath.Join(home, "userdata")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeT3Store(t *testing.T, home string) {
	t.Helper()
	dir := filepath.Join(home, "userdata")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "statev2.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`
		CREATE TABLE projection_projects(project_id TEXT PRIMARY KEY, deleted_at TEXT);
		CREATE TABLE orchestration_v2_projection_threads(thread_id TEXT PRIMARY KEY, deleted_at TEXT);
		CREATE TABLE orchestration_v2_projection_messages(message_id TEXT PRIMARY KEY, streaming INTEGER NOT NULL DEFAULT 0);
		INSERT INTO orchestration_v2_projection_threads VALUES ('t1', NULL), ('t2', NULL);
		INSERT INTO orchestration_v2_projection_messages VALUES ('m1', 0), ('m2', 0), ('m3', 1);
	`)
	if err != nil {
		t.Fatal(err)
	}
}

func TestAppendT3DoctorCheckNotDetected(t *testing.T) {
	home := t.TempDir()
	t.Setenv("T3CODE_HOME", home)
	rep := &store.DoctorReport{}
	appendT3DoctorCheck(rep)
	check := findT3Check(t, rep)
	if check.Status != store.StatusPass {
		t.Fatalf("status = %s, want pass (%s)", check.Status, check.Message)
	}
	if check.Detail == "" {
		t.Fatal("expected the looked-for path in detail")
	}
}

func TestAppendT3DoctorCheckUnregistered(t *testing.T) {
	home := t.TempDir()
	t.Setenv("T3CODE_HOME", home)
	writeT3Settings(t, home, map[string]any{"favorites": []any{}})
	rep := &store.DoctorReport{}
	appendT3DoctorCheck(rep)
	check := findT3Check(t, rep)
	if check.Status != store.StatusWarn {
		t.Fatalf("status = %s, want warn (%s)", check.Status, check.Message)
	}
	if check.Repair == "" || !strings.Contains(check.Repair, "--tools=t3") {
		t.Fatalf("repair does not name the install target: %q", check.Repair)
	}
}

func TestAppendT3DoctorCheckRegistered(t *testing.T) {
	home := t.TempDir()
	t.Setenv("T3CODE_HOME", home)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	writeT3Settings(t, home, map[string]any{
		"mcpServers": map[string]any{
			"sila": map[string]any{"command": exe, "args": []string{"mcp", "--profile=continuity"}},
		},
	})
	writeT3Store(t, home)
	rep := &store.DoctorReport{}
	appendT3DoctorCheck(rep)
	check := findT3Check(t, rep)
	if check.Status != store.StatusPass {
		t.Fatalf("status = %s, want pass (%s / %s)", check.Status, check.Message, check.Detail)
	}
	if !strings.Contains(check.Message, "2 threads") || !strings.Contains(check.Message, "2 messages") {
		t.Fatalf("unexpected message: %s", check.Message)
	}
}

func TestAppendT3DoctorCheckLegacyEnvMCP(t *testing.T) {
	home := t.TempDir()
	t.Setenv("T3CODE_HOME", home)
	writeT3Settings(t, home, map[string]any{"favorites": []any{}})
	if err := os.WriteFile(filepath.Join(home, "userdata", "server-runtime.json"), []byte(`{"serverVersion":"0.1.13"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := &store.DoctorReport{}
	appendT3DoctorCheck(rep)
	check := findT3Check(t, rep)
	if check.Status != store.StatusWarn {
		t.Fatalf("status = %s, want warn", check.Status)
	}
	if !strings.Contains(check.Message, "0.1.13") || !strings.Contains(check.Repair, "thread loader") {
		t.Fatalf("legacy explanation missing: %s / %s", check.Message, check.Repair)
	}
}

func TestAppendT3DoctorCheckMalformedSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("T3CODE_HOME", home)
	dir := filepath.Join(home, "userdata")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := &store.DoctorReport{}
	appendT3DoctorCheck(rep)
	check := findT3Check(t, rep)
	if check.Status != store.StatusWarn {
		t.Fatalf("status = %s, want warn", check.Status)
	}
}

func TestT3StoreCountsRejectsUnknownSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "statev2.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE unrelated(id TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := t3StoreCounts(path); err == nil {
		t.Fatal("expected an error for an unknown schema")
	}
}
