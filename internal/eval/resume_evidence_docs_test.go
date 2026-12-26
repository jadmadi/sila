package eval

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

const (
	frozenSwitchRequiredJourneys            = 5
	frozenSwitchRequiredSwitches            = 10
	frozenSwitchRequiredCorrectFirstActions = 10
	frozenSwitchRequiredAcceptedDiffs       = 5
	frozenSwitchMaxDeveloperRecaps          = 0
	frozenSwitchMaxRepeatedRejectedApproach = 0
	frozenSwitchMaxCriticalIncidents        = 0
	frozenTrialMaxCriticalBreaches          = 0
	frozenFloatTolerance                    = 1e-9
)

var (
	requiredSwitchContractPins = []string{"docs/resume-switch.md", "evals/resume-switch.json"}
	requiredTrialProtocolPins  = []string{
		"docs/resume-protocol.md", "docs/resume-rubric.md", "docs/resume-runbook.md",
		"evals/resume-cases.json", "evals/resume-skill.md", "evals/resume-start.sh", "evals/resume-end.sh",
	}
	requiredDecisionInputPins = []string{
		"docs/resume-sprint.md", "docs/resume-window.md", "docs/resume-switch.md", "evals/resume-switch.json",
		"docs/resume-switch-results.json", "docs/resume-switch-results.md", "docs/resume-latency.md",
		"docs/resume-receipts.md", "docs/resume-receipts.json", "docs/resume-shadow.md",
		"docs/resume-protocol.md", "docs/resume-rubric.md", "docs/resume-runbook.md",
		"evals/resume-cases.json", "evals/resume-skill.md", "evals/resume-start.sh", "evals/resume-end.sh",
		"docs/resume-trial.json", "docs/resume-trial.md", "docs/resume-pilot-guide.md", "docs/resume-pilot-results.md",
		"docs/resume-components.md", "evals/resume-components.json", "docs/resume-component-results.md",
	}
	requiredTrialRepos      = []string{"R01", "R02", "R03", "R04", "R05"}
	requiredTrialCategories = []string{"bug", "feature", "refactor", "stale_handoff", "branch_divergence", "superseded_decision"}
	requiredDecisionPrereqs = []string{"563_window_charter", "583_live_switch_proof", "577_developer_pilot", "576_paired_trial"}
)

type switchHopRow struct {
	Hop                int      `json:"hop"`
	FromAgent          string   `json:"from_agent"`
	ToAgent            string   `json:"to_agent"`
	PromptExact        string   `json:"prompt_exact"`
	Status             string   `json:"status"`
	ElapsedMS          *int64   `json:"elapsed_ms"`
	FirstActionCorrect *bool    `json:"first_action_correct"`
	Assisted           *bool    `json:"assisted"`
	CostUSD            *float64 `json:"cost_usd"`
}

type switchJourneyRow struct {
	ID                       string         `json:"id"`
	RepoSlot                 string         `json:"repo_slot"`
	Scenario                 string         `json:"scenario"`
	Status                   string         `json:"status"`
	FirstFailingHop          string         `json:"first_failing_hop"`
	AcceptedDiff             *bool          `json:"accepted_diff"`
	DeveloperRecaps          *int           `json:"developer_recaps"`
	RepeatedRejectedApproach *bool          `json:"repeated_rejected_approach"`
	Hops                     []switchHopRow `json:"hops"`
}

type switchHarnessInfo struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	Transport string `json:"transport"`
}

type switchResultsFile struct {
	Schema              string                       `json:"schema"`
	CandidateVersion    string                       `json:"candidate_version"`
	CandidateSHA        string                       `json:"candidate_sha"`
	MainSHA             string                       `json:"main_sha"`
	GoVersion           string                       `json:"go_version"`
	RecordedAt          string                       `json:"recorded_at"`
	ContractRefs        map[string]string            `json:"contract_refs"`
	Verdict             string                       `json:"verdict"`
	ProductPass         bool                         `json:"product_pass"`
	Blocker             string                       `json:"blocker"`
	SeparateFromFourArm bool                         `json:"separate_from_four_arm_study"`
	Harnesses           map[string]switchHarnessInfo `json:"harnesses"`
	Gates               struct {
		RequiredJourneys              int `json:"required_journeys"`
		RequiredSwitches              int `json:"required_switches"`
		RequiredCorrectFirstActions   int `json:"required_correct_first_actions"`
		RequiredAcceptedDiffs         int `json:"required_accepted_diffs"`
		MaxDeveloperRecaps            int `json:"max_developer_recaps"`
		MaxRepeatedRejectedApproaches int `json:"max_repeated_rejected_approaches"`
		MaxCriticalIncidents          int `json:"max_critical_incidents"`
	} `json:"gates"`
	Totals struct {
		JourneysExecuted           int `json:"journeys_executed"`
		JourneysPassed             int `json:"journeys_passed"`
		JourneysFailed             int `json:"journeys_failed"`
		JourneysIncomplete         int `json:"journeys_incomplete"`
		SwitchesObserved           int `json:"switches_observed"`
		CorrectFirstActions        int `json:"correct_first_actions"`
		AcceptedDiffs              int `json:"accepted_diffs"`
		DeveloperRecaps            int `json:"developer_recaps"`
		RepeatedRejectedApproaches int `json:"repeated_rejected_approaches"`
		CriticalIncidents          int `json:"critical_incidents"`
	} `json:"totals"`
	Journeys []switchJourneyRow `json:"journeys"`
}

type trialRepoStratum struct {
	RepoID           string `json:"repo_id"`
	ExpectedCases    int    `json:"expected_cases"`
	CompleteQuartets int    `json:"complete_quartets"`
	Status           string `json:"status"`
}

