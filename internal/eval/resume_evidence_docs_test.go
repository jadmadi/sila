package eval

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

var (
	requiredSwitchContractPins = []string{
		"docs/resume-switch.md",
		"evals/resume-switch.json",
	}
	requiredTrialProtocolPins = []string{
		"docs/resume-protocol.md",
		"docs/resume-rubric.md",
		"docs/resume-runbook.md",
		"evals/resume-cases.json",
		"evals/resume-skill.md",
		"evals/resume-start.sh",
		"evals/resume-end.sh",
	}
	requiredDecisionInputPins = []string{
		"docs/resume-sprint.md",
		"docs/resume-window.md",
		"docs/resume-switch.md",
		"evals/resume-switch.json",
		"docs/resume-switch-results.json",
		"docs/resume-switch-results.md",
		"docs/resume-latency.md",
		"docs/resume-receipts.md",
		"docs/resume-receipts.json",
		"docs/resume-shadow.md",
		"docs/resume-protocol.md",
		"docs/resume-rubric.md",
		"docs/resume-runbook.md",
		"evals/resume-cases.json",
		"evals/resume-skill.md",
		"evals/resume-start.sh",
		"evals/resume-end.sh",
		"docs/resume-trial.json",
		"docs/resume-trial.md",
		"docs/resume-pilot-guide.md",
		"docs/resume-pilot-results.md",
		"docs/resume-components.md",
		"evals/resume-components.json",
		"docs/resume-component-results.md",
	}
	requiredTrialRepos      = []string{"R01", "R02", "R03", "R04", "R05"}
	requiredTrialCategories = []string{"bug", "feature", "refactor", "stale_handoff", "branch_divergence", "superseded_decision"}
	requiredDecisionPrereqs = []string{
		"563_window_charter",
		"583_live_switch_proof",
		"577_developer_pilot",
		"576_paired_trial",
	}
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
	CompletePairs     int      `json:"complete_pairs"`
	TreatmentAccepted int      `json:"treatment_accepted"`
	ControlAccepted   int      `json:"control_accepted"`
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
	if len(doc.Journeys) != 5 {
		return doc, fmt.Errorf("expected 5 journeys, got %d", len(doc.Journeys))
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
		if doc.Verdict != "pass" ||
			doc.Totals.JourneysExecuted < doc.Gates.RequiredJourneys ||
			doc.Totals.JourneysPassed < doc.Gates.RequiredJourneys ||
			doc.Totals.JourneysFailed != 0 ||
			doc.Totals.JourneysIncomplete != 0 ||
			doc.Totals.SwitchesObserved < doc.Gates.RequiredSwitches ||
			doc.Totals.CorrectFirstActions < doc.Gates.RequiredCorrectFirstActions ||
			doc.Totals.AcceptedDiffs < doc.Gates.RequiredAcceptedDiffs ||
			doc.Totals.DeveloperRecaps > doc.Gates.MaxDeveloperRecaps ||
			doc.Totals.RepeatedRejectedApproaches > doc.Gates.MaxRepeatedRejectedApproaches ||
			doc.Totals.CriticalIncidents > doc.Gates.MaxCriticalIncidents {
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
			doc.Denominators.CriticalBreaches > doc.Thresholds.MaxCriticalBreaches {
			return doc, errors.New("verdict=proceed violates 120-run / 30-quartet / zero-unknown / zero-critical gates")
		}
		if !doc.BlindedAdjudication.Required || !doc.BlindedAdjudication.Phase1Executed || !doc.BlindedAdjudication.Phase2Executed {
			return doc, errors.New("verdict=proceed requires completed Phase 1 and Phase 2 blinded adjudication")
		}
		for _, key := range []string{"d_vs_b", "d_vs_c", "d_vs_a", "c_vs_b"} {
			comp := doc.Comparisons[key]
			if comp == nil || comp.MedianSavings == nil || comp.CompletePairs < 30 {
				return doc, fmt.Errorf("verdict=proceed requires complete comparison %q with 30 pairs and measured savings", key)
			}
		}
		if *doc.Comparisons["d_vs_b"].MedianSavings < doc.Thresholds.DvsBMinMedianSavings {
			return doc, errors.New("verdict=proceed requires D vs B median savings >= threshold")
		}
		if *doc.Comparisons["d_vs_c"].MedianSavings < doc.Thresholds.DvsCMinMedianSavings {
			return doc, errors.New("verdict=proceed requires D vs C median savings >= threshold")
		}
		for _, key := range []string{"d_vs_a", "d_vs_b", "d_vs_c"} {
			comp := doc.Comparisons[key]
			if comp.TreatmentAccepted < comp.ControlAccepted {
				return doc, fmt.Errorf("verdict=proceed requires acceptance non-regression for %s", key)
			}
		}
	}
	return doc, nil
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
	pilotIncomplete := strings.Contains(string(pilotBytes), "**Status:** **`incomplete`**")

	hasIncompleteBlocking := !switchDoc.ProductPass || trialDoc.Verdict == VerdictInconclusive || pilotIncomplete
	for _, p := range doc.LivePrerequisites {
		if p.Blocking && (p.Status != "complete" || p.Completed < p.Required) {
			hasIncompleteBlocking = true
			break
		}
	}
	if hasIncompleteBlocking && doc.Verdict != VerdictInconclusive {
		return fmt.Errorf("incomplete blocking live prerequisites require verdict=inconclusive, got %q", doc.Verdict)
	}
	return nil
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

	t.Run("switch_pass_missing_correct_first_action_rejected", func(t *testing.T) {
		p := writeMutated("docs/resume-switch-results.json", "bad-switch-gate.json", func(m map[string]any) {
			totals := m["totals"].(map[string]any)
			totals["journeys_executed"] = 5
			totals["journeys_passed"] = 5
			totals["journeys_failed"] = 0
			totals["journeys_incomplete"] = 0
			totals["switches_observed"] = 10
			totals["correct_first_actions"] = 9
			totals["accepted_diffs"] = 5
			totals["developer_recaps"] = 0
			totals["repeated_rejected_approaches"] = 0
			totals["critical_incidents"] = 0
			m["verdict"] = "pass"
			m["product_pass"] = true
		})
		if _, err := loadAndValidateSwitchResults(repoRoot, p); err == nil {
			t.Fatal("expected switch gate failure for 9/10 correct_first_actions, got nil")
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

	t.Run("trial_proceed_without_adjudication_or_comparisons_rejected", func(t *testing.T) {
		p := writeMutated("docs/resume-trial.json", "bad-trial-unmeasured.json", func(m map[string]any) {
			den := m["denominators"].(map[string]any)
			den["live_runs_executed"] = 120
			den["complete_quartets"] = 30
			den["unknown_rows"] = 0
			den["critical_breaches"] = 0
			m["verdict"] = "proceed"
		})
		if _, err := loadAndValidateTrialResults(repoRoot, p); err == nil {
			t.Fatal("expected trial proceed rejection when adjudication/comparisons are missing, got nil")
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

	t.Run("premature_decision_proceed_rejected", func(t *testing.T) {
		p := writeMutated("docs/resume-decision.json", "bad-decision.json", func(m map[string]any) {
			prereqs := m["live_prerequisites"].(map[string]any)
			for _, key := range []string{"583_live_switch_proof", "577_developer_pilot", "576_paired_trial"} {
				entry := prereqs[key].(map[string]any)
				entry["status"] = "incomplete"
				entry["completed"] = 0
			}
			m["verdict"] = "proceed"
		})
		if err := validateDecisionLedger(repoRoot, p); err == nil {
			t.Fatal("expected premature decision proceed error, got nil")
		}
	})

	t.Run("falsified_decision_prereq_summary_rejected_against_source_dossiers", func(t *testing.T) {
		zeroSwitch := writeMutated("docs/resume-switch-results.json", "zero-switch-source.json", func(m map[string]any) {
			totals := m["totals"].(map[string]any)
			totals["journeys_executed"] = 0
			totals["journeys_passed"] = 0
			totals["switches_observed"] = 0
			m["verdict"] = "incomplete"
			m["product_pass"] = false
		})
		p := writeMutated("docs/resume-decision.json", "bad-decision-spoofed.json", func(m map[string]any) {
			prereqs := m["live_prerequisites"].(map[string]any)
			for _, key := range []string{"583_live_switch_proof", "577_developer_pilot", "576_paired_trial"} {
				entry := prereqs[key].(map[string]any)
				entry["status"] = "complete"
				entry["completed"] = entry["required"]
			}
			m["verdict"] = "proceed"
		})
		err := validateDecisionLedgerWithSources(
			repoRoot,
			p,
			zeroSwitch,
			filepath.Join(repoRoot, "docs/resume-trial.json"),
			filepath.Join(repoRoot, "docs/resume-pilot-results.md"),
		)
		if err == nil {
			t.Fatal("expected falsified prerequisite summary to be rejected against incomplete source dossiers, got nil")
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
