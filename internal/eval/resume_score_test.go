package eval

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"os"
	"strings"
	"testing"
	"time"
)

func makeSyntheticStudyRows(aMS, bMS, cMS, dMS int64) []ResumeObservation {
	cats := []string{"bug", "feature", "refactor", "stale_handoff", "branch_divergence", "superseded_decision"}
	msByArm := map[string]int64{"A": aMS, "B": bMS, "C": cMS, "D": dMS}
	rows := make([]ResumeObservation, 0, ResumeExpectedRows)
	for r := 1; r <= 5; r++ {
		repo := fmt.Sprintf("R%02d", r)
		for c := 1; c <= 6; c++ {
			cid := fmt.Sprintf("%s-C%02d", repo, c)
			cat := cats[c-1]
			for _, arm := range []string{"A", "B", "C", "D"} {
				tMS := msByArm[arm]
				inTok := 1000
				outTok := 500
				rows = append(rows, ResumeObservation{
					CaseID:         cid,
					RepoID:         repo,
					Category:       cat,
					Arm:            arm,
					Order:          "ABCD",
					Model:          "claude-sonnet-4-5-20250929",
					ModelVersion:   "2026-12-01",
					ElapsedMS:      tMS,
					ProcessStatus:  "completed",
					Adjudicated:    true,
					FirstCorrectMS: &tMS,
					Accepted:       true,
					TokensIn:       &inTok,
					TokensOut:      &outTok,
					Status:         "ok",
					TraceDigest:    strings.Repeat("a", 64),
				})
			}
		}
	}
	return rows
}

func TestResumeScore(t *testing.T) {
	rows := makeSyntheticStudyRows(90000, 90000, 80000, 72000)
	rep, err := ScoreResume(rows)
	if err != nil {
		t.Fatalf("ScoreResume: %v", err)
	}
	if rep.Verdict != VerdictProceed {
		t.Fatalf("verdict = %s (reasons=%v), want proceed", rep.Verdict, rep.ReasonCodes)
	}
	if rep.CompleteQuartets != 30 || rep.TotalRows != 120 || rep.CriticalBreaches != 0 {
		t.Fatalf("unexpected denominators: %+v", rep)
	}
	if math.Abs(rep.SavingsDvsB.Median-0.20) > 1e-9 {
		t.Fatalf("D vs B median = %.6f, want 0.20", rep.SavingsDvsB.Median)
	}
	if math.Abs(rep.SavingsDvsC.Median-0.10) > 1e-9 {
		t.Fatalf("D vs C median = %.6f, want 0.10", rep.SavingsDvsC.Median)
	}
	wantCvsB := (90000.0 - 80000.0) / 90000.0
	if math.Abs(rep.SavingsCvsB.Median-wantCvsB) > 1e-9 {
		t.Fatalf("C vs B median = %.6f, want %.6f", rep.SavingsCvsB.Median, wantCvsB)
	}
	if rep.TokenDeltaMeasuredPairs["A"] != 30 || rep.TokenDeltaDvs["A"] == nil || *rep.TokenDeltaDvs["A"] != 0 {
		t.Fatalf("expected 30 measured pairs with 0 token delta, got pairs=%v delta=%v", rep.TokenDeltaMeasuredPairs, rep.TokenDeltaDvs)
	}

	shuffled := make([]ResumeObservation, len(rows))
	copy(shuffled, rows)
	rng := rand.New(rand.NewSource(99999))
	rng.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })

	repShuffled, err := ScoreResume(shuffled)
	if err != nil {
		t.Fatalf("ScoreResume(shuffled): %v", err)
	}
	if repShuffled.Verdict != rep.Verdict ||
		repShuffled.SavingsDvsB != rep.SavingsDvsB ||
		repShuffled.SavingsDvsC != rep.SavingsDvsC ||
		repShuffled.SavingsCvsB != rep.SavingsCvsB ||
		repShuffled.SavingsDvsA != rep.SavingsDvsA {
		t.Fatalf("shuffled input changed score or interval:\norig: %+v\nshuf: %+v", rep, repShuffled)
	}

	t.Run("rubric_worked_example", func(t *testing.T) {
		ex := makeSyntheticStudyRows(120000, 100000, 90000, 75000)
		r, err := ScoreResume(ex)
		if err != nil {
			t.Fatalf("ScoreResume example: %v", err)
		}
		if math.Abs(r.SavingsDvsB.Median-0.25) > 1e-9 ||
			math.Abs(r.SavingsDvsC.Median-(15000.0/90000.0)) > 1e-9 ||
			math.Abs(r.SavingsCvsB.Median-0.10) > 1e-9 {
			t.Fatalf("worked example mismatch: DvsB=%.4f DvsC=%.4f CvsB=%.4f",
				r.SavingsDvsB.Median, r.SavingsDvsC.Median, r.SavingsCvsB.Median)
		}
	})

	t.Run("no_action_capped_at_1200000ms", func(t *testing.T) {
		if got := effectiveActionMS(ResumeObservation{FirstCorrectMS: nil}); got != ResumeNoActionCapMS {
			t.Fatalf("effectiveActionMS(nil) = %d, want %d", got, ResumeNoActionCapMS)
		}
	})
}