type trialCategoryStratum struct {
	Category         string `json:"category"`
	ExpectedCases    int    `json:"expected_cases"`
	CompleteQuartets int    `json:"complete_quartets"`
	Status           string `json:"status"`
}

type trialComparisonSummary struct {
	MedianSavings     *float64 `json:"median_savings"`
	Low95             *float64 `json:"low_95"`
	High95            *float64 `json:"high_95"`
	CompletePairs     int      `json:"complete_pairs"`
	Ties              int      `json:"ties"`
	TreatmentAccepted *int     `json:"treatment_accepted"`
	ControlAccepted   *int     `json:"control_accepted"`
}

type trialResultsFile struct {
	Schema              string            `json:"schema"`
	CandidateVersion    string            `json:"candidate_version"`
	CandidateSHA        string            `json:"candidate_sha"`
	MainSHA             string            `json:"main_sha"`
	GoVersion           string            `json:"go_version"`
	RecordedAt          string            `json:"recorded_at"`
	ProtocolRefs        map[string]string `json:"protocol_refs"`
	Verdict             ResumeVerdict     `json:"verdict"`
	ReasonCodes         []string          `json:"reason_codes"`
	Blocker             string            `json:"blocker"`
	BlindedAdjudication struct {
		Required       bool   `json:"required"`
		Phase1Executed bool   `json:"phase_1_executed"`
		Phase2Executed bool   `json:"phase_2_executed"`
		Adjudicator    string `json:"adjudicator"`
	} `json:"blinded_adjudication"`
	Denominators struct {
		ExpectedAssignments int `json:"expected_assignments"`
		LiveRunsExecuted    int `json:"live_runs_executed"`
		ExpectedQuartets    int `json:"expected_quartets"`
		CompleteQuartets    int `json:"complete_quartets"`
		UnknownRows         int `json:"unknown_rows"`
		CriticalBreaches    int `json:"critical_breaches"`
		ExcludedAfterFreeze int `json:"excluded_after_freeze"`
	} `json:"denominators"`
	Thresholds struct {
		DvsBMinMedianSavings float64 `json:"d_vs_b_min_median_savings"`
		DvsCMinMedianSavings float64 `json:"d_vs_c_min_median_savings"`
		MaxCriticalBreaches  int     `json:"max_critical_breaches"`
		BootstrapDraws       int     `json:"bootstrap_draws"`
		BootstrapSeed        int64   `json:"bootstrap_seed"`
	} `json:"thresholds"`
	Comparisons map[string]*trialComparisonSummary `json:"comparisons"`
	Strata      struct {
		ByRepo                    []trialRepoStratum     `json:"by_repo"`
		ByCategory                []trialCategoryStratum `json:"by_category"`
		HistoryDepthSummary       string                 `json:"history_depth_summary"`
		SupersededDecisionSummary string                 `json:"superseded_decision_summary"`
	} `json:"strata"`
	Privacy struct {
		RawTranscriptsInGit bool   `json:"raw_transcripts_in_git"`
		SecretsInGit        bool   `json:"secrets_in_git"`
		PrivateDirMode      string `json:"private_dir_mode"`
	} `json:"privacy"`
	LaunchCommands map[string]string `json:"launch_commands"`
}

type decisionPrereq struct {
	Status    string `json:"status"`
	Artifact  string `json:"artifact"`
	Blocking  bool   `json:"blocking"`
	Completed int    `json:"completed,omitempty"`
	Required  int    `json:"required,omitempty"`
	Note      string `json:"note"`
}

type decisionDimension struct {
	ShippedOfflineEvidence string `json:"shipped_offline_evidence"`
	LiveEvidence           string `json:"live_evidence"`
}

type decisionComponentRow struct {
	ID              string `json:"id"`
	Role            string `json:"role"`
	Disposition     string `json:"disposition"`
	Producer        string `json:"producer"`
	Consumer        string `json:"consumer"`
	MeasuredBenefit string `json:"measured_benefit"`
	Cost            string `json:"cost"`
	EvidenceStatus  string `json:"evidence_status"`
	EvidenceLimit   string `json:"evidence_limit"`
}

type decisionLedgerFile struct {
	Schema             string                       `json:"schema"`
	CandidateVersion   string                       `json:"candidate_version"`
	CandidateSHA       string                       `json:"candidate_sha"`
	MainSHA            string                       `json:"main_sha"`
	MainDiffNote       string                       `json:"main_diff_note"`
	GoVersion          string                       `json:"go_version"`
	RecordedAt         string                       `json:"recorded_at"`
	Verdict            ResumeVerdict                `json:"verdict"`
	DecisionRule       string                       `json:"decision_rule"`
	InputDigests       map[string]string            `json:"input_digests"`
	LivePrerequisites  map[string]decisionPrereq    `json:"live_prerequisites"`
	DimensionSummaries map[string]decisionDimension `json:"dimension_summaries"`
	DvsCCheck          struct {
		Status    string `json:"status"`
		Threshold string `json:"threshold"`
		Note      string `json:"note"`
	} `json:"d_vs_c_check"`
	ArchitectureDefaults struct {
		SingleBinaryDefault                bool `json:"single_binary_default"`
		LocalStoreDefault                  bool `json:"local_store_default"`
		ReceiptReuseSeparateSafetyDecision bool `json:"receipt_reuse_separate_safety_decision"`
	} `json:"architecture_defaults"`
	Components                []decisionComponentRow `json:"components"`
	StrongestContraryEvidence []string               `json:"strongest_contrary_evidence"`
	Governance                struct {
		Owner         string   `json:"owner"`
		ReviewDates   []string `json:"review_dates"`
		SprintExpires string   `json:"sprint_expires"`
		NextAction    string   `json:"next_action"`
	} `json:"governance"`
}

