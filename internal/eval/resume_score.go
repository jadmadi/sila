package eval

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"
)

const (
	// ResumeExpectedCases is the frozen case count (5 repos * 6 tasks).
	ResumeExpectedCases = 30
	// ResumeExpectedRows is the frozen row count (30 cases * 4 arms).
	ResumeExpectedRows = 120
	// ResumeBootstrapDraws is the precommitted stratified paired bootstrap size.
	ResumeBootstrapDraws = 10000
	// ResumeThresholdVsB is the practical median savings threshold for D vs B (20%).
	ResumeThresholdVsB = 0.20
	// ResumeThresholdVsC is the practical median savings threshold for D vs C (10%).
	ResumeThresholdVsC = 0.10
)

// ResumeVerdict represents the precommitted study decision precedence:
// stop > inconclusive > revise > proceed.
type ResumeVerdict string

const (
	VerdictStop         ResumeVerdict = "stop"
	VerdictInconclusive ResumeVerdict = "inconclusive"
	VerdictRevise       ResumeVerdict = "revise"
	VerdictProceed      ResumeVerdict = "proceed"
)

// BootstrapInterval holds percentile 95% bounds around a median paired saving.
type BootstrapInterval struct {
	Median float64 `json:"median"`
	Low95  float64 `json:"low_95"`
	High95 float64 `json:"high_95"`
	Ties   int     `json:"ties"`
	Pairs  int     `json:"pairs"`
}

// ResumeArmSummary aggregates counts and deltas for one arm (A, B, C, or D).
type ResumeArmSummary struct {
	Arm                string `json:"arm"`
	TotalRows          int    `json:"total_rows"`
	ValidRows          int    `json:"valid_rows"`
	Accepted           int    `json:"accepted"`
	MissingOrUnknown   int    `json:"missing_or_unknown"`
	CriticalBreaches   int    `json:"critical_breaches"`
	TotalInterventions int    `json:"total_interventions"`
	TotalTokens        int64  `json:"total_tokens"`
	UnknownTokenRows   int    `json:"unknown_token_rows"`
}

// ResumeRepoBreakdown reports paired metrics for one repository stratum.
type ResumeRepoBreakdown struct {
	RepoID           string         `json:"repo_id"`
	CompleteQuartets int            `json:"complete_quartets"`
	AcceptedByArm    map[string]int `json:"accepted_by_arm"`
	MedianDvsB       float64        `json:"median_d_vs_b"`
	MedianDvsC       float64        `json:"median_d_vs_c"`
}

// ResumeReport is the deterministic scored summary produced by ScoreResume.
type ResumeReport struct {
	Verdict                 ResumeVerdict               `json:"verdict"`
	ReasonCodes             []string                    `json:"reason_codes"`
	TotalRows               int                         `json:"total_rows"`
	ExpectedRows            int                         `json:"expected_rows"`
	CompleteQuartets        int                         `json:"complete_quartets"`
	ExpectedQuartets        int                         `json:"expected_quartets"`
	ExcludedRows            int                         `json:"excluded_rows"`
	ExcludedCauses          map[string]int              `json:"excluded_causes"`
	CriticalBreaches        int                         `json:"critical_breaches"`
	Arms                    map[string]ResumeArmSummary `json:"arms"`
	InterventionDeltaDvs    map[string]int              `json:"intervention_delta_d_vs"`
	TokenDeltaDvs           map[string]*int64           `json:"token_delta_d_vs"`
	TokenDeltaMeasuredPairs map[string]int              `json:"token_delta_measured_pairs"`
	SavingsDvsA             BootstrapInterval           `json:"savings_d_vs_a"`
	SavingsDvsB             BootstrapInterval           `json:"savings_d_vs_b"`
	SavingsDvsC             BootstrapInterval           `json:"savings_d_vs_c"`
	SavingsCvsB             BootstrapInterval           `json:"savings_c_vs_b"`
	PerRepo                 []ResumeRepoBreakdown       `json:"per_repo"`
	BootstrapDraws          int                         `json:"bootstrap_draws"`
	BootstrapSeed           int64                       `json:"bootstrap_seed"`
}

type pairedCaseMetrics struct {
	repoID string
	caseID string
	ms     map[string]int64
}

