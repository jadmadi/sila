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
	Verdict              ResumeVerdict               `json:"verdict"`
	ReasonCodes          []string                    `json:"reason_codes"`
	TotalRows            int                         `json:"total_rows"`
	ExpectedRows         int                         `json:"expected_rows"`
	CompleteQuartets     int                         `json:"complete_quartets"`
	ExpectedQuartets     int                         `json:"expected_quartets"`
	ExcludedRows         int                         `json:"excluded_rows"`
	ExcludedCauses       map[string]int              `json:"excluded_causes"`
	CriticalBreaches     int                         `json:"critical_breaches"`
	Arms                 map[string]ResumeArmSummary `json:"arms"`
	InterventionDeltaDvs map[string]int              `json:"intervention_delta_d_vs"`
	TokenDeltaDvs        map[string]int64            `json:"token_delta_d_vs"`
	SavingsDvsA          BootstrapInterval           `json:"savings_d_vs_a"`
	SavingsDvsB          BootstrapInterval           `json:"savings_d_vs_b"`
	SavingsDvsC          BootstrapInterval           `json:"savings_d_vs_c"`
	SavingsCvsB          BootstrapInterval           `json:"savings_c_vs_b"`
	PerRepo              []ResumeRepoBreakdown       `json:"per_repo"`
	BootstrapDraws       int                         `json:"bootstrap_draws"`
	BootstrapSeed        int64                       `json:"bootstrap_seed"`
}

type pairedCaseMetrics struct {
	repoID string
	caseID string
	ms     map[string]int64
}

var requiredAdverseCategories = []string{"stale_handoff", "branch_divergence", "superseded_decision"}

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

	seenKeys := make(map[string]bool, len(sorted))
	byCase := make(map[string]map[string]ResumeObservation)
	caseRepo := make(map[string]string)
	caseCats := make(map[string]bool)
	excludedCauses := make(map[string]int)
	excludedRows := 0
	criticalCount := 0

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

		if byCase[r.CaseID] == nil {
			byCase[r.CaseID] = make(map[string]ResumeObservation, 4)
		}
		byCase[r.CaseID][r.Arm] = r
		if r.RepoID != "" {
			caseRepo[r.CaseID] = r.RepoID
		}
		if r.Category != "" {
			caseCats[strings.ToLower(strings.TrimSpace(r.Category))] = true
		}

		s := arms[r.Arm]
		s.TotalRows++
		s.TotalInterventions += r.Interventions

		if r.Critical {
			s.CriticalBreaches++
			criticalCount++
		}
		rowExcluded := false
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
		} else {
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

	// Build deterministically sorted list of complete valid quartets.
	caseIDs := make([]string, 0, len(byCase))
	for cid := range byCase {
		caseIDs = append(caseIDs, cid)
	}
	sort.Slice(caseIDs, func(i, j int) bool {
		ri, rj := caseRepo[caseIDs[i]], caseRepo[caseIDs[j]]
		if ri != rj {
			return ri < rj
		}
		return caseIDs[i] < caseIDs[j]
	})

	var quartets []pairedCaseMetrics
	repoQuartets := make(map[string][]pairedCaseMetrics)
	repoAccepted := make(map[string]map[string]int)
	for _, cid := range caseIDs {
		m := byCase[cid]
		repo := caseRepo[cid]
		if repoAccepted[repo] == nil {
			repoAccepted[repo] = map[string]int{"A": 0, "B": 0, "C": 0, "D": 0}
		}
		for _, a := range []string{"A", "B", "C", "D"} {
			if row, ok := m[a]; ok && row.Status == "ok" && row.Accepted {
				repoAccepted[repo][a]++
			}
		}
		if len(m) < 4 {
			excludedCauses["incomplete_quartet"]++
			continue
		}
		complete := true
		msByArm := make(map[string]int64, 4)
		for _, a := range []string{"A", "B", "C", "D"} {
			row := m[a]
			if row.Status != "ok" || row.TokensIn == nil || row.TokensOut == nil {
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
	tokDelta := map[string]int64{
		"A": arms["D"].TotalTokens - arms["A"].TotalTokens,
		"B": arms["D"].TotalTokens - arms["B"].TotalTokens,
		"C": arms["D"].TotalTokens - arms["C"].TotalTokens,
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
	case len(sorted) < ResumeExpectedRows || len(quartets) < ResumeExpectedCases || missingRowsTotal > 0 || unknownTokensTotal > 0 || missingAdverse:
		verdict = VerdictInconclusive
		if len(sorted) < ResumeExpectedRows {
			reasons = append(reasons, fmt.Sprintf("missing_rows:%d_of_%d", len(sorted), ResumeExpectedRows))
		}
		if len(quartets) < ResumeExpectedCases {
			reasons = append(reasons, fmt.Sprintf("incomplete_quartets:%d_of_%d", len(quartets), ResumeExpectedCases))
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
		Verdict:              verdict,
		ReasonCodes:          reasons,
		TotalRows:            len(sorted),
		ExpectedRows:         ResumeExpectedRows,
		CompleteQuartets:     len(quartets),
		ExpectedQuartets:     ResumeExpectedCases,
		ExcludedRows:         excludedRows,
		ExcludedCauses:       excludedCauses,
		CriticalBreaches:     criticalCount,
		Arms:                 arms,
		InterventionDeltaDvs: intDelta,
		TokenDeltaDvs:        tokDelta,
		SavingsDvsA:          savingsDvsA,
		SavingsDvsB:          savingsDvsB,
		SavingsDvsC:          savingsDvsC,
		SavingsCvsB:          savingsCvsB,
		PerRepo:              perRepo,
		BootstrapDraws:       ResumeBootstrapDraws,
		BootstrapSeed:        ResumeStudySeed,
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

	// Stratified paired bootstrap: resample cases with replacement within each
	// sorted repository stratum 10,000 times with frozen seed 20261217.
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
