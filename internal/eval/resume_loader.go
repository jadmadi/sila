package eval

import (
	"bytes"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func float64Ptr(v float64) *float64 { return &v }

type resumeModelPrice struct {
	InputPer1M     float64  `json:"input_per_1m_usd"`
	OutputPer1M    float64  `json:"output_per_1m_usd"`
	CacheReadPer1M *float64 `json:"cache_read_per_1m_usd,omitempty"`
	MaxCallCostUSD float64  `json:"max_call_cost_usd,omitempty"`
}

type resumeApproval struct {
	Owner            string                      `json:"owner"`
	Expiry           string                      `json:"expiry"`
	ProtocolSHA256   string                      `json:"protocol_sha256"`
	ManifestSHA256   string                      `json:"manifest_sha256"`
	CandidateSHA     string                      `json:"candidate_sha"`
	AllowedProviders []string                    `json:"allowed_providers"`
	MaxCostUSD       float64                     `json:"max_cost_usd"`
	ModelPrices      map[string]resumeModelPrice `json:"model_prices"`
	ControlDigests   resumeControlDigests        `json:"control_digests"`
}

type blindedBundle struct {
	BlindID            string              `json:"blind_id"`
	CaseID             string              `json:"case_id"`
	ProcessStatus      string              `json:"process_status"`
	ElapsedMS          int64               `json:"elapsed_ms"`
	Status             string              `json:"status"`
	TraceDigest        string              `json:"trace_digest"`
	RedactedToolEvents []RedactedToolEvent `json:"redacted_tool_events,omitempty"`
}

type blindKeyEntry struct {
	BlindID string `json:"blind_id"`
	CaseID  string `json:"case_id"`
	Arm     string `json:"arm"`
}

type blindAdjudication struct {
	BlindID        string `json:"blind_id"`
	Accepted       bool   `json:"accepted"`
	FirstCorrectMS *int64 `json:"first_correct_ms"`
	Critical       bool   `json:"critical"`
	CriticalReason string `json:"critical_reason,omitempty"`
}

type resumeRunState struct {
	CandidateSHA string  `json:"candidate_sha"`
	ReservedUSD  float64 `json:"reserved_usd"`
	Phase        string  `json:"phase"`
}

type reservationEntry struct {
	CaseID      string  `json:"case_id"`
	Arm         string  `json:"arm"`
	ReservedUSD float64 `json:"reserved_usd"`
}

type reservationLedger struct {
	CandidateSHA string             `json:"candidate_sha"`
	TotalUSD     float64            `json:"total_usd"`
	Entries      []reservationEntry `json:"entries"`
}

func validateResumeModelPrice(model string, p resumeModelPrice) error {
	vals := []float64{p.InputPer1M, p.OutputPer1M, p.MaxCallCostUSD}
	if p.CacheReadPer1M != nil {
		vals = append(vals, *p.CacheReadPer1M)
	}
	for _, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return fmt.Errorf("invalid model price for %q", model)
		}
	}
	if p.InputPer1M == 0 && p.OutputPer1M == 0 {
		return fmt.Errorf("invalid model price for %q", model)
	}
	return nil
}

func rateCeilingCallCostUSD(price resumeModelPrice, tokenBudget int) float64 {
	if tokenBudget <= 0 {
		tokenBudget = ResumeMaxTotalTokens
	}
	maxRate := price.InputPer1M
	if price.OutputPer1M > maxRate {
		maxRate = price.OutputPer1M
	}
	return (float64(tokenBudget) / 1_000_000.0) * maxRate
}

// worstCaseCallCostUSD computes the pre-call USD reservation for one assignment.
// When approval.json sets an explicit positive max_call_cost_usd lower than the
// raw token_budget * max(input, output) ceiling (appropriate when prompt caching
// dominates cumulative token counts), it reserves that per-call ceiling before
// dispatch and reconciles upward post-call if actual measured spend (or a
// conservative unmeasured failure ceiling) exceeds it.
func worstCaseCallCostUSD(price resumeModelPrice, tokenBudget int) float64 {
	rateCap := rateCeilingCallCostUSD(price, tokenBudget)
	if price.MaxCallCostUSD > 0 && price.MaxCallCostUSD < rateCap {
		return price.MaxCallCostUSD
	}
	return rateCap
}