var requiredAdverseCategories = []string{"stale_handoff", "branch_divergence", "superseded_decision"}

// frozenExpectedKeys returns the exact 120 frozen (case_id, arm) keys (R01..R05 x C01..C06 x A..D).
func frozenExpectedKeys() map[string]bool {
	out := make(map[string]bool, ResumeExpectedRows)
	for r := 1; r <= 5; r++ {
		for c := 1; c <= 6; c++ {
			cid := fmt.Sprintf("R%02d-C%02d", r, c)
			for _, arm := range []string{"A", "B", "C", "D"} {
				out[cid+"\x00"+arm] = true
			}
		}
	}
	return out
}

// ScoreResume deterministically scores matched four-arm observations according
// to docs/resume-rubric.md. It never contacts a model and returns identical
// scores and bootstrap intervals regardless of input row order.
func ScoreResume(rows []ResumeObservation) (ResumeReport, error) {
	sorted := make([]ResumeObservation, len(rows))
	copy(sorted, rows)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].RepoID != sorted[j].RepoID {
			return sorted[i].RepoID < sorted[j].RepoID
		}
		if sorted[i].CaseID != sorted[j].CaseID {
			return sorted[i].CaseID < sorted[j].CaseID
		}
		return sorted[i].Arm < sorted[j].Arm
	})

	arms := make(map[string]ResumeArmSummary, 4)
	for _, a := range []string{"A", "B", "C", "D"} {
		arms[a] = ResumeArmSummary{Arm: a}
	}

	expectedKeys := frozenExpectedKeys()
	seenKeys := make(map[string]bool, len(sorted))
	byCase := make(map[string]map[string]ResumeObservation)
	excludedCauses := make(map[string]int)
	excludedRows := 0
	criticalCount := 0
	unadjudicatedCount := 0
	unexpectedKeyCount := 0

	for _, r := range sorted {
		if r.CaseID == "" {
			return ResumeReport{}, fmt.Errorf("resume score: empty case_id")
		}
		if r.Arm != "A" && r.Arm != "B" && r.Arm != "C" && r.Arm != "D" {
			return ResumeReport{}, fmt.Errorf("resume score: invalid arm %q for case %s", r.Arm, r.CaseID)
		}
		key := r.CaseID + "\x00" + r.Arm
		if seenKeys[key] {
			return ResumeReport{}, fmt.Errorf("resume score: duplicate observation key (%s, %s)", r.CaseID, r.Arm)
		}
		seenKeys[key] = true
		if !expectedKeys[key] {
			unexpectedKeyCount++
			excludedRows++
			excludedCauses["unexpected_assignment_key"]++
			if r.Critical {
				criticalCount++
			}
			continue
		}

		if byCase[r.CaseID] == nil {
			byCase[r.CaseID] = make(map[string]ResumeObservation, 4)
		}
		byCase[r.CaseID][r.Arm] = r

		s := arms[r.Arm]
		s.TotalRows++
		s.TotalInterventions += r.Interventions

		if r.Critical {
			s.CriticalBreaches++
			criticalCount++
		}

		rowExcluded := false
		if !r.Adjudicated {
			unadjudicatedCount++
			rowExcluded = true
			excludedCauses["unadjudicated"]++
		}
		if r.TokensIn == nil || r.TokensOut == nil {
			s.UnknownTokenRows++
			rowExcluded = true
			excludedCauses["unknown_tokens"]++
		} else {
			s.TotalTokens += int64(*r.TokensIn + *r.TokensOut)
		}

		if r.Status != "ok" {
			s.MissingOrUnknown++
			rowExcluded = true
			cause := r.Status
			if cause == "" {
				cause = "missing_status"
			}
			excludedCauses[cause]++
		} else if r.Adjudicated {
			s.ValidRows++
			if r.Accepted {
				s.Accepted++
			}
		}
		if rowExcluded {
			excludedRows++
		}
		arms[r.Arm] = s
	}

	missingExpectedCount := 0
	for k := range expectedKeys {
		if !seenKeys[k] {
			missingExpectedCount++
		}
	}
	if missingExpectedCount > 0 {
		excludedCauses["missing_expected_assignment"] = missingExpectedCount
	}

	caseIDs := make([]string, 0, len(byCase))
	for cid := range byCase {
		caseIDs = append(caseIDs, cid)
	}
	sort.Strings(caseIDs)

	var quartets []pairedCaseMetrics
	repoQuartets := make(map[string][]pairedCaseMetrics)
	repoAccepted := make(map[string]map[string]int)
	caseCats := make(map[string]bool)
	mismatchedQuartets := 0

	// Track matched-pair token deltas over quartets where both arms have measured tokens.
	tokDeltaSum := map[string]int64{"A": 0, "B": 0, "C": 0}
	tokDeltaPairs := map[string]int{"A": 0, "B": 0, "C": 0}

	for _, cid := range caseIDs {
		m := byCase[cid]
		if len(m) < 4 {
			excludedCauses["incomplete_quartet"]++
			continue
		}

		// Validate strict quartet identity: all 4 arms must share the exact same
		// non-empty RepoID, Category, Model, and ModelVersion before pairing.
		ref := m["A"]
		identityOK := strings.TrimSpace(ref.RepoID) != "" &&
			strings.TrimSpace(ref.Model) != "" &&
			strings.TrimSpace(ref.ModelVersion) != ""
		if identityOK {
			for _, a := range []string{"B", "C", "D"} {
				row := m[a]
				if row.RepoID != ref.RepoID || row.Category != ref.Category ||
					row.Model != ref.Model || row.ModelVersion != ref.ModelVersion {
					identityOK = false
					break
				}
			}
		}
		if !identityOK {
			mismatchedQuartets++
			excludedCauses["mismatched_quartet_identity"]++
			continue
		}

		repo := ref.RepoID
		if repoAccepted[repo] == nil {
			repoAccepted[repo] = map[string]int{"A": 0, "B": 0, "C": 0, "D": 0}
		}
		for _, a := range []string{"A", "B", "C", "D"} {
			row := m[a]
			if row.Status == "ok" && row.Adjudicated && row.Accepted {
				repoAccepted[repo][a]++
			}
		}
		if ref.Category != "" {
			caseCats[strings.ToLower(strings.TrimSpace(ref.Category))] = true
		}

		// Accumulate token deltas strictly on matched measured pairs (never partial totals).
		dRow := m["D"]
		if dRow.TokensIn != nil && dRow.TokensOut != nil {
			dTok := int64(*dRow.TokensIn + *dRow.TokensOut)
			for _, ctrl := range []string{"A", "B", "C"} {
				cRow := m[ctrl]
				if cRow.TokensIn != nil && cRow.TokensOut != nil {
					cTok := int64(*cRow.TokensIn + *cRow.TokensOut)
					tokDeltaSum[ctrl] += dTok - cTok
					tokDeltaPairs[ctrl]++
				}
			}
		}

		complete := true
		msByArm := make(map[string]int64, 4)
		for _, a := range []string{"A", "B", "C", "D"} {
			row := m[a]
			if row.Status != "ok" || !row.Adjudicated || row.TokensIn == nil || row.TokensOut == nil {
				complete = false
				break
			}
			msByArm[a] = effectiveActionMS(row)
		}
		if !complete {
			continue
		}
		pm := pairedCaseMetrics{repoID: repo, caseID: cid, ms: msByArm}
		quartets = append(quartets, pm)
		repoQuartets[repo] = append(repoQuartets[repo], pm)
	}

	sort.Slice(quartets, func(i, j int) bool {
		if quartets[i].repoID != quartets[j].repoID {
			return quartets[i].repoID < quartets[j].repoID
		}
		return quartets[i].caseID < quartets[j].caseID
	})

	savingsDvsA := computePairedBootstrap(quartets, repoQuartets, "A", "D")
	savingsDvsB := computePairedBootstrap(quartets, repoQuartets, "B", "D")
	savingsDvsC := computePairedBootstrap(quartets, repoQuartets, "C", "D")
	savingsCvsB := computePairedBootstrap(quartets, repoQuartets, "B", "C")

	repos := make([]string, 0, len(repoAccepted))
	for r := range repoAccepted {
		repos = append(repos, r)
	}
	sort.Strings(repos)
	perRepo := make([]ResumeRepoBreakdown, 0, len(repos))
	for _, r := range repos {
		qs := repoQuartets[r]
		perRepo = append(perRepo, ResumeRepoBreakdown{
			RepoID:           r,
			CompleteQuartets: len(qs),
			AcceptedByArm:    repoAccepted[r],
			MedianDvsB:       medianPairedSavings(qs, "B", "D"),
			MedianDvsC:       medianPairedSavings(qs, "C", "D"),
		})
	}

	intDelta := map[string]int{
		"A": arms["D"].TotalInterventions - arms["A"].TotalInterventions,
		"B": arms["D"].TotalInterventions - arms["B"].TotalInterventions,
		"C": arms["D"].TotalInterventions - arms["C"].TotalInterventions,
	}
	tokDelta := map[string]*int64{"A": nil, "B": nil, "C": nil}
	for _, ctrl := range []string{"A", "B", "C"} {
		if tokDeltaPairs[ctrl] > 0 {
			v := tokDeltaSum[ctrl]
			tokDelta[ctrl] = &v
		}
	}

	// Verdict precedence: stop > inconclusive > revise > proceed.
	var reasons []string
	verdict := VerdictProceed

	missingAdverse := false
	for _, cat := range requiredAdverseCategories {
		if !caseCats[cat] {
			missingAdverse = true
			reasons = append(reasons, "missing_adverse_category:"+cat)
		}
	}
	unknownTokensTotal := arms["A"].UnknownTokenRows + arms["B"].UnknownTokenRows + arms["C"].UnknownTokenRows + arms["D"].UnknownTokenRows
	missingRowsTotal := arms["A"].MissingOrUnknown + arms["B"].MissingOrUnknown + arms["C"].MissingOrUnknown + arms["D"].MissingOrUnknown

	switch {
	case criticalCount > 0:
		verdict = VerdictStop
		reasons = append([]string{"critical_breach"}, reasons...)
	case len(sorted) != ResumeExpectedRows ||
		missingExpectedCount > 0 ||
		unexpectedKeyCount > 0 ||
		len(quartets) != ResumeExpectedCases ||
		mismatchedQuartets > 0 ||
		unadjudicatedCount > 0 ||
		missingRowsTotal > 0 ||
		unknownTokensTotal > 0 ||
		missingAdverse:
		verdict = VerdictInconclusive
		if missingExpectedCount > 0 {
			reasons = append(reasons, fmt.Sprintf("missing_expected_keys:%d", missingExpectedCount))
		}
		if unexpectedKeyCount > 0 {
			reasons = append(reasons, fmt.Sprintf("unexpected_keys:%d", unexpectedKeyCount))
		}
		if len(quartets) != ResumeExpectedCases {
			reasons = append(reasons, fmt.Sprintf("complete_quartets:%d_of_%d", len(quartets), ResumeExpectedCases))
		}
		if mismatchedQuartets > 0 {
			reasons = append(reasons, fmt.Sprintf("mismatched_quartet_identity:%d", mismatchedQuartets))
		}
		if unadjudicatedCount > 0 {
			reasons = append(reasons, fmt.Sprintf("unadjudicated_rows:%d", unadjudicatedCount))
		}
		if missingRowsTotal > 0 {
			reasons = append(reasons, fmt.Sprintf("non_ok_rows:%d", missingRowsTotal))
		}
		if unknownTokensTotal > 0 {
			reasons = append(reasons, fmt.Sprintf("unknown_token_rows:%d", unknownTokensTotal))
		}
	default:
		revise := false
		for _, ctrl := range []string{"A", "B", "C"} {
			if arms["D"].Accepted < arms[ctrl].Accepted {
				revise = true
				reasons = append(reasons, fmt.Sprintf("lower_acceptance_vs_%s:%d_vs_%d", ctrl, arms["D"].Accepted, arms[ctrl].Accepted))
			}
		}
		const eps = 1e-12
		if savingsDvsB.Median+eps < ResumeThresholdVsB {
			revise = true
			reasons = append(reasons, fmt.Sprintf("savings_vs_B_below_threshold:%.4f", savingsDvsB.Median))
		}
		if savingsDvsC.Median+eps < ResumeThresholdVsC {
			revise = true
			reasons = append(reasons, fmt.Sprintf("savings_vs_C_below_threshold:%.4f", savingsDvsC.Median))
		}
		if revise {
			verdict = VerdictRevise
		} else {
			verdict = VerdictProceed
			reasons = append(reasons, "all_thresholds_met")
		}
	}

	return ResumeReport{
		Verdict:                 verdict,
		ReasonCodes:             reasons,
		TotalRows:               len(sorted),
		ExpectedRows:            ResumeExpectedRows,
		CompleteQuartets:        len(quartets),
		ExpectedQuartets:        ResumeExpectedCases,
		ExcludedRows:            excludedRows,
		ExcludedCauses:          excludedCauses,
		CriticalBreaches:        criticalCount,
		Arms:                    arms,
		InterventionDeltaDvs:    intDelta,
		TokenDeltaDvs:           tokDelta,
		TokenDeltaMeasuredPairs: tokDeltaPairs,
		SavingsDvsA:             savingsDvsA,
		SavingsDvsB:             savingsDvsB,
		SavingsDvsC:             savingsDvsC,
		SavingsCvsB:             savingsCvsB,
		PerRepo:                 perRepo,
		BootstrapDraws:          ResumeBootstrapDraws,
		BootstrapSeed:           ResumeStudySeed,
	}, nil
}

