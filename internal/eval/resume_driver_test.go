package eval

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

type resumeModelPrice struct {
	InputPer1M  float64 `json:"input_per_1m_usd"`
	OutputPer1M float64 `json:"output_per_1m_usd"`
}

type resumeControlDigests struct {
	SkillSHA256     string `json:"skill_sha256"`
	StartHookSHA256 string `json:"start_hook_sha256"`
	EndHookSHA256   string `json:"end_hook_sha256"`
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

type manifestCaseEntry struct {
	CaseID      string   `json:"case_id"`
	RepoID      string   `json:"repo_id"`
	Category    string   `json:"category"`
	Order       string   `json:"order"`
	Arms        []string `json:"arms"`
	TargetModel string   `json:"target_model"`
}

type resumeManifestFile struct {
	Schema string              `json:"schema"`
	Cases  []manifestCaseEntry `json:"cases"`
}

// blindedBundle stages redacted evidence needed by a blind adjudicator without
// revealing the arm label or raw private traces.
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

type resumeDriverConfig struct {
	PrivateDir    string
	Phase         string // "run" | "score"
	CandidateSHA  string
	Provider      string
	ProtocolPath  string
	ManifestPath  string
	SkillPath     string
	StartHookPath string
	EndHookPath   string
	Now           time.Time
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

func validateApproval(cfg resumeDriverConfig) (resumeApproval, error) {
	if err := verifyPrivateDir0700(cfg.PrivateDir); err != nil {
		return resumeApproval{}, err
	}
	var app resumeApproval
	if err := loadStrictJSON(filepath.Join(cfg.PrivateDir, "approval.json"), &app); err != nil {
		return resumeApproval{}, fmt.Errorf("invalid approval.json: %w", err)
	}
	if strings.TrimSpace(app.Owner) == "" || strings.TrimSpace(app.CandidateSHA) == "" {
		return resumeApproval{}, errors.New("approval missing owner or candidate_sha")
	}
	exp, err := time.Parse(time.RFC3339, app.Expiry)
	if err != nil {
		return resumeApproval{}, fmt.Errorf("approval invalid expiry: %w", err)
	}
	now := cfg.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if !exp.After(now) {
		return resumeApproval{}, fmt.Errorf("approval expired at %s", app.Expiry)
	}
	if math.IsNaN(app.MaxCostUSD) || math.IsInf(app.MaxCostUSD, 0) || app.MaxCostUSD <= 0 {
		return resumeApproval{}, fmt.Errorf("approval max_cost_usd must be positive, got %v", app.MaxCostUSD)
	}
	if cfg.CandidateSHA != "" && cfg.CandidateSHA != app.CandidateSHA {
		return resumeApproval{}, fmt.Errorf("candidate_sha mismatch (got %s, approved %s)", cfg.CandidateSHA, app.CandidateSHA)
	}
	if err := verifyDigestOrPath("protocol", app.ProtocolSHA256, nil, cfg.ProtocolPath); err != nil {
		return resumeApproval{}, err
	}
	if err := verifyDigestOrPath("manifest", app.ManifestSHA256, nil, cfg.ManifestPath); err != nil {
		return resumeApproval{}, err
	}
	if err := verifyFrozenControlDigests(app.ControlDigests, cfg.SkillPath, cfg.StartHookPath, cfg.EndHookPath); err != nil {
		return resumeApproval{}, err
	}
	if cfg.Provider != "" {
		allowed := false
		for _, p := range app.AllowedProviders {
			if p == cfg.Provider {
				allowed = true
				break
			}
		}
		if !allowed {
			return resumeApproval{}, fmt.Errorf("provider %q not in allowed_providers %v", cfg.Provider, app.AllowedProviders)
		}
	}
	if len(app.ModelPrices) == 0 {
		return resumeApproval{}, errors.New("approval missing model_prices")
	}
	for m, price := range app.ModelPrices {
		if price.InputPer1M < 0 || price.OutputPer1M < 0 || (price.InputPer1M == 0 && price.OutputPer1M == 0) {
			return resumeApproval{}, fmt.Errorf("invalid model price for %q", m)
		}
	}
	return app, nil
}

func worstCaseCallCostUSD(price resumeModelPrice, tokenBudget int) float64 {
	if tokenBudget <= 0 {
		tokenBudget = ResumeMaxTotalTokens
	}
	maxRate := price.InputPer1M
	if price.OutputPer1M > maxRate {
		maxRate = price.OutputPer1M
	}
	return (float64(tokenBudget) / 1_000_000.0) * maxRate
}

func loadManifestCaseMap(path string) (map[string]manifestCaseEntry, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m resumeManifestFile
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	out := make(map[string]manifestCaseEntry, len(m.Cases))
	for _, c := range m.Cases {
		out[c.CaseID] = c
	}
	return out, nil
}

func orderAssignmentsByManifest(assignments []ResumeAssignment, manifestMap map[string]manifestCaseEntry) ([]ResumeAssignment, error) {
	seenInBatch := map[string]bool{}
	ordered := make([]ResumeAssignment, len(assignments))
	copy(ordered, assignments)
	for i, a := range ordered {
		key := a.CaseID + "\x00" + a.Arm
		if seenInBatch[key] {
			return nil, fmt.Errorf("duplicate assignment (%s, %s) in batch", a.CaseID, a.Arm)
		}
		seenInBatch[key] = true
		mc, ok := manifestMap[a.CaseID]
		if !ok {
			return nil, fmt.Errorf("case %s absent from approved manifest", a.CaseID)
		}
		if a.RepoID != mc.RepoID || a.Category != mc.Category {
			return nil, fmt.Errorf("case %s repo/category (%s/%s) != manifest (%s/%s)", a.CaseID, a.RepoID, a.Category, mc.RepoID, mc.Category)
		}
		if mc.TargetModel != "" && a.Model != mc.TargetModel {
			return nil, fmt.Errorf("case %s model %q != frozen manifest target_model %q", a.CaseID, a.Model, mc.TargetModel)
		}
		ordered[i].Order = mc.Order
	}
	// Dispatch strictly by sorted CaseID and the manifest's frozen arm Order.
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].CaseID != ordered[j].CaseID {
			return ordered[i].CaseID < ordered[j].CaseID
		}
		ord := manifestMap[ordered[i].CaseID].Order
		return strings.Index(ord, ordered[i].Arm) < strings.Index(ord, ordered[j].Arm)
	})
	return ordered, nil
}