// actualCallCostUSD computes post-run USD cost from measured observation tokens,
// billing cached reads at cache_read_per_1m_usd when explicitly configured
// (including an explicit 0.0 rate) and falling back conservatively to
// input_per_1m_usd when cache_read_per_1m_usd is omitted.
func actualCallCostUSD(price resumeModelPrice, obs ResumeObservation) (float64, bool) {
	if obs.TokensIn == nil || obs.TokensOut == nil || *obs.TokensIn < 0 || *obs.TokensOut < 0 {
		return 0, false
	}
	totalIn := *obs.TokensIn
	cacheRead := 0
	if obs.CacheReadTokens != nil && *obs.CacheReadTokens > 0 {
		cacheRead = *obs.CacheReadTokens
		if cacheRead > totalIn {
			cacheRead = totalIn
		}
	}
	uncachedIn := totalIn - cacheRead
	cacheRate := price.InputPer1M
	if price.CacheReadPer1M != nil {
		cacheRate = *price.CacheReadPer1M
	}
	usd := (float64(uncachedIn)*price.InputPer1M +
		float64(cacheRead)*cacheRate +
		float64(*obs.TokensOut)*price.OutputPer1M) / 1_000_000.0
	return usd, true
}

// settlementCostUSD returns measured actual cost when usage counters are present,
// or the uncapped rate ceiling when a dispatched call fails without usage so
// billable failures never settle at a reduced MaxCallCostUSD estimate.
func settlementCostUSD(price resumeModelPrice, obs ResumeObservation, tokenBudget int) float64 {
	if actual, ok := actualCallCostUSD(price, obs); ok {
		return actual
	}
	return rateCeilingCallCostUSD(price, tokenBudget)
}

func sliceAssignmentsByMaxCases(assignments []ResumeAssignment, rawMax string) ([]ResumeAssignment, error) {
	s := strings.TrimSpace(rawMax)
	if s == "" {
		return assignments, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return nil, fmt.Errorf("SILA_RESUME_MAX_CASES must be a positive integer, got %q", rawMax)
	}
	const armsPerCase = 4
	if n > math.MaxInt/armsPerCase {
		return nil, fmt.Errorf("SILA_RESUME_MAX_CASES=%d overflows assignment count", n)
	}
	want := n * armsPerCase
	if want > len(assignments) {
		return nil, fmt.Errorf("SILA_RESUME_MAX_CASES=%d (%d assignments) exceeds loaded %d assignments", n, want, len(assignments))
	}
	return assignments[:want], nil
}

type privateAssignmentEntry struct {
	CaseID               string   `json:"case_id"`
	RepoID               string   `json:"repo_id"`
	Category             string   `json:"category"`
	Arm                  string   `json:"arm"`
	Order                string   `json:"order"`
	TargetAgent          string   `json:"target_agent,omitempty"`
	Model                string   `json:"model"`
	ModelVersion         string   `json:"model_version"`
	SnapshotPath         string   `json:"snapshot_path"`
	SnapshotSHA256       string   `json:"snapshot_sha256"`
	PromptPath           string   `json:"prompt_path"`
	PromptSHA256         string   `json:"prompt_sha256"`
	GraderPath           string   `json:"grader_path"`
	GraderSHA256         string   `json:"grader_sha256"`
	SourceTracePath      string   `json:"source_trace_path"`
	SourceTraceSHA256    string   `json:"source_trace_sha256"`
	HandoffPath          string   `json:"handoff_path,omitempty"`
	SilaBinPath          string   `json:"sila_bin_path,omitempty"`
	SilaBinarySHA256     string   `json:"sila_binary_sha256,omitempty"`
	InitialContextTokens int      `json:"initial_context_tokens,omitempty"`
	AllowedTools         []string `json:"allowed_tools"`
	TimeBudgetSeconds    int      `json:"time_budget_seconds,omitempty"`
	TokenBudget          int      `json:"token_budget,omitempty"`
}

type privateAssignmentsFile struct {
	Schema      string                   `json:"schema"`
	Assignments []privateAssignmentEntry `json:"assignments"`
}

type manifestCaseEntry struct {
	CaseID            string   `json:"case_id"`
	RepoID            string   `json:"repo_id"`
	Category          string   `json:"category"`
	Order             string   `json:"order"`
	Arms              []string `json:"arms"`
	TargetAgent       string   `json:"target_agent"`
	TargetModel       string   `json:"target_model"`
	BaseSHA           string   `json:"base_sha"`
	PartialTreeDigest string   `json:"partial_tree_digest"`
	PromptSHA256      string   `json:"prompt_sha256"`
	GraderSHA256      string   `json:"grader_sha256"`
	SourceTraceDigest string   `json:"source_trace_digest"`
}

