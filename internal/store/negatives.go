package store

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// NegativeSignal represents an unverified or silenced architectural invariant rule.
type NegativeSignal struct {
	RuleID             string   `json:"rule_id"`
	RuleText           string   `json:"rule_text"`
	RuleKind           string   `json:"rule_kind"`
	LastAssertedAt     string   `json:"last_asserted_at,omitempty"`
	DaysSinceAssertion float64  `json:"days_since_assertion"`
	TotalAssertions    int      `json:"total_assertions"`
	SuspicionScore     float64  `json:"suspicion_score"` // 0.0 to 1.0+ (Phi or normalized decay)
	Status             string   `json:"status"`          // "silenced", "decaying", "never_asserted"
	RepoFiles          []string `json:"repo_files,omitempty"`
}

// NegativeSignalReport is the liveness census with the durable-memory
// exemption count reported separately.
type NegativeSignalReport struct {
	Signals         []NegativeSignal `json:"signals"`
	DurableExempted int              `json:"durable_exempted"`
}

// DetectNegativeSignals queries for architectural invariants and semantic rules that have not
// received verification assertions or heartbeats within maxSilenceAge.
func (s *Store) DetectNegativeSignals(ctx context.Context, projectID string, maxSilenceAge time.Duration) ([]NegativeSignal, error) {
	report, err := s.DetectNegativeSignalReport(ctx, projectID, maxSilenceAge)
	if err != nil {
		return nil, err
	}
	return report.Signals, nil
}

// DetectNegativeSignalReport returns the signal cohort plus the number of
// user-authored manual memories excluded as durable.
func (s *Store) DetectNegativeSignalReport(ctx context.Context, projectID string, maxSilenceAge time.Duration) (*NegativeSignalReport, error) {
	if maxSilenceAge <= 0 {
		maxSilenceAge = 7 * 24 * time.Hour // default 7 days lookback
	}

	cutoffTime := time.Now().UTC().Add(-maxSilenceAge).Format(time.RFC3339)
	now := time.Now().UTC()

	proj, _ := s.ResolveProject(projectID)
	projPath := proj.Path

	// Fetch all pass heartbeats for this project and verify evidence grounding on disk
	hbRows, err := s.DB.QueryContext(ctx, `
		SELECT invariant_rule, evidence_type, evidence_ref, created_at
		FROM epistemic_heartbeats
		WHERE project_id = ? AND status = 'pass' AND evidence_ref != ''
	`, projectID)
	if err != nil {
		return nil, fmt.Errorf("detect negative signals (query heartbeats): %w", err)
	}
	defer hbRows.Close()

	type ruleGrounding struct {
		lastHeartbeat string
		count         int
	}
	ruleMap := make(map[string]*ruleGrounding)

	for hbRows.Next() {
		var invRule, evType, evRef, createdAt string
		if err := hbRows.Scan(&invRule, &evType, &evRef, &createdAt); err != nil {
			return nil, err
		}
		if evType == "file" {
			exists := false
			if _, err := os.Stat(evRef); err == nil {
				exists = true
			} else if projPath != "" {
				if _, err := os.Stat(filepath.Join(projPath, evRef)); err == nil {
					exists = true
				}
			}
			if !exists {
				// Ungrounded evidence: does not clear invariant warnings
				continue
			}
		}
		rg, ok := ruleMap[invRule]
		if !ok {
			rg = &ruleGrounding{}
			ruleMap[invRule] = rg
		}
		rg.count++
		if createdAt > rg.lastHeartbeat {
			rg.lastHeartbeat = createdAt
		}
	}

	query := `
		SELECT f.id, f.claim, COALESCE(f.kind, 'invariant'), f.first_seen,
		       COALESCE(MAX(a.created_at), '') as last_assertion,
		       COUNT(a.id) as assertion_count, COALESCE(f.repo_files, '[]'),
		       COALESCE(f.origin_role, ''), COALESCE(f.session_ref, '')
		FROM facts f
		LEFT JOIN assertions a
		  ON f.project_id = a.project_id
		 AND f.id = a.statement_id
		WHERE f.project_id = ?
		  AND (f.kind = 'invariant' OR f.tier = 'semantic' OR f.confidence = 'invariant' OR f.claim LIKE 'Decision:%' OR f.claim LIKE 'Rule:%')
		GROUP BY f.id
	`

	rows, err := s.DB.QueryContext(ctx, query, projectID)
	if err != nil {
		return nil, fmt.Errorf("detect negative signals: %w", err)
	}
	defer rows.Close()

	var signals []NegativeSignal
	report := &NegativeSignalReport{}

	for rows.Next() {
		var (
			ruleID         string
			claim          string
			kind           string
			firstSeen      string
			lastAssertion  string
			assertionCount int
			repoJSON       string
			originRole     string
			sessionRef     string
		)

		if err := rows.Scan(&ruleID, &claim, &kind, &firstSeen, &lastAssertion, &assertionCount, &repoJSON, &originRole, &sessionRef); err != nil {
			return nil, err
		}

		lastHeartbeat := ""
		heartbeatCount := 0
		for rule, rg := range ruleMap {
			if rule == claim || strings.Contains(rule, ruleID) {
				heartbeatCount += rg.count
				if rg.lastHeartbeat > lastHeartbeat {
					lastHeartbeat = rg.lastHeartbeat
				}
			}
		}

		lastActivity := lastHeartbeat
		if lastAssertion > lastActivity {
			lastActivity = lastAssertion
		}
		totalCount := heartbeatCount + assertionCount

		var daysSince float64
		var status string
		var suspicion float64

		if lastActivity == "" {
			// Rule was never asserted since registration
			status = "never_asserted"
			firstSeenTime, err := time.Parse(time.RFC3339, firstSeen)
			if err != nil {
				daysSince = 14.0
			} else {
				daysSince = now.Sub(firstSeenTime).Hours() / 24.0
			}
			suspicion = math.Min(1.0, 0.5+0.05*daysSince)
		} else {
			lastTime, err := time.Parse(time.RFC3339, lastActivity)
			if err != nil {
				lastTime = now.Add(-maxSilenceAge)
			}
			daysSince = now.Sub(lastTime).Hours() / 24.0

			if lastActivity < cutoffTime {
				status = "silenced"
				elapsedPastCutoff := daysSince - (maxSilenceAge.Hours() / 24.0)
				suspicion = math.Min(1.0, 0.4+0.1*math.Max(0, elapsedPastCutoff))
			} else if daysSince > (maxSilenceAge.Hours()/24.0)*0.7 {
				status = "decaying"
				suspicion = 0.3 + 0.1*(daysSince/(maxSilenceAge.Hours()/24.0))
			} else {
				// Clean: active recently
				continue
			}
		}

		if originRole == "user" && sessionRef == "manual_memo" {
			report.DurableExempted++
			continue
		}
		var repoFiles []string
		_ = json.Unmarshal([]byte(repoJSON), &repoFiles)
		signals = append(signals, NegativeSignal{
			RuleID:             ruleID,
			RuleText:           claim,
			RuleKind:           kind,
			LastAssertedAt:     lastActivity,
			DaysSinceAssertion: math.Round(daysSince*10) / 10,
			TotalAssertions:    totalCount,
			SuspicionScore:     math.Round(suspicion*100) / 100,
			Status:             status,
			RepoFiles:          repoFiles,
		})
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}
	return &NegativeSignalReport{Signals: signals, DurableExempted: report.DurableExempted}, nil
}