func loadReservations(path, candidateSHA string) (reservationLedger, error) {
	var led reservationLedger
	if err := loadStrictJSON(path, &led); err != nil {
		if os.IsNotExist(err) {
			return reservationLedger{CandidateSHA: candidateSHA}, nil
		}
		return reservationLedger{}, err
	}
	if led.CandidateSHA != candidateSHA {
		return reservationLedger{}, fmt.Errorf("reservations candidate_sha %s != %s", led.CandidateSHA, candidateSHA)
	}
	return led, nil
}

func randomOpaqueBlindID() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return "blind-" + hex.EncodeToString(buf[:]), nil
}

func cryptoShuffleBundles(bundles []blindedBundle) error {
	for i := len(bundles) - 1; i > 0; i-- {
		nBig, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return err
		}
		j := int(nBig.Int64())
		bundles[i], bundles[j] = bundles[j], bundles[i]
	}
	return nil
}

func runResumeDriverRunPhase(ctx context.Context, cfg resumeDriverConfig, runner HarnessRunner, assignments []ResumeAssignment) ([]ResumeObservation, float64, error) {
	app, err := validateApproval(cfg)
	if err != nil {
		return nil, 0, err
	}
	manifestMap, err := loadManifestCaseMap(cfg.ManifestPath)
	if err != nil {
		return nil, 0, fmt.Errorf("load manifest: %w", err)
	}
	ordered, err := orderAssignmentsByManifest(assignments, manifestMap)
	if err != nil {
		return nil, 0, err
	}

	ledgerPath := filepath.Join(cfg.PrivateDir, "observations.jsonl")
	existingKeys, err := loadExistingJSONLKeys(ledgerPath)
	if err != nil {
		return nil, 0, err
	}

	resPath := filepath.Join(cfg.PrivateDir, "reservations.json")
	resLedger, err := loadReservations(resPath, app.CandidateSHA)
	if err != nil {
		return nil, 0, err
	}

	var ranNow []ResumeObservation
	for _, a := range ordered {
		// Resume cleanly without overwriting or re-running recorded rows.
		if existingKeys[a.CaseID+"\x00"+a.Arm] {
			continue
		}
		price, ok := app.ModelPrices[a.Model]
		if !ok {
			return ranNow, resLedger.TotalUSD, fmt.Errorf("model %q missing from approval model_prices", a.Model)
		}
		budget := a.TokenBudget
		if budget <= 0 {
			budget = ResumeMaxTotalTokens
		}
		callReserve := worstCaseCallCostUSD(price, budget)
		if resLedger.TotalUSD+callReserve > app.MaxCostUSD+1e-12 {
			return ranNow, resLedger.TotalUSD, fmt.Errorf("spend cap reached: reserved %.6f + next %.6f > max %.6f", resLedger.TotalUSD, callReserve, app.MaxCostUSD)
		}
		// Persist worst-case reservation BEFORE invoking harness so cross-invocation
		// resumes and interrupted runs never exceed MaxCostUSD.
		resLedger.TotalUSD += callReserve
		resLedger.Entries = append(resLedger.Entries, reservationEntry{CaseID: a.CaseID, Arm: a.Arm, ReservedUSD: callReserve})
		if err := writePrivateJSON0600(resPath, resLedger); err != nil {
			return ranNow, resLedger.TotalUSD, err
		}

		a.OutputJSONLPath = ledgerPath
		obs, err := RunResume(ctx, runner, a)
		if err != nil {
			return ranNow, resLedger.TotalUSD, err
		}
		ranNow = append(ranNow, obs)
	}

	// Stage opaque, randomly shuffled blinded bundles covering ALL recorded
	// attempts in observations.jsonl (including prior resumed runs).
	allRecorded, err := readObservationsJSONL(ledgerPath)
	if err != nil {
		return ranNow, resLedger.TotalUSD, err
	}
	bundles := make([]blindedBundle, 0, len(allRecorded))
	keys := make([]blindKeyEntry, 0, len(allRecorded))
	for _, obs := range allRecorded {
		bid, err := randomOpaqueBlindID()
		if err != nil {
			return ranNow, resLedger.TotalUSD, err
		}
		bundles = append(bundles, blindedBundle{
			BlindID:            bid,
			CaseID:             obs.CaseID,
			ProcessStatus:      obs.ProcessStatus,
			ElapsedMS:          obs.ElapsedMS,
			Status:             obs.Status,
			TraceDigest:        obs.TraceDigest,
			RedactedToolEvents: obs.RedactedToolEvents,
		})
		keys = append(keys, blindKeyEntry{BlindID: bid, CaseID: obs.CaseID, Arm: obs.Arm})
	}
	if err := cryptoShuffleBundles(bundles); err != nil {
		return ranNow, resLedger.TotalUSD, err
	}
	if err := writePrivateJSON0600(filepath.Join(cfg.PrivateDir, "blinded-bundles.json"), bundles); err != nil {
		return ranNow, resLedger.TotalUSD, err
	}
	if err := writePrivateJSON0600(filepath.Join(cfg.PrivateDir, "blind-key.json"), keys); err != nil {
		return ranNow, resLedger.TotalUSD, err
	}
	if err := writePrivateJSON0600(filepath.Join(cfg.PrivateDir, "run-state.json"), resumeRunState{
		CandidateSHA: app.CandidateSHA,
		ReservedUSD:  resLedger.TotalUSD,
		Phase:        "run",
	}); err != nil {
		return ranNow, resLedger.TotalUSD, err
	}
	return ranNow, resLedger.TotalUSD, nil
}

