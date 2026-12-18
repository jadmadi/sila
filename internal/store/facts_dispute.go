package store

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"
)

// DisputedFactRecord describes one disputed fact with triage classification.
type DisputedFactRecord struct {
	ID             string `json:"id"`
	DisputedBy     string `json:"disputed_by"`
	Claim          string `json:"claim"`
	ScopeKey       string `json:"scope_key,omitempty"`
	Branch         string `json:"branch,omitempty"`
	PromotedAt     string `json:"promoted_at,omitempty"`
	IsStale        bool   `json:"is_stale"`
	Classification string `json:"classification"` // "active" or "stale"
	Reason         string `json:"reason,omitempty"`
}

// DisputedFactsSummary splits disputed facts into actionable current-branch
// disputes versus stale, expired, orphaned, or other-branch conflicts.
type DisputedFactsSummary struct {
	ProjectID   string               `json:"project"`
	Branch      string               `json:"branch,omitempty"`
	ActiveCount int                  `json:"active_count"`
	StaleCount  int                  `json:"stale_count"`
	Active      []DisputedFactRecord `json:"active"`
	Stale       []DisputedFactRecord `json:"stale"`
}

// BatchDisputeAction records one deterministic triage action taken (or planned).
type BatchDisputeAction struct {
	Action string `json:"action"` // "supersede" or "clear_orphan"
	Winner string `json:"winner"`
	Loser  string `json:"loser,omitempty"`
	Reason string `json:"reason"`
}

// BatchDisputeResolution summarizes a deterministic --auto-supersede-stale pass.
type BatchDisputeResolution struct {
	ProjectID       string               `json:"project"`
	Branch          string               `json:"branch,omitempty"`
	DryRun          bool                 `json:"dry_run"`
	ResolvedCount   int                  `json:"resolved_count"`
	RemainingActive int                  `json:"remaining_active"`
	Actions         []BatchDisputeAction `json:"actions"`
}

// FindMemoConflict returns another active memo with the same scope key in the
// project, or "" when there is none.
func (s *Store) FindMemoConflict(projectID, scopeKey, excludeID string, now time.Time) (string, error) {
	return s.FindMemoConflictForBranch(projectID, scopeKey, excludeID, "", "", now)
}

// FindMemoConflictForBranch returns another active, non-stale, non-superseded
// memo in the same scope and compatible branch whose claim differs from claim.
func (s *Store) FindMemoConflictForBranch(projectID, scopeKey, excludeID, branch, claim string, now time.Time) (string, error) {
	if scopeKey == "" {
		return "", nil
	}
	nowUTC := now.UTC()
	nowStr := nowUTC.Format(time.RFC3339)
	rows, err := s.DB.Query(`SELECT f.id, f.claim, f.branch, f.promoted_at, f.ttl_seconds
		FROM facts f
		WHERE f.project_id = ? AND (f.kind = 'memo' OR f.kind = '') AND f.scope_key = ? AND f.id != ?
		  AND COALESCE(f.review_status, '') != 'archived'
		  AND COALESCE(f.disputed_by, '') = ''
		  AND COALESCE(f.is_stale, 0) = 0
		  AND (f.valid_from = '' OR f.valid_from <= ?)
		  AND (f.valid_until = '' OR f.valid_until > ?)
		  AND NOT EXISTS (
			SELECT 1 FROM facts s
			WHERE s.supersedes_id = f.id
			  AND COALESCE(s.review_status, '') != 'archived'
		  )
		ORDER BY f.promoted_at DESC, f.id`, projectID, scopeKey, excludeID, nowStr, nowStr)
	if err != nil {
		return "", err
	}
	defer rows.Close()

	normClaim := normalizeDisputeClaim(claim)
	normBranch := strings.TrimSpace(branch)
	for rows.Next() {
		var id, existingClaim, existingBranch, promotedAt string
		var ttlSeconds int64
		if err := rows.Scan(&id, &existingClaim, &existingBranch, &promotedAt, &ttlSeconds); err != nil {
			return "", err
		}
		if isTTLTimestampExpired(promotedAt, ttlSeconds, nowUTC) {
			continue
		}
		eb := strings.TrimSpace(existingBranch)
		if normBranch != "" && eb != "" && eb != normBranch {
			continue
		}
		if normClaim != "" && normalizeDisputeClaim(existingClaim) == normClaim {
			continue
		}
		return id, nil
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	return "", nil
}

func normalizeDisputeClaim(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(s)), " "))
}

func isTTLTimestampExpired(promotedAt string, ttlSeconds int64, now time.Time) bool {
	if ttlSeconds <= 0 || strings.TrimSpace(promotedAt) == "" {
		return false
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(promotedAt))
	if err != nil {
		t, err = time.Parse(time.RFC3339Nano, strings.TrimSpace(promotedAt))
		if err != nil {
			return false
		}
	}
	return !t.Add(time.Duration(ttlSeconds) * time.Second).After(now.UTC())
}

