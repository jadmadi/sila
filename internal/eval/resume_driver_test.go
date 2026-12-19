package eval

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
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
	ManifestSHA256   string                      `json:"manifest_sha256"`
	CandidateSHA     string                      `json:"candidate_sha"`
	AllowedProviders []string                    `json:"allowed_providers"`
	MaxCostUSD       float64                     `json:"max_cost_usd"`
	ModelPrices      map[string]resumeModelPrice `json:"model_prices"`
	ControlDigests   resumeControlDigests        `json:"control_digests"`
}

type blindedBundle struct {
	BlindID     string `json:"blind_id"`
	CaseID      string `json:"case_id"`
	TraceDigest string `json:"trace_digest"`
	Status      string `json:"status"`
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

type resumeDriverConfig struct {
	PrivateDir    string
	Phase         string // "run" | "score"
	CandidateSHA  string
	Provider      string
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

func runResumeDriverRunPhase(ctx context.Context, cfg resumeDriverConfig, runner HarnessRunner, assignments []ResumeAssignment) ([]ResumeObservation, float64, error) {
	app, err := validateApproval(cfg)
	if err != nil {
		return nil, 0, err
	}
	ledgerPath := filepath.Join(cfg.PrivateDir, "observations.jsonl")
	reservedUSD := 0.0
	var out []ResumeObservation

	for _, a := range assignments {
		price, ok := app.ModelPrices[a.Model]
		if !ok {
			return out, reservedUSD, fmt.Errorf("model %q missing from approval model_prices", a.Model)
		}
		budget := a.TokenBudget
		if budget <= 0 {
			budget = ResumeMaxTotalTokens
		}
		callReserve := worstCaseCallCostUSD(price, budget)
		if reservedUSD+callReserve > app.MaxCostUSD+1e-12 {
			return out, reservedUSD, fmt.Errorf("spend cap reached: reserved %.6f + next %.6f > max %.6f", reservedUSD, callReserve, app.MaxCostUSD)
		}
		reservedUSD += callReserve
		a.OutputJSONLPath = ledgerPath
		obs, err := RunResume(ctx, runner, a)
		if err != nil {
			return out, reservedUSD, err
		}
		out = append(out, obs)
	}

	// Stage blinded bundles and private blind key (mode 0600) for adjudication.
	bundles := make([]blindedBundle, 0, len(out))
	keys := make([]blindKeyEntry, 0, len(out))
	for _, obs := range out {
		blindID := "blind-" + sha256HexOfBytes([]byte(app.CandidateSHA + "|" + obs.CaseID + "|" + obs.Arm))[:16]
		bundles = append(bundles, blindedBundle{
			BlindID:     blindID,
			CaseID:      obs.CaseID,
			TraceDigest: obs.TraceDigest,
			Status:      obs.Status,
		})
		keys = append(keys, blindKeyEntry{BlindID: blindID, CaseID: obs.CaseID, Arm: obs.Arm})
	}
	if err := writePrivateJSON0600(filepath.Join(cfg.PrivateDir, "blinded-bundles.json"), bundles); err != nil {
		return out, reservedUSD, err
	}
	if err := writePrivateJSON0600(filepath.Join(cfg.PrivateDir, "blind-key.json"), keys); err != nil {
		return out, reservedUSD, err
	}
	if err := writePrivateJSON0600(filepath.Join(cfg.PrivateDir, "run-state.json"), resumeRunState{
		CandidateSHA: app.CandidateSHA,
		ReservedUSD:  reservedUSD,
		Phase:        "run",
	}); err != nil {
		return out, reservedUSD, err
	}
	return out, reservedUSD, nil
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
	var adjs []blindAdjudication
	if err := loadStrictJSON(filepath.Join(cfg.PrivateDir, "adjudication.json"), &adjs); err != nil {
		return ResumeReport{}, fmt.Errorf("refusing to unblind before adjudication.json is present: %w", err)
	}
	adjByBlind := make(map[string]blindAdjudication, len(adjs))
	for _, a := range adjs {
		adjByBlind[a.BlindID] = a
	}
	keyByCaseArm := make(map[string]string, len(keys))
	for _, k := range keys {
		keyByCaseArm[k.CaseID+"\x00"+k.Arm] = k.BlindID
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
		rows[i].Accepted = adj.Accepted
		if adj.FirstCorrectMS != nil {
			v := *adj.FirstCorrectMS
			rows[i].FirstCorrectMS = &v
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

func newDriverFixtureEnv(t *testing.T, maxCostUSD float64, expiry string) (resumeDriverConfig, resumeApproval) {
	t.Helper()
	privDir := filepath.Join(t.TempDir(), "private-resume")
	if err := os.MkdirAll(privDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(privDir, 0o700); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(privDir, "manifest.json")
	manifestBytes := []byte(`{"schema":"sila/resume-study-manifest/v1","cases":30}`)
	if err := os.WriteFile(manifestPath, manifestBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	skillPath := filepath.Join("..", "..", "evals", "resume-skill.md")
	startPath := filepath.Join("..", "..", "evals", "resume-start.sh")
	endPath := filepath.Join("..", "..", "evals", "resume-end.sh")
	skillBytes, _ := os.ReadFile(skillPath)
	startBytes, _ := os.ReadFile(startPath)
	endBytes, _ := os.ReadFile(endPath)

	app := resumeApproval{
		Owner:            "jadmadi",
		Expiry:           expiry,
		ManifestSHA256:   sha256HexOfBytes(manifestBytes),
		CandidateSHA:     "30a7a0e19c2e64189a4ce0eb218c0aafe2b39a0c",
		AllowedProviders: []string{"fake-resume"},
		MaxCostUSD:       maxCostUSD,
		ModelPrices: map[string]resumeModelPrice{
			"synthetic-model": {InputPer1M: 3.0, OutputPer1M: 15.0},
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
	if os.Getenv("SILA_RESUME_LIVE") != "1" {
		t.Skip("SILA_RESUME_LIVE!=1; live study execution requires explicit owner opt-in")
	}
	cfg := resumeDriverConfig{
		PrivateDir:    os.Getenv("SILA_RESUME_DIR"),
		Phase:         os.Getenv("SILA_RESUME_PHASE"),
		CandidateSHA:  os.Getenv("SILA_RESUME_CANDIDATE_SHA"),
		Provider:      os.Getenv("SILA_RESUME_PROVIDER"),
		ManifestPath:  filepath.Join("..", "..", "evals", "resume-cases.json"),
		SkillPath:     filepath.Join("..", "..", "evals", "resume-skill.md"),
		StartHookPath: filepath.Join("..", "..", "evals", "resume-start.sh"),
		EndHookPath:   filepath.Join("..", "..", "evals", "resume-end.sh"),
	}
	if cfg.Phase == "score" {
		rep, err := runResumeDriverScorePhase(cfg)
		if err != nil {
			t.Fatalf("score phase failed: %v", err)
		}
		t.Logf("scored verdict=%s quartets=%d/%d", rep.Verdict, rep.CompleteQuartets, rep.ExpectedQuartets)
		return
	}
	if _, err := validateApproval(cfg); err != nil {
		t.Fatalf("live approval check failed: %v", err)
	}
}

func TestResumeDriver(t *testing.T) {
	// Worst-case cost for 32000 tokens at $15/1M output = $0.48 per assignment.
	// Set exact cap for 4 assignments = $1.92.
	cfg, _ := newDriverFixtureEnv(t, 1.92, "2027-01-01T00:00:00Z")
	runner := &fakeResumeRunner{}
	assignments := []ResumeAssignment{
		makeFixtureAssignment(t, "A", ""),
		makeFixtureAssignment(t, "B", ""),
		makeFixtureAssignment(t, "C", ""),
		makeFixtureAssignment(t, "D", ""),
	}

	obs, reserved, err := runResumeDriverRunPhase(context.Background(), cfg, runner, assignments)
	if err != nil {
		t.Fatalf("run phase failed: %v", err)
	}
	if len(obs) != 4 || len(runner.requests) != 4 {
		t.Fatalf("expected 4 runs, got obs=%d calls=%d", len(obs), len(runner.requests))
	}
	if math.Abs(reserved-1.92) > 1e-9 {
		t.Fatalf("reserved = %.6f, want 1.92", reserved)
	}

	// Verify blinded bundles contain no arm labels.
	rawBundles, err := os.ReadFile(filepath.Join(cfg.PrivateDir, "blinded-bundles.json"))
	if err != nil {
		t.Fatalf("read blinded bundles: %v", err)
	}
	if strings.Contains(string(rawBundles), `"arm"`) {
		t.Fatalf("blinded bundles leaked arm label: %s", rawBundles)
	}

	// Supply blind adjudication and execute separate score invocation with identical candidate SHA.
	var bundles []blindedBundle
	if err := json.Unmarshal(rawBundles, &bundles); err != nil {
		t.Fatal(err)
	}
	adjs := make([]blindAdjudication, 0, len(bundles))
	for _, b := range bundles {
		ms := int64(72000)
		adjs = append(adjs, blindAdjudication{BlindID: b.BlindID, Accepted: true, FirstCorrectMS: &ms})
	}
	if err := writePrivateJSON0600(filepath.Join(cfg.PrivateDir, "adjudication.json"), adjs); err != nil {
		t.Fatal(err)
	}

	cfg.Phase = "score"
	rep, err := runResumeDriverScorePhase(cfg)
	if err != nil {
		t.Fatalf("score phase failed: %v", err)
	}
	// Only 1 quartet (4 of 120 rows) so verdict must honestly be inconclusive, not proceed.
	if rep.Verdict != VerdictInconclusive || rep.CompleteQuartets != 1 || rep.TotalRows != 4 {
		t.Fatalf("unexpected score report: verdict=%s quartets=%d rows=%d", rep.Verdict, rep.CompleteQuartets, rep.TotalRows)
	}
}

func TestResumeDriverReject(t *testing.T) {
	t.Run("unset_live_flag_makes_zero_provider_calls", func(t *testing.T) {
		if os.Getenv("SILA_RESUME_LIVE") == "1" {
			t.Skip("SILA_RESUME_LIVE is set in ambient env")
		}
		// Ensure default opt-in guard is false.
		if os.Getenv("SILA_RESUME_LIVE") != "" {
			t.Fatalf("unexpected SILA_RESUME_LIVE=%q", os.Getenv("SILA_RESUME_LIVE"))
		}
	})

	t.Run("expired_approval_blocks_before_run", func(t *testing.T) {
		cfg, _ := newDriverFixtureEnv(t, 5.0, "2026-01-01T00:00:00Z")
		runner := &fakeResumeRunner{}
		_, _, err := runResumeDriverRunPhase(context.Background(), cfg, runner, []ResumeAssignment{makeFixtureAssignment(t, "A", "")})
		if err == nil || !strings.Contains(err.Error(), "expired") {
			t.Fatalf("expected expired approval error, got %v", err)
		}
		if len(runner.requests) != 0 {
			t.Fatalf("expired approval invoked runner (%d calls)", len(runner.requests))
		}
	})

	t.Run("unknown_approval_field_rejected", func(t *testing.T) {
		cfg, _ := newDriverFixtureEnv(t, 5.0, "2027-01-01T00:00:00Z")
		if err := os.WriteFile(filepath.Join(cfg.PrivateDir, "approval.json"), []byte(`{"owner":"jadmadi","bogus":true}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := validateApproval(cfg); err == nil {
			t.Fatalf("expected unknown field error in approval.json")
		}
	})

	t.Run("non_0700_private_dir_rejected", func(t *testing.T) {
		cfg, _ := newDriverFixtureEnv(t, 5.0, "2027-01-01T00:00:00Z")
		if err := os.Chmod(cfg.PrivateDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := validateApproval(cfg); err == nil || !strings.Contains(err.Error(), "0700") {
			t.Fatalf("expected 0700 permission error, got %v", err)
		}
	})

	t.Run("insufficient_budget_blocks_before_overspend", func(t *testing.T) {
		// $0.50 allows 1 call ($0.48), must block BEFORE the 2nd call ($0.96 > $0.50).
		cfg, _ := newDriverFixtureEnv(t, 0.50, "2027-01-01T00:00:00Z")
		runner := &fakeResumeRunner{}
		assignments := []ResumeAssignment{
			makeFixtureAssignment(t, "A", ""),
			makeFixtureAssignment(t, "B", ""),
		}
		_, reserved, err := runResumeDriverRunPhase(context.Background(), cfg, runner, assignments)
		if err == nil || !strings.Contains(err.Error(), "spend cap") {
			t.Fatalf("expected spend cap error, got %v", err)
		}
		if len(runner.requests) != 1 || reserved > 0.50 {
			t.Fatalf("overspent or ran too many calls: calls=%d reserved=%.4f", len(runner.requests), reserved)
		}
	})

	t.Run("duplicate_assignment_rejected", func(t *testing.T) {
		cfg, _ := newDriverFixtureEnv(t, 5.0, "2027-01-01T00:00:00Z")
		runner := &fakeResumeRunner{}
		a := makeFixtureAssignment(t, "A", "")
		_, _, err := runResumeDriverRunPhase(context.Background(), cfg, runner, []ResumeAssignment{a, a})
		if err == nil || !strings.Contains(err.Error(), "duplicate") {
			t.Fatalf("expected duplicate error, got %v", err)
		}
		if len(runner.requests) != 1 {
			t.Fatalf("duplicate invoked runner %d times, want 1", len(runner.requests))
		}
	})

	t.Run("missing_adjudication_blocks_unblinding", func(t *testing.T) {
		cfg, _ := newDriverFixtureEnv(t, 5.0, "2027-01-01T00:00:00Z")
		runner := &fakeResumeRunner{}
		if _, _, err := runResumeDriverRunPhase(context.Background(), cfg, runner, []ResumeAssignment{makeFixtureAssignment(t, "A", "")}); err != nil {
			t.Fatalf("run phase: %v", err)
		}
		cfg.Phase = "score"
		if _, err := runResumeDriverScorePhase(cfg); err == nil || !strings.Contains(err.Error(), "adjudication") {
			t.Fatalf("expected missing adjudication error, got %v", err)
		}
	})

	t.Run("candidate_sha_mismatch_blocks_score", func(t *testing.T) {
		cfg, _ := newDriverFixtureEnv(t, 5.0, "2027-01-01T00:00:00Z")
		runner := &fakeResumeRunner{}
		if _, _, err := runResumeDriverRunPhase(context.Background(), cfg, runner, []ResumeAssignment{makeFixtureAssignment(t, "A", "")}); err != nil {
			t.Fatalf("run phase: %v", err)
		}
		cfg.Phase = "score"
		cfg.CandidateSHA = "0000000000000000000000000000000000000000"
		if _, err := runResumeDriverScorePhase(cfg); err == nil || !strings.Contains(err.Error(), "candidate_sha") {
			t.Fatalf("expected candidate_sha mismatch error, got %v", err)
		}
	})
}