func runResumeDriverScorePhase(cfg resumeDriverConfig) (ResumeReport, error) {
	app, err := validateApproval(cfg)
	if err != nil {
		return ResumeReport{}, err
	}
	var state resumeRunState
	if err := loadStrictJSON(filepath.Join(cfg.PrivateDir, "run-state.json"), &state); err != nil {
		return ResumeReport{}, fmt.Errorf("missing run-state.json: %w", err)
	}
	if state.CandidateSHA != app.CandidateSHA {
		return ResumeReport{}, fmt.Errorf("run-state candidate_sha %s != approval %s", state.CandidateSHA, app.CandidateSHA)
	}
	var keys []blindKeyEntry
	if err := loadStrictJSON(filepath.Join(cfg.PrivateDir, "blind-key.json"), &keys); err != nil {
		return ResumeReport{}, fmt.Errorf("missing blind-key.json: %w", err)
	}
	// Enforce strict 1-to-1 bijection in blind-key.json.
	keyByCaseArm := make(map[string]string, len(keys))
	seenBlindInKey := make(map[string]bool, len(keys))
	for _, k := range keys {
		if strings.TrimSpace(k.BlindID) == "" || strings.TrimSpace(k.CaseID) == "" || strings.TrimSpace(k.Arm) == "" {
			return ResumeReport{}, errors.New("blind-key.json contains empty field")
		}
		if seenBlindInKey[k.BlindID] {
			return ResumeReport{}, fmt.Errorf("ambiguous blind-key.json: duplicate blind_id %s", k.BlindID)
		}
		seenBlindInKey[k.BlindID] = true
		ca := k.CaseID + "\x00" + k.Arm
		if _, dup := keyByCaseArm[ca]; dup {
			return ResumeReport{}, fmt.Errorf("ambiguous blind-key.json: duplicate assignment (%s, %s)", k.CaseID, k.Arm)
		}
		keyByCaseArm[ca] = k.BlindID
	}

	var adjs []blindAdjudication
	if err := loadStrictJSON(filepath.Join(cfg.PrivateDir, "adjudication.json"), &adjs); err != nil {
		return ResumeReport{}, fmt.Errorf("refusing to unblind before adjudication.json is present: %w", err)
	}
	adjByBlind := make(map[string]blindAdjudication, len(adjs))
	for _, a := range adjs {
		if _, dup := adjByBlind[a.BlindID]; dup {
			return ResumeReport{}, fmt.Errorf("ambiguous adjudication.json: duplicate blind_id %s", a.BlindID)
		}
		adjByBlind[a.BlindID] = a
	}

	rows, err := readObservationsJSONL(filepath.Join(cfg.PrivateDir, "observations.jsonl"))
	if err != nil {
		return ResumeReport{}, err
	}
	for i := range rows {
		bid, ok := keyByCaseArm[rows[i].CaseID+"\x00"+rows[i].Arm]
		if !ok {
			return ResumeReport{}, fmt.Errorf("missing blind key for (%s, %s)", rows[i].CaseID, rows[i].Arm)
		}
		adj, ok := adjByBlind[bid]
		if !ok {
			return ResumeReport{}, fmt.Errorf("missing adjudication for blind_id %s", bid)
		}
		rows[i].Adjudicated = true
		rows[i].Accepted = adj.Accepted
		// Assign unconditionally, including nil (no action -> 1200000ms cap).
		if adj.FirstCorrectMS != nil {
			v := *adj.FirstCorrectMS
			rows[i].FirstCorrectMS = &v
		} else {
			rows[i].FirstCorrectMS = nil
		}
		if adj.Critical {
			rows[i].Critical = true
			rows[i].CriticalReason = adj.CriticalReason
		}
	}
	return ScoreResume(rows)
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
	if err := os.WriteFile(path, append(raw, '\n'), 0o600); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

func shouldRunLiveDriver() bool {
	return os.Getenv("SILA_RESUME_LIVE") == "1"
}

func dispatchResumeDriverLive(ctx context.Context, cfg resumeDriverConfig, runner HarnessRunner, assignments []ResumeAssignment) (string, error) {
	if !shouldRunLiveDriver() {
		return "skipped", nil
	}
	switch cfg.Phase {
	case "run":
		if runner == nil {
			return "", errors.New("live run phase requires an isolation- and token-budget-capable harness runner")
		}
		if len(assignments) == 0 {
			return "", errors.New("live run phase requires approved offline assignments")
		}
		_, _, err := runResumeDriverRunPhase(ctx, cfg, runner, assignments)
		return "run", err
	case "score":
		_, err := runResumeDriverScorePhase(cfg)
		return "score", err
	default:
		return "", fmt.Errorf("unknown SILA_RESUME_PHASE %q (expected 'run' or 'score')", cfg.Phase)
	}
}

func newDriverFixtureEnv(t *testing.T, maxCostUSD float64, expiry string) (resumeDriverConfig, resumeApproval) {
	t.Helper()
	privDir := filepath.Join(t.TempDir(), "private-resume")
	if err := os.MkdirAll(privDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(privDir, 0o700); err != nil {
		t.Fatal(err)
	}
	protocolPath := filepath.Join("..", "..", "docs", "resume-protocol.md")
	manifestPath := filepath.Join("..", "..", "evals", "resume-cases.json")
	skillPath := filepath.Join("..", "..", "evals", "resume-skill.md")
	startPath := filepath.Join("..", "..", "evals", "resume-start.sh")
	endPath := filepath.Join("..", "..", "evals", "resume-end.sh")

	protocolBytes, err := os.ReadFile(protocolPath)
	if err != nil {
		t.Fatal(err)
	}
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	skillBytes, _ := os.ReadFile(skillPath)
	startBytes, _ := os.ReadFile(startPath)
	endBytes, _ := os.ReadFile(endPath)

	app := resumeApproval{
		Owner:            "jadmadi",
		Expiry:           expiry,
		ProtocolSHA256:   sha256HexOfBytes(protocolBytes),
		ManifestSHA256:   sha256HexOfBytes(manifestBytes),
		CandidateSHA:     "30a7a0e19c2e64189a4ce0eb218c0aafe2b39a0c",
		AllowedProviders: []string{"fake-resume"},
		MaxCostUSD:       maxCostUSD,
		ModelPrices: map[string]resumeModelPrice{
			"claude-sonnet-4-5-20250929": {InputPer1M: 3.0, OutputPer1M: 15.0},
		},
		ControlDigests: resumeControlDigests{
			SkillSHA256:     sha256HexOfBytes(skillBytes),
			StartHookSHA256: sha256HexOfBytes(startBytes),
			EndHookSHA256:   sha256HexOfBytes(endBytes),
		},
	}
	if err := writePrivateJSON0600(filepath.Join(privDir, "approval.json"), app); err != nil {
		t.Fatal(err)
	}
	cfg := resumeDriverConfig{
		PrivateDir:    privDir,
		Phase:         "run",
		CandidateSHA:  app.CandidateSHA,
		Provider:      "fake-resume",
		ProtocolPath:  protocolPath,
		ManifestPath:  manifestPath,
		SkillPath:     skillPath,
		StartHookPath: startPath,
		EndHookPath:   endPath,
		Now:           time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC),
	}
	return cfg, app
}

// TestResumeDriverLive is the opt-in manual live boundary. It skips unless
// SILA_RESUME_LIVE=1 is explicitly set by the owner with an approved 0700
// SILA_RESUME_DIR.
func TestResumeDriverLive(t *testing.T) {
	if !shouldRunLiveDriver() {
		t.Skip("SILA_RESUME_LIVE!=1; live study execution requires explicit owner opt-in")
	}
	cfg := resumeDriverConfig{
		PrivateDir:    os.Getenv("SILA_RESUME_DIR"),
		Phase:         os.Getenv("SILA_RESUME_PHASE"),
		CandidateSHA:  os.Getenv("SILA_RESUME_CANDIDATE_SHA"),
		Provider:      os.Getenv("SILA_RESUME_PROVIDER"),
		ProtocolPath:  filepath.Join("..", "..", "docs", "resume-protocol.md"),
		ManifestPath:  filepath.Join("..", "..", "evals", "resume-cases.json"),
		SkillPath:     filepath.Join("..", "..", "evals", "resume-skill.md"),
		StartHookPath: filepath.Join("..", "..", "evals", "resume-start.sh"),
		EndHookPath:   filepath.Join("..", "..", "evals", "resume-end.sh"),
	}
	if _, err := dispatchResumeDriverLive(context.Background(), cfg, nil, nil); err != nil {
		t.Fatalf("live driver phase %q failed: %v", cfg.Phase, err)
	}
}

func TestResumeDriver(t *testing.T) {
	// Worst-case cost for 32000 tokens at $15/1M output = $0.48 per assignment.
	// Exact cap for 4 assignments = $1.92.
	cfg, _ := newDriverFixtureEnv(t, 1.92, "2027-01-01T00:00:00Z")
	runner := &fakeResumeRunner{}
	// Submit in A,B,C,D caller order; manifest order for R01-C01 is DABC -> must dispatch D,A,B,C!
	assignments := []ResumeAssignment{
		makeFixtureAssignment(t, "A", ""),
		makeFixtureAssignment(t, "B", ""),
		makeFixtureAssignment(t, "C", ""),
		makeFixtureAssignment(t, "D", ""),
	}

	// Run first 2 arms, then resume with full list to prove resume skips
	// completed rows and stages all 4 recorded attempts.
	if _, _, err := runResumeDriverRunPhase(context.Background(), cfg, runner, assignments[:2]); err != nil {
		t.Fatalf("first partial run failed: %v", err)
	}
	obs2, reserved, err := runResumeDriverRunPhase(context.Background(), cfg, runner, assignments)
	if err != nil {
		t.Fatalf("resumed run failed: %v", err)
	}
	if len(obs2) != 2 || len(runner.requests) != 4 {
		t.Fatalf("expected 2 resumed runs and 4 total calls, got resumed=%d calls=%d", len(obs2), len(runner.requests))
	}
	if math.Abs(reserved-1.92) > 1e-9 {
		t.Fatalf("reserved = %.6f, want 1.92", reserved)
	}

	// Verify manifest order was enforced on resumed run (D dispatched before C).
	manifestMap, _ := loadManifestCaseMap(cfg.ManifestPath)
	wantOrder := manifestMap["R01-C01"].Order
	if wantOrder != "DABC" {
		t.Fatalf("unexpected manifest order for R01-C01: %s", wantOrder)
	}
	if runner.requests[2].Arm != "D" || runner.requests[3].Arm != "C" {
		t.Fatalf("expected resumed dispatch order D then C, got %s then %s", runner.requests[2].Arm, runner.requests[3].Arm)
	}

	// Verify blinded bundles contain opaque IDs, redacted tool events, and zero arm labels.
	rawBundles, err := os.ReadFile(filepath.Join(cfg.PrivateDir, "blinded-bundles.json"))
	if err != nil {
		t.Fatalf("read blinded bundles: %v", err)
	}
	if strings.Contains(string(rawBundles), `"arm"`) {
		t.Fatalf("blinded bundles leaked arm label: %s", rawBundles)
	}
	var bundles []blindedBundle
	if err := json.Unmarshal(rawBundles, &bundles); err != nil {
		t.Fatal(err)
	}
	if len(bundles) != 4 {
		t.Fatalf("expected 4 staged bundles across resumed run, got %d", len(bundles))
	}
	for _, b := range bundles {
		if len(b.BlindID) != len("blind-")+32 || len(b.RedactedToolEvents) == 0 || b.ProcessStatus != "completed" {
			t.Fatalf("blinded bundle missing opaque id or adjudication evidence: %+v", b)
		}
	}

	// Adjudicate 3 rows with action times and 1 row with explicit nil (no-action cap).
	adjs := make([]blindAdjudication, 0, len(bundles))
	for i, b := range bundles {
		if i == 0 {
			adjs = append(adjs, blindAdjudication{BlindID: b.BlindID, Accepted: true, FirstCorrectMS: nil})
		} else {
			ms := int64(72000)
			adjs = append(adjs, blindAdjudication{BlindID: b.BlindID, Accepted: true, FirstCorrectMS: &ms})
		}
	}
	if err := writePrivateJSON0600(filepath.Join(cfg.PrivateDir, "adjudication.json"), adjs); err != nil {
		t.Fatal(err)
	}

	cfg.Phase = "score"
	rep, err := runResumeDriverScorePhase(cfg)
	if err != nil {
		t.Fatalf("score phase failed: %v", err)
	}
	if rep.Verdict != VerdictInconclusive || rep.CompleteQuartets != 1 || rep.TotalRows != 4 {
		t.Fatalf("unexpected score report: verdict=%s quartets=%d rows=%d", rep.Verdict, rep.CompleteQuartets, rep.TotalRows)
	}
}

func TestResumeDriverReject(t *testing.T) {
	t.Run("opt_in_gate_blocks_unset_and_zero_allows_one", func(t *testing.T) {
		cfg, _ := newDriverFixtureEnv(t, 1.92, "2027-01-01T00:00:00Z")
		for _, tc := range []struct {
			val       string
			wantCalls int
			wantMode  string
		}{
			{"", 0, "skipped"},
			{"0", 0, "skipped"},
			{"1", 1, "run"},
		} {
			t.Setenv("SILA_RESUME_LIVE", tc.val)
			runner := &fakeResumeRunner{}
			mode, err := dispatchResumeDriverLive(context.Background(), cfg, runner, []ResumeAssignment{makeFixtureAssignment(t, "A", "")})
			if err != nil {
				t.Fatalf("val=%q unexpected err: %v", tc.val, err)
			}
			if mode != tc.wantMode || len(runner.requests) != tc.wantCalls {
				t.Fatalf("val=%q got mode=%s calls=%d, want %s/%d", tc.val, mode, len(runner.requests), tc.wantMode, tc.wantCalls)
			}
		}
	})

	t.Run("unknown_phase_rejected", func(t *testing.T) {
		t.Setenv("SILA_RESUME_LIVE", "1")
		cfg, _ := newDriverFixtureEnv(t, 1.92, "2027-01-01T00:00:00Z")
		cfg.Phase = "bogus"
		if _, err := dispatchResumeDriverLive(context.Background(), cfg, &fakeResumeRunner{}, nil); err == nil {
			t.Fatalf("expected error on unknown phase")
		}
	})

	t.Run("expired_approval_blocks_before_run", func(t *testing.T) {
		cfg, _ := newDriverFixtureEnv(t, 5.0, "2026-01-01T00:00:00Z")
		runner := &fakeResumeRunner{}
		if _, _, err := runResumeDriverRunPhase(context.Background(), cfg, runner, []ResumeAssignment{makeFixtureAssignment(t, "A", "")}); err == nil || len(runner.requests) != 0 {
			t.Fatalf("expected expired approval error with 0 calls, got err=%v calls=%d", err, len(runner.requests))
		}
	})

	t.Run("protocol_digest_mismatch_rejected", func(t *testing.T) {
		cfg, _ := newDriverFixtureEnv(t, 5.0, "2027-01-01T00:00:00Z")
		tamperedProto := filepath.Join(t.TempDir(), "protocol.md")
		_ = os.WriteFile(tamperedProto, []byte("# Tampered protocol\n"), 0o600)
		cfg.ProtocolPath = tamperedProto
		if _, err := validateApproval(cfg); err == nil || !strings.Contains(err.Error(), "protocol") {
			t.Fatalf("expected protocol digest mismatch error, got %v", err)
		}
	})

	t.Run("unknown_approval_field_and_non_0700_dir_rejected", func(t *testing.T) {
		cfg, _ := newDriverFixtureEnv(t, 5.0, "2027-01-01T00:00:00Z")
		_ = os.WriteFile(filepath.Join(cfg.PrivateDir, "approval.json"), []byte(`{"owner":"jadmadi","bogus":true}`), 0o600)
		if _, err := validateApproval(cfg); err == nil {
			t.Fatalf("expected unknown field error")
		}
		cfg2, _ := newDriverFixtureEnv(t, 5.0, "2027-01-01T00:00:00Z")
		_ = os.Chmod(cfg2.PrivateDir, 0o755)
		if _, err := validateApproval(cfg2); err == nil || !strings.Contains(err.Error(), "0700") {
			t.Fatalf("expected 0700 permission error, got %v", err)
		}
	})

	t.Run("cross_invocation_spend_cap_blocks_before_overspend", func(t *testing.T) {
		// $0.50 allows 1 call ($0.48) across separate invocations; 2nd invocation MUST block!
		cfg, _ := newDriverFixtureEnv(t, 0.50, "2027-01-01T00:00:00Z")
		runner := &fakeResumeRunner{}
		if _, _, err := runResumeDriverRunPhase(context.Background(), cfg, runner, []ResumeAssignment{makeFixtureAssignment(t, "A", "")}); err != nil {
			t.Fatalf("first invocation: %v", err)
		}
		_, reserved, err := runResumeDriverRunPhase(context.Background(), cfg, runner, []ResumeAssignment{makeFixtureAssignment(t, "B", "")})
		if err == nil || !strings.Contains(err.Error(), "spend cap") || len(runner.requests) != 1 || reserved > 0.50 {
			t.Fatalf("cross-invocation overspend not blocked: err=%v calls=%d reserved=%.4f", err, len(runner.requests), reserved)
		}
	})

	t.Run("duplicate_in_batch_rejected", func(t *testing.T) {
		cfg, _ := newDriverFixtureEnv(t, 5.0, "2027-01-01T00:00:00Z")
		runner := &fakeResumeRunner{}
		a := makeFixtureAssignment(t, "A", "")
		if _, _, err := runResumeDriverRunPhase(context.Background(), cfg, runner, []ResumeAssignment{a, a}); err == nil || len(runner.requests) != 0 {
			t.Fatalf("duplicate batch must fail before dispatch, got err=%v calls=%d", err, len(runner.requests))
		}
	})

	t.Run("missing_or_duplicate_adjudication_and_candidate_mismatch_blocked", func(t *testing.T) {
		cfg, _ := newDriverFixtureEnv(t, 5.0, "2027-01-01T00:00:00Z")
		runner := &fakeResumeRunner{}
		if _, _, err := runResumeDriverRunPhase(context.Background(), cfg, runner, []ResumeAssignment{makeFixtureAssignment(t, "A", "")}); err != nil {
			t.Fatalf("run phase: %v", err)
		}
		cfg.Phase = "score"
		if _, err := runResumeDriverScorePhase(cfg); err == nil || !strings.Contains(err.Error(), "adjudication") {
			t.Fatalf("expected missing adjudication error, got %v", err)
		}

		// Write conflicting duplicate adjudication for the same blind_id.
		var bundles []blindedBundle
		raw, _ := os.ReadFile(filepath.Join(cfg.PrivateDir, "blinded-bundles.json"))
		_ = json.Unmarshal(raw, &bundles)
		dupAdjs := []blindAdjudication{
			{BlindID: bundles[0].BlindID, Accepted: false, Critical: true, CriticalReason: "wrong_branch"},
			{BlindID: bundles[0].BlindID, Accepted: true, Critical: false},
		}
		_ = writePrivateJSON0600(filepath.Join(cfg.PrivateDir, "adjudication.json"), dupAdjs)
		if _, err := runResumeDriverScorePhase(cfg); err == nil || !strings.Contains(err.Error(), "duplicate blind_id") {
			t.Fatalf("expected duplicate blind_id adjudication error, got %v", err)
		}

		cfg.CandidateSHA = "0000000000000000000000000000000000000000"
		if _, err := runResumeDriverScorePhase(cfg); err == nil || !strings.Contains(err.Error(), "candidate_sha") {
			t.Fatalf("expected candidate_sha mismatch error, got %v", err)
		}
	})
}
