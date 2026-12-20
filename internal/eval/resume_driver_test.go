package eval

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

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

// blindedBundle stages redacted, arm-neutral evidence needed by a blind
// adjudicator without revealing arm labels, Sila tool names, or raw traces.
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
	PrivateDir, Phase, CandidateSHA, Provider                         string
	ProtocolPath, ManifestPath, SkillPath, StartHookPath, EndHookPath string
	Now                                                               time.Time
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
	for _, p := range app.AllowedProviders {
		if isForbiddenClaudeRef(p) {
			return resumeApproval{}, fmt.Errorf("approval forbidden provider %q: Claude/Anthropic is excluded from the 576 study", p)
		}
	}
	if cfg.Provider != "" {
		if isForbiddenClaudeRef(cfg.Provider) {
			return resumeApproval{}, fmt.Errorf("forbidden provider %q: Claude/Anthropic is excluded from the 576 study", cfg.Provider)
		}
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
		if isForbiddenClaudeRef(m) {
			return resumeApproval{}, fmt.Errorf("approval forbidden model %q: Claude/Anthropic is excluded from the 576 study", m)
		}
		if err := validateResumeModelPrice(m, price); err != nil {
			return resumeApproval{}, err
		}
	}
	return app, nil
}

func loadManifestCaseMap(path string) (map[string]manifestCaseEntry, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m manifestFile
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	out := make(map[string]manifestCaseEntry, len(m.Cases))
	for _, c := range m.Cases {
		out[c.CaseID] = c
	}
	return out, nil
}

// orderAndValidateContiguousBatch validates every assignment against the
// approved manifest, sorts by (CaseID, frozen Order), and verifies that for
// each case the already-recorded keys plus new unrun arms form a contiguous
// prefix of the manifest's frozen arm Order (rejecting out-of-order partial
// batches that skip an earlier arm).
func orderAndValidateContiguousBatch(assignments []ResumeAssignment, manifestMap map[string]manifestCaseEntry, existingKeys map[string]bool) ([]ResumeAssignment, error) {
	seenInBatch := map[string]bool{}
	ordered := make([]ResumeAssignment, len(assignments))
	copy(ordered, assignments)
	byCaseNew := map[string]map[string]bool{}

	for i, a := range ordered {
		if a.Arm != "A" && a.Arm != "B" && a.Arm != "C" && a.Arm != "D" {
			return nil, fmt.Errorf("invalid arm %q for case %s", a.Arm, a.CaseID)
		}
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
		if !existingKeys[key] {
			if byCaseNew[a.CaseID] == nil {
				byCaseNew[a.CaseID] = map[string]bool{}
			}
			byCaseNew[a.CaseID][a.Arm] = true
		}
	}

	for cid, newArms := range byCaseNew {
		ord := manifestMap[cid].Order
		prefixLen := 0
		for prefixLen < len(ord) && existingKeys[cid+"\x00"+string(ord[prefixLen])] {
			prefixLen++
		}
		for idx := prefixLen; idx < len(ord); idx++ {
			if existingKeys[cid+"\x00"+string(ord[idx])] {
				return nil, fmt.Errorf("case %s ledger violates frozen order %s", cid, ord)
			}
		}
		wantCount := len(newArms)
		if prefixLen+wantCount > len(ord) {
			return nil, fmt.Errorf("case %s batch exceeds frozen arm count (%d + %d > %d)", cid, prefixLen, wantCount, len(ord))
		}
		for offset := 0; offset < wantCount; offset++ {
			arm := string(ord[prefixLen+offset])
			if !newArms[arm] {
				return nil, fmt.Errorf("case %s partial batch skips frozen arm %s in order %s", cid, arm, ord)
			}
		}
	}

	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].CaseID != ordered[j].CaseID {
			return ordered[i].CaseID < ordered[j].CaseID
		}
		ord := manifestMap[ordered[i].CaseID].Order
		return strings.Index(ord, ordered[i].Arm) < strings.Index(ord, ordered[j].Arm)
	})
	return ordered, nil
}

// reserveSpendAtomically serializes spend checks and updates across processes
// via an OS-locked, crash-released SQLite BEGIN IMMEDIATE transaction, reusing
// sufficient existing (case_id, arm) reservations while reserving any shortfall.
func reserveSpendAtomically(privDir, candidateSHA, caseID, arm string, callReserve, maxCostUSD float64) (float64, error) {
	return updateSpendReservation(privDir, candidateSHA, caseID, arm, callReserve, maxCostUSD, false)
}

