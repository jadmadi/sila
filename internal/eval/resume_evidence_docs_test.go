package eval

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	Comparisons map[string]any `json:"comparisons"`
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

func verifyDigestMap(repoRoot string, digests map[string]string) error {
	if len(digests) == 0 {
		return errors.New("digest map is empty")
	}
	for rel, want := range digests {
		clean := filepath.Clean(rel)
		if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") || clean != rel {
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

func validateSwitchResults(repoRoot, path string) error {
	var doc switchResultsFile
	if err := loadStrictJSON(path, &doc); err != nil {
		return err
	}
	if doc.Schema != "sila/resume-switch-results/v1" {
		return fmt.Errorf("unexpected switch schema %q", doc.Schema)
	}
	if !doc.SeparateFromFourArm {
		return errors.New("switch proof must stay separate from four-arm study")
	}
	if err := verifyDigestMap(repoRoot, doc.ContractRefs); err != nil {
		return err
	}
	if len(doc.Journeys) != 5 {
		return fmt.Errorf("expected 5 journeys, got %d", len(doc.Journeys))
	}
	seen := make(map[string]bool, len(doc.Journeys))
	for _, j := range doc.Journeys {
		if seen[j.ID] {
			return fmt.Errorf("duplicate journey id %q", j.ID)
		}
		seen[j.ID] = true
		if len(j.Hops) != 2 {
			return fmt.Errorf("journey %s has %d hops, want 2", j.ID, len(j.Hops))
		}
		for _, h := range j.Hops {
			if h.PromptExact != "Continue." {
				return fmt.Errorf("journey %s hop %d prompt = %q, want Continue.", j.ID, h.Hop, h.PromptExact)
			}
		}
	}
	if doc.Totals.JourneysExecuted == 0 {
		if doc.Verdict != "incomplete" || doc.ProductPass {
			return fmt.Errorf("zero executed journeys must report verdict=incomplete and product_pass=false (got verdict=%q pass=%v)", doc.Verdict, doc.ProductPass)
		}
	}
	if doc.ProductPass {
		if doc.Verdict != "pass" ||
			doc.Totals.JourneysPassed < doc.Gates.RequiredJourneys ||
			doc.Totals.SwitchesObserved < doc.Gates.RequiredSwitches ||
			doc.Totals.CriticalIncidents > doc.Gates.MaxCriticalIncidents {
			return errors.New("product_pass=true violates switch gates")
		}
	}
	return nil
}

func validateTrialResults(repoRoot, path string) error {
	var doc trialResultsFile
	if err := loadStrictJSON(path, &doc); err != nil {
		return err
	}
	if doc.Schema != "sila/resume-trial/v1" {
		return fmt.Errorf("unexpected trial schema %q", doc.Schema)
	}
	if err := verifyDigestMap(repoRoot, doc.ProtocolRefs); err != nil {
		return err
	}
	if doc.Denominators.ExpectedAssignments != 120 || doc.Denominators.ExpectedQuartets != 30 {
		return fmt.Errorf("unexpected trial denominators: %+v", doc.Denominators)
	}
	if len(doc.Strata.ByRepo) != 5 || len(doc.Strata.ByCategory) != 6 {
		return fmt.Errorf("unexpected trial strata counts: repos=%d categories=%d", len(doc.Strata.ByRepo), len(doc.Strata.ByCategory))
	}
	if doc.Privacy.RawTranscriptsInGit || doc.Privacy.SecretsInGit {
		return errors.New("trial privacy flags forbid raw transcripts or secrets in git")
	}
	if doc.Denominators.LiveRunsExecuted == 0 {
		if doc.Verdict != VerdictInconclusive || doc.Denominators.CompleteQuartets != 0 {
			return fmt.Errorf("zero live runs must report verdict=inconclusive and complete_quartets=0 (got verdict=%q quartets=%d)", doc.Verdict, doc.Denominators.CompleteQuartets)
		}
	}
	if doc.Verdict == VerdictProceed {
		if doc.Denominators.LiveRunsExecuted < 120 || doc.Denominators.CompleteQuartets < 30 || doc.Denominators.CriticalBreaches > 0 {
			return errors.New("verdict=proceed violates 120-run / 30-quartet / zero-critical gates")
		}
	}
	return nil
}

func validateDecisionLedger(repoRoot, path string) error {
	var doc decisionLedgerFile
	if err := loadStrictJSON(path, &doc); err != nil {
		return err
	}
	if doc.Schema != "sila/resume-decision/v1" {
		return fmt.Errorf("unexpected decision schema %q", doc.Schema)
	}
	if err := verifyDigestMap(repoRoot, doc.InputDigests); err != nil {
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
	hasIncompleteBlocking := false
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

	if err := validateSwitchResults(repoRoot, filepath.Join(repoRoot, "docs/resume-switch-results.json")); err != nil {
		t.Fatalf("validateSwitchResults: %v", err)
	}
	if err := validateTrialResults(repoRoot, filepath.Join(repoRoot, "docs/resume-trial.json")); err != nil {
		t.Fatalf("validateTrialResults: %v", err)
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

	t.Run("premature_switch_pass_rejected", func(t *testing.T) {
		p := writeMutated("docs/resume-switch-results.json", "bad-switch.json", func(m map[string]any) {
			m["verdict"] = "pass"
			m["product_pass"] = true
		})
		if err := validateSwitchResults(repoRoot, p); err == nil {
			t.Fatal("expected premature switch pass error, got nil")
		}
	})

	t.Run("premature_trial_proceed_rejected", func(t *testing.T) {
		p := writeMutated("docs/resume-trial.json", "bad-trial.json", func(m map[string]any) {
			m["verdict"] = "proceed"
		})
		if err := validateTrialResults(repoRoot, p); err == nil {
			t.Fatal("expected premature trial proceed error, got nil")
		}
	})

	t.Run("premature_decision_proceed_rejected", func(t *testing.T) {
		p := writeMutated("docs/resume-decision.json", "bad-decision.json", func(m map[string]any) {
			m["verdict"] = "proceed"
		})
		if err := validateDecisionLedger(repoRoot, p); err == nil {
			t.Fatal("expected premature decision proceed error, got nil")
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