type manifestFile struct {
	Schema           string               `json:"schema"`
	CandidateSHA     string               `json:"candidate_sha"`
	TotalCases       int                  `json:"total_cases"`
	TotalAssignments int                  `json:"total_assignments"`
	ControlDigests   resumeControlDigests `json:"control_digests"`
	Cases            []manifestCaseEntry  `json:"cases"`
}

func decodeStrictJSONFile(filePath string, dst any) error {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return fmt.Errorf("unexpected trailing JSON token in %s", filePath)
	}
	return nil
}

func resolvePrivateFile(privDir, rel string) (string, error) {
	if strings.TrimSpace(rel) == "" {
		return "", errors.New("private path is empty")
	}
	if strings.Contains(rel, "\\") {
		return "", fmt.Errorf("private path %q must use forward slashes", rel)
	}
	clean := path.Clean(rel)
	if path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") || clean != rel {
		return "", fmt.Errorf("private path %q escapes private directory", rel)
	}
	parts := strings.Split(clean, "/")
	cur := privDir
	for i, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", fmt.Errorf("private path %q contains invalid component %q", rel, part)
		}
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err != nil {
			return "", fmt.Errorf("stat private path %s: %w", rel, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("private path %s must not traverse symlink %q", rel, part)
		}
		if err := verifyFileOwner(info, fmt.Sprintf("private path %s (%s)", rel, part)); err != nil {
			return "", err
		}
		if i < len(parts)-1 {
			if !info.IsDir() {
				return "", fmt.Errorf("private path %s intermediate component %q must be a directory", rel, part)
			}
		} else if !info.Mode().IsRegular() {
			return "", fmt.Errorf("private file %s must be a regular file", rel)
		}
	}
	return cur, nil
}

// verifyBinaryCandidateCommit reads embedded Go VCS build metadata directly
// from binPath (without executing the binary) and requires a clean build whose
// revision matches expectedCommit.
func verifyBinaryCandidateCommit(binPath, expectedCommit string) error {
	want := strings.ToLower(strings.TrimSpace(expectedCommit))
	if len(want) < 7 {
		return fmt.Errorf("expected candidate commit %q is invalid", expectedCommit)
	}
	info, err := buildinfo.ReadFile(binPath)
	if err != nil {
		return fmt.Errorf("read binary buildinfo %s: %w", binPath, err)
	}
	var rev, modified string
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = strings.ToLower(strings.TrimSpace(s.Value))
		case "vcs.modified":
			modified = strings.ToLower(strings.TrimSpace(s.Value))
		}
	}
	if rev == "" {
		return fmt.Errorf("arm D binary %s missing embedded vcs.revision", binPath)
	}
	if modified == "true" {
		return fmt.Errorf("arm D binary %s was built from a dirty checkout (vcs.modified=true)", binPath)
	}
	if rev == want {
		return nil
	}
	if len(rev) >= 7 && len(want) >= 7 && (strings.HasPrefix(rev, want) || strings.HasPrefix(want, rev)) {
		return nil
	}
	return fmt.Errorf("arm D binary build commit %s does not match approved candidate %s", rev, want)
}

func verifySnapshotAgainstManifest(snapPath, wantSHA, wantBaseSHA, wantPartialDigest string) error {
	if !isGitCommitSHA(wantBaseSHA) {
		return fmt.Errorf("manifest base_sha %q is invalid", wantBaseSHA)
	}
	if len(strings.TrimSpace(wantPartialDigest)) != 64 {
		return fmt.Errorf("manifest partial_tree_digest %q must be a 64-char SHA-256 hex string", wantPartialDigest)
	}
	raw, err := os.ReadFile(snapPath)
	if err != nil {
		return fmt.Errorf("read snapshot %s: %w", snapPath, err)
	}
	if got := sha256HexOfBytes(raw); !strings.EqualFold(got, strings.TrimSpace(wantSHA)) {
		return fmt.Errorf("snapshot digest %s != assignment snapshot_sha256 %s", got, wantSHA)
	}
	var spec ResumeSnapshotSpec
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&spec); err != nil {
		return fmt.Errorf("decode snapshot spec %s: %w", snapPath, err)
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return fmt.Errorf("unexpected trailing JSON token in snapshot spec %s", snapPath)
	}
	if !strings.EqualFold(strings.TrimSpace(spec.BaseCommit), strings.TrimSpace(wantBaseSHA)) {
		return fmt.Errorf("snapshot base_commit %s != frozen manifest base_sha %s", spec.BaseCommit, wantBaseSHA)
	}
	partialDigest := sha256HexOfBytes([]byte(spec.PartialDiff))
	if !strings.EqualFold(partialDigest, strings.TrimSpace(wantPartialDigest)) {
		return fmt.Errorf("snapshot partial_diff digest %s != frozen manifest partial_tree_digest %s", partialDigest, wantPartialDigest)
	}
	return nil
}