// MarkDisputed cross-references two facts so readers can see the conflict.
func (s *Store) MarkDisputed(first, second string) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`UPDATE facts SET disputed_by = ? WHERE id = ?`, second, first); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE facts SET disputed_by = ? WHERE id = ?`, first, second); err != nil {
		return err
	}
	return tx.Commit()
}

// ResolveDispute keeps winner, archives loser, and clears the winner's dispute.
func (s *Store) ResolveDispute(winner, loser string) error {
	if winner == "" || loser == "" || winner == loser {
		return fmt.Errorf("resolve needs two different fact ids")
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`UPDATE facts SET review_status = 'archived', is_stale = 1,
		stale_reason = 'superseded by ' || ?, disputed_by = '' WHERE id = ?`, winner, loser); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE facts SET disputed_by = '' WHERE id = ?`, winner); err != nil {
		return err
	}
	return tx.Commit()
}

type rawDisputedRow struct {
	id           string
	disputedBy   string
	claim        string
	scopeKey     string
	branch       string
	promotedAt   string
	validUntil   string
	ttlSeconds   int64
	isStale      bool
	reviewStatus string
	superseded   bool
}

// ListDisputedFacts classifies every non-archived disputed fact in projectID
// into active current-branch disputes versus stale/archived-branch conflicts.
func (s *Store) ListDisputedFacts(projectID, currentBranch string, now time.Time) (*DisputedFactsSummary, error) {
	summary := &DisputedFactsSummary{
		ProjectID: projectID,
		Branch:    strings.TrimSpace(currentBranch),
		Active:    []DisputedFactRecord{},
		Stale:     []DisputedFactRecord{},
	}
	if projectID == "" {
		return summary, nil
	}
	nowUTC := now.UTC()
	rows, err := s.DB.Query(`SELECT f.id, f.disputed_by, f.claim, f.scope_key, f.branch,
			f.promoted_at, f.valid_until, f.ttl_seconds, f.is_stale, f.review_status,
			EXISTS (
				SELECT 1 FROM facts s
				WHERE s.supersedes_id = f.id
				  AND COALESCE(s.review_status, '') != 'archived'
			) AS superseded
		FROM facts f
		WHERE f.project_id = ?
		  AND COALESCE(f.disputed_by, '') != ''
		  AND COALESCE(f.review_status, '') != 'archived'
		ORDER BY f.id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var all []rawDisputedRow
	for rows.Next() {
		var r rawDisputedRow
		var staleInt int
		var supInt int
		if err := rows.Scan(&r.id, &r.disputedBy, &r.claim, &r.scopeKey, &r.branch,
			&r.promotedAt, &r.validUntil, &r.ttlSeconds, &staleInt, &r.reviewStatus, &supInt); err != nil {
			return nil, err
		}
		r.isStale = staleInt != 0
		r.superseded = supInt != 0
		all = append(all, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Lookup partner status for any disputed_by peer so orphaned disputes are caught.
	partnerStatus := make(map[string]string, len(all))
	for _, r := range all {
		partnerStatus[r.id] = r.reviewStatus
	}
	for _, r := range all {
		peer := strings.TrimSpace(r.disputedBy)
		if peer == "" {
			continue
		}
		if _, seen := partnerStatus[peer]; seen {
			continue
		}
		var status string
		err := s.DB.QueryRow(`SELECT COALESCE(review_status, '') FROM facts WHERE id = ?`, peer).Scan(&status)
		if err == sql.ErrNoRows {
			partnerStatus[peer] = "__missing__"
		} else if err == nil {
			partnerStatus[peer] = status
		}
	}

	curBranch := strings.TrimSpace(currentBranch)
	for _, r := range all {
		reason := classifyDisputeStaleness(r, curBranch, nowUTC, partnerStatus)
		rec := DisputedFactRecord{
			ID:         r.id,
			DisputedBy: r.disputedBy,
			Claim:      r.claim,
			ScopeKey:   r.scopeKey,
			Branch:     strings.TrimSpace(r.branch),
			PromotedAt: r.promotedAt,
			IsStale:    r.isStale || reason != "",
			Reason:     reason,
		}
		if reason == "" {
			rec.Classification = "active"
			summary.Active = append(summary.Active, rec)
		} else {
			rec.Classification = "stale"
			summary.Stale = append(summary.Stale, rec)
		}
	}
	summary.ActiveCount = len(summary.Active)
	summary.StaleCount = len(summary.Stale)
	return summary, nil
}

func classifyDisputeStaleness(r rawDisputedRow, currentBranch string, now time.Time, partnerStatus map[string]string) string {
	if r.superseded {
		return "superseded"
	}
	if r.isStale {
		return "stale"
	}
	if vu := strings.TrimSpace(r.validUntil); vu != "" {
		if t, err := time.Parse(time.RFC3339, vu); err == nil && !t.After(now) {
			return "expired"
		}
	}
	if isTTLTimestampExpired(r.promotedAt, r.ttlSeconds, now) {
		return "expired"
	}
	if peer := strings.TrimSpace(r.disputedBy); peer != "" {
		switch partnerStatus[peer] {
		case "__missing__":
			return "partner_missing"
		case "archived":
			return "partner_archived"
		}
	}
	if fb := strings.TrimSpace(r.branch); currentBranch != "" && fb != "" && fb != currentBranch {
		return "other_branch:" + fb
	}
	return ""
}

// AutoSupersedeStaleDisputes deterministically resolves stale, expired,
// orphaned, and off-branch disputes while leaving active current-branch
// conflict pairs untouched for explicit triage.
func (s *Store) AutoSupersedeStaleDisputes(projectID, currentBranch string, now time.Time, dryRun bool) (*BatchDisputeResolution, error) {
	summary, err := s.ListDisputedFacts(projectID, currentBranch, now)
	if err != nil {
		return nil, err
	}
	res := &BatchDisputeResolution{
		ProjectID: projectID,
		Branch:    strings.TrimSpace(currentBranch),
		DryRun:    dryRun,
		Actions:   []BatchDisputeAction{},
	}

	byID := make(map[string]DisputedFactRecord, len(summary.Active)+len(summary.Stale))
	for _, r := range summary.Active {
		byID[r.ID] = r
	}
	for _, r := range summary.Stale {
		byID[r.ID] = r
	}

	handled := make(map[string]bool)
	staleSorted := append([]DisputedFactRecord(nil), summary.Stale...)
	sort.Slice(staleSorted, func(i, j int) bool { return staleSorted[i].ID < staleSorted[j].ID })

	for _, r := range staleSorted {
		if handled[r.ID] {
			continue
		}
		peerID := strings.TrimSpace(r.DisputedBy)
		peer, hasPeer := byID[peerID]
		if !hasPeer || r.Reason == "partner_archived" || r.Reason == "partner_missing" {
			handled[r.ID] = true
			action := BatchDisputeAction{
				Action: "clear_orphan",
				Winner: r.ID,
				Reason: r.Reason,
			}
			if !dryRun {
				if _, err := s.DB.Exec(`UPDATE facts SET disputed_by = '' WHERE id = ?`, r.ID); err != nil {
					return nil, err
				}
			}
			res.Actions = append(res.Actions, action)
			continue
		}
		if handled[peer.ID] {
			continue
		}
		handled[r.ID] = true
		handled[peer.ID] = true

		var winner, loser DisputedFactRecord
		var reason string
		if peer.Classification == "active" {
			winner, loser = peer, r
			reason = fmt.Sprintf("loser %s (%s)", loser.ID, r.Reason)
		} else {
			// Both sides are stale/off-branch: keep the newer promoted_at, tie-break by id.
			if r.PromotedAt > peer.PromotedAt || (r.PromotedAt == peer.PromotedAt && r.ID > peer.ID) {
				winner, loser = r, peer
			} else {
				winner, loser = peer, r
			}
			reason = fmt.Sprintf("both stale (%s vs %s); kept newer", r.Reason, peer.Reason)
		}
		if !dryRun {
			if err := s.ResolveDispute(winner.ID, loser.ID); err != nil {
				return nil, err
			}
		}
		res.Actions = append(res.Actions, BatchDisputeAction{
			Action: "supersede",
			Winner: winner.ID,
			Loser:  loser.ID,
			Reason: reason,
		})
	}

	res.ResolvedCount = len(res.Actions)
	if dryRun {
		remaining := 0
		for _, a := range summary.Active {
			if !handled[a.ID] {
				remaining++
			}
		}
		res.RemainingActive = remaining
	} else {
		after, err := s.ListDisputedFacts(projectID, currentBranch, now)
		if err == nil {
			res.RemainingActive = after.ActiveCount
		}
	}
	return res, nil
}

// DisputedFactLine renders "Disputed: N (id, id)" with at most two ids, or ""
// when the project has no active disputes.
func (s *Store) DisputedFactLine(projectID string) (string, error) {
	return s.DisputedFactLineForBranch(projectID, "")
}

// DisputedFactLineForBranch renders active current-branch disputes only,
// suppressing stale, expired, orphaned, and other-branch conflicts from prime.
func (s *Store) DisputedFactLineForBranch(projectID, currentBranch string) (string, error) {
	summary, err := s.ListDisputedFacts(projectID, currentBranch, time.Now().UTC())
	if err != nil {
		return "", err
	}
	if summary.ActiveCount == 0 {
		return "", nil
	}
	shown := make([]string, 0, 2)
	for i := 0; i < len(summary.Active) && i < 2; i++ {
		shown = append(shown, summary.Active[i].ID)
	}
	line := fmt.Sprintf("Disputed: %d (%s)", summary.ActiveCount, strings.Join(shown, ", "))
	if summary.StaleCount > 0 {
		line += fmt.Sprintf(" · %d stale/other-branch hidden (`sila memo conflicts`)", summary.StaleCount)
	}
	return line, nil
}
