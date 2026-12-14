package loaders

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func newT3Fixture(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "statev2.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`
		CREATE TABLE projection_projects(
			project_id TEXT PRIMARY KEY,
			workspace_root TEXT NOT NULL,
			deleted_at TEXT
		);
		CREATE TABLE orchestration_v2_projection_threads(
			thread_id TEXT PRIMARY KEY,
			project_id TEXT NOT NULL,
			title TEXT,
			payload_json TEXT,
			created_at TEXT,
			updated_at TEXT,
			archived_at TEXT,
			deleted_at TEXT
		);
		CREATE TABLE orchestration_v2_projection_messages(
			message_id TEXT PRIMARY KEY,
			thread_id TEXT NOT NULL,
			role TEXT NOT NULL,
			streaming INTEGER NOT NULL,
			created_at TEXT,
			updated_at TEXT,
			payload_json TEXT
		);
		CREATE TABLE orchestration_v2_projection_provider_sessions(
			provider_session_id TEXT PRIMARY KEY,
			thread_id TEXT,
			updated_at TEXT,
			payload_json TEXT
		);
		INSERT INTO projection_projects VALUES
			('p-main', '/repo/main', NULL),
			('p-deleted', '/repo/deleted', '2026-12-02T09:00:00.000Z');
		INSERT INTO orchestration_v2_projection_threads VALUES
			('t-main', 'p-main', 'Main', '{"worktreePath":"/repo/worktree","lineage":{"relationshipToParent":null}}', '2026-12-02T10:00:00.000Z', '2026-12-02T10:00:05.000Z', NULL, NULL),
			('t-cwd', 'p-main', 'CWD', '{"lineage":{"relationshipToParent":null}}', '2026-12-02T10:00:00.000Z', '2026-12-02T10:00:05.000Z', NULL, NULL),
			('t-sub', 'p-main', 'Sub', '{"lineage":{"relationshipToParent":"subagent"}}', '2026-12-02T10:00:00.000Z', '2026-12-02T10:00:05.000Z', NULL, NULL),
			('t-del', 'p-main', 'Deleted', '{}', '2026-12-02T10:00:00.000Z', '2026-12-02T10:00:05.000Z', NULL, '2026-12-02T10:00:06.000Z'),
			('t-pdel', 'p-deleted', 'Deleted project', '{}', '2026-12-02T10:00:00.000Z', '2026-12-02T10:00:05.000Z', NULL, NULL);
		INSERT INTO orchestration_v2_projection_provider_sessions VALUES
			('s-main', 't-main', '2026-12-02T10:01:00.000Z', '{"cwd":"/repo/provider"}'),
			('s-cwd', 't-cwd', '2026-12-02T10:01:00.000Z', '{"cwd":"/repo/provider"}');
		INSERT INTO orchestration_v2_projection_messages VALUES
			('m-user', 't-main', 'user', 0, '2026-12-02T10:00:00.100Z', '2026-12-02T10:00:00.100Z', '{"text":"hello"}'),
			('m-assistant', 't-main', 'assistant', 0, '2026-12-02T10:00:05.000Z', '2026-12-02T10:00:05.000Z', '{"text":"world"}'),
			('m-streaming', 't-main', 'assistant', 1, '2026-12-02T10:00:06.000Z', '2026-12-02T10:00:06.000Z', '{"text":"partial"}'),
			('m-bad-json', 't-main', 'assistant', 0, '2026-12-02T10:00:06.500Z', '2026-12-02T10:00:06.500Z', '{bad'),
			('m-cwd', 't-cwd', 'user', 0, '2026-12-02T10:00:02.000Z', '2026-12-02T10:00:02.000Z', '{"text":"cwd user"}'),
			('m-sub', 't-sub', 'user', 0, '2026-12-02T10:00:03.000Z', '2026-12-02T10:00:03.000Z', '{"text":"subagent talk"}'),
			('m-del', 't-del', 'user', 0, '2026-12-02T10:00:04.000Z', '2026-12-02T10:00:04.000Z', '{"text":"deleted talk"}'),
			('m-pdel', 't-pdel', 'user', 0, '2026-12-02T10:00:04.000Z', '2026-12-02T10:00:04.000Z', '{"text":"deleted project talk"}');
	`)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestT3LoaderFullScan(t *testing.T) {
	path := newT3Fixture(t)
	loader := NewT3Loader(path)
	msgs, wm, err := loader.Load("", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 3 {
		t.Fatalf("got %d messages, want 3: %+v", len(msgs), msgs)
	}
	if msgs[0].SessionID != "t-main" || msgs[0].Role != "user" || msgs[0].Content != "hello" {
		t.Fatalf("unexpected first message: %+v", msgs[0])
	}
	if msgs[0].ProjectDir != "/repo/worktree" {
		t.Fatalf("worktree should win over provider cwd, got %q", msgs[0].ProjectDir)
	}
	if msgs[1].SessionID != "t-cwd" || msgs[1].ProjectDir != "/repo/provider" {
		t.Fatalf("provider cwd fallback failed: %+v", msgs[1])
	}
	if msgs[2].SessionID != "t-main" || msgs[2].Role != "assistant" || msgs[2].Content != "world" {
		t.Fatalf("unexpected final message: %+v", msgs[2])
	}
	if wm != "2026-12-02T10:00:05.000Z" {
		t.Fatalf("watermark = %q, want the last emitted row", wm)
	}
	for _, m := range msgs {
		if m.Tool != "t3" || m.SourceLocation != path {
			t.Fatalf("provenance lost: %+v", m)
		}
	}
	if m := msgs[0]; m.TS.IsZero() || m.SourceOrder == 0 {
		t.Fatalf("timestamp/order missing: %+v", m)
	}
}

func TestT3LoaderIncrementalPicksUpFinalizedStream(t *testing.T) {
	path := newT3Fixture(t)
	loader := NewT3Loader(path)
	// The first pass stops before the streaming row.
	msgs, wm, err := loader.Load("2026-12-02T10:00:04.000Z", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].Content != "world" {
		t.Fatalf("incremental pass = %+v, want only the final assistant row", msgs)
	}
	if wm != "2026-12-02T10:00:05.000Z" {
		t.Fatalf("watermark = %q", wm)
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE orchestration_v2_projection_messages
		SET streaming = 0, payload_json = '{"text":"partial done"}',
		    updated_at = '2026-12-02T10:00:07.000Z'
		WHERE message_id = 'm-streaming'`); err != nil {
		t.Fatal(err)
	}
	msgs, wm, err = loader.Load(wm, nil)
	if err != nil {
		t.Fatal(err)
	}
	var gotStream bool
	for _, m := range msgs {
		if m.Content == "partial done" {
			gotStream = true
		}
	}
	if !gotStream {
		t.Fatalf("finalized stream missing from %+v", msgs)
	}
	if wm != "2026-12-02T10:00:07.000Z" {
		t.Fatalf("watermark = %q", wm)
	}
}