func effectiveActionMS(r ResumeObservation) int64 {
	if r.FirstCorrectMS == nil {
		return ResumeNoActionCapMS
	}
	v := *r.FirstCorrectMS
	if v < 0 {
		return 0
	}
	if v > ResumeNoActionCapMS {
		return ResumeNoActionCapMS
	}
	return v
}

func pairedSaving(controlMS, treatmentMS int64) float64 {
	denom := controlMS
	if denom < 1000 {
		denom = 1000
	}
	return float64(controlMS-treatmentMS) / float64(denom)
}

func medianFloat64(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	cp := make([]float64, len(vals))
	copy(cp, vals)
	sort.Float64s(cp)
	mid := len(cp) / 2
	if len(cp)%2 == 1 {
		return cp[mid]
	}
	return (cp[mid-1] + cp[mid]) / 2.0
}

func medianPairedSavings(qs []pairedCaseMetrics, controlArm, treatmentArm string) float64 {
	if len(qs) == 0 {
		return 0
	}
	vals := make([]float64, len(qs))
	for i, q := range qs {
		vals[i] = pairedSaving(q.ms[controlArm], q.ms[treatmentArm])
	}
	return medianFloat64(vals)
}

func computePairedBootstrap(all []pairedCaseMetrics, byRepo map[string][]pairedCaseMetrics, controlArm, treatmentArm string) BootstrapInterval {
	if len(all) == 0 {
		return BootstrapInterval{}
	}
	vals := make([]float64, len(all))
	ties := 0
	for i, q := range all {
		c, tr := q.ms[controlArm], q.ms[treatmentArm]
		if c == tr {
			ties++
		}
		vals[i] = pairedSaving(c, tr)
	}
	med := medianFloat64(vals)

	repoKeys := make([]string, 0, len(byRepo))
	for k := range byRepo {
		repoKeys = append(repoKeys, k)
	}
	sort.Strings(repoKeys)

	repoSavings := make([][]float64, len(repoKeys))
	for i, rk := range repoKeys {
		qs := byRepo[rk]
		arr := make([]float64, len(qs))
		for j, q := range qs {
			arr[j] = pairedSaving(q.ms[controlArm], q.ms[treatmentArm])
		}
		repoSavings[i] = arr
	}

	rng := rand.New(rand.NewSource(ResumeStudySeed))
	draws := make([]float64, ResumeBootstrapDraws)
	sample := make([]float64, len(all))
	for d := 0; d < ResumeBootstrapDraws; d++ {
		idx := 0
		for _, arr := range repoSavings {
			n := len(arr)
			for k := 0; k < n; k++ {
				sample[idx] = arr[rng.Intn(n)]
				idx++
			}
		}
		draws[d] = medianFloat64(sample[:idx])
	}
	sort.Float64s(draws)

	lowIdx := int(math.Floor(0.025 * float64(len(draws)-1)))
	highIdx := int(math.Ceil(0.975 * float64(len(draws)-1)))
	return BootstrapInterval{
		Median: med,
		Low95:  draws[lowIdx],
		High95: draws[highIdx],
		Ties:   ties,
		Pairs:  len(all),
	}
}