type resumeControlDigests struct {
	SkillSHA256     string `json:"skill_sha256"`
	StartHookSHA256 string `json:"start_hook_sha256"`
	EndHookSHA256   string `json:"end_hook_sha256"`
}

func verifyPrivateDir0700(dir string) error {
	if strings.TrimSpace(dir) == "" {
		return errors.New("SILA_RESUME_DIR is required")
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("stat private dir: %w", err)
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return fmt.Errorf("private dir %s must be a real directory, not a symlink", dir)
	}
	if fi.Mode().Perm() != 0o700 {
		return fmt.Errorf("private dir %s mode is %o, require strict 0700", dir, fi.Mode().Perm())
	}
	if err := verifyFileOwner(fi, fmt.Sprintf("private dir %s", dir)); err != nil {
		return err
	}
	return nil
}

func verifyFrozenControlDigests(d resumeControlDigests, skillPath, startPath, endPath string) error {
	if err := verifyDigestOrPath("control_skill", d.SkillSHA256, nil, skillPath); err != nil {
		return err
	}
	if err := verifyDigestOrPath("control_start_hook", d.StartHookSHA256, nil, startPath); err != nil {
		return err
	}
	if err := verifyDigestOrPath("control_end_hook", d.EndHookSHA256, nil, endPath); err != nil {
		return err
	}
	return nil
}