func TestT3LoaderCountAndProjectScope(t *testing.T) {
	path := newT3Fixture(t)
	loader := NewT3Loader(path)
	n, err := loader.Count(nil)
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatalf("Count = %d, want 3", n)
	}
	// The loader defers project filtering to ingest.normalize, which
	// canonicalizes worktrees. A selector still returns the full curated set.
	sel := "main"
	msgs, _, err := loader.Load("", &sel)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 3 {
		t.Fatalf("scoped load = %d messages, want 3 (filtered downstream)", len(msgs))
	}
}

func TestT3LoaderRejectsUnknownSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "statev2.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE unrelated(id TEXT)`); err != nil {
		t.Fatal(err)
	}
	_, _, err = NewT3Loader(path).Load("", nil)
	if err == nil || !strings.Contains(err.Error(), "schema not recognized") {
		t.Fatalf("expected a schema error, got %v", err)
	}
}

func TestDefaultT3DBPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("T3CODE_HOME", "")
	want := filepath.Join(home, ".t3", "userdata", "statev2.sqlite")
	if got := defaultT3DBPath(home); got != want {
		t.Fatalf("default = %q, want %q", got, want)
	}
	t.Setenv("T3CODE_HOME", filepath.Join(home, "custom"))
	want = filepath.Join(home, "custom", "userdata", "statev2.sqlite")
	if got := defaultT3DBPath(home); got != want {
		t.Fatalf("T3CODE_HOME = %q, want %q", got, want)
	}
}