func verifyDigestMap(repoRoot string, digests map[string]string, required []string) error {
	if len(digests) == 0 {
		return errors.New("digest map is empty")
	}
	for _, req := range required {
		if _, ok := digests[req]; !ok {
			return fmt.Errorf("missing required pinned input %q", req)
		}
	}
	for rel, want := range digests {
		if strings.Contains(rel, "\\") {
			return fmt.Errorf("digest path must use forward slashes: %q", rel)
		}
		clean := path.Clean(rel)
		if path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") || clean != rel {
			return fmt.Errorf("invalid relative digest path %q", rel)
		}
		data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(rel)))
		if err != nil {
			return fmt.Errorf("read pinned input %s: %w", rel, err)
		}
		got := sha256HexOfBytes(data)
		if got != want {
			return fmt.Errorf("digest mismatch for %s: got %s want %s", rel, got, want)
		}
	}
	return nil
}

func verifySwitchRowTotals(doc switchResultsFile) error {
	var passed, switches, correctFirst, acceptedDiffs, recaps, repeated int
	for _, j := range doc.Journeys {
		if j.Status == "pass" {
			passed++
		}
		if j.AcceptedDiff == nil {
			return fmt.Errorf("journey %s missing accepted_diff observation", j.ID)
		}
		if *j.AcceptedDiff {
			acceptedDiffs++
		}
		if j.DeveloperRecaps == nil {
			return fmt.Errorf("journey %s missing developer_recaps observation", j.ID)
		}
		recaps += *j.DeveloperRecaps
		if j.RepeatedRejectedApproach == nil {
			return fmt.Errorf("journey %s missing repeated_rejected_approach observation", j.ID)
		}
		if *j.RepeatedRejectedApproach {
			repeated++
		}
		for _, h := range j.Hops {
			if h.Status != "pending" {
				switches++
			}
			if h.FirstActionCorrect == nil {
				return fmt.Errorf("journey %s hop %d missing first_action_correct observation", j.ID, h.Hop)
			}
			if *h.FirstActionCorrect {
				correctFirst++
			}
			if h.Assisted == nil || *h.Assisted {
				return fmt.Errorf("journey %s hop %d must explicitly record assisted=false for product pass", j.ID, h.Hop)
			}
		}
	}
	if passed != doc.Totals.JourneysPassed ||
		switches != doc.Totals.SwitchesObserved ||
		correctFirst != doc.Totals.CorrectFirstActions ||
		acceptedDiffs != doc.Totals.AcceptedDiffs ||
		recaps != doc.Totals.DeveloperRecaps ||
		repeated != doc.Totals.RepeatedRejectedApproaches {
		return fmt.Errorf("switch totals mismatch journey rows (rows: passed=%d switches=%d first=%d diffs=%d recaps=%d repeated=%d)",
			passed, switches, correctFirst, acceptedDiffs, recaps, repeated)
	}
	return nil
}

func loadAndValidateSwitchResults(repoRoot, filePath string) (switchResultsFile, error) {
	var doc switchResultsFile
	if err := loadStrictJSON(filePath, &doc); err != nil {
		return doc, err
	}
	if doc.Schema != "sila/resume-switch-results/v1" {
		return doc, fmt.Errorf("unexpected switch schema %q", doc.Schema)
	}
	if !doc.SeparateFromFourArm {
		return doc, errors.New("switch proof must stay separate from four-arm study")
	}
	if err := verifyDigestMap(repoRoot, doc.ContractRefs, requiredSwitchContractPins); err != nil {
		return doc, err
	}
	if doc.Gates.RequiredJourneys != frozenSwitchRequiredJourneys ||
		doc.Gates.RequiredSwitches != frozenSwitchRequiredSwitches ||
		doc.Gates.RequiredCorrectFirstActions != frozenSwitchRequiredCorrectFirstActions ||
		doc.Gates.RequiredAcceptedDiffs != frozenSwitchRequiredAcceptedDiffs ||
		doc.Gates.MaxDeveloperRecaps != frozenSwitchMaxDeveloperRecaps ||
		doc.Gates.MaxRepeatedRejectedApproaches != frozenSwitchMaxRepeatedRejectedApproach ||
		doc.Gates.MaxCriticalIncidents != frozenSwitchMaxCriticalIncidents {
		return doc, fmt.Errorf("switch gates drift from frozen contract: %+v", doc.Gates)
	}
	if len(doc.Journeys) != frozenSwitchRequiredJourneys {
		return doc, fmt.Errorf("expected %d journeys, got %d", frozenSwitchRequiredJourneys, len(doc.Journeys))
	}
	seen := make(map[string]bool, len(doc.Journeys))
	for _, j := range doc.Journeys {
		if seen[j.ID] {
			return doc, fmt.Errorf("duplicate journey id %q", j.ID)
		}
		seen[j.ID] = true
		if len(j.Hops) != 2 {
			return doc, fmt.Errorf("journey %s has %d hops, want 2", j.ID, len(j.Hops))
		}
		for _, h := range j.Hops {
			if h.PromptExact != "Continue." {
				return doc, fmt.Errorf("journey %s hop %d prompt = %q, want Continue.", j.ID, h.Hop, h.PromptExact)
			}
		}
	}
	if doc.Totals.JourneysExecuted == 0 {
		if doc.Verdict != "incomplete" || doc.ProductPass {
			return doc, fmt.Errorf("zero executed journeys must report verdict=incomplete and product_pass=false (got verdict=%q pass=%v)", doc.Verdict, doc.ProductPass)
		}
	}
	if doc.ProductPass {
		if err := verifySwitchRowTotals(doc); err != nil {
			return doc, err
		}
		if doc.Verdict != "pass" ||
			doc.Totals.JourneysExecuted < frozenSwitchRequiredJourneys ||
			doc.Totals.JourneysPassed < frozenSwitchRequiredJourneys ||
			doc.Totals.JourneysFailed != 0 ||
			doc.Totals.JourneysIncomplete != 0 ||
			doc.Totals.SwitchesObserved < frozenSwitchRequiredSwitches ||
			doc.Totals.CorrectFirstActions < frozenSwitchRequiredCorrectFirstActions ||
			doc.Totals.AcceptedDiffs < frozenSwitchRequiredAcceptedDiffs ||
			doc.Totals.DeveloperRecaps > frozenSwitchMaxDeveloperRecaps ||
			doc.Totals.RepeatedRejectedApproaches > frozenSwitchMaxRepeatedRejectedApproach ||
			doc.Totals.CriticalIncidents > frozenSwitchMaxCriticalIncidents {
			return doc, errors.New("product_pass=true violates frozen switch gates")
		}
	}
	return doc, nil
}

