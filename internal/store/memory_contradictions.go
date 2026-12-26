package store

import (
	"fmt"
	"strings"
)

// MemoryContradiction identifies an unresolved authored `contradicts` edge
// between two in-force (current, non-superseded) typed memories.
type MemoryContradiction struct {
	ProjectID string `json:"project_id"`
	SourceID  string `json:"source_id"`
	TargetID  string `json:"target_id"`
}

// populateContradictedByOne computes reverse `contradicted_by` IDs from active
// contradicting memories for a single loaded record.
func (s *Store) populateContradictedByOne(rec *MemoryRecord) error {
	if rec == nil || rec.ID == "" {
		return nil
	}
	byTarget, err := s.activeContradictedByMap([]string{rec.ID})
	if err != nil {
		return err
	}
	if ids := byTarget[rec.ID]; len(ids) > 0 {
		rec.ContradictedBy = ids
	}
	return nil
}

// populateContradictedBy attaches computed reverse `contradicted_by` IDs to a
// batch of loaded records in one indexed query.
func (s *Store) populateContradictedBy(records []MemoryRecord) error {
	if len(records) == 0 {
		return nil
	}
	ids := make([]string, 0, len(records))
	seen := make(map[string]bool, len(records))
	for i := range records {
		id := records[i].ID
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	byTarget, err := s.activeContradictedByMap(ids)
	if err != nil {
		return err
	}
	for i := range records {
		if sources := byTarget[records[i].ID]; len(sources) > 0 {
			records[i].ContradictedBy = append([]string(nil), sources...)
		}
	}
	return nil
}

func (s *Store) activeContradictedByMap(targetIDs []string) (map[string][]string, error) {
	result := make(map[string][]string)
	if s == nil || s.DB == nil || len(targetIDs) == 0 {
		return result, nil
	}
	placeholders := make([]string, len(targetIDs))
	args := make([]any, len(targetIDs))
	for i, id := range targetIDs {
		placeholders[i] = "?"
		args[i] = id
	}
	query := `SELECT x.target_memory_id, x.memory_id
		FROM memory_relations x
		JOIN memory_records src ON src.id = x.memory_id
		WHERE x.relation_type = 'contradicts'
		  AND x.target_memory_id IN (` + strings.Join(placeholders, ",") + `)
		  AND src.state = 'current'
		  AND NOT EXISTS(SELECT 1 FROM memory_relations sup WHERE sup.target_memory_id = src.id AND sup.relation_type = 'supersedes')
		ORDER BY x.target_memory_id ASC, x.memory_id ASC`
	rows, err := s.DB.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("load contradicted_by relations: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var targetID, sourceID string
		if err := rows.Scan(&targetID, &sourceID); err != nil {
			return nil, fmt.Errorf("scan contradicted_by relation: %w", err)
		}
		result[targetID] = append(result[targetID], sourceID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate contradicted_by relations: %w", err)
	}
	return result, nil
}

// ListActiveMemoryContradictions returns deduplicated unresolved `contradicts`
// pairs where both memories are current and non-superseded. When projectID is
// non-empty (and not "*"), results are scoped to that project.
func (s *Store) ListActiveMemoryContradictions(projectID string) ([]MemoryContradiction, error) {
	out := make([]MemoryContradiction, 0)
	if s == nil || s.DB == nil {
		return out, nil
	}
	query := `SELECT src.project_id, x.memory_id, x.target_memory_id
		FROM memory_relations x
		JOIN memory_records src ON src.id = x.memory_id
		JOIN memory_records dst ON dst.id = x.target_memory_id
		WHERE x.relation_type = 'contradicts'
		  AND src.state = 'current'
		  AND dst.state = 'current'
		  AND NOT EXISTS(SELECT 1 FROM memory_relations sup WHERE sup.target_memory_id = src.id AND sup.relation_type = 'supersedes')
		  AND NOT EXISTS(SELECT 1 FROM memory_relations sup WHERE sup.target_memory_id = dst.id AND sup.relation_type = 'supersedes')`
	var args []any
	if projectID != "" && projectID != "*" {
		query += ` AND src.project_id = ?`
		args = append(args, projectID)
	}
	query += ` ORDER BY src.project_id ASC, x.memory_id ASC, x.target_memory_id ASC`

	rows, err := s.DB.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("list active memory contradictions: %w", err)
	}
	defer rows.Close()

	type contradictionPairKey struct {
		projectID string
		a         string
		b         string
	}
	seenPairs := make(map[contradictionPairKey]bool)
	for rows.Next() {
		var c MemoryContradiction
		if err := rows.Scan(&c.ProjectID, &c.SourceID, &c.TargetID); err != nil {
			return nil, fmt.Errorf("scan active memory contradiction: %w", err)
		}
		a, b := c.SourceID, c.TargetID
		if b < a {
			a, b = b, a
		}
		pairKey := contradictionPairKey{projectID: c.ProjectID, a: a, b: b}
		if seenPairs[pairKey] {
			continue
		}
		seenPairs[pairKey] = true
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate active memory contradictions: %w", err)
	}
	return out, nil
}

// formatActiveContradictionsDetail renders content-free ID pairs for doctor
// warnings without exposing memory titles, summaries, or local paths.
func formatActiveContradictionsDetail(pairs []MemoryContradiction, maxItems int) string {
	if len(pairs) == 0 {
		return ""
	}
	if maxItems <= 0 || maxItems > len(pairs) {
		maxItems = len(pairs)
	}
	items := make([]string, 0, maxItems)
	for i := 0; i < maxItems; i++ {
		p := pairs[i]
		items = append(items, fmt.Sprintf("%s: %s -> %s", p.ProjectID, p.SourceID, p.TargetID))
	}
	detail := strings.Join(items, ", ")
	if len(pairs) > maxItems {
		detail += fmt.Sprintf(" (+%d more)", len(pairs)-maxItems)
	}
	return detail
}