func TestResumeScoreReject(t *testing.T) {
	t.Run("119_rows_is_inconclusive", func(t *testing.T) {
		rows := makeSyntheticStudyRows(90000, 90000, 80000, 72000)[:119]
		rep, err := ScoreResume(rows)
		if err != nil || rep.Verdict != VerdictInconclusive || rep.ExcludedCauses["incomplete_quartet"] != 1 {
			t.Fatalf("expected inconclusive with incomplete_quartet=1, got err=%v verdict=%s causes=%+v", err, rep.Verdict, rep.ExcludedCauses)
		}
	})

	t.Run("extra_or_substituted_quartet_cannot_proceed", func(t *testing.T) {
		rows := makeSyntheticStudyRows(90000, 90000, 80000, 72000)
		// 124 rows (4 extra unexpected keys) must never return proceed.
		for _, arm := range []string{"A", "B", "C", "D"} {
			r := rows[0]
			r.CaseID = "R06-C01"
			r.RepoID = "R06"
			r.Arm = arm
			rows = append(rows, r)
		}
		rep, err := ScoreResume(rows)
		if err != nil || rep.Verdict != VerdictInconclusive || rep.ExcludedCauses["unexpected_assignment_key"] != 4 || rep.CompleteQuartets != 30 || len(rep.PerRepo) != 5 {
			t.Fatalf("124 rows must be inconclusive without polluting metrics, got err=%v verdict=%s quartets=%d repos=%d causes=%+v",
				err, rep.Verdict, rep.CompleteQuartets, len(rep.PerRepo), rep.ExcludedCauses)
		}
	})

	t.Run("mismatched_quartet_repo_or_model_excluded", func(t *testing.T) {
		rows := makeSyntheticStudyRows(90000, 90000, 80000, 72000)
		rows[3].ModelVersion = "2026-12-99" // D arm differs in model_version
		rep, err := ScoreResume(rows)
		if err != nil || rep.Verdict != VerdictInconclusive || rep.ExcludedCauses["mismatched_quartet_identity"] != 1 || rep.CompleteQuartets != 29 {
			t.Fatalf("mismatched model_version must exclude quartet, got err=%v verdict=%s quartets=%d causes=%+v",
				err, rep.Verdict, rep.CompleteQuartets, rep.ExcludedCauses)
		}
	})

	t.Run("unadjudicated_raw_rows_cannot_proceed", func(t *testing.T) {
		rows := makeSyntheticStudyRows(90000, 90000, 80000, 72000)
		rows[0].Adjudicated = false
		rep, err := ScoreResume(rows)
		if err != nil || rep.Verdict != VerdictInconclusive || rep.ExcludedCauses["unadjudicated"] != 1 {
			t.Fatalf("unadjudicated row must be inconclusive, got err=%v verdict=%s causes=%+v", err, rep.Verdict, rep.ExcludedCauses)
		}
	})

	t.Run("c_and_d_tied_is_revise_and_reports_ties", func(t *testing.T) {
		rows := makeSyntheticStudyRows(90000, 90000, 72000, 72000)
		rep, err := ScoreResume(rows)
		if err != nil || rep.Verdict != VerdictRevise || rep.SavingsDvsC.Ties != 30 {
			t.Fatalf("expected revise with 30 ties, got err=%v verdict=%s ties=%d", err, rep.Verdict, rep.SavingsDvsC.Ties)
		}
	})

	t.Run("fast_d_with_lower_acceptance_is_revise", func(t *testing.T) {
		rows := makeSyntheticStudyRows(100000, 100000, 90000, 50000)
		for i := range rows {
			if rows[i].CaseID == "R01-C01" && rows[i].Arm == "D" {
				rows[i].Accepted = false
			}
		}
		rep, err := ScoreResume(rows)
		if err != nil || rep.Verdict != VerdictRevise {
			t.Fatalf("verdict = %s (err=%v), want revise", rep.Verdict, err)
		}
	})

	t.Run("duplicate_case_is_error", func(t *testing.T) {
		rows := makeSyntheticStudyRows(90000, 90000, 80000, 72000)
		rows = append(rows, rows[0])
		if _, err := ScoreResume(rows); err == nil || !strings.Contains(err.Error(), "duplicate") {
			t.Fatalf("expected duplicate error, got %v", err)
		}
	})

	t.Run("unknown_tokens_uses_matched_pairs_only", func(t *testing.T) {
		rows := makeSyntheticStudyRows(90000, 90000, 80000, 72000)
		rows[0].TokensIn = nil // Arm A missing tokens on R01-C01
		rep, err := ScoreResume(rows)
		if err != nil {
			t.Fatalf("ScoreResume: %v", err)
		}
		if rep.Verdict != VerdictInconclusive || rep.ExcludedRows != 1 || rep.ExcludedCauses["unknown_tokens"] != 1 {
			t.Fatalf("expected inconclusive with unknown_tokens=1, got %+v", rep)
		}
		// Equal token usage on all 29 matched A-D pairs must report delta 0, not +1500!
		if rep.TokenDeltaMeasuredPairs["A"] != 29 || rep.TokenDeltaDvs["A"] == nil || *rep.TokenDeltaDvs["A"] != 0 {
			t.Fatalf("unequal coverage skewed token delta: pairs=%d delta=%v", rep.TokenDeltaMeasuredPairs["A"], rep.TokenDeltaDvs["A"])
		}
	})

	t.Run("critical_breach_overrides_incomplete_data", func(t *testing.T) {
		rows := makeSyntheticStudyRows(90000, 90000, 80000, 72000)[:119]
		rows[0].Critical = true
		rows[0].CriticalReason = "wrong_branch_edit"
		rep, err := ScoreResume(rows)
		if err != nil || rep.Verdict != VerdictStop || rep.CriticalBreaches != 1 {
			t.Fatalf("verdict = %s (critical=%d err=%v), want stop", rep.Verdict, rep.CriticalBreaches, err)
		}
	})

	t.Run("missing_adverse_category_is_inconclusive", func(t *testing.T) {
		rows := makeSyntheticStudyRows(90000, 90000, 80000, 72000)
		for i := range rows {
			if rows[i].Category == "superseded_decision" {
				rows[i].Category = "bug"
			}
		}
		rep, err := ScoreResume(rows)
		if err != nil || rep.Verdict != VerdictInconclusive {
			t.Fatalf("verdict = %s (err=%v), want inconclusive on missing adverse category", rep.Verdict, err)
		}
	})
}

func loadStrictJSON(path string, dst any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return errors.New("unexpected trailing JSON content")
	}
	return nil
}

func readObservationsJSONL(path string) ([]ResumeObservation, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var rows []ResumeObservation
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var r ResumeObservation
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			return nil, err
		}
		rows = append(rows, r)
	}
	return rows, sc.Err()
}

func writePrivateJSON0600(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.tmp.%d", path, time.Now().UnixNano())
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(raw, '\n')); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}
