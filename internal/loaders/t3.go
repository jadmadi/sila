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
	subagent   bool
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

// t3Threads loads thread attribution once. Subagent threads are marked so the
// message scan can skip them, matching T3's own message-search index.
func t3Threads(q t3Querier) (map[string]t3ThreadMeta, error) {
	rows, err := q.Query(`
		SELECT t.thread_id,
		       p.workspace_root,
		       COALESCE(CASE WHEN json_valid(t.payload_json)
		                     THEN json_extract(t.payload_json, '$.worktreePath') END, ''),
		       COALESCE((SELECT CASE WHEN json_valid(s.payload_json)
		                             THEN json_extract(s.payload_json, '$.cwd') END
		                 FROM orchestration_v2_projection_provider_sessions s
		                 WHERE s.thread_id = t.thread_id
		                   AND COALESCE(CASE WHEN json_valid(s.payload_json)
		                                     THEN json_extract(s.payload_json, '$.cwd') END, '') <> ''
		                 ORDER BY s.updated_at DESC LIMIT 1), ''),
		       COALESCE(CASE WHEN json_valid(t.payload_json)
		                     THEN json_extract(t.payload_json, '$.lineage.relationshipToParent') END, '')
		FROM orchestration_v2_projection_threads t
		JOIN projection_projects p ON p.project_id = t.project_id
		WHERE t.deleted_at IS NULL AND p.deleted_at IS NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]t3ThreadMeta{}
	for rows.Next() {
		var threadID, workspaceRoot, worktree, cwd, relationship string
		if err := rows.Scan(&threadID, &workspaceRoot, &worktree, &cwd, &relationship); err != nil {
			return nil, err
		}
		out[threadID] = t3ThreadMeta{
			projectDir: firstNonEmptyString(worktree, cwd, workspaceRoot),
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
	rows, err := q.Query(`
		SELECT m.thread_id, m.message_id, m.role, m.created_at, m.updated_at,
		       COALESCE(CASE WHEN json_valid(m.payload_json)
		                     THEN json_extract(m.payload_json, '$.text') END, '')
		FROM orchestration_v2_projection_messages m
		WHERE m.role IN ('user', 'assistant')
		  AND m.streaming = 0
		  AND m.updated_at >= ?
		ORDER BY m.updated_at, m.message_id`, watermark)
	if err != nil {
		return nil, watermark, err
	}
	defer rows.Close()

	var msgs []Message
	newWM := watermark
	for rows.Next() {
		var threadID, messageID, role, createdAt, updatedAt, text string
		if err := rows.Scan(&threadID, &messageID, &role, &createdAt, &updatedAt, &text); err != nil {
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
		msgs = append(msgs, Message{
			Tool:           "t3",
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