func TestT3SourceRegistered(t *testing.T) {
	t.Setenv("T3CODE_HOME", "")
	src, ok := AllSources()["t3"]
	if !ok || src.Name != "t3" {
		t.Fatalf("t3 source missing: %+v", src)
	}
	for _, alias := range []string{"t3", "t3-code", "t3code"} {
		if got := ResolveTool(alias); got != "t3" {
			t.Fatalf("ResolveTool(%q) = %q, want t3", alias, got)
		}
	}
}

func TestT3BuildLoaderMissingSource(t *testing.T) {
	src := &Source{Name: "t3", DBPath: filepath.Join(t.TempDir(), "missing.sqlite"), New: NewT3Loader}
	if _, err := BuildLoader(src); !IsMissingSource(err) {
		t.Fatalf("BuildLoader missing path = %v, want errMissingDB", err)
	}
}

func TestT3LoaderSnapshotTransaction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "statev2.sqlite")
	rw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer rw.Close()

	_, err = rw.Exec(`
		PRAGMA journal_mode=WAL;
		CREATE TABLE projection_projects(
			project_id TEXT PRIMARY KEY,
			workspace_root TEXT NOT NULL,
			deleted_at TEXT
		);
		CREATE TABLE orchestration_v2_projection_threads(
			thread_id TEXT PRIMARY KEY,
			project_id TEXT NOT NULL,
			title TEXT,
			payload_json TEXT,
			created_at TEXT,
			updated_at TEXT,
			archived_at TEXT,
			deleted_at TEXT
		);
		CREATE TABLE orchestration_v2_projection_messages(
			message_id TEXT PRIMARY KEY,
			thread_id TEXT NOT NULL,
			role TEXT NOT NULL,
			streaming INTEGER NOT NULL,
			created_at TEXT,
			updated_at TEXT,
			payload_json TEXT
		);
		CREATE TABLE orchestration_v2_projection_provider_sessions(
			provider_session_id TEXT PRIMARY KEY,
			thread_id TEXT,
			updated_at TEXT,
			payload_json TEXT
		);
		INSERT INTO projection_projects VALUES ('p-main', '/repo/main', NULL);
		INSERT INTO orchestration_v2_projection_threads VALUES
			('t-a', 'p-main', 'Thread A', '{}', '2026-12-02T10:00:00.000Z', '2026-12-02T10:00:01.000Z', NULL, NULL);
		INSERT INTO orchestration_v2_projection_messages VALUES
			('m-a1', 't-a', 'user', 0, '2026-12-02T10:00:01.000Z', '2026-12-02T10:00:01.000Z', '{"text":"msg A/01"}');
	`)
	if err != nil {
		t.Fatal(err)
	}

	ro, err := openReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()

	tx, err := ro.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	threads, err := t3Threads(tx)
	if err != nil {
		tx.Rollback()
		t.Fatal(err)
	}

	// Simulate a concurrent T3 write committing a new thread B (msg B/02) and
	// a later message on thread A (msg A/03) between t3Threads and message scan.
	_, err = rw.Exec(`
		INSERT INTO orchestration_v2_projection_threads VALUES
			('t-b', 'p-main', 'Thread B', '{}', '2026-12-02T10:00:02.000Z', '2026-12-02T10:00:02.000Z', NULL, NULL);
		INSERT INTO orchestration_v2_projection_messages VALUES
			('m-b2', 't-b', 'user', 0, '2026-12-02T10:00:02.000Z', '2026-12-02T10:00:02.000Z', '{"text":"msg B/02"}'),
			('m-a3', 't-a', 'assistant', 0, '2026-12-02T10:00:03.000Z', '2026-12-02T10:00:03.000Z', '{"text":"msg A/03"}');
	`)
	if err != nil {
		tx.Rollback()
		t.Fatal(err)
	}

	msgs, wm, err := loadT3Messages(tx, path, "", threads)
	tx.Rollback()
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].Content != "msg A/01" {
		t.Fatalf("snapshot read = %+v, want only msg A/01 from pre-commit snapshot", msgs)
	}
	if wm != "2026-12-02T10:00:01.000Z" {
		t.Fatalf("watermark = %q, want 2026-12-02T10:00:01.000Z (must not advance past B/02)", wm)
	}

	// Next incremental scan sees both B/02 and A/03 and advances watermark to 03.
	nextMsgs, nextWM, err := NewT3Loader(path).Load(wm, nil)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, m := range nextMsgs {
		seen[m.Content] = true
	}
	if !seen["msg B/02"] || !seen["msg A/03"] {
		t.Fatalf("incremental scan missed concurrent messages: %+v", nextMsgs)
	}
	if nextWM != "2026-12-02T10:00:03.000Z" {
		t.Fatalf("next watermark = %q, want 2026-12-02T10:00:03.000Z", nextWM)
	}
}