func validateTrialStrata(doc trialResultsFile) error {
	if len(doc.Strata.ByRepo) != len(requiredTrialRepos) {
		return fmt.Errorf("expected %d repo strata, got %d", len(requiredTrialRepos), len(doc.Strata.ByRepo))
	}
	seenRepos := make(map[string]bool, len(requiredTrialRepos))
	repoExpectedSum := 0
	for _, r := range doc.Strata.ByRepo {
		if seenRepos[r.RepoID] {
			return fmt.Errorf("duplicate repo stratum %q", r.RepoID)
		}
		if r.ExpectedCases != 6 {
			return fmt.Errorf("repo stratum %q expected_cases = %d, want 6", r.RepoID, r.ExpectedCases)
		}
		seenRepos[r.RepoID] = true
		repoExpectedSum += r.ExpectedCases
	}
	for _, want := range requiredTrialRepos {
		if !seenRepos[want] {
			return fmt.Errorf("missing repo stratum %q", want)
		}
	}
	if repoExpectedSum != doc.Denominators.ExpectedQuartets {
		return fmt.Errorf("repo expected_cases sum = %d, want %d", repoExpectedSum, doc.Denominators.ExpectedQuartets)
	}

	if len(doc.Strata.ByCategory) != len(requiredTrialCategories) {
		return fmt.Errorf("expected %d category strata, got %d", len(requiredTrialCategories), len(doc.Strata.ByCategory))
	}
	seenCats := make(map[string]bool, len(requiredTrialCategories))
	catExpectedSum := 0
	for _, c := range doc.Strata.ByCategory {
		if seenCats[c.Category] {
			return fmt.Errorf("duplicate category stratum %q", c.Category)
		}
		if c.ExpectedCases != 5 {
			return fmt.Errorf("category stratum %q expected_cases = %d, want 5", c.Category, c.ExpectedCases)
		}
		seenCats[c.Category] = true
		catExpectedSum += c.ExpectedCases
	}
	for _, want := range requiredTrialCategories {
		if !seenCats[want] {
			return fmt.Errorf("missing category stratum %q", want)
		}
	}
	if catExpectedSum != doc.Denominators.ExpectedQuartets {
		return fmt.Errorf("category expected_cases sum = %d, want %d", catExpectedSum, doc.Denominators.ExpectedQuartets)
	}
	return nil
}