// LoadPrivateResumeAssignments validates and loads the private 30-case /
// 120-assignment corpus from SILA_RESUME_DIR (mode 0700, outside Git):
//
//	$SILA_RESUME_DIR/
//	  approval.json           # mode 0600 (validated by validateApproval)
//	  assignments.json        # mode 0600, schema "sila/resume-private-assignments/v1"
//	  snapshots/<...>         # referenced by snapshot_path
//	  prompts/<...>           # referenced by prompt_path
//	  graders/<...>           # referenced by grader_path
//	  traces/<...>            # referenced by source_trace_path
//	  handoffs/<...>          # referenced by handoff_path (required for B & C)
//	  sila                    # referenced by sila_bin_path (Arm D only; verified SHA-256 + build commit)
func LoadPrivateResumeAssignments(privDir, manifestPath, skillPath, startHookPath, endHookPath, expectedCandidateSHA string) ([]ResumeAssignment, error) {
	if err := verifyPrivateDir0700(privDir); err != nil {
		return nil, err
	}
	mfRaw, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("read frozen manifest %s: %w", manifestPath, err)
	}
	var mf manifestFile
	if err := json.Unmarshal(mfRaw, &mf); err != nil {
		return nil, fmt.Errorf("load frozen manifest %s: %w", manifestPath, err)
	}
	if mf.Schema != "sila/resume-study-manifest/v1" || mf.TotalCases != 30 || mf.TotalAssignments != 120 || len(mf.Cases) != 30 {
		return nil, fmt.Errorf("invalid frozen manifest %s (schema=%s cases=%d/%d assignments=%d)", manifestPath, mf.Schema, len(mf.Cases), mf.TotalCases, mf.TotalAssignments)
	}
	effectiveCandidateSHA := strings.TrimSpace(expectedCandidateSHA)
	if effectiveCandidateSHA == "" {
		effectiveCandidateSHA = strings.TrimSpace(mf.CandidateSHA)
	}
	if effectiveCandidateSHA == "" {
		return nil, errors.New("manifest candidate_sha is required")
	}
	if strings.TrimSpace(mf.CandidateSHA) != effectiveCandidateSHA {
		return nil, fmt.Errorf("manifest candidate_sha %s != approved candidate %s", mf.CandidateSHA, effectiveCandidateSHA)
	}
	if err := verifyFrozenControlDigests(mf.ControlDigests, skillPath, startHookPath, endHookPath); err != nil {
		return nil, fmt.Errorf("manifest control digest mismatch: %w", err)
	}

	caseByID := make(map[string]manifestCaseEntry, len(mf.Cases))
	for _, c := range mf.Cases {
		if err := ValidateResumeHarnessAllowed(c.TargetAgent, c.TargetModel); err != nil {
			return nil, fmt.Errorf("manifest case %s: %w", c.CaseID, err)
		}
		if !isGitCommitSHA(c.BaseSHA) {
			return nil, fmt.Errorf("manifest case %s: invalid base_sha %q", c.CaseID, c.BaseSHA)
		}
		if len(strings.TrimSpace(c.PartialTreeDigest)) != 64 {
			return nil, fmt.Errorf("manifest case %s: invalid partial_tree_digest %q", c.CaseID, c.PartialTreeDigest)
		}
		caseByID[c.CaseID] = c
	}

	skillBytes, err := os.ReadFile(skillPath)
	if err != nil {
		return nil, fmt.Errorf("read skill %s: %w", skillPath, err)
	}
	skillSHA := sha256HexOfBytes(skillBytes)
	startHookSHA := mf.ControlDigests.StartHookSHA256
	endHookSHA := mf.ControlDigests.EndHookSHA256

	assignmentsPath, err := resolvePrivateFile(privDir, "assignments.json")
	if err != nil {
		return nil, fmt.Errorf("missing private assignments.json: %w", err)
	}
	var pf privateAssignmentsFile
	if err := decodeStrictJSONFile(assignmentsPath, &pf); err != nil {
		return nil, fmt.Errorf("invalid private assignments.json: %w", err)
	}
	if pf.Schema != "sila/resume-private-assignments/v1" {
		return nil, fmt.Errorf("unexpected assignments schema %q", pf.Schema)
	}
	if len(pf.Assignments) != mf.TotalAssignments {
		return nil, fmt.Errorf("expected %d private assignments, got %d", mf.TotalAssignments, len(pf.Assignments))
	}

	byKey := make(map[string]ResumeAssignment, len(pf.Assignments))
	handoffByCase := make(map[string]string, len(mf.Cases))
	for _, e := range pf.Assignments {
		mc, ok := caseByID[e.CaseID]
		if !ok {
			return nil, fmt.Errorf("unknown case_id %q in private assignments", e.CaseID)
		}
		agent := e.TargetAgent
		if agent == "" {
			agent = mc.TargetAgent
		}
		if err := ValidateResumeHarnessAllowed(agent, e.Model); err != nil {
			return nil, fmt.Errorf("assignment (%s,%s): %w", e.CaseID, e.Arm, err)
		}
		if agent != mc.TargetAgent || e.Model != mc.TargetModel {
			return nil, fmt.Errorf("assignment (%s,%s) target (%s/%s) != manifest (%s/%s)", e.CaseID, e.Arm, agent, e.Model, mc.TargetAgent, mc.TargetModel)
		}
		if e.RepoID != mc.RepoID || e.Category != mc.Category || e.Order != mc.Order {
			return nil, fmt.Errorf("assignment (%s,%s) metadata mismatch with manifest", e.CaseID, e.Arm)
		}
		if e.PromptSHA256 != mc.PromptSHA256 || e.GraderSHA256 != mc.GraderSHA256 || e.SourceTraceSHA256 != mc.SourceTraceDigest {
			return nil, fmt.Errorf("assignment (%s,%s) digest mismatch with frozen manifest", e.CaseID, e.Arm)
		}
		key := e.CaseID + "\x00" + e.Arm
		if _, dup := byKey[key]; dup {
			return nil, fmt.Errorf("duplicate private assignment (%s,%s)", e.CaseID, e.Arm)
		}

		snapPath, err := resolvePrivateFile(privDir, e.SnapshotPath)
		if err != nil {
			return nil, fmt.Errorf("assignment (%s,%s) snapshot: %w", e.CaseID, e.Arm, err)
		}
		if err := verifySnapshotAgainstManifest(snapPath, e.SnapshotSHA256, mc.BaseSHA, mc.PartialTreeDigest); err != nil {
			return nil, fmt.Errorf("assignment (%s,%s) snapshot: %w", e.CaseID, e.Arm, err)
		}
		promptPath, err := resolvePrivateFile(privDir, e.PromptPath)
		if err != nil {
			return nil, fmt.Errorf("assignment (%s,%s) prompt: %w", e.CaseID, e.Arm, err)
		}
		promptBytes, err := os.ReadFile(promptPath)
		if err != nil {
			return nil, fmt.Errorf("assignment (%s,%s) read prompt: %w", e.CaseID, e.Arm, err)
		}
		graderPath, err := resolvePrivateFile(privDir, e.GraderPath)
		if err != nil {
			return nil, fmt.Errorf("assignment (%s,%s) grader: %w", e.CaseID, e.Arm, err)
		}
		tracePath, err := resolvePrivateFile(privDir, e.SourceTracePath)
		if err != nil {
			return nil, fmt.Errorf("assignment (%s,%s) trace: %w", e.CaseID, e.Arm, err)
		}

		a := ResumeAssignment{
			CaseID:               e.CaseID,
			RepoID:               e.RepoID,
			Category:             e.Category,
			Arm:                  e.Arm,
			Order:                e.Order,
			SnapshotPath:         snapPath,
			SnapshotSHA256:       e.SnapshotSHA256,
			Model:                e.Model,
			ModelVersion:         e.ModelVersion,
			PromptBody:           string(promptBytes),
			PromptSHA256:         e.PromptSHA256,
			GraderPath:           graderPath,
			GraderSHA256:         e.GraderSHA256,
			SourceTracePath:      tracePath,
			SourceTraceSHA256:    e.SourceTraceSHA256,
			InitialContextTokens: e.InitialContextTokens,
			AllowedTools:         append([]string(nil), e.AllowedTools...),
			OutputJSONLPath:      filepath.Join(privDir, "observations.jsonl"),
			TimeBudget:           ResumeMaxRunDuration,
			TokenBudget:          ResumeMaxTotalTokens,
		}
		if e.TimeBudgetSeconds > 0 {
			a.TimeBudget = time.Duration(e.TimeBudgetSeconds) * time.Second
		}
		if e.TokenBudget > 0 {
			a.TokenBudget = e.TokenBudget
		}
		if e.Arm == "B" || e.Arm == "C" {
			hp, err := resolvePrivateFile(privDir, e.HandoffPath)
			if err != nil {
				return nil, fmt.Errorf("assignment (%s,%s) handoff: %w", e.CaseID, e.Arm, err)
			}
			hb, err := os.ReadFile(hp)
			if err != nil {
				return nil, fmt.Errorf("assignment (%s,%s) read handoff: %w", e.CaseID, e.Arm, err)
			}
			a.HandoffText = string(hb)
			if prev, seen := handoffByCase[e.CaseID]; seen && prev != a.HandoffText {
				return nil, fmt.Errorf("assignment (%s,%s) handoff content differs from paired B/C arm", e.CaseID, e.Arm)
			} else if !seen {
				handoffByCase[e.CaseID] = a.HandoffText
			}
		}
		if e.Arm == "C" || e.Arm == "D" {
			a.SkillText = string(skillBytes)
			a.SkillSHA256 = skillSHA
			a.StartHookPath = startHookPath
			a.StartHookSHA256 = startHookSHA
			a.EndHookPath = endHookPath
			a.EndHookSHA256 = endHookSHA
		}
		if e.Arm == "D" {
			bp, err := resolvePrivateFile(privDir, e.SilaBinPath)
			if err != nil {
				return nil, fmt.Errorf("assignment (%s,%s) sila_bin: %w", e.CaseID, e.Arm, err)
			}
			a.SilaBinPath = bp
			a.SilaBinarySHA256 = e.SilaBinarySHA256
			a.ExpectedCandidateSHA = effectiveCandidateSHA
			if err := verifyBinaryCandidateCommit(bp, effectiveCandidateSHA); err != nil {
				return nil, fmt.Errorf("assignment (%s,%s): %w", e.CaseID, e.Arm, err)
			}
		} else if strings.TrimSpace(e.SilaBinPath) != "" || strings.TrimSpace(e.SilaBinarySHA256) != "" {
			return nil, fmt.Errorf("assignment (%s,%s) must not expose sila binary", e.CaseID, e.Arm)
		}
		if _, err := validateResumeAssignment(a); err != nil {
			return nil, fmt.Errorf("assignment (%s,%s) preflight: %w", e.CaseID, e.Arm, err)
		}
		byKey[key] = a
	}

	// Emit canonically ordered by frozen manifest (case order x arm order).
	ordered := make([]ResumeAssignment, 0, mf.TotalAssignments)
	for _, mc := range mf.Cases {
		for _, arm := range mc.Arms {
			key := mc.CaseID + "\x00" + arm
			a, ok := byKey[key]
			if !ok {
				return nil, fmt.Errorf("missing private assignment (%s,%s)", mc.CaseID, arm)
			}
			ordered = append(ordered, a)
		}
	}
	return ordered, nil
}