func TestT3LoaderMissingMessagesTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "statev2.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`
		CREATE TABLE projection_projects(project_id TEXT PRIMARY KEY, workspace_root TEXT NOT NULL, deleted_at TEXT);
		CREATE TABLE orchestration_v2_projection_threads(thread_id TEXT PRIMARY KEY, project_id TEXT NOT NULL, deleted_at TEXT);
		CREATE TABLE orchestration_v2_projection_provider_sessions(provider_session_id TEXT PRIMARY KEY, thread_id TEXT);
	`)
	if err != nil {
		t.Fatal(err)
	}
	const priorWM = "2026-12-02T10:00:01.000Z"
	msgs, wm, err := loadT3(path, nil, priorWM)
	if err == nil || !strings.Contains(err.Error(), "schema not recognized") {
		t.Fatalf("expected schema error for missing messages table, got %v", err)
	}
	if len(msgs) != 0 {
		t.Fatalf("expected no messages on schema error, got %+v", msgs)
	}
	if wm != priorWM {
		t.Fatalf("watermark changed on error: got %q, want %q", wm, priorWM)
	}
}

func TestT3LoaderRecordsProviderSessionAndRunProvenance(t *testing.T) {
	path := filepath.Join(t.TempDir(), "statev2.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	_, err = db.Exec(`
		CREATE TABLE projection_projects(
			project_id TEXT PRIMARY KEY,
			workspace_root TEXT NOT NULL,
			deleted_at TEXT
		);
		CREATE TABLE orchestration_v2_projection_threads(
			thread_id TEXT PRIMARY KEY,
			project_id TEXT NOT NULL,
			title TEXT,
			default_provider TEXT,
			payload_json TEXT,
			created_at TEXT,
			updated_at TEXT,
			archived_at TEXT,
			deleted_at TEXT
		);
		CREATE TABLE orchestration_v2_projection_runs(
			run_id TEXT PRIMARY KEY,
			thread_id TEXT NOT NULL,
			provider TEXT NOT NULL,
			driver TEXT,
			payload_json TEXT NOT NULL
		);
		CREATE TABLE orchestration_v2_projection_messages(
			message_id TEXT PRIMARY KEY,
			thread_id TEXT NOT NULL,
			run_id TEXT,
			role TEXT NOT NULL,
			streaming INTEGER NOT NULL,
			created_at TEXT,
			updated_at TEXT,
			payload_json TEXT
		);
		CREATE TABLE orchestration_v2_projection_provider_sessions(
			provider_session_id TEXT PRIMARY KEY,
			thread_id TEXT,
			provider TEXT,
			driver TEXT,
			updated_at TEXT,
			payload_json TEXT
		);
		CREATE TABLE orchestration_v2_projection_provider_session_bindings(
			provider_session_id TEXT NOT NULL,
			thread_id TEXT NOT NULL,
			PRIMARY KEY (provider_session_id, thread_id)
		);

		INSERT INTO projection_projects VALUES ('p-main', '/repo/main', NULL);

		INSERT INTO orchestration_v2_projection_threads VALUES
			('t-opencode', 'p-main', 'OpenCode thread', 'opencode', '{}', '2026-12-03T10:00:00.000Z', '2026-12-03T10:00:05.000Z', NULL, NULL),
			('t-switch', 'p-main', 'Claude to Codex switch', 'claudeAgent', '{}', '2026-12-03T10:01:00.000Z', '2026-12-03T10:02:05.000Z', NULL, NULL),
			('t-shared-codex', 'p-main', 'Bound shared Codex session', '', '{}', '2026-12-03T10:03:00.000Z', '2026-12-03T10:03:05.000Z', NULL, NULL);

		INSERT INTO orchestration_v2_projection_provider_sessions VALUES
			('s-oc', 't-opencode', 'opencode', 'opencode', '2026-12-03T10:00:05.000Z', '{"cwd":"/repo/main","driver":"opencode"}'),
			('s-cl', 't-switch', 'claude_proxy', 'claudeAgent', '2026-12-03T10:01:05.000Z', '{"cwd":"/repo/main","driver":"claudeAgent"}'),
			('s-shared', NULL, 'codex', 'codex', '2026-12-03T10:03:05.000Z', '{"cwd":"/repo/main","provider":"codex"}');

		INSERT INTO orchestration_v2_projection_provider_session_bindings VALUES
			('s-shared', 't-shared-codex');

		INSERT INTO orchestration_v2_projection_runs VALUES
			('r-1', 't-switch', 'claude_proxy', 'claudeAgent', '{"driver":"claudeAgent"}'),
			('r-2', 't-switch', 'codex', 'codex', '{"driver":"codex"}');

		INSERT INTO orchestration_v2_projection_messages VALUES
			('m-1', 't-opencode', NULL, 'user', 0, '2026-12-03T10:00:01.000Z', '2026-12-03T10:00:01.000Z', '{"text":"opencode prompt"}'),
			('m-2', 't-switch', 'r-1', 'assistant', 0, '2026-12-03T10:01:02.000Z', '2026-12-03T10:01:02.000Z', '{"text":"claude turn"}'),
			('m-3', 't-switch', 'r-2', 'assistant', 0, '2026-12-03T10:02:02.000Z', '2026-12-03T10:02:02.000Z', '{"text":"codex handoff turn"}'),
			('m-4', 't-shared-codex', NULL, 'user', 0, '2026-12-03T10:03:02.000Z', '2026-12-03T10:03:02.000Z', '{"text":"shared codex turn"}');
	`)
	if err != nil {
		t.Fatal(err)
	}

	msgs, _, err := NewT3Loader(path).Load("", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 4 {
		t.Fatalf("got %d messages, want 4: %+v", len(msgs), msgs)
	}
	wantTools := []string{"t3/opencode", "t3/claude", "t3/codex", "t3/codex"}
	for i, want := range wantTools {
		if msgs[i].Tool != want {
			t.Fatalf("msgs[%d] (%q) Tool = %q, want %q", i, msgs[i].Content, msgs[i].Tool, want)
		}
	}
}
