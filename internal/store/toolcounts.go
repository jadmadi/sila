package store

import (
	"encoding/json"
	"strings"
)

// expandSourceToolLabels returns the ordered provenance labels to store in
// messages.source_tools. A hierarchical label such as "t3/opencode" records
// both the umbrella source ("t3") and the provider ("t3/opencode") so existing
// "t3" totals and filters stay unchanged while provider grouping works.
func expandSourceToolLabels(umbrellaTool, msgTool string) []string {
	umbrella := strings.TrimSpace(umbrellaTool)
	specific := strings.TrimSpace(msgTool)
	if specific == "" {
		specific = umbrella
	}
	var out []string
	add := func(v string) {
		if v != "" && !contains(out, v) {
			out = append(out, v)
		}
	}
	if base, _, ok := strings.Cut(specific, "/"); ok && base != "" {
		add(base)
	}
	if umbrella != "" && (umbrella == specific || strings.HasPrefix(specific, umbrella+"/")) {
		add(umbrella)
	}
	add(specific)
	return out
}

// ToolMessageCounts returns stored message counts per contributing tool by
// expanding each message's source_tools JSON array (a message co-authored by
// two tools counts once for each). Mirrors BenchmarkRows' Go-side expansion.
func (s *Store) ToolMessageCounts() (map[string]int64, error) {
	return s.ToolMessageCountsForProject("")
}

// ToolMessageCountsForProject returns stored message counts per contributing
// tool (and sub-provider such as "t3/opencode"), optionally scoped to one
// project ID. An empty projectID aggregates across all projects.
func (s *Store) ToolMessageCountsForProject(projectID string) (map[string]int64, error) {
	query := `SELECT source_tools, COUNT(*) FROM messages`
	var args []any
	if strings.TrimSpace(projectID) != "" {
		query += ` WHERE project_id = ?`
		args = append(args, strings.TrimSpace(projectID))
	}
	query += ` GROUP BY source_tools`

	rows, err := s.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]int64{}
	for rows.Next() {
		var raw string
		var n int64
		if err := rows.Scan(&raw, &n); err != nil {
			return nil, err
		}
		var tools []string
		if json.Unmarshal([]byte(raw), &tools) != nil {
			continue
		}
		for _, t := range tools {
			out[t] += n
		}
	}
	return out, rows.Err()
}