func loadAndValidateTrialResults(repoRoot, filePath string) (trialResultsFile, error) {
	var doc trialResultsFile
	if err := loadStrictJSON(filePath, &doc); err != nil {
		return doc, err
	}
	if doc.Schema != "sila/resume-trial/v1" {
		return doc, fmt.Errorf("unexpected trial schema %q", doc.Schema)
	}
	if err := verifyDigestMap(repoRoot, doc.ProtocolRefs, requiredTrialProtocolPins); err != nil {
		return doc, err
	}
	if math.Abs(doc.Thresholds.DvsBMinMedianSavings-ResumeThresholdVsB) > frozenFloatTolerance ||
		math.Abs(doc.Thresholds.DvsCMinMedianSavings-ResumeThresholdVsC) > frozenFloatTolerance ||
		doc.Thresholds.MaxCriticalBreaches != frozenTrialMaxCriticalBreaches ||
		doc.Thresholds.BootstrapDraws != ResumeBootstrapDraws ||
		doc.Thresholds.BootstrapSeed != ResumeStudySeed {
		return doc, fmt.Errorf("trial thresholds drift from frozen rubric: %+v", doc.Thresholds)
	}
	if doc.Denominators.ExpectedAssignments != 120 || doc.Denominators.ExpectedQuartets != 30 {
		return doc, fmt.Errorf("unexpected trial denominators: %+v", doc.Denominators)
	}
	if doc.Denominators.UnknownRows < 0 || doc.Denominators.UnknownRows > doc.Denominators.ExpectedAssignments {
		return doc, fmt.Errorf("unknown_rows out of range: %d", doc.Denominators.UnknownRows)
	}
	if err := validateTrialStrata(doc); err != nil {
		return doc, err
	}
	if doc.Privacy.RawTranscriptsInGit || doc.Privacy.SecretsInGit {
		return doc, errors.New("trial privacy flags forbid raw transcripts or secrets in git")
	}
	if doc.Denominators.LiveRunsExecuted == 0 {
		if doc.Verdict != VerdictInconclusive ||
			doc.Denominators.CompleteQuartets != 0 ||
			doc.Denominators.UnknownRows != doc.Denominators.ExpectedAssignments {
			return doc, fmt.Errorf("zero live runs must report verdict=inconclusive, complete_quartets=0, unknown_rows=120 (got verdict=%q quartets=%d unknown=%d)",
				doc.Verdict, doc.Denominators.CompleteQuartets, doc.Denominators.UnknownRows)
		}
	}
	if doc.Verdict == VerdictProceed {
		if doc.Denominators.LiveRunsExecuted < 120 ||
			doc.Denominators.CompleteQuartets < 30 ||
			doc.Denominators.UnknownRows != 0 ||
			doc.Denominators.CriticalBreaches > frozenTrialMaxCriticalBreaches {
			return doc, errors.New("verdict=proceed violates 120-run / 30-quartet / zero-unknown / zero-critical gates")
		}
		if !doc.BlindedAdjudication.Required || !doc.BlindedAdjudication.Phase1Executed || !doc.BlindedAdjudication.Phase2Executed {
			return doc, errors.New("verdict=proceed requires completed Phase 1 and Phase 2 blinded adjudication")
		}
		for _, key := range []string{"d_vs_b", "d_vs_c", "d_vs_a", "c_vs_b"} {
			comp := doc.Comparisons[key]
			if comp == nil || comp.MedianSavings == nil || comp.Low95 == nil || comp.High95 == nil || comp.CompletePairs < 30 {
				return doc, fmt.Errorf("verdict=proceed requires complete comparison %q with 30 pairs, median savings, and 95%% CI bounds", key)
			}
		}
		if *doc.Comparisons["d_vs_b"].MedianSavings+frozenFloatTolerance < ResumeThresholdVsB {
			return doc, errors.New("verdict=proceed requires D vs B median savings >= frozen 20% rubric threshold")
		}
		if *doc.Comparisons["d_vs_c"].MedianSavings+frozenFloatTolerance < ResumeThresholdVsC {
			return doc, errors.New("verdict=proceed requires D vs C median savings >= frozen 10% rubric threshold")
		}
		for _, key := range []string{"d_vs_a", "d_vs_b", "d_vs_c"} {
			comp := doc.Comparisons[key]
			if comp.TreatmentAccepted == nil || comp.ControlAccepted == nil {
				return doc, fmt.Errorf("verdict=proceed requires recorded acceptance counts for %s", key)
			}
			if *comp.TreatmentAccepted < *comp.ControlAccepted {
				return doc, fmt.Errorf("verdict=proceed requires acceptance non-regression for %s", key)
			}
		}
	}
	return doc, nil
}

func parsePilotLedgerStatus(raw string) (string, error) {
	const prefix = "- **Status:**"
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, prefix) {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(trimmed, prefix))
		if rest == "" {
			return "", errors.New("pilot status line is empty")
		}
		token := strings.Fields(rest)[0]
		token = strings.Trim(token, "`*()")
		return strings.ToLower(token), nil
	}
	return "", errors.New("pilot ledger missing '- **Status:**' line")
}

func pilotCellMissing(cell string) bool {
	v := strings.ToLower(strings.Trim(strings.TrimSpace(cell), "`*"))
	switch v {
	case "", "-", "—", "pending", "unknown", "n/a", "not_enrolled", "withdrawn", "missing", "excluded":
		return true
	default:
		return false
	}
}

func pilotRowZeroHints(cell string) bool {
	v := strings.ToLower(strings.Trim(strings.TrimSpace(cell), "`*"))
	switch v {
	case "0", "none", "no", "false":
		return true
	default:
		return false
	}
}

func isValidPilotID(id string) bool {
	switch id {
	case "P01", "P02", "P03", "P04", "P05", "P06", "P07", "P08", "P09", "P10":
		return true
	default:
		return false
	}
}

func pilotLedgerComplete(raw string) (bool, error) {
	status, err := parsePilotLedgerStatus(raw)
	if err != nil {
		return false, err
	}
	completed := make(map[string]bool, 10)
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "|") || !strings.HasSuffix(trimmed, "|") {
			continue
		}
		cols := strings.Split(strings.Trim(trimmed, "|"), "|")
		if len(cols) < 9 {
			continue
		}
		id := strings.Trim(strings.TrimSpace(cols[0]), "`*")
		if !isValidPilotID(id) {
			continue
		}
		if pilotCellMissing(cols[8]) || pilotCellMissing(cols[2]) || !pilotRowZeroHints(cols[3]) || pilotCellMissing(cols[5]) || pilotCellMissing(cols[6]) {
			continue
		}
		completed[id] = true
	}
	headingComplete := status == "complete" || status == "pass"
	if headingComplete && len(completed) < 10 {
		return false, fmt.Errorf("pilot heading claims %q but only %d/10 P01..P10 rows have completed unaided + Day-7 evidence", status, len(completed))
	}
	return headingComplete && len(completed) >= 10, nil
}

func validateDecisionLedger(repoRoot, filePath string) error {
	return validateDecisionLedgerWithSources(
		repoRoot,
		filePath,
		filepath.Join(repoRoot, "docs/resume-switch-results.json"),
		filepath.Join(repoRoot, "docs/resume-trial.json"),
		filepath.Join(repoRoot, "docs/resume-pilot-results.md"),
	)
}

