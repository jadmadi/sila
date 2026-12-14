package loaders

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

type t3Querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

// t3ThreadMeta is the per-thread attribution every message row inherits.
// T3 stores the worktree on the thread and the working directory on the
// provider session; the project workspace root is the last fallback.
type t3ThreadMeta struct {
	projectDir string
	provider   string
	subagent   bool
}

type t3SchemaCaps struct {
	sessionDriver        bool
	sessionProvider      bool
	sessionBindingsTable bool
	threadDefaultProv    bool
	messageRunID         bool
	runsTable            bool
	runDriver            bool
	runProvider          bool
	runPayload           bool
}

// NewT3Loader returns a loader over T3 Code's canonical thread store.
func NewT3Loader(path string) Loader {
	return funcLoader{
		name: "t3",
		path: path,
		fn: func(p string, project *string, wm string) ([]Message, string, error) {
			return loadT3(p, project, wm)
		},
		count: countT3,
	}
}

// ensureT3Schema fails with a named error when the store is not the projection
// schema this loader understands. A future T3 release that renames a table
// should produce a clear skip, not a silent empty ingest.
func ensureT3Schema(db *sql.DB) error {
	var tables int
	err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master
		WHERE type = 'table' AND name IN (
			'projection_projects',
			'orchestration_v2_projection_threads',
			'orchestration_v2_projection_messages',
			'orchestration_v2_projection_provider_sessions')`).Scan(&tables)
	if err != nil {
		return err
	}
	if tables < 4 {
		return fmt.Errorf("t3 code thread store schema not recognized (found %d/4 tables); update sila or T3", tables)
	}
	return nil
}

func inspectT3SchemaCaps(q t3Querier) t3SchemaCaps {
	sessionCols := t3TableColumns(q, "orchestration_v2_projection_provider_sessions")
	threadCols := t3TableColumns(q, "orchestration_v2_projection_threads")
	msgCols := t3TableColumns(q, "orchestration_v2_projection_messages")
	runCols := t3TableColumns(q, "orchestration_v2_projection_runs")
	bindingsCols := t3TableColumns(q, "orchestration_v2_projection_provider_session_bindings")

	return t3SchemaCaps{
		sessionDriver:        sessionCols["driver"],
		sessionProvider:      sessionCols["provider"],
		sessionBindingsTable: bindingsCols["provider_session_id"] && bindingsCols["thread_id"],
		threadDefaultProv:    threadCols["default_provider"],
		messageRunID:         msgCols["run_id"],
		runsTable:            runCols["run_id"],
		runDriver:            runCols["driver"],
		runProvider:          runCols["provider"],
		runPayload:           runCols["payload_json"],
	}
}

func t3TableColumns(q t3Querier, table string) map[string]bool {
	cols := map[string]bool{}
	rows, err := q.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return cols
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notNull, pk int
		var name, colType string
		var dflt sql.NullString
		if rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk) == nil {
			cols[strings.ToLower(strings.TrimSpace(name))] = true
		}
	}
	return cols
}

// normalizeT3Provider maps T3 provider driver identifiers onto stable lowercase
// harness slugs (for example "claudeAgent" -> "claude", "opencode" -> "opencode").
func normalizeT3Provider(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	switch lower {
	case "claudeagent", "claude-agent", "claude_agent", "claude-code", "claudecode":
		return "claude"
	case "t3", "t3-code", "t3code":
		return ""
	}
	var b strings.Builder
	lastDash := false
	for _, r := range lower {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_':
			b.WriteRune(r)
			lastDash = false
		case r == '-' || r == '/' || r == ' ' || r == ':':
			if b.Len() > 0 && !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

func t3ToolName(provider string) string {
	norm := normalizeT3Provider(provider)
	if norm == "" {
		return "t3"
	}
	return "t3/" + norm
}

// t3Threads loads thread attribution once. Subagent threads are marked so the
// message scan can skip them, matching T3's own message-search index.
func t3Threads(q t3Querier) (map[string]t3ThreadMeta, error) {
	caps := inspectT3SchemaCaps(q)

	sessionMatch := "s.thread_id = t.thread_id"
	if caps.sessionBindingsTable {
		sessionMatch = `(s.thread_id = t.thread_id OR EXISTS (
			SELECT 1 FROM orchestration_v2_projection_provider_session_bindings b
			WHERE b.provider_session_id = s.provider_session_id AND b.thread_id = t.thread_id
		))`
	}

	var sessionProvParts []string
	if caps.sessionDriver {
		sessionProvParts = append(sessionProvParts, "NULLIF(TRIM(s.driver), '')")
	}
	sessionProvParts = append(sessionProvParts,
		"NULLIF(TRIM(CASE WHEN json_valid(s.payload_json) THEN json_extract(s.payload_json, '$.driver') END), '')")
	if caps.sessionProvider {
		sessionProvParts = append(sessionProvParts, "NULLIF(TRIM(s.provider), '')")
	}
	sessionProvParts = append(sessionProvParts,
		"NULLIF(TRIM(CASE WHEN json_valid(s.payload_json) THEN json_extract(s.payload_json, '$.provider') END), '')",
		"NULLIF(TRIM(CASE WHEN json_valid(s.payload_json) THEN json_extract(s.payload_json, '$.providerId') END), '')",
	)
	sessionProvExpr := "COALESCE(" + strings.Join(sessionProvParts, ", ") + ", '')"

	var threadProvParts []string
	if caps.threadDefaultProv {
		threadProvParts = append(threadProvParts, "NULLIF(TRIM(t.default_provider), '')")
	}
	threadProvParts = append(threadProvParts,
		"NULLIF(TRIM(CASE WHEN json_valid(t.payload_json) THEN json_extract(t.payload_json, '$.defaultProvider') END), '')",
		"NULLIF(TRIM(CASE WHEN json_valid(t.payload_json) THEN json_extract(t.payload_json, '$.provider') END), '')",
		"NULLIF(TRIM(CASE WHEN json_valid(t.payload_json) THEN json_extract(t.payload_json, '$.modelSelection.provider') END), '')",
	)
	threadProvExpr := "COALESCE(" + strings.Join(threadProvParts, ", ") + ", '')"

	query := fmt.Sprintf(`
		SELECT t.thread_id,
		       p.workspace_root,
		       COALESCE(CASE WHEN json_valid(t.payload_json)
		                     THEN json_extract(t.payload_json, '$.worktreePath') END, ''),
		       COALESCE((SELECT CASE WHEN json_valid(s.payload_json)
		                             THEN json_extract(s.payload_json, '$.cwd') END
		                 FROM orchestration_v2_projection_provider_sessions s
		                 WHERE %s
		                   AND COALESCE(CASE WHEN json_valid(s.payload_json)
		                                     THEN json_extract(s.payload_json, '$.cwd') END, '') <> ''
		                 ORDER BY s.updated_at DESC LIMIT 1), ''),
		       COALESCE(CASE WHEN json_valid(t.payload_json)
		                     THEN json_extract(t.payload_json, '$.lineage.relationshipToParent') END, ''),
		       COALESCE((SELECT %s
		                 FROM orchestration_v2_projection_provider_sessions s
		                 WHERE %s
		                   AND %s <> ''
		                 ORDER BY s.updated_at DESC LIMIT 1), ''),
		       %s
		FROM orchestration_v2_projection_threads t
		JOIN projection_projects p ON p.project_id = t.project_id
		WHERE t.deleted_at IS NULL AND p.deleted_at IS NULL`,
		sessionMatch, sessionProvExpr, sessionMatch, sessionProvExpr, threadProvExpr)

	rows, err := q.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]t3ThreadMeta{}
	for rows.Next() {
		var threadID, workspaceRoot, worktree, cwd, relationship, sessionProvider, threadProvider string
		if err := rows.Scan(&threadID, &workspaceRoot, &worktree, &cwd, &relationship, &sessionProvider, &threadProvider); err != nil {
			return nil, err
		}
		out[threadID] = t3ThreadMeta{
			projectDir: firstNonEmptyString(worktree, cwd, workspaceRoot),
			provider:   normalizeT3Provider(firstNonEmptyString(sessionProvider, threadProvider)),
			subagent:   relationship == "subagent",
		}
	}
	return out, rows.Err()
}

// loadT3 streams the user and final assistant messages from T3's projection.
// It reads orchestration_v2_projection_messages only: T3 stores the same final
// assistant text in turn_items, so reading both would double-emit it.
//
// Curation rules:
//   - streaming rows are skipped; the watermark uses updated_at so the row is
//     picked up after it finalizes;
//   - subagent threads are skipped, matching T3's own search index;
//   - deleted projects and threads are skipped; archived threads are kept;
//   - project filtering is left to ingest.normalize, which canonicalizes Git
//     worktrees before comparing; this loader never drops a row by basename.
func loadT3(path string, _ *string, watermark string) ([]Message, string, error) {
	db, err := openReadOnly(path)
	if err != nil {
		return nil, watermark, err
	}
	defer db.Close()
	if _, err := db.Exec("PRAGMA busy_timeout=5000"); err != nil {
		return nil, watermark, err
	}
	if err := ensureT3Schema(db); err != nil {
		return nil, watermark, err
	}
	tx, err := db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, watermark, err
	}
	defer tx.Rollback()

	threads, err := t3Threads(tx)
	if err != nil {
		return nil, watermark, err
	}
	return loadT3Messages(tx, path, watermark, threads)
}

func loadT3Messages(q t3Querier, path, watermark string, threads map[string]t3ThreadMeta) ([]Message, string, error) {
	caps := inspectT3SchemaCaps(q)

	runJoin := ""
	runProvExpr := "''"
	if caps.messageRunID && caps.runsTable {
		var parts []string
		if caps.runDriver {
			parts = append(parts, "NULLIF(TRIM(r.driver), '')")
		}
		if caps.runPayload {
			parts = append(parts, "NULLIF(TRIM(CASE WHEN json_valid(r.payload_json) THEN json_extract(r.payload_json, '$.driver') END), '')")
		}
		if caps.runProvider {
			parts = append(parts, "NULLIF(TRIM(r.provider), '')")
		}
		if caps.runPayload {
			parts = append(parts, "NULLIF(TRIM(CASE WHEN json_valid(r.payload_json) THEN json_extract(r.payload_json, '$.provider') END), '')")
		}
		if len(parts) > 0 {
			runJoin = "LEFT JOIN orchestration_v2_projection_runs r ON r.run_id = m.run_id"
			runProvExpr = "COALESCE(" + strings.Join(parts, ", ") + ", '')"
		}
	}

	query := fmt.Sprintf(`
		SELECT m.thread_id, m.message_id, m.role, m.created_at, m.updated_at,
		       COALESCE(CASE WHEN json_valid(m.payload_json)
		                     THEN json_extract(m.payload_json, '$.text') END, ''),
		       %s
		FROM orchestration_v2_projection_messages m
		%s
		WHERE m.role IN ('user', 'assistant')
		  AND m.streaming = 0
		  AND m.updated_at >= ?
		ORDER BY m.updated_at, m.message_id`, runProvExpr, runJoin)

	rows, err := q.Query(query, watermark)
	if err != nil {
		return nil, watermark, err
	}
	defer rows.Close()

	var msgs []Message
	newWM := watermark
	for rows.Next() {
		var threadID, messageID, role, createdAt, updatedAt, text, runProvider string
		if err := rows.Scan(&threadID, &messageID, &role, &createdAt, &updatedAt, &text, &runProvider); err != nil {
			return nil, watermark, err
		}
		meta, ok := threads[threadID]
		if !ok || meta.subagent {
			continue
		}
		content := strings.TrimSpace(text)
		if content == "" {
			continue
		}
		ts := parseT3Time(createdAt)
		if ts.IsZero() {
			ts = parseT3Time(updatedAt)
		}
		if ts.IsZero() {
			continue
		}
		// Advance the cursor only for a row this loader would emit. A skipped
		// row (subagent, deleted project, malformed payload) must not move the
		// watermark past a later valid update that shares the same timestamp.
		if updatedAt > newWM {
			newWM = updatedAt
		}
		provider := firstNonEmptyString(normalizeT3Provider(runProvider), meta.provider)
		msgs = append(msgs, Message{
			Tool:           t3ToolName(provider),
			SessionID:      threadID,
			ProjectDir:     meta.projectDir,
			TS:             ts.UTC(),
			Role:           role,
			Content:        content,
			SourceLocation: path,
			SourceOrder:    ts.UnixMilli(),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, watermark, err
	}
	if newWM == "" {
		newWM = watermark
	}
	return msgs, newWM, nil
}

// parseT3Time accepts the RFC3339 timestamps T3 writes, including millisecond
// precision. An unparseable timestamp yields the zero time and the row is
// skipped rather than being assigned a guessed time.
func parseT3Time(value string) time.Time {
	if value == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}
	}
	return t
}

// countT3 counts the curated messages for assess, keeping Total >= New.
func countT3(path string, _ *string) (int64, error) {
	db, err := openReadOnly(path)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	if _, err := db.Exec("PRAGMA busy_timeout=5000"); err != nil {
		return 0, err
	}
	if err := ensureT3Schema(db); err != nil {
		return 0, err
	}
	var n int64
	err = db.QueryRow(`
		SELECT COUNT(*)
		FROM orchestration_v2_projection_messages m
		JOIN orchestration_v2_projection_threads t ON t.thread_id = m.thread_id
		JOIN projection_projects p ON p.project_id = t.project_id
		WHERE m.role IN ('user', 'assistant')
		  AND m.streaming = 0
		  AND COALESCE(CASE WHEN json_valid(m.payload_json)
		                    THEN json_extract(m.payload_json, '$.text') END, '') <> ''
		  AND COALESCE(CASE WHEN json_valid(t.payload_json)
		                    THEN json_extract(t.payload_json, '$.lineage.relationshipToParent') END, '') <> 'subagent'
		  AND t.deleted_at IS NULL AND p.deleted_at IS NULL`).Scan(&n)
	if err != nil {
		return 0, err
	}
	return n, nil
}
