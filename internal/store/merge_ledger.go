package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// ErrMergeBlockedByLedger is returned when MergeProjects refuses to mutate
// hashed facts because the global fact ledger already has integrity violations.
var ErrMergeBlockedByLedger = errors.New("fact ledger has pre-existing integrity violations")

// mergeIncidentID generates a collision-resistant SHA-256 incident ID so
// large multi-thousand-block merges never collide or drop audit provenance.
func mergeIncidentID(prefix, factID, storedHash, computedHash, nowNano string) string {
	h := sha256.New()
	h.Write([]byte(prefix))
	h.Write([]byte{0})
	h.Write([]byte(factID))
	h.Write([]byte{0})
	h.Write([]byte(storedHash))
	h.Write([]byte{0})
	h.Write([]byte(computedHash))
	h.Write([]byte{0})
	h.Write([]byte(nowNano))
	return prefix + "_" + hex.EncodeToString(h.Sum(nil))
}

// factsHasHashColumnsTx reports whether the facts table already has the
// fact_hash and prev_hash columns added in migration 19. Migration 18 runs
// repairWorktreeProjects -> mergeProjectData before those columns exist.
func factsHasHashColumnsTx(tx *sql.Tx) (bool, error) {
	rows, err := tx.Query(`PRAGMA table_info(facts)`)
	if err != nil {
		return false, fmt.Errorf("inspect facts columns: %w", err)
	}
	defer rows.Close()

	hasFactHash, hasPrevHash := false, false
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return false, fmt.Errorf("scan facts column info: %w", err)
		}
		switch name {
		case "fact_hash":
			hasFactHash = true
		case "prev_hash":
			hasPrevHash = true
		}
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("iterate facts column info: %w", err)
	}
	return hasFactHash && hasPrevHash, nil
}

// chainIntactTx reports whether the fact hash chain inside tx is currently
// intact with zero legacy unhashed blocks, duplicate hashes, broken prev_hash
// links, or digest mismatches. It is used as a fail-closed guard before
// mutating hashed facts in mergeProjectData so a merge can never silently
// delete or erase pre-existing ledger tampering.
func chainIntactTx(tx *sql.Tx) (bool, error) {
	rows, err := tx.Query(`
		SELECT id, project_id, claim, kind, session_ref, first_seen,
		       COALESCE(origin_role, ''), COALESCE(fact_hash, ''), COALESCE(prev_hash, '')
		FROM facts
		ORDER BY rowid ASC
	`)
	if err != nil {
		return false, fmt.Errorf("check pre-merge fact chain: %w", err)
	}
	defer rows.Close()

	expectedPrev := GenesisHash
	seenHashes := make(map[string]bool)
	blockNum := 0
	for rows.Next() {
		var f Fact
		if err := rows.Scan(
			&f.ID, &f.ProjectID, &f.Claim, &f.Kind, &f.SessionRef,
			&f.FirstSeen, &f.OriginRole, &f.FactHash, &f.PrevHash,
		); err != nil {
			return false, fmt.Errorf("scan pre-merge fact: %w", err)
		}
		blockNum++
		if f.FactHash == "" {
			return false, nil
		}
		if seenHashes[f.FactHash] {
			return false, nil
		}
		seenHashes[f.FactHash] = true
		if blockNum == 1 && f.PrevHash != GenesisHash {
			return false, nil
		}
		if f.PrevHash != expectedPrev {
			return false, nil
		}
		if f.FactHash != ComputeFactHash(f, f.PrevHash) {
			return false, nil
		}
		expectedPrev = f.FactHash
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("iterate pre-merge facts: %w", err)
	}
	return true, nil
}