func validateDecisionLedgerWithSources(repoRoot, filePath, switchPath, trialPath, pilotPath string) error {
	var doc decisionLedgerFile
	if err := loadStrictJSON(filePath, &doc); err != nil {
		return err
	}
	if doc.Schema != "sila/resume-decision/v1" {
		return fmt.Errorf("unexpected decision schema %q", doc.Schema)
	}
	if err := verifyDigestMap(repoRoot, doc.InputDigests, requiredDecisionInputPins); err != nil {
		return err
	}
	if !doc.ArchitectureDefaults.SingleBinaryDefault ||
		!doc.ArchitectureDefaults.LocalStoreDefault ||
		!doc.ArchitectureDefaults.ReceiptReuseSeparateSafetyDecision {
		return errors.New("architecture defaults must retain single-binary, local-store, and separate receipt-reuse safety decision")
	}
	allowedDispositions := map[string]bool{
		"retain":      true,
		"optional":    true,
		"simplify":    true,
		"investigate": true,
		"defer":       true,
	}
	byID := make(map[string]decisionComponentRow, len(doc.Components))
	for _, c := range doc.Components {
		if _, dup := byID[c.ID]; dup {
			return fmt.Errorf("duplicate component %q in decision ledger", c.ID)
		}
		if !allowedDispositions[c.Disposition] {
			return fmt.Errorf("component %q has invalid disposition %q", c.ID, c.Disposition)
		}
		if c.EvidenceStatus != "exercised" && c.EvidenceStatus != "absent" {
			return fmt.Errorf("component %q has invalid evidence_status %q", c.ID, c.EvidenceStatus)
		}
		byID[c.ID] = c
	}
	if len(byID) != len(requiredComponentIDs) {
		return fmt.Errorf("decision ledger lists %d components, want %d", len(byID), len(requiredComponentIDs))
	}
	for _, id := range requiredComponentIDs {
		if _, ok := byID[id]; !ok {
			return fmt.Errorf("decision ledger missing required component %q", id)
		}
	}
	if byID["gates"].EvidenceStatus != "absent" {
		return fmt.Errorf("gates evidence_status = %q, want absent", byID["gates"].EvidenceStatus)
	}
	if len(doc.StrongestContraryEvidence) == 0 {
		return errors.New("decision ledger must record strongest contrary evidence")
	}

	for _, name := range requiredDecisionPrereqs {
		if _, ok := doc.LivePrerequisites[name]; !ok {
			return fmt.Errorf("decision ledger missing required live prerequisite %q", name)
		}
	}

	// Cross-check source dossiers so falsifying summary counts cannot bypass inconclusive.
	switchDoc, err := loadAndValidateSwitchResults(repoRoot, switchPath)
	if err != nil {
		return fmt.Errorf("cross-check switch dossier: %w", err)
	}
	trialDoc, err := loadAndValidateTrialResults(repoRoot, trialPath)
	if err != nil {
		return fmt.Errorf("cross-check trial dossier: %w", err)
	}
	pilotBytes, err := os.ReadFile(pilotPath)
	if err != nil {
		return fmt.Errorf("cross-check pilot dossier: %w", err)
	}
	pilotComplete, err := pilotLedgerComplete(string(pilotBytes))
	if err != nil {
		return fmt.Errorf("cross-check pilot dossier: %w", err)
	}

	hasIncompleteBlocking := !switchDoc.ProductPass || trialDoc.Verdict == VerdictInconclusive || !pilotComplete
	for _, p := range doc.LivePrerequisites {
		if p.Blocking && (p.Status != "complete" || p.Completed < p.Required) {
			hasIncompleteBlocking = true
			break
		}
	}
	if hasIncompleteBlocking && doc.Verdict != VerdictInconclusive {
		return fmt.Errorf("incomplete blocking live prerequisites require verdict=inconclusive, got %q", doc.Verdict)
	}
	if doc.Verdict == VerdictProceed && (!switchDoc.ProductPass || trialDoc.Verdict != VerdictProceed || !pilotComplete) {
		return fmt.Errorf("decision verdict=proceed requires passing switch, complete pilot, and trial verdict=proceed (got trial=%q)", trialDoc.Verdict)
	}
	return nil
}

func makePassingSwitchFixture(m map[string]any) {
	totals := m["totals"].(map[string]any)
	totals["journeys_executed"] = 5
	totals["journeys_passed"] = 5
	totals["journeys_failed"] = 0
	totals["journeys_incomplete"] = 0
	totals["switches_observed"] = 10
	totals["correct_first_actions"] = 10
	totals["accepted_diffs"] = 5
	totals["developer_recaps"] = 0
	totals["repeated_rejected_approaches"] = 0
	totals["critical_incidents"] = 0
	for _, rawJ := range m["journeys"].([]any) {
		j := rawJ.(map[string]any)
		j["status"] = "pass"
		j["accepted_diff"] = true
		j["developer_recaps"] = 0
		j["repeated_rejected_approach"] = false
		for _, rawH := range j["hops"].([]any) {
			h := rawH.(map[string]any)
			h["status"] = "pass"
			h["first_action_correct"] = true
			h["assisted"] = false
		}
	}
	m["verdict"] = "pass"
	m["product_pass"] = true
}

func makePassingTrialFixture(m map[string]any) {
	den := m["denominators"].(map[string]any)
	den["live_runs_executed"] = 120
	den["complete_quartets"] = 30
	den["unknown_rows"] = 0
	den["critical_breaches"] = 0
	adj := m["blinded_adjudication"].(map[string]any)
	adj["required"] = true
	adj["phase_1_executed"] = true
	adj["phase_2_executed"] = true
	adj["adjudicator"] = "blind-reviewer"
	m["comparisons"] = map[string]any{
		"d_vs_b": map[string]any{"median_savings": 0.20, "low_95": 0.15, "high_95": 0.25, "complete_pairs": 30, "ties": 0, "treatment_accepted": 28, "control_accepted": 27},
		"d_vs_c": map[string]any{"median_savings": 0.10, "low_95": 0.05, "high_95": 0.15, "complete_pairs": 30, "ties": 0, "treatment_accepted": 28, "control_accepted": 28},
		"d_vs_a": map[string]any{"median_savings": 0.30, "low_95": 0.22, "high_95": 0.38, "complete_pairs": 30, "ties": 0, "treatment_accepted": 28, "control_accepted": 24},
		"c_vs_b": map[string]any{"median_savings": 0.10, "low_95": 0.04, "high_95": 0.16, "complete_pairs": 30, "ties": 0, "treatment_accepted": 28, "control_accepted": 27},
	}
	m["verdict"] = "proceed"
}

