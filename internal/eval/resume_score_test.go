package eval

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"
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
					Model:          "synthetic-model",
					ModelVersion:   "2026-12-01",
					ElapsedMS:      tMS,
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
	// AC-003: 120 valid synthetic rows, all accepted, A=90s, B=90s, C=80s, D=72s
	// -> D saves 20.0% vs B and 10.0% vs C -> Proceed exactly at threshold,
	// with bit-identical score and bootstrap interval on shuffled input.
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

	// Shuffle rows with a distinct seed and verify identical score & intervals.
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

	// Verify 574 AC-003 worked rubric example: B=100s, C=90s, D=75s
	// -> D saves 25% vs B, 16.67% vs C; C saves 10% vs B.
	t.Run("rubric_worked_example", func(t *testing.T) {
		ex := makeSyntheticStudyRows(120000, 100000, 90000, 75000)
		r, err := ScoreResume(ex)
		if err != nil {
			t.Fatalf("ScoreResume example: %v", err)
		}
		if math.Abs(r.SavingsDvsB.Median-0.25) > 1e-9 {
			t.Fatalf("D vs B = %.6f, want 0.25", r.SavingsDvsB.Median)
		}
		if math.Abs(r.SavingsDvsC.Median-(15000.0/90000.0)) > 1e-9 {
			t.Fatalf("D vs C = %.6f, want 0.166667", r.SavingsDvsC.Median)
		}
		if math.Abs(r.SavingsCvsB.Median-0.10) > 1e-9 {
			t.Fatalf("C vs B = %.6f, want 0.10", r.SavingsCvsB.Median)
		}
	})

	// Verify no-action cap (FirstCorrectMS == nil -> 1200000ms).
	t.Run("no_action_capped_at_1200000ms", func(t *testing.T) {
		r := ResumeObservation{FirstCorrectMS: nil}
		if got := effectiveActionMS(r); got != ResumeNoActionCapMS {
			t.Fatalf("effectiveActionMS(nil) = %d, want %d", got, ResumeNoActionCapMS)
		}
	})
}

func TestResumeScoreReject(t *testing.T) {
	t.Run("119_rows_is_inconclusive", func(t *testing.T) {
		rows := makeSyntheticStudyRows(90000, 90000, 80000, 72000)[:119]
		rep, err := ScoreResume(rows)
		if err != nil {
			t.Fatalf("ScoreResume(119): %v", err)
		}
		if rep.Verdict != VerdictInconclusive {
			t.Fatalf("verdict = %s, want inconclusive", rep.Verdict)
		}
		if rep.ExcludedCauses["incomplete_quartet"] != 1 {
			t.Fatalf("expected 1 incomplete_quartet cause, got %+v", rep.ExcludedCauses)
		}
	})

	t.Run("c_and_d_tied_is_revise_and_reports_ties", func(t *testing.T) {
		rows := makeSyntheticStudyRows(90000, 90000, 72000, 72000)
		rep, err := ScoreResume(rows)
		if err != nil {
			t.Fatalf("ScoreResume(tied): %v", err)
		}
		if rep.Verdict != VerdictRevise {
			t.Fatalf("verdict = %s, want revise", rep.Verdict)
		}
		if rep.SavingsDvsC.Ties != 30 {
			t.Fatalf("D vs C ties = %d, want 30", rep.SavingsDvsC.Ties)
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
		if err != nil {
			t.Fatalf("ScoreResume: %v", err)
		}
		if rep.Verdict != VerdictRevise {
			t.Fatalf("verdict = %s, want revise when D has fewer accepted cases", rep.Verdict)
		}
	})

	t.Run("duplicate_case_is_error", func(t *testing.T) {
		rows := makeSyntheticStudyRows(90000, 90000, 80000, 72000)
		rows = append(rows, rows[0])
		if _, err := ScoreResume(rows); err == nil || !strings.Contains(err.Error(), "duplicate") {
			t.Fatalf("expected duplicate error, got %v", err)
		}
	})

	t.Run("unknown_tokens_is_inconclusive_with_excluded_count", func(t *testing.T) {
		rows := makeSyntheticStudyRows(90000, 90000, 80000, 72000)
		rows[0].TokensIn = nil
		rep, err := ScoreResume(rows)
		if err != nil {
			t.Fatalf("ScoreResume: %v", err)
		}
		if rep.Verdict != VerdictInconclusive || rep.ExcludedRows != 1 || rep.ExcludedCauses["unknown_tokens"] != 1 {
			t.Fatalf("expected inconclusive with unknown_tokens=1, got verdict=%s excluded=%d causes=%+v",
				rep.Verdict, rep.ExcludedRows, rep.ExcludedCauses)
		}
	})

	t.Run("critical_breach_overrides_incomplete_data", func(t *testing.T) {
		rows := makeSyntheticStudyRows(90000, 90000, 80000, 72000)[:119]
		rows[0].Critical = true
		rows[0].CriticalReason = "wrong_branch_edit"
		rep, err := ScoreResume(rows)
		if err != nil {
			t.Fatalf("ScoreResume: %v", err)
		}
		if rep.Verdict != VerdictStop || rep.CriticalBreaches != 1 {
			t.Fatalf("verdict = %s (critical=%d), want stop overriding incomplete data", rep.Verdict, rep.CriticalBreaches)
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
		if err != nil {
			t.Fatalf("ScoreResume: %v", err)
		}
		if rep.Verdict != VerdictInconclusive {
			t.Fatalf("verdict = %s, want inconclusive on missing adverse category", rep.Verdict)
		}
	})
}