// resealFactsAfterMergeTx recomputes fact_hash and prev_hash across blocks
// affected by an authorized project merge and records durable audit provenance
// in fact_incidents for both deleted hashed duplicates and re-sealed surviving
// rows. Callers MUST verify chainIntactTx(tx) == true before mutating facts so
// pre-existing tampering is never overwritten.
func resealFactsAfterMergeTx(tx *sql.Tx, dropID, keepID string, deletedHashed []Fact) (int, error) {
	rows, err := tx.Query(`
		SELECT id, project_id, claim, kind, session_ref, first_seen,
		       COALESCE(origin_role, ''), COALESCE(fact_hash, ''), COALESCE(prev_hash, '')
		FROM facts
		ORDER BY rowid ASC
	`)
	if err != nil {
		return 0, fmt.Errorf("query facts for merge reseal: %w", err)
	}

	type resealItem struct {
		id        string
		factHash  string
		prevHash  string
		recordInc bool
		inc       FactIncident
	}

	var updates []resealItem
	expectedPrev := GenesisHash
	blockNum := 0
	now := time.Now().UTC().Format(time.RFC3339)
	nowNano := time.Now().UTC().Format(time.RFC3339Nano)

	for rows.Next() {
		var f Fact
		if err := rows.Scan(
			&f.ID, &f.ProjectID, &f.Claim, &f.Kind, &f.SessionRef,
			&f.FirstSeen, &f.OriginRole, &f.FactHash, &f.PrevHash,
		); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("scan fact for merge reseal: %w", err)
		}
		blockNum++
		computed := ComputeFactHash(f, expectedPrev)
		if f.PrevHash != expectedPrev || f.FactHash != computed {
			item := resealItem{
				id:        f.ID,
				factHash:  computed,
				prevHash:  expectedPrev,
				recordInc: true,
				inc: FactIncident{
					ID:               mergeIncidentID("merge", f.ID, f.FactHash, computed, nowNano),
					FactID:           f.ID,
					IncidentType:     "rebaseline_merge",
					StoredHash:       f.FactHash,
					ComputedHash:     computed,
					StoredPrevHash:   f.PrevHash,
					ExpectedPrevHash: expectedPrev,
					Claim:            f.Claim,
					Details:          fmt.Sprintf("block %d: re-sealed after project merge %s -> %s", blockNum, dropID, keepID),
					CreatedAt:        now,
				},
			}
			updates = append(updates, item)
		}
		expectedPrev = computed
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, fmt.Errorf("iterate facts for merge reseal: %w", err)
	}
	_ = rows.Close()

	if len(updates) == 0 && len(deletedHashed) == 0 {
		return 0, nil
	}

	stmtInc, err := tx.Prepare(`
		INSERT INTO fact_incidents(
			id, fact_id, incident_type, stored_hash, computed_hash,
			stored_prev_hash, expected_prev_hash, claim, details, created_at
		) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return 0, fmt.Errorf("prepare merge reseal incident: %w", err)
	}
	defer stmtInc.Close()

	for _, del := range deletedHashed {
		incID := mergeIncidentID("merge_del", del.ID, del.FactHash, dropID+"->"+keepID, nowNano)
		details := fmt.Sprintf("deleted duplicate fact during project merge %s -> %s", dropID, keepID)
		if _, err := stmtInc.Exec(
			incID, del.ID, "rebaseline_merge", del.FactHash, "",
			del.PrevHash, "", del.Claim, details, now,
		); err != nil {
			return 0, fmt.Errorf("record deleted duplicate merge provenance for %s: %w", del.ID, err)
		}
	}

	if len(updates) == 0 {
		return 0, nil
	}

	stmtUpd, err := tx.Prepare(`UPDATE facts SET fact_hash = ?, prev_hash = ? WHERE id = ?`)
	if err != nil {
		return 0, fmt.Errorf("prepare merge reseal update: %w", err)
	}
	defer stmtUpd.Close()

	for _, item := range updates {
		if item.recordInc {
			if _, err := stmtInc.Exec(
				item.inc.ID, item.inc.FactID, item.inc.IncidentType, item.inc.StoredHash, item.inc.ComputedHash,
				item.inc.StoredPrevHash, item.inc.ExpectedPrevHash, item.inc.Claim, item.inc.Details, item.inc.CreatedAt,
			); err != nil {
				return 0, fmt.Errorf("record merge reseal incident for %s: %w", item.id, err)
			}
		}
		if _, err := stmtUpd.Exec(item.factHash, item.prevHash, item.id); err != nil {
			return 0, fmt.Errorf("update resealed fact hash for %s: %w", item.id, err)
		}
	}

	return len(updates), nil
}