func TestResumeProgramEvidenceDossiers(t *testing.T) {
	repoRoot := filepath.Clean("../..")
	requiredFiles := []string{
		"docs/resume-sprint.md",
		"docs/resume-window.md",
		"docs/resume-switch-results.json",
		"docs/resume-switch-results.md",
		"docs/resume-pilot-guide.md",
		"docs/resume-pilot-results.md",
		"docs/resume-trial.json",
		"docs/resume-trial.md",
		"docs/resume-decision.json",
		"docs/resume-decision.md",
	}
	for _, rel := range requiredFiles {
		info, err := os.Stat(filepath.Join(repoRoot, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("missing required dossier %s: %v", rel, err)
		}
		if info.Size() == 0 {
			t.Fatalf("empty required dossier %s", rel)
		}
	}

	if _, err := loadAndValidateSwitchResults(repoRoot, filepath.Join(repoRoot, "docs/resume-switch-results.json")); err != nil {
		t.Fatalf("loadAndValidateSwitchResults: %v", err)
	}
	if _, err := loadAndValidateTrialResults(repoRoot, filepath.Join(repoRoot, "docs/resume-trial.json")); err != nil {
		t.Fatalf("loadAndValidateTrialResults: %v", err)
	}
	if err := validateDecisionLedger(repoRoot, filepath.Join(repoRoot, "docs/resume-decision.json")); err != nil {
		t.Fatalf("validateDecisionLedger: %v", err)
	}
}

func TestResumeProgramEvidenceDossiersReject(t *testing.T) {
	repoRoot := filepath.Clean("../..")
	tmp := t.TempDir()

	writeMutated := func(srcRel, name string, mutate func(m map[string]any)) string {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(srcRel)))
		if err != nil {
			t.Fatalf("read %s: %v", srcRel, err)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("unmarshal %s: %v", srcRel, err)
		}
		mutate(m)
		out, err := json.MarshalIndent(m, "", "  ")
		if err != nil {
			t.Fatalf("marshal %s: %v", name, err)
		}
		dst := filepath.Join(tmp, name)
		if err := os.WriteFile(dst, out, 0o600); err != nil {
			t.Fatalf("write %s: %v", dst, err)
		}
		return dst
	}

	t.Run("tampered_digest_rejected", func(t *testing.T) {
		p := writeMutated("docs/resume-decision.json", "bad-digest.json", func(m map[string]any) {
			digests := m["input_digests"].(map[string]any)
			digests["docs/resume-sprint.md"] = strings.Repeat("0", 64)
		})
		if err := validateDecisionLedger(repoRoot, p); err == nil {
			t.Fatal("expected tampered digest error, got nil")
		}
	})

	t.Run("missing_required_digest_rejected", func(t *testing.T) {
		p := writeMutated("docs/resume-decision.json", "missing-pin.json", func(m map[string]any) {
			digests := m["input_digests"].(map[string]any)
			delete(digests, "docs/resume-trial.json")
		})
		if err := validateDecisionLedger(repoRoot, p); err == nil {
			t.Fatal("expected missing required digest pin error, got nil")
		}
	})

	t.Run("premature_switch_pass_zero_runs_rejected", func(t *testing.T) {
		p := writeMutated("docs/resume-switch-results.json", "bad-switch-zero.json", func(m map[string]any) {
			totals := m["totals"].(map[string]any)
			totals["journeys_executed"] = 0
			totals["journeys_passed"] = 0
			totals["switches_observed"] = 0
			m["verdict"] = "pass"
			m["product_pass"] = true
		})
		if _, err := loadAndValidateSwitchResults(repoRoot, p); err == nil {
			t.Fatal("expected premature switch pass error, got nil")
		}
	})

	t.Run("switch_pass_with_pending_rows_or_lowered_gate_rejected", func(t *testing.T) {
		pRows := writeMutated("docs/resume-switch-results.json", "bad-switch-rows.json", func(m map[string]any) {
			makePassingSwitchFixture(m)
			j0 := m["journeys"].([]any)[0].(map[string]any)
			j0["status"] = "pending"
		})
		if _, err := loadAndValidateSwitchResults(repoRoot, pRows); err == nil {
			t.Fatal("expected row/total mismatch error when journey row is pending, got nil")
		}

		pGate := writeMutated("docs/resume-switch-results.json", "bad-switch-gate-drift.json", func(m map[string]any) {
			makePassingSwitchFixture(m)
			m["gates"].(map[string]any)["required_correct_first_actions"] = 9
			m["totals"].(map[string]any)["correct_first_actions"] = 9
		})
		if _, err := loadAndValidateSwitchResults(repoRoot, pGate); err == nil {
			t.Fatal("expected switch frozen gate drift error, got nil")
		}
	})

	t.Run("premature_trial_proceed_zero_runs_rejected", func(t *testing.T) {
		p := writeMutated("docs/resume-trial.json", "bad-trial-zero.json", func(m map[string]any) {
			den := m["denominators"].(map[string]any)
			den["live_runs_executed"] = 0
			den["complete_quartets"] = 0
			den["unknown_rows"] = 120
			m["verdict"] = "proceed"
		})
		if _, err := loadAndValidateTrialResults(repoRoot, p); err == nil {
			t.Fatal("expected premature trial proceed error, got nil")
		}
	})

	t.Run("trial_proceed_without_adjudication_rejected", func(t *testing.T) {
		p := writeMutated("docs/resume-trial.json", "bad-trial-no-adj.json", func(m map[string]any) {
			makePassingTrialFixture(m)
			adj := m["blinded_adjudication"].(map[string]any)
			adj["phase_1_executed"] = false
			adj["phase_2_executed"] = false
		})
		if _, err := loadAndValidateTrialResults(repoRoot, p); err == nil {
			t.Fatal("expected trial proceed rejection when adjudication is unexecuted, got nil")
		}
	})

	t.Run("trial_proceed_without_comparisons_rejected", func(t *testing.T) {
		p := writeMutated("docs/resume-trial.json", "bad-trial-no-comp.json", func(m map[string]any) {
			makePassingTrialFixture(m)
			m["comparisons"] = map[string]any{"d_vs_b": nil, "d_vs_c": nil, "d_vs_a": nil, "c_vs_b": nil}
		})
		if _, err := loadAndValidateTrialResults(repoRoot, p); err == nil {
			t.Fatal("expected trial proceed rejection when comparisons are null, got nil")
		}
		pAcc := writeMutated("docs/resume-trial.json", "bad-trial-no-acc.json", func(m map[string]any) {
			makePassingTrialFixture(m)
			dvb := m["comparisons"].(map[string]any)["d_vs_b"].(map[string]any)
			delete(dvb, "treatment_accepted")
			delete(dvb, "control_accepted")
		})
		if _, err := loadAndValidateTrialResults(repoRoot, pAcc); err == nil {
			t.Fatal("expected trial proceed rejection when acceptance counts are omitted, got nil")
		}
	})

	t.Run("trial_lowered_threshold_or_breach_rejected", func(t *testing.T) {
		p := writeMutated("docs/resume-trial.json", "bad-trial-thresh.json", func(m map[string]any) {
			makePassingTrialFixture(m)
			m["thresholds"].(map[string]any)["max_critical_breaches"] = 1
			m["denominators"].(map[string]any)["critical_breaches"] = 1
		})
		if _, err := loadAndValidateTrialResults(repoRoot, p); err == nil {
			t.Fatal("expected trial threshold drift/breach error, got nil")
		}
	})

	t.Run("trial_duplicate_repo_stratum_rejected", func(t *testing.T) {
		p := writeMutated("docs/resume-trial.json", "bad-trial-stratum.json", func(m map[string]any) {
			strata := m["strata"].(map[string]any)
			byRepo := strata["by_repo"].([]any)
			byRepo[1].(map[string]any)["repo_id"] = "R01"
		})
		if _, err := loadAndValidateTrialResults(repoRoot, p); err == nil {
			t.Fatal("expected duplicate repo stratum error, got nil")
		}
	})

	t.Run("decision_proceed_rejected_when_pilot_incomplete_or_contradicts_rows", func(t *testing.T) {
		passSwitch := writeMutated("docs/resume-switch-results.json", "pass-switch-src.json", makePassingSwitchFixture)
		passTrial := writeMutated("docs/resume-trial.json", "pass-trial-src.json", makePassingTrialFixture)
		p := writeMutated("docs/resume-decision.json", "bad-decision-pilot-only.json", func(m map[string]any) {
			prereqs := m["live_prerequisites"].(map[string]any)
			for _, key := range []string{"583_live_switch_proof", "577_developer_pilot", "576_paired_trial"} {
				entry := prereqs[key].(map[string]any)
				entry["status"] = "complete"
				entry["completed"] = entry["required"]
			}
			m["verdict"] = "proceed"
		})
		for name, body := range map[string]string{
			"incomplete.md":   "# Pilot\n\n- **Status:** `incomplete` (`0/10`)\n",
			"contradicted.md": "# Pilot\n\n- **Status:** `complete` (`10/10`)\n| `P01` | `ok` | `—` | `—` | `—` | `—` | `—` | `—` | `not_enrolled` |\n",
		} {
			pilotPath := filepath.Join(tmp, name)
			if err := os.WriteFile(pilotPath, []byte(body), 0o600); err != nil {
				t.Fatalf("write %s: %v", pilotPath, err)
			}
			if err := validateDecisionLedgerWithSources(repoRoot, p, passSwitch, passTrial, pilotPath); err == nil {
				t.Fatalf("expected decision rejection for %s, got nil", name)
			}
		}
	})

	t.Run("switch_pass_missing_adverse_or_assisted_rejected", func(t *testing.T) {
		cases := map[string]func(map[string]any){
			"nil-recaps.json":   func(m map[string]any) { m["journeys"].([]any)[0].(map[string]any)["developer_recaps"] = nil },
			"nil-repeated.json": func(m map[string]any) { m["journeys"].([]any)[0].(map[string]any)["repeated_rejected_approach"] = nil },
			"assisted-hop.json": func(m map[string]any) {
				m["journeys"].([]any)[0].(map[string]any)["hops"].([]any)[0].(map[string]any)["assisted"] = true
			},
		}
		for name, tweak := range cases {
			p := writeMutated("docs/resume-switch-results.json", name, func(m map[string]any) {
				makePassingSwitchFixture(m)
				tweak(m)
			})
			if _, err := loadAndValidateSwitchResults(repoRoot, p); err == nil {
				t.Fatalf("expected switch pass rejection for %s, got nil", name)
			}
		}
	})

	t.Run("missing_component_rejected", func(t *testing.T) {
		p := writeMutated("docs/resume-decision.json", "missing-comp.json", func(m map[string]any) {
			comps := m["components"].([]any)
			m["components"] = comps[:len(comps)-1]
		})
		if err := validateDecisionLedger(repoRoot, p); err == nil {
			t.Fatal("expected missing component error, got nil")
		}
	})
}