// QueryNegativeSignals is an alias for DetectNegativeSignals providing compatibility
// with epistemic invariant auditing across harnesses.
func (s *Store) QueryNegativeSignals(ctx context.Context, projectID string, maxSilenceAge time.Duration) ([]NegativeSignal, error) {
	return s.DetectNegativeSignals(ctx, projectID, maxSilenceAge)
}

// RetireInvariant archives a fact with a reason and records an integrity
// incident as the audit trail. The ledger chain stays intact because the
// claim and hash fields are untouched.
func (s *Store) RetireInvariant(id, reason, agent string) error {
	id = strings.TrimSpace(id)
	reason = strings.TrimSpace(reason)
	if id == "" {
		return fmt.Errorf("fact id is required")
	}
	if reason == "" {
		return fmt.Errorf("--reason is required to retire a fact")
	}
	var projectID, claim string
	if err := s.DB.QueryRow(`SELECT project_id, claim FROM facts WHERE id = ?`, id).Scan(&projectID, &claim); err != nil {
		return fmt.Errorf("fact %q not found", id)
	}
	if agent == "" {
		agent = "agent"
	}
	res, err := s.DB.Exec(`UPDATE facts SET review_status = 'archived', is_stale = 1, stale_reason = ?
		WHERE id = ? AND COALESCE(review_status, '') != 'archived'`, "retired: "+reason, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	return s.RecordFactIncident(FactIncident{
		FactID:       id,
		IncidentType: "retirement",
		Claim:        claim,
		Details:      "retired by " + agent + ": " + reason,
	})
}

// AssertFact records an assertion for a fact against a file or commit.
func (s *Store) AssertFact(id, evidenceType, evidenceID string) (*Assertion, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("fact id is required")
	}
	var projectID string
	if err := s.DB.QueryRow(`SELECT project_id FROM facts WHERE id = ?`, id).Scan(&projectID); err != nil {
		return nil, fmt.Errorf("fact %q not found", id)
	}
	if evidenceType == "" {
		evidenceType = "file"
	}
	if evidenceID == "" {
		return nil, fmt.Errorf("--evidence is required")
	}
	a := Assertion{
		ProjectID:     projectID,
		StatementID:   id,
		StatementType: "fact",
		EvidenceType:  evidenceType,
		EvidenceID:    evidenceID,
		Confidence:    "grounded",
	}
	if err := s.InsertAssertion(a); err != nil {
		return nil, err
	}
	stored, err := s.AssertionsForStatement(id)
	if err != nil || len(stored) == 0 {
		return &a, err
	}
	return &stored[len(stored)-1], nil
}