func reconcileActualSpend(privDir, candidateSHA, caseID, arm string, actualUSD, maxCostUSD float64) (float64, error) {
	return updateSpendReservation(privDir, candidateSHA, caseID, arm, actualUSD, maxCostUSD, true)
}

func updateSpendReservation(privDir, candidateSHA, caseID, arm string, callReserve, maxCostUSD float64, commitOnExceed bool) (float64, error) {
	dbPath := filepath.Join(privDir, "reservations.db")
	if f, err := os.OpenFile(dbPath, os.O_CREATE|os.O_RDWR, 0o600); err != nil {
		return 0, fmt.Errorf("create reservation db: %w", err)
	} else {
		_ = f.Chmod(0o600)
		_ = f.Close()
	}
	db, err := sql.Open("sqlite", dbPath+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(DELETE)")
	if err != nil {
		return 0, err
	}
	defer db.Close()
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return 0, fmt.Errorf("acquire reservation lock: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(ctx, "ROLLBACK")
		}
	}()
	const ddl = `CREATE TABLE IF NOT EXISTS spend_reservations (case_id TEXT NOT NULL, arm TEXT NOT NULL, candidate_sha TEXT NOT NULL, reserved_usd REAL NOT NULL, PRIMARY KEY(case_id, arm))`
	if _, err := conn.ExecContext(ctx, ddl); err != nil {
		return 0, err
	}
	rows, err := conn.QueryContext(ctx, `SELECT case_id, arm, candidate_sha, reserved_usd FROM spend_reservations ORDER BY case_id, arm`)
	if err != nil {
		return 0, err
	}
	led, existingIdx := reservationLedger{CandidateSHA: candidateSHA}, -1
	for rows.Next() {
		var cid, a, csha string
		var usd float64
		if err := rows.Scan(&cid, &a, &csha, &usd); err != nil {
			_ = rows.Close()
			return 0, err
		}
		if csha != candidateSHA {
			_ = rows.Close()
			return 0, fmt.Errorf("reservations candidate_sha %s != %s", csha, candidateSHA)
		}
		if cid == caseID && a == arm {
			existingIdx = len(led.Entries)
		}
		led.Entries = append(led.Entries, reservationEntry{CaseID: cid, Arm: a, ReservedUSD: usd})
		led.TotalUSD += usd
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(led.Entries) == 0 {
		var legacy reservationLedger
		if lerr := loadStrictJSON(filepath.Join(privDir, "reservations.json"), &legacy); lerr == nil {
			if legacy.CandidateSHA != candidateSHA {
				return 0, fmt.Errorf("reservations candidate_sha %s != %s", legacy.CandidateSHA, candidateSHA)
			}
			for _, e := range legacy.Entries {
				if _, err := conn.ExecContext(ctx, `INSERT OR REPLACE INTO spend_reservations(case_id,arm,candidate_sha,reserved_usd) VALUES (?,?,?,?)`, e.CaseID, e.Arm, candidateSHA, e.ReservedUSD); err != nil {
					return 0, err
				}
				if e.CaseID == caseID && e.Arm == arm {
					existingIdx = len(led.Entries)
				}
				led.Entries = append(led.Entries, e)
				led.TotalUSD += e.ReservedUSD
			}
		} else if !os.IsNotExist(lerr) {
			return 0, fmt.Errorf("migrate reservations.json: %w", lerr)
		}
	}
	delta := callReserve
	if existingIdx >= 0 {
		delta = callReserve - led.Entries[existingIdx].ReservedUSD
		if delta <= 1e-12 {
			_, _ = conn.ExecContext(ctx, "COMMIT")
			committed = true
			return led.TotalUSD, nil
		}
	}
	exceeded := led.TotalUSD+delta > maxCostUSD+1e-12
	if exceeded && !commitOnExceed {
		return led.TotalUSD, fmt.Errorf("spend cap reached: reserved %.6f + next %.6f > max %.6f", led.TotalUSD, delta, maxCostUSD)
	}
	if existingIdx >= 0 {
		if _, err := conn.ExecContext(ctx, `UPDATE spend_reservations SET reserved_usd=? WHERE case_id=? AND arm=?`, callReserve, caseID, arm); err != nil {
			return led.TotalUSD, err
		}
		led.Entries[existingIdx].ReservedUSD = callReserve
	} else {
		if _, err := conn.ExecContext(ctx, `INSERT INTO spend_reservations(case_id,arm,candidate_sha,reserved_usd) VALUES (?,?,?,?)`, caseID, arm, candidateSHA, callReserve); err != nil {
			return led.TotalUSD, err
		}
		led.Entries = append(led.Entries, reservationEntry{CaseID: caseID, Arm: arm, ReservedUSD: callReserve})
	}
	led.TotalUSD += delta
	if err := writePrivateJSON0600(filepath.Join(privDir, "reservations.json"), led); err != nil {
		return led.TotalUSD, err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return led.TotalUSD, err
	}
	committed = true
	if exceeded {
		return led.TotalUSD, fmt.Errorf("spend cap exceeded after actual spend reconciliation: total %.6f > max %.6f", led.TotalUSD, maxCostUSD)
	}
	return led.TotalUSD, nil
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

// sanitizeToolEventsForBlinding maps arm-identifying tool names to arm-neutral
// labels and strips absolute UTC timestamps so execution order cannot reveal the arm.
func sanitizeToolEventsForBlinding(events []RedactedToolEvent) []RedactedToolEvent {
	if len(events) == 0 {
		return nil
	}
	out := make([]RedactedToolEvent, len(events))
	for i, e := range events {
		tool := e.Tool
		if isSilaToolName(tool) {
			tool = "context_lookup"
		}
		out[i] = RedactedToolEvent{Turn: e.Turn, Tool: tool}
	}
	return out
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
	ledgerPath := filepath.Join(cfg.PrivateDir, "observations.jsonl")
	existingKeys, err := loadExistingJSONLKeys(ledgerPath)
	if err != nil {
		return nil, 0, err
	}
	ordered, err := orderAndValidateContiguousBatch(assignments, manifestMap, existingKeys)
	if err != nil {
		return nil, 0, err
	}

	// Validate prior candidate state, reservations, and blind-key mapping BEFORE
	// any dispatch or no-call resume so corrupt state or candidate drift fails closed.
	var totalReserved float64
	var led reservationLedger
	if lerr := loadStrictJSON(filepath.Join(cfg.PrivateDir, "reservations.json"), &led); lerr == nil {
		if led.CandidateSHA != app.CandidateSHA {
			return nil, 0, fmt.Errorf("reservations candidate_sha %s != approval %s", led.CandidateSHA, app.CandidateSHA)
		}
		totalReserved = led.TotalUSD
	} else if !os.IsNotExist(lerr) {
		return nil, 0, fmt.Errorf("read reservations.json: %w", lerr)
	}
	var prevState resumeRunState
	if serr := loadStrictJSON(filepath.Join(cfg.PrivateDir, "run-state.json"), &prevState); serr == nil {
		if prevState.CandidateSHA != app.CandidateSHA {
			return nil, 0, fmt.Errorf("run-state candidate_sha %s != approval %s", prevState.CandidateSHA, app.CandidateSHA)
		}
	} else if !os.IsNotExist(serr) {
		return nil, 0, fmt.Errorf("read run-state.json: %w", serr)
	}
	existingBlindMap := map[string]string{}
	blindKeyPath := filepath.Join(cfg.PrivateDir, "blind-key.json")
	var prevKeys []blindKeyEntry
	if berr := loadStrictJSON(blindKeyPath, &prevKeys); berr == nil {
		for _, k := range prevKeys {
			existingBlindMap[k.CaseID+"\x00"+k.Arm] = k.BlindID
		}
	} else if !os.IsNotExist(berr) {
		return nil, 0, fmt.Errorf("read blind-key.json: %w", berr)
	}

	var ranNow []ResumeObservation
	for _, a := range ordered {
		if existingKeys[a.CaseID+"\x00"+a.Arm] {
			continue
		}
		price, ok := app.ModelPrices[a.Model]
		if !ok {
			return ranNow, totalReserved, fmt.Errorf("model %q missing from approval model_prices", a.Model)
		}
		if a.Arm == "C" || a.Arm == "D" {
			if a.SkillSHA256 != app.ControlDigests.SkillSHA256 ||
				a.StartHookSHA256 != app.ControlDigests.StartHookSHA256 ||
				a.EndHookSHA256 != app.ControlDigests.EndHookSHA256 {
				return ranNow, totalReserved, fmt.Errorf("arm %s control digests do not match frozen approval.json", a.Arm)
			}
		}
		if _, err := validateResumeAssignment(a); err != nil {
			return ranNow, totalReserved, err
		}
		budget := a.TokenBudget
		if budget <= 0 {
			budget = ResumeMaxTotalTokens
		}
		callReserve := worstCaseCallCostUSD(price, budget)
		nextTotal, err := reserveSpendAtomically(cfg.PrivateDir, app.CandidateSHA, a.CaseID, a.Arm, callReserve, app.MaxCostUSD)
		totalReserved = nextTotal
		if err != nil {
			return ranNow, totalReserved, err
		}

		a.OutputJSONLPath = ledgerPath
		obs, err := RunResume(ctx, runner, a)
		if err != nil {
			return ranNow, totalReserved, err
		}
		ranNow = append(ranNow, obs)
		if actual, ok := actualCallCostUSD(price, obs); ok && actual > callReserve+1e-12 {
			nextTotal, rerr := reconcileActualSpend(cfg.PrivateDir, app.CandidateSHA, a.CaseID, a.Arm, actual, app.MaxCostUSD)
			totalReserved = nextTotal
			if rerr != nil {
				return ranNow, totalReserved, rerr
			}
		}
	}

	allRecorded, err := readObservationsJSONL(ledgerPath)
	if err != nil {
		return ranNow, totalReserved, err
	}
	bundles := make([]blindedBundle, 0, len(allRecorded))
	keys := make([]blindKeyEntry, 0, len(allRecorded))
	for _, obs := range allRecorded {
		ca := obs.CaseID + "\x00" + obs.Arm
		bid := existingBlindMap[ca]
		if bid == "" {
			bid, err = randomOpaqueBlindID()
			if err != nil {
				return ranNow, totalReserved, err
			}
		}
		bundles = append(bundles, blindedBundle{
			BlindID:            bid,
			CaseID:             obs.CaseID,
			ProcessStatus:      obs.ProcessStatus,
			ElapsedMS:          obs.ElapsedMS,
			Status:             obs.Status,
			TraceDigest:        obs.TraceDigest,
			RedactedToolEvents: sanitizeToolEventsForBlinding(obs.RedactedToolEvents),
		})
		keys = append(keys, blindKeyEntry{BlindID: bid, CaseID: obs.CaseID, Arm: obs.Arm})
	}
	if err := cryptoShuffleBundles(bundles); err != nil {
		return ranNow, totalReserved, err
	}
	if err := writePrivateJSON0600(filepath.Join(cfg.PrivateDir, "blinded-bundles.json"), bundles); err != nil {
		return ranNow, totalReserved, err
	}
	if err := writePrivateJSON0600(blindKeyPath, keys); err != nil {
		return ranNow, totalReserved, err
	}
	if err := writePrivateJSON0600(filepath.Join(cfg.PrivateDir, "run-state.json"), resumeRunState{
		CandidateSHA: app.CandidateSHA,
		ReservedUSD:  totalReserved,
		Phase:        "run",
	}); err != nil {
		return ranNow, totalReserved, err
	}
	return ranNow, totalReserved, nil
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
	rep, err := ScoreResume(rows)
	if err != nil {
		return ResumeReport{}, err
	}
	if err := writePrivateJSON0600(filepath.Join(cfg.PrivateDir, "score-report.json"), rep); err != nil {
		return rep, err
	}
	return rep, nil
}

func shouldRunLiveDriver() bool {
	return os.Getenv("SILA_RESUME_LIVE") == "1"
}

func dispatchResumeDriverLive(ctx context.Context, cfg resumeDriverConfig, runner HarnessRunner, assignments []ResumeAssignment) (string, *ResumeReport, error) {
	if !shouldRunLiveDriver() {
		return "skipped", nil, nil
	}
	switch cfg.Phase {
	case "run":
		if runner == nil {
			return "", nil, errors.New("live run phase requires an owner-wired ResumeCapableRunner adapter")
		}
		if len(assignments) == 0 {
			return "", nil, errors.New("live run phase requires owner-supplied private offline assignments")
		}
		_, _, err := runResumeDriverRunPhase(ctx, cfg, runner, assignments)
		return "run", nil, err
	case "score":
		rep, err := runResumeDriverScorePhase(cfg)
		if err != nil {
			return "score", nil, err
		}
		return "score", &rep, nil
	default:
		return "", nil, fmt.Errorf("unknown SILA_RESUME_PHASE %q (expected 'run' or 'score')", cfg.Phase)
	}
}

func newDriverFixtureEnv(t *testing.T, maxCostUSD float64, expiry string) (resumeDriverConfig, resumeApproval) {
	t.Helper()
	privDir := filepath.Join(t.TempDir(), "private-resume")
	if err := os.MkdirAll(privDir, 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(privDir, 0o700)
	mustSHA := func(p string) string {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return sha256HexOfBytes(b)
	}
	protocolPath := filepath.Join("..", "..", "docs", "resume-protocol.md")
	manifestPath := filepath.Join("..", "..", "evals", "resume-cases.json")
	skillPath := filepath.Join("..", "..", "evals", "resume-skill.md")
	startPath := filepath.Join("..", "..", "evals", "resume-start.sh")
	endPath := filepath.Join("..", "..", "evals", "resume-end.sh")

	app := resumeApproval{
		Owner: "jadmadi", Expiry: expiry,
		ProtocolSHA256: mustSHA(protocolPath), ManifestSHA256: mustSHA(manifestPath),
		CandidateSHA: "41f3a91fe4cd21e998ec0fb8b2d4edb13e6fc952", AllowedProviders: []string{"fake-resume"},
		MaxCostUSD: maxCostUSD,
		ModelPrices: map[string]resumeModelPrice{
			"grok-4.7": {InputPer1M: 2.0, OutputPer1M: 6.0, CacheReadPer1M: 0.2, MaxCallCostUSD: 0.48},
		},
		ControlDigests: resumeControlDigests{
			SkillSHA256: mustSHA(skillPath), StartHookSHA256: mustSHA(startPath), EndHookSHA256: mustSHA(endPath),
		},
	}
	if err := writePrivateJSON0600(filepath.Join(privDir, "approval.json"), app); err != nil {
		t.Fatal(err)
	}
	return resumeDriverConfig{
		PrivateDir: privDir, Phase: "run", CandidateSHA: app.CandidateSHA, Provider: "fake-resume",
		ProtocolPath: protocolPath, ManifestPath: manifestPath, SkillPath: skillPath,
		StartHookPath: startPath, EndHookPath: endPath, Now: time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC),
	}, app
}

// TestResumeDriverLive is the opt-in manual live boundary. It skips unless
// SILA_RESUME_LIVE=1 is set. Phase "score" executes directly and writes
// score-report.json; phase "run" intentionally fails closed until an
// owner-wired ResumeCapableRunner and private corpus loader are supplied.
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
	var runner HarnessRunner
	var assignments []ResumeAssignment
	if cfg.Phase == "run" {
		app, err := validateApproval(cfg)
		if err != nil {
			t.Fatalf("approval validation failed: %v", err)
		}
		runner, err = NewResumeHarnessRunner(cfg.Provider, os.Getenv("SILA_RESUME_RUNNER_BIN"))
		if err != nil {
			t.Fatalf("live runner init failed: %v", err)
		}
		assignments, err = LoadPrivateResumeAssignments(cfg.PrivateDir, cfg.ManifestPath, cfg.SkillPath, cfg.StartHookPath, cfg.EndHookPath, app.CandidateSHA)
		if err != nil {
			t.Fatalf("load private assignments failed: %v", err)
		}
	}
	mode, rep, err := dispatchResumeDriverLive(context.Background(), cfg, runner, assignments)
	if err != nil {
		t.Fatalf("live driver phase %q failed: %v", cfg.Phase, err)
	}
	if mode == "score" && rep != nil {
		t.Logf("score verdict=%s reasons=%v quartets=%d/%d", rep.Verdict, rep.ReasonCodes, rep.CompleteQuartets, rep.ExpectedQuartets)
	}
}

func TestResumeDriver(t *testing.T) {
	cfg, _ := newDriverFixtureEnv(t, 1.92, "2027-01-01T00:00:00Z")
	runner := &fakeResumeRunner{
		fn: func(ctx context.Context, req RunRequest) (*RunResult, error) {
			tools := []ToolCallRecord{{Tool: "git_status", Turn: 1, Timestamp: "2026-12-19T00:00:01Z"}}
			if req.Arm == "D" {
				tools = append(tools, ToolCallRecord{Tool: "sila_prime", Turn: 2, Timestamp: "2026-12-19T00:00:02Z"})
			}
			return &RunResult{
				CaseID: req.Case.ID, Arm: req.Arm, ExitCode: 0, Duration: 10 * time.Millisecond,
				ToolCalls: tools,
				Tokens:    TokenUsage{PromptTokens: 400, CompletionTokens: 150, TotalTokens: 550, Measured: true},
			}, nil
		},
	}

	// Manifest order for R01-C01 is DABC. Run contiguous prefix [A, D] (which
	// sorts to D, A), capture its blind IDs, then resume with all 4 arms!
	aD := makeFixtureAssignment(t, "D", "")
	aA := makeFixtureAssignment(t, "A", "")
	aB := makeFixtureAssignment(t, "B", "")
	aC := makeFixtureAssignment(t, "C", "")

	if _, _, err := runResumeDriverRunPhase(context.Background(), cfg, runner, []ResumeAssignment{aA, aD}); err != nil {
		t.Fatalf("prefix [D,A] run failed: %v", err)
	}
	if runner.requests[0].Arm != "D" || runner.requests[1].Arm != "A" {
		t.Fatalf("prefix dispatch order = %s,%s, want D,A", runner.requests[0].Arm, runner.requests[1].Arm)
	}
	var prefixKeys []blindKeyEntry
	if err := loadStrictJSON(filepath.Join(cfg.PrivateDir, "blind-key.json"), &prefixKeys); err != nil {
		t.Fatal(err)
	}
	prefixBlindByArm := map[string]string{}
	for _, k := range prefixKeys {
		prefixBlindByArm[k.Arm] = k.BlindID
	}

	// Resume with full batch [A,B,C,D]: must skip D,A, dispatch B,C, preserve D,A blind IDs!
	obs2, reserved, err := runResumeDriverRunPhase(context.Background(), cfg, runner, []ResumeAssignment{aA, aB, aC, aD})
	if err != nil {
		t.Fatalf("resumed run failed: %v", err)
	}
	if len(obs2) != 2 || len(runner.requests) != 4 || math.Abs(reserved-1.92) > 1e-9 {
		t.Fatalf("resumed=%d calls=%d reserved=%.4f", len(obs2), len(runner.requests), reserved)
	}
	if runner.requests[2].Arm != "B" || runner.requests[3].Arm != "C" {
		t.Fatalf("resumed dispatch order = %s,%s, want B,C", runner.requests[2].Arm, runner.requests[3].Arm)
	}

	var allKeys []blindKeyEntry
	if err := loadStrictJSON(filepath.Join(cfg.PrivateDir, "blind-key.json"), &allKeys); err != nil {
		t.Fatal(err)
	}
	for _, k := range allKeys {
		if prev, ok := prefixBlindByArm[k.Arm]; ok && prev != k.BlindID {
			t.Fatalf("blind ID for arm %s rotated on resume: %s -> %s", k.Arm, prev, k.BlindID)
		}
	}

	// Blinded bundles must scrub arm labels AND arm-identifying sila_prime tool names.
	rawBundles, err := os.ReadFile(filepath.Join(cfg.PrivateDir, "blinded-bundles.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawBundles), `"arm"`) || strings.Contains(string(rawBundles), "sila_prime") {
		t.Fatalf("blinded bundles leaked arm or sila tool name:\n%s", rawBundles)
	}
	var bundles []blindedBundle
	if err := json.Unmarshal(rawBundles, &bundles); err != nil || len(bundles) != 4 {
		t.Fatalf("parse 4 bundles: err=%v len=%d", err, len(bundles))
	}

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

	t.Setenv("SILA_RESUME_LIVE", "1")
	cfg.Phase = "score"
	mode, rep, err := dispatchResumeDriverLive(context.Background(), cfg, nil, nil)
	if err != nil || mode != "score" || rep == nil || rep.Verdict != VerdictInconclusive || rep.CompleteQuartets != 1 {
		t.Fatalf("score dispatch failed: mode=%s rep=%+v err=%v", mode, rep, err)
	}
	if _, err := os.Stat(filepath.Join(cfg.PrivateDir, "score-report.json")); err != nil {
		t.Fatalf("score-report.json not written: %v", err)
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
			mode, _, err := dispatchResumeDriverLive(context.Background(), cfg, runner, []ResumeAssignment{makeFixtureAssignment(t, "D", "")})
			if err != nil {
				t.Fatalf("val=%q unexpected err: %v", tc.val, err)
			}
			if mode != tc.wantMode || len(runner.requests) != tc.wantCalls {
				t.Fatalf("val=%q got mode=%s calls=%d, want %s/%d", tc.val, mode, len(runner.requests), tc.wantMode, tc.wantCalls)
			}
		}
	})

	t.Run("partial_batch_skipping_earlier_frozen_arm_rejected", func(t *testing.T) {
		cfg, _ := newDriverFixtureEnv(t, 5.0, "2027-01-01T00:00:00Z")
		runner := &fakeResumeRunner{}
		// Manifest order for R01-C01 is DABC; submitting [A, B] without D must fail closed.
		_, _, err := runResumeDriverRunPhase(context.Background(), cfg, runner, []ResumeAssignment{
			makeFixtureAssignment(t, "A", ""),
			makeFixtureAssignment(t, "B", ""),
		})
		if err == nil || !strings.Contains(err.Error(), "skips frozen arm D") || len(runner.requests) != 0 {
			t.Fatalf("expected skipped frozen arm D error with 0 calls, got err=%v calls=%d", err, len(runner.requests))
		}
	})

	t.Run("preflight_rejection_does_not_consume_spend_cap", func(t *testing.T) {
		cfg, _ := newDriverFixtureEnv(t, 0.50, "2027-01-01T00:00:00Z")
		runner := &fakeResumeRunner{}
		bad := makeFixtureAssignment(t, "D", "")
		bad.SnapshotSHA256 = strings.Repeat("0", 64)
		if _, _, err := runResumeDriverRunPhase(context.Background(), cfg, runner, []ResumeAssignment{bad}); err == nil {
			t.Fatalf("expected preflight snapshot mismatch")
		}
		// Corrected retry must still succeed under the $0.50 cap!
		good := makeFixtureAssignment(t, "D", "")
		if _, reserved, err := runResumeDriverRunPhase(context.Background(), cfg, runner, []ResumeAssignment{good}); err != nil || reserved > 0.50 {
			t.Fatalf("corrected retry after preflight failure hit cap: err=%v reserved=%.4f", err, reserved)
		}
	})

	t.Run("unknown_phase_and_expired_and_protocol_mismatch_rejected", func(t *testing.T) {
		t.Setenv("SILA_RESUME_LIVE", "1")
		cfg, _ := newDriverFixtureEnv(t, 1.92, "2027-01-01T00:00:00Z")
		cfg.Phase = "bogus"
		if _, _, err := dispatchResumeDriverLive(context.Background(), cfg, &fakeResumeRunner{}, nil); err == nil {
			t.Fatalf("expected error on unknown phase")
		}
		expCfg, _ := newDriverFixtureEnv(t, 5.0, "2026-01-01T00:00:00Z")
		if _, _, err := runResumeDriverRunPhase(context.Background(), expCfg, &fakeResumeRunner{}, []ResumeAssignment{makeFixtureAssignment(t, "D", "")}); err == nil {
			t.Fatalf("expected expired approval error")
		}
		protoCfg, _ := newDriverFixtureEnv(t, 5.0, "2027-01-01T00:00:00Z")
		tampered := filepath.Join(t.TempDir(), "protocol.md")
		_ = os.WriteFile(tampered, []byte("# Tampered\n"), 0o600)
		protoCfg.ProtocolPath = tampered
		if _, err := validateApproval(protoCfg); err == nil || !strings.Contains(err.Error(), "protocol") {
			t.Fatalf("expected protocol mismatch error, got %v", err)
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
			t.Fatalf("expected 0700 error, got %v", err)
		}
	})

	t.Run("cross_invocation_spend_cap_and_retry_shortfall_blocked", func(t *testing.T) {
		cfg, _ := newDriverFixtureEnv(t, 0.50, "2027-01-01T00:00:00Z")
		runner := &fakeResumeRunner{}
		if _, _, err := runResumeDriverRunPhase(context.Background(), cfg, runner, []ResumeAssignment{makeFixtureAssignment(t, "D", "")}); err != nil {
			t.Fatalf("first invocation: %v", err)
		}
		_, reserved, err := runResumeDriverRunPhase(context.Background(), cfg, runner, []ResumeAssignment{makeFixtureAssignment(t, "A", "")})
		if err == nil || !strings.Contains(err.Error(), "spend cap") || len(runner.requests) != 1 || reserved > 0.50 {
			t.Fatalf("cross-invocation overspend not blocked: err=%v calls=%d reserved=%.4f", err, len(runner.requests), reserved)
		}
		// Smaller reservation ($0.015) reused at same budget, rejected when retry grows to $0.48 > $0.02 cap.
		cfgSmall, appSmall := newDriverFixtureEnv(t, 0.02, "2027-01-01T00:00:00Z")
		if tot, err := reserveSpendAtomically(cfgSmall.PrivateDir, appSmall.CandidateSHA, "R01-C01", "D", 0.015, 0.02); err != nil || math.Abs(tot-0.015) > 1e-9 {
			t.Fatalf("initial small reserve failed: tot=%.4f err=%v", tot, err)
		}
		if tot, err := reserveSpendAtomically(cfgSmall.PrivateDir, appSmall.CandidateSHA, "R01-C01", "D", 0.015, 0.02); err != nil || math.Abs(tot-0.015) > 1e-9 {
			t.Fatalf("same-budget retry double-charged: tot=%.4f err=%v", tot, err)
		}
		if _, err := reserveSpendAtomically(cfgSmall.PrivateDir, appSmall.CandidateSHA, "R01-C01", "D", 0.48, 0.02); err == nil || !strings.Contains(err.Error(), "spend cap") {
			t.Fatalf("larger-budget retry must fail spend cap, got %v", err)
		}
	})

	t.Run("duplicate_in_batch_and_missing_or_dup_adjudication_blocked", func(t *testing.T) {
		cfg, _ := newDriverFixtureEnv(t, 5.0, "2027-01-01T00:00:00Z")
		runner := &fakeResumeRunner{}
		d := makeFixtureAssignment(t, "D", "")
		if _, _, err := runResumeDriverRunPhase(context.Background(), cfg, runner, []ResumeAssignment{d, d}); err == nil || len(runner.requests) != 0 {
			t.Fatalf("duplicate batch must fail before dispatch")
		}
		if _, _, err := runResumeDriverRunPhase(context.Background(), cfg, runner, []ResumeAssignment{d}); err != nil {
			t.Fatalf("run phase: %v", err)
		}
		cfg.Phase = "score"
		if _, err := runResumeDriverScorePhase(cfg); err == nil || !strings.Contains(err.Error(), "adjudication") {
			t.Fatalf("expected missing adjudication error, got %v", err)
		}
		var bundles []blindedBundle
		raw, _ := os.ReadFile(filepath.Join(cfg.PrivateDir, "blinded-bundles.json"))
		_ = json.Unmarshal(raw, &bundles)
		dupAdjs := []blindAdjudication{
			{BlindID: bundles[0].BlindID, Accepted: false, Critical: true, CriticalReason: "wrong_branch"},
			{BlindID: bundles[0].BlindID, Accepted: true, Critical: false},
		}
		_ = writePrivateJSON0600(filepath.Join(cfg.PrivateDir, "adjudication.json"), dupAdjs)
		if _, err := runResumeDriverScorePhase(cfg); err == nil || !strings.Contains(err.Error(), "duplicate blind_id") {
			t.Fatalf("expected duplicate blind_id error, got %v", err)
		}
		cfg.CandidateSHA = "0000000000000000000000000000000000000000"
		if _, err := runResumeDriverScorePhase(cfg); err == nil || !strings.Contains(err.Error(), "candidate_sha") {
			t.Fatalf("expected candidate_sha mismatch error, got %v", err)
		}
	})
}
