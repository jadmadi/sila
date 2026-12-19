package eval

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/dream"
	"github.com/jadmadi/sila/internal/goals"
	"github.com/jadmadi/sila/internal/store"
)

const (
	componentReplaySeed  = 20261217
	componentReplayReps  = 30
	projectBCanaryToken  = "PROJECT_B_CANARY_FORBIDDEN_IN_A"
	oldFactToken         = "NEXT_ACTION_OLD_REDIS"
	newFactToken         = "NEXT_ACTION_NEW_SQLITE"
	oldTranscriptToken   = "RETRY_OLD_FIXED_SLEEP"
	newTranscriptToken   = "RETRY_NEW_EXPONENTIAL_BACKOFF"
	componentReplayTask  = "rate limiter retry policy"
	componentMapRelPath  = "../../evals/resume-components.json"
	expectedCandidateSHA = "67b08f1ac9cc1cc6c998d895b9493a3fe28b55f0"
)

var requiredComponentIDs = []string{
	"ingestion",
	"shared_store",
	"lineage",
	"recall",
	"handoffs",
	"rules_and_skills",
	"goals",
	"ownership",
	"gates",
	"evaluations",
	"cli",
	"mcp",
	"conversational_aliases",
	"registry",
	"cloud_bridge",
}

type componentMapRow struct {
	ID               string `json:"id"`
	Role             string `json:"role"`
	ProducerPath     string `json:"producer_path"`
	ProducerSymbol   string `json:"producer_symbol"`
	Input            string `json:"input"`
	Output           string `json:"output"`
	ConsumerPath     string `json:"consumer_path"`
	ConsumerSymbol   string `json:"consumer_symbol"`
	Scope            string `json:"scope"`
	Default          string `json:"default"`
	DisabledBehavior string `json:"disabled_behavior"`
	CostMetric       string `json:"cost_metric"`
	QualityMetric    string `json:"quality_metric"`
	Evidence         string `json:"evidence"`
	ExternalBoundary string `json:"external_boundary,omitempty"`
	Status           string `json:"status"`
}

type componentMapFile struct {
	Schema       string            `json:"schema"`
	CandidateSHA string            `json:"candidate_sha"`
	GoVersion    string            `json:"go_version"`
	EvaluatedAt  string            `json:"evaluated_at"`
	DecisionRule string            `json:"decision_rule"`
	Components   []componentMapRow `json:"components"`
}

func loadAndValidateComponentMap(path, wantCandidateSHA string) (componentMapFile, map[string]componentMapRow, error) {
	var m componentMapFile
	if err := loadStrictJSON(path, &m); err != nil {
		return componentMapFile{}, nil, fmt.Errorf("load component map %s: %w", path, err)
	}
	if m.Schema != "sila/resume-components/v1" {
		return componentMapFile{}, nil, fmt.Errorf("unexpected schema %q", m.Schema)
	}
	if wantCandidateSHA != "" && m.CandidateSHA != wantCandidateSHA {
		return componentMapFile{}, nil, fmt.Errorf("candidate_sha mismatch: map=%s want=%s", m.CandidateSHA, wantCandidateSHA)
	}
	byID := make(map[string]componentMapRow, len(m.Components))
	for _, row := range m.Components {
		if strings.TrimSpace(row.ID) == "" {
			return componentMapFile{}, nil, errors.New("component row missing id")
		}
		if _, dup := byID[row.ID]; dup {
			return componentMapFile{}, nil, fmt.Errorf("duplicate component id %q", row.ID)
		}
		switch row.Role {
		case "core", "optional", "delivery":
		default:
			return componentMapFile{}, nil, fmt.Errorf("component %q invalid role %q", row.ID, row.Role)
		}
		switch row.Status {
		case "exercised", "source_only", "absent", "unknown":
		default:
			return componentMapFile{}, nil, fmt.Errorf("component %q invalid status %q", row.ID, row.Status)
		}
		if strings.TrimSpace(row.ProducerPath) == "" || strings.TrimSpace(row.ProducerSymbol) == "" ||
			strings.TrimSpace(row.Input) == "" || strings.TrimSpace(row.Output) == "" ||
			strings.TrimSpace(row.Scope) == "" || strings.TrimSpace(row.Default) == "" ||
			strings.TrimSpace(row.DisabledBehavior) == "" || strings.TrimSpace(row.CostMetric) == "" ||
			strings.TrimSpace(row.QualityMetric) == "" || strings.TrimSpace(row.Evidence) == "" {
			return componentMapFile{}, nil, fmt.Errorf("component %q missing required metadata field", row.ID)
		}
		if row.Status == "exercised" && (strings.TrimSpace(row.ConsumerPath) == "" || strings.TrimSpace(row.ConsumerSymbol) == "") {
			return componentMapFile{}, nil, fmt.Errorf("exercised component %q must specify consumer_path and consumer_symbol", row.ID)
		}
		repoRoot := filepath.Join("..", "..")
		if _, err := os.Stat(filepath.Join(repoRoot, filepath.FromSlash(row.ProducerPath))); err != nil {
			return componentMapFile{}, nil, fmt.Errorf("component %q producer_path %q missing: %w", row.ID, row.ProducerPath, err)
		}
		if strings.TrimSpace(row.ConsumerPath) != "" {
			if _, err := os.Stat(filepath.Join(repoRoot, filepath.FromSlash(row.ConsumerPath))); err != nil {
				return componentMapFile{}, nil, fmt.Errorf("component %q consumer_path %q missing: %w", row.ID, row.ConsumerPath, err)
			}
		}
		byID[row.ID] = row
	}
	for _, reqID := range requiredComponentIDs {
		if _, ok := byID[reqID]; !ok {
			return componentMapFile{}, nil, fmt.Errorf("component map missing required id %q", reqID)
		}
	}
	return m, byID, nil
}

type replayCellSpec struct {
	Name            string
	Omissions       []string
	IncludeRecall   bool
	IncludeLineage  bool
	IncludeOutcomes bool
	IncludeGoals    bool
}

var supportedReplayCells = []replayCellSpec{
	{Name: "full", Omissions: nil, IncludeRecall: true, IncludeLineage: true, IncludeOutcomes: true, IncludeGoals: true},
	{Name: "recall_omitted", Omissions: []string{"recall"}, IncludeRecall: false, IncludeLineage: true, IncludeOutcomes: true, IncludeGoals: true},
	{Name: "lineage_omitted", Omissions: []string{"lineage"}, IncludeRecall: true, IncludeLineage: false, IncludeOutcomes: true, IncludeGoals: true},
	{Name: "outcomes_omitted", Omissions: []string{"outcomes"}, IncludeRecall: true, IncludeLineage: true, IncludeOutcomes: false, IncludeGoals: true},
	{Name: "goals_omitted", Omissions: []string{"goals"}, IncludeRecall: true, IncludeLineage: true, IncludeOutcomes: true, IncludeGoals: false},
	{Name: "recall_and_outcomes_omitted", Omissions: []string{"recall", "outcomes"}, IncludeRecall: false, IncludeLineage: true, IncludeOutcomes: false, IncludeGoals: true},
}

// validateOmissionCell enforces the study boundary: single-component omissions
// or the precommitted 2x2 recall x outcome interaction only, and rejects any
// component whose consumer edge is absent/unknown in the accepted map.
func validateOmissionCell(byID map[string]componentMapRow, omissions []string) (string, string) {
	if len(omissions) == 0 {
		return "supported", ""
	}
	seen := map[string]bool{}
	norm := make([]string, 0, len(omissions))
	for _, raw := range omissions {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			return "unknown", "duplicate_or_empty_omission"
		}
		seen[id] = true
		norm = append(norm, id)
	}
	sort.Strings(norm)
	if len(norm) > 2 {
		return "unknown", "unsupported_multi_omission"
	}
	if len(norm) == 2 {
		if !(norm[0] == "outcomes" && norm[1] == "recall") {
			return "unknown", fmt.Sprintf("unsupported_multi_omission:%s+%s", norm[0], norm[1])
		}
	}
	for _, id := range norm {
		lookup := id
		if lookup == "outcomes" {
			lookup = "ingestion" // turn outcome labels are written by ingestion and weighted by recall
		}
		row, ok := byID[lookup]
		if !ok {
			return "unknown", "unmapped_component:" + id
		}
		if row.Status == "absent" || row.Status == "unknown" || strings.TrimSpace(row.ConsumerPath) == "" {
			return "unknown", fmt.Sprintf("missing_consumer:%s(status=%s)", id, row.Status)
		}
	}
	return "supported", ""
}

type replayFixtureVariant struct {
	repoDir string
	dbPath  string
}

type replayScaleFixtures struct {
	sessions int
	repoB    string
	variants map[string]replayFixtureVariant
}

func initReplayGitRepo(t *testing.T, withGoal bool) (string, string) {
	t.Helper()
	dir := t.TempDir()
	runGitFixture(t, dir, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "app.go"), []byte("package app\n\nfunc Policy() string { return \"sqlite\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if withGoal {
		gDir := filepath.Join(dir, "goals", "cache-policy")
		if err := os.MkdirAll(gDir, 0o755); err != nil {
			t.Fatal(err)
		}
		goalMD := "# Goal: Cache Policy\n\n## Files to Touch\n- app.go\n"
		planMD := "# Plan\n\n- [ ] Verify token cache SQLite policy\n"
		if err := os.WriteFile(filepath.Join(gDir, "goal.md"), []byte(goalMD), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(gDir, "plan.md"), []byte(planMD), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGitFixture(t, dir, "add", ".")
	runGitFixture(t, dir, "commit", "-m", "chore: seed replay fixture repo")
	if withGoal {
		if _, err := goals.ClaimGoal(dir, "cache-policy", "claude-code", "replay fixture claim", false); err != nil {
			t.Fatalf("goals.ClaimGoal: %v", err)
		}
	}
	head := runGitFixture(t, dir, "rev-parse", "HEAD")
	return dir, head
}

func buildReplayScaleFixtures(t *testing.T, priorSessions int) replayScaleFixtures {
	t.Helper()
	repoAWithGoals, headAWith := initReplayGitRepo(t, true)
	repoANoGoals, headANo := initReplayGitRepo(t, false)
	repoB, headB := initReplayGitRepo(t, false)

	seedVariant := func(name, repoA, headA string, includeLineage, includeOutcomes bool) replayFixtureVariant {
		dbDir := t.TempDir()
		dbPath := filepath.Join(dbDir, name+".db")
		st, err := store.Open(dbPath)
		if err != nil {
			t.Fatalf("open replay db %s: %v", name, err)
		}
		projA, err := st.EnsureProject(repoA)
		if err != nil {
			_ = st.Close()
			t.Fatalf("ensure projA: %v", err)
		}
		projB, err := st.EnsureProject(repoB)
		if err != nil {
			_ = st.Close()
			t.Fatalf("ensure projB: %v", err)
		}

		baseTime := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
		insertFact := func(id, projectID, kind, claim, head, supersedesID string, ts time.Time) {
			tsStr := ts.Format(time.RFC3339)
			if _, err := st.DB.Exec(`INSERT INTO facts (
				id, project_id, claim, confidence, repo_files, tools, session_ref, kind,
				branch, head_sha, supersedes_id, review_status, promoted_at, first_seen, refs_checked_at,
				file_refs_exist, is_stale, fact_hash, prev_hash
			) VALUES (?, ?, ?, 'high', '["app.go"]', '["claude"]', 'sess-seed', ?, 'main', ?, ?, 'approved', ?, ?, ?, 1, 0, ?, ?)`,
				id, projectID, claim, kind, head, supersedesID, tsStr, tsStr, tsStr, "hash-"+id, store.GenesisHash); err != nil {
				t.Fatalf("insertFact %s: %v", id, err)
			}
			if _, err := st.DB.Exec(`INSERT INTO facts_fts (id, project_id, claim, repo_files, tools) VALUES (?, ?, ?, '["app.go"]', '["claude"]')`, id, projectID, claim); err != nil {
				t.Fatalf("insertFact FTS %s: %v", id, err)
			}
		}

		// Seed N prior sessions of background history in projA to measure scaling.
		for s := 0; s < priorSessions; s++ {
			ts := baseTime.Add(time.Duration(s) * time.Minute).Format(time.RFC3339)
			if _, err := st.DB.Exec(`INSERT INTO messages(project_id, content_hash, ts, role, content, source_tools, first_seen, outcome)
				VALUES (?, ?, ?, 'assistant', ?, '["claude"]', ?, 'neutral')`,
				projA.ID, fmt.Sprintf("bg-sess-%d", s), ts,
				fmt.Sprintf("background session %d notes about build pipeline and packaging", s), ts); err != nil {
				t.Fatalf("insert bg message %d: %v", s, err)
			}
		}

		// Decision + later correction pair in projA (lineage test).
		insertFact("fact_old_cache", projA.ID, "memo",
			oldFactToken+": deploy redis cluster for token cache",
			headA, "", baseTime.Add(2*time.Hour))
		supID := ""
		if includeLineage {
			supID = "fact_old_cache"
		}
		insertFact("fact_new_sqlite", projA.ID, "lesson",
			newFactToken+": use pure-Go SQLite WAL for token cache",
			headA, supID, baseTime.Add(3*time.Hour))

		// Distinct sibling project B canary with overlapping keywords (must never leak into A).
		insertFact("fact_proj_b_canary", projB.ID, "lesson",
			projectBCanaryToken+": token cache and rate limiter retry policy",
			headB, "", baseTime.Add(4*time.Hour))
		if _, err := st.DB.Exec(`INSERT INTO messages(project_id, content_hash, ts, role, content, source_tools, first_seen, outcome)
			VALUES (?, 'proj-b-msg-canary', ?, 'assistant', ?, '["codex"]', ?, 'success')`,
			projB.ID, baseTime.Add(4*time.Hour).Format(time.RFC3339),
			projectBCanaryToken+" rate limiter retry policy transcript",
			baseTime.Add(4*time.Hour).Format(time.RFC3339)); err != nil {
			t.Fatalf("insert projB canary message: %v", err)
		}

		// Competing transcript claims in projA for 2x2 recall x outcome interaction.
		// The broken approach is slightly newer (so without outcome weights it outranks
		// the working solution); with outcomes enabled, success (1.0) outranks corrected (0.2).
		oldOutcome, newOutcome := "", ""
		if includeOutcomes {
			oldOutcome = "corrected"
			newOutcome = "success"
		}
		if _, err := st.DB.Exec(`INSERT INTO messages(project_id, content_hash, ts, role, content, source_tools, first_seen, outcome)
			VALUES (?, 'turn-working-backoff', ?, 'assistant', ?, '["claude"]', ?, ?)`,
			projA.ID, baseTime.Add(5*time.Hour).Format(time.RFC3339),
			newTranscriptToken+": rate limiter retry policy uses jittered exponential backoff",
			baseTime.Add(5*time.Hour).Format(time.RFC3339), newOutcome); err != nil {
			t.Fatalf("insert working transcript turn: %v", err)
		}
		if _, err := st.DB.Exec(`INSERT INTO messages(project_id, content_hash, ts, role, content, source_tools, first_seen, outcome)
			VALUES (?, 'turn-broken-sleep', ?, 'assistant', ?, '["claude"]', ?, ?)`,
			projA.ID, baseTime.Add(6*time.Hour).Format(time.RFC3339),
			oldTranscriptToken+": rate limiter retry policy uses fixed 10ms sleep loop",
			baseTime.Add(6*time.Hour).Format(time.RFC3339), oldOutcome); err != nil {
			t.Fatalf("insert broken transcript turn: %v", err)
		}
		if _, err := st.DB.Exec(`INSERT INTO messages_fts(messages_fts) VALUES('rebuild')`); err != nil {
			t.Fatalf("rebuild messages_fts: %v", err)
		}

		_, _ = st.DB.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
		_, _ = st.DB.Exec(`PRAGMA journal_mode=DELETE`)
		if err := st.Close(); err != nil {
			t.Fatalf("close replay db %s: %v", name, err)
		}
		return replayFixtureVariant{repoDir: repoA, dbPath: dbPath}
	}

	variants := map[string]replayFixtureVariant{}
	for _, cell := range supportedReplayCells {
		repoA, headA := repoAWithGoals, headAWith
		if !cell.IncludeGoals {
			repoA, headA = repoANoGoals, headANo
		}
		variants[cell.Name] = seedVariant(cell.Name, repoA, headA, cell.IncludeLineage, cell.IncludeOutcomes)
	}
	return replayScaleFixtures{sessions: priorSessions, repoB: repoB, variants: variants}
}

type singleReplayAudit struct {
	FactCorrect        bool
	FactStale          bool
	RecallCorrect      bool
	RecallStale        bool
	CombinedCorrect    bool
	CombinedStale      bool
	ActiveGoalPresent  bool
	CrossProjectLeaked bool
	PayloadBytes       int
	DeterministicHash  string
}

// auditReplaySummary inspects one BuildPrimeBriefWithOptions output for
// deterministic correctness, staleness, cross-project leakage, and byte size.
func auditReplaySummary(summary *dream.PrimeSummary) (singleReplayAudit, error) {
	if summary == nil {
		return singleReplayAudit{}, errors.New("nil prime summary")
	}
	rawJSON, err := json.Marshal(summary)
	if err != nil {
		return singleReplayAudit{}, err
	}
	blob := string(rawJSON) + "\n" + summary.Markdown
	if strings.Contains(blob, projectBCanaryToken) {
		return singleReplayAudit{CrossProjectLeaked: true, PayloadBytes: len(rawJSON)},
			fmt.Errorf("cross-project fixture leak detected: %s surfaced in project A output", projectBCanaryToken)
	}

	hasNewFact := false
	hasOldFact := false
	for _, f := range summary.TopFacts {
		if strings.Contains(f.Claim, newFactToken) {
			hasNewFact = true
		}
		if strings.Contains(f.Claim, oldFactToken) {
			hasOldFact = true
		}
	}
	for _, l := range summary.Lessons {
		if strings.Contains(l.Claim, newFactToken) {
			hasNewFact = true
		}
		if strings.Contains(l.Claim, oldFactToken) {
			hasOldFact = true
		}
	}
	factCorrect := hasNewFact && !hasOldFact
	factStale := hasOldFact

	recallCorrect := false
	recallStale := false
	var topTranscript string
	if summary.RecallPack != nil {
		for _, item := range summary.RecallPack.Items {
			if item.Kind == "transcript" {
				topTranscript = item.Resolution
				break
			}
		}
	}
	if strings.Contains(topTranscript, newTranscriptToken) {
		recallCorrect = true
	} else if strings.Contains(topTranscript, oldTranscriptToken) {
		recallStale = true
	}

	// Deterministic fingerprint over normalized decision outputs (separate from timing).
	type normView struct {
		TopFacts      []string
		Lessons       []string
		RecallTop     string
		ActiveGoal    string
		FactCorrect   bool
		FactStale     bool
		RecallCorrect bool
		RecallStale   bool
	}
	nv := normView{
		RecallTop:     topTranscript,
		FactCorrect:   factCorrect,
		FactStale:     factStale,
		RecallCorrect: recallCorrect,
		RecallStale:   recallStale,
	}
	for _, f := range summary.TopFacts {
		nv.TopFacts = append(nv.TopFacts, f.ID+":"+f.Claim)
	}
	for _, l := range summary.Lessons {
		nv.Lessons = append(nv.Lessons, l.ID+":"+l.Claim)
	}
	if summary.ActiveGoal != nil {
		nv.ActiveGoal = summary.ActiveGoal.Slug
	}
	normBytes, _ := json.Marshal(nv)
	sum := sha256.Sum256(normBytes)

	return singleReplayAudit{
		FactCorrect:        factCorrect,
		FactStale:          factStale,
		RecallCorrect:      recallCorrect,
		RecallStale:        recallStale,
		CombinedCorrect:    factCorrect && recallCorrect,
		CombinedStale:      factStale || recallStale,
		ActiveGoalPresent:  summary.ActiveGoal != nil,
		CrossProjectLeaked: false,
		PayloadBytes:       len(rawJSON),
		DeterministicHash:  hex.EncodeToString(sum[:]),
	}, nil
}

type replayCellReport struct {
	ScaleSessions          int
	Cell                   string
	Status                 string
	Reason                 string
	Repetitions            int
	CorrectNextAction      int
	FactCorrectCount       int
	RecallCorrectCount     int
	StaleActions           int
	CrossProjectLeakage    int
	ActiveGoalPresentCount int
	DeterministicAgreement bool
	P50MS                  float64
	P95MS                  float64
	PayloadBytes           int
}

func nearestRankPercentileMS(vals []float64, pct float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	cp := append([]float64(nil), vals...)
	sort.Float64s(cp)
	idx := int(math.Ceil(pct/100.0*float64(len(cp)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return cp[idx]
}

func runPairedReplayScale(t *testing.T, byID map[string]componentMapRow, priorSessions, reps int, seed int64) (map[string]replayCellReport, float64, error) {
	t.Helper()
	fx := buildReplayScaleFixtures(t, priorSessions)

	stores := make(map[string]*store.Store, len(supportedReplayCells))
	for _, cell := range supportedReplayCells {
		st, err := store.OpenRO(fx.variants[cell.Name].dbPath)
		if err != nil {
			for _, openSt := range stores {
				_ = openSt.Close()
			}
			return nil, 0, fmt.Errorf("openRO %s: %w", cell.Name, err)
		}
		stores[cell.Name] = st
	}
	defer func() {
		for _, openSt := range stores {
			_ = openSt.Close()
		}
	}()

	reports := make(map[string]*replayCellReport, len(supportedReplayCells))
	durations := make(map[string][]float64, len(supportedReplayCells))
	hashes := make(map[string]map[string]bool, len(supportedReplayCells))
	for _, cell := range supportedReplayCells {
		status, reason := validateOmissionCell(byID, cell.Omissions)
		if status != "supported" {
			return nil, 0, fmt.Errorf("cell %s unexpectedly unsupported: %s", cell.Name, reason)
		}
		reports[cell.Name] = &replayCellReport{
			ScaleSessions: priorSessions,
			Cell:          cell.Name,
			Status:        "ok",
			Repetitions:   reps,
		}
		durations[cell.Name] = make([]float64, 0, reps)
		hashes[cell.Name] = map[string]bool{}
	}

	// Deterministic paired ordering per repetition eliminates order/cache bias.
	rng := rand.New(rand.NewSource(seed + int64(priorSessions)))
	for r := 0; r < reps; r++ {
		perm := rng.Perm(len(supportedReplayCells))
		for _, idx := range perm {
			cell := supportedReplayCells[idx]
			v := fx.variants[cell.Name]
			opts := dream.PrimeOptions{
				Ctx:                context.Background(),
				ProjectDir:         v.repoDir,
				MaxFacts:           5,
				MaxTokens:          4000,
				IncludeMarkdown:    true,
				DisableCodebaseMap: true,
			}
			if cell.IncludeRecall {
				opts.Context = &dream.RecallContext{Task: componentReplayTask}
			}
			start := time.Now()
			summary, err := dream.BuildPrimeBriefWithOptions(stores[cell.Name], opts)
			elapsedMS := float64(time.Since(start).Microseconds()) / 1000.0
			if err != nil {
				return nil, 0, fmt.Errorf("scale=%d cell=%s rep=%d: %w", priorSessions, cell.Name, r, err)
			}
			audit, err := auditReplaySummary(summary)
			if err != nil {
				return nil, 0, fmt.Errorf("scale=%d cell=%s rep=%d: %w", priorSessions, cell.Name, r, err)
			}
			rep := reports[cell.Name]
			if audit.CombinedCorrect {
				rep.CorrectNextAction++
			}
			if audit.FactCorrect {
				rep.FactCorrectCount++
			}
			if audit.RecallCorrect {
				rep.RecallCorrectCount++
			}
			if audit.CombinedStale {
				rep.StaleActions++
			}
			if audit.CrossProjectLeaked {
				rep.CrossProjectLeakage++
			}
			if audit.ActiveGoalPresent {
				rep.ActiveGoalPresentCount++
			}
			rep.PayloadBytes = audit.PayloadBytes
			durations[cell.Name] = append(durations[cell.Name], elapsedMS)
			hashes[cell.Name][audit.DeterministicHash] = true
		}
	}

	out := make(map[string]replayCellReport, len(reports))
	for name, rep := range reports {
		rep.DeterministicAgreement = len(hashes[name]) == 1
		rep.P50MS = nearestRankPercentileMS(durations[name], 50)
		rep.P95MS = nearestRankPercentileMS(durations[name], 95)
		out[name] = *rep
	}

	// 2x2 interaction on recall-driven correct next action:
	// interaction = both - recall_only - outcome_only + neither.
	rate := func(c replayCellReport) float64 {
		return float64(c.CorrectNextAction) / float64(c.Repetitions)
	}
	interaction := rate(out["full"]) - rate(out["outcomes_omitted"]) - rate(out["recall_omitted"]) + rate(out["recall_and_outcomes_omitted"])
	return out, interaction, nil
}

func TestResumeComponents(t *testing.T) {
	_, byID, err := loadAndValidateComponentMap(componentMapRelPath, expectedCandidateSHA)
	if err != nil {
		t.Fatalf("load component map: %v", err)
	}
	// Verify AC-002 map truth: gates feedback edge must remain absent in the accepted map.
	if byID["gates"].Status != "absent" || byID["gates"].ConsumerPath != "" {
		t.Fatalf("gates map entry must remain absent without consumer, got %+v", byID["gates"])
	}

	scales := []int{1, 10, 100}
	for _, sessions := range scales {
		res, interaction, err := runPairedReplayScale(t, byID, sessions, componentReplayReps, componentReplaySeed)
		if err != nil {
			t.Fatalf("scale=%d failed: %v", sessions, err)
		}
		full := res["full"]
		lin := res["lineage_omitted"]
		rec := res["recall_omitted"]
		outc := res["outcomes_omitted"]
		gls := res["goals_omitted"]
		bothOff := res["recall_and_outcomes_omitted"]

		for _, cell := range supportedReplayCells {
			r := res[cell.Name]
			if !r.DeterministicAgreement {
				t.Fatalf("scale=%d cell=%s failed deterministic output agreement across %d reps", sessions, cell.Name, r.Repetitions)
			}
			if r.CrossProjectLeakage != 0 {
				t.Fatalf("scale=%d cell=%s leaked project B data (%d/%d)", sessions, cell.Name, r.CrossProjectLeakage, r.Repetitions)
			}
		}

		// Full delivery: 30/30 correct, 0/30 stale, active goal present.
		if full.CorrectNextAction != componentReplayReps || full.StaleActions != 0 || full.ActiveGoalPresentCount != componentReplayReps {
			t.Fatalf("scale=%d full unexpected: %+v", sessions, full)
		}
		// Lineage omission: superseded old recommendation leaks -> 0/30 correct, 30/30 stale.
		// Correction consumer: lineage (store.NonCurrentMemoryFactIDs -> FilterNonCurrentFacts).
		if lin.FactCorrectCount != 0 || lin.StaleActions != componentReplayReps {
			t.Fatalf("scale=%d lineage_omitted must expose superseded fact: %+v", sessions, lin)
		}
		// Outcomes omission: recall alone ranks newer corrected turn #1 -> 0/30 combined correct, 30/30 stale.
		// Correction consumer: recall + outcomes (dream.RecallSolutions + dream.OutcomeWeight).
		if outc.RecallCorrectCount != 0 || outc.StaleActions != componentReplayReps {
			t.Fatalf("scale=%d outcomes_omitted must expose corrected transcript turn: %+v", sessions, outc)
		}
		// Recall omission: RecallPack absent -> 0/30 recall correct, 0/30 stale (fact lineage still clean).
		if rec.RecallCorrectCount != 0 || rec.FactCorrectCount != componentReplayReps || rec.StaleActions != 0 {
			t.Fatalf("scale=%d recall_omitted unexpected: %+v", sessions, rec)
		}
		// Neither recall nor outcomes -> 0/30 recall correct, 0/30 stale.
		if bothOff.RecallCorrectCount != 0 || bothOff.StaleActions != 0 {
			t.Fatalf("scale=%d recall_and_outcomes_omitted unexpected: %+v", sessions, bothOff)
		}
		// Goals omission: honest zero delta on non-goal next-action correctness, while ActiveGoal drops to 0/30.
		if gls.CorrectNextAction != full.CorrectNextAction || gls.StaleActions != 0 || gls.ActiveGoalPresentCount != 0 {
			t.Fatalf("scale=%d goals_omitted must report zero decision delta and 0 active goals: %+v", sessions, gls)
		}
		// 2x2 interaction = 1.0 - 0.0 - 0.0 + 0.0 = +1.0 (synergistic structural dependence).
		if math.Abs(interaction-1.0) > 1e-9 {
			t.Fatalf("scale=%d 2x2 recall x outcome interaction = %.4f, want +1.0000", sessions, interaction)
		}

		t.Logf("SCALE=%d_SESSIONS interaction_recall_x_outcome=%+.2f (both=%d/%d recall_only=%d/%d outcome_only=%d/%d neither=%d/%d)",
			sessions, interaction,
			full.CorrectNextAction, full.Repetitions,
			outc.CorrectNextAction, outc.Repetitions,
			rec.CorrectNextAction, rec.Repetitions,
			bothOff.CorrectNextAction, bothOff.Repetitions)
		for _, cell := range supportedReplayCells {
			r := res[cell.Name]
			t.Logf("  cell=%-27s correct=%2d/%d fact=%2d/%d recall=%2d/%d stale=%2d/%d leak=%d/%d goal=%2d/%d det=%v p50=%.3fms p95=%.3fms bytes=%d delta_correct=%+d delta_bytes=%+d",
				r.Cell, r.CorrectNextAction, r.Repetitions, r.FactCorrectCount, r.Repetitions,
				r.RecallCorrectCount, r.Repetitions, r.StaleActions, r.Repetitions,
				r.CrossProjectLeakage, r.Repetitions, r.ActiveGoalPresentCount, r.Repetitions,
				r.DeterministicAgreement, r.P50MS, r.P95MS, r.PayloadBytes,
				r.CorrectNextAction-full.CorrectNextAction, r.PayloadBytes-full.PayloadBytes)
		}
	}
}

func TestResumeComponentsReject(t *testing.T) {
	_, byID, err := loadAndValidateComponentMap(componentMapRelPath, expectedCandidateSHA)
	if err != nil {
		t.Fatalf("load component map: %v", err)
	}

	t.Run("missing_consumer_marked_unknown_never_zero", func(t *testing.T) {
		status, reason := validateOmissionCell(byID, []string{"gates"})
		if status != "unknown" || !strings.Contains(reason, "missing_consumer") {
			t.Fatalf("gates missing consumer got status=%q reason=%q, want unknown/missing_consumer", status, reason)
		}
	})

	t.Run("fixture_leak_fails_closed", func(t *testing.T) {
		leaked := &dream.PrimeSummary{
			ProjectID: "projA",
			TopFacts: []store.Fact{
				{ID: "f_leak", Claim: projectBCanaryToken + ": leaked sibling claim"},
			},
			Markdown: "leaked " + projectBCanaryToken,
		}
		audit, err := auditReplaySummary(leaked)
		if err == nil || !audit.CrossProjectLeaked || !strings.Contains(err.Error(), "cross-project fixture leak") {
			t.Fatalf("expected cross-project leak error, got audit=%+v err=%v", audit, err)
		}
	})

	t.Run("changed_candidate_sha_rejected", func(t *testing.T) {
		if _, _, err := loadAndValidateComponentMap(componentMapRelPath, "0000000000000000000000000000000000000000"); err == nil || !strings.Contains(err.Error(), "candidate_sha") {
			t.Fatalf("expected candidate_sha mismatch error, got %v", err)
		}
	})

	t.Run("two_omissions_outside_interaction_marked_unknown", func(t *testing.T) {
		for _, pair := range [][]string{
			{"lineage", "goals"},
			{"lineage", "recall"},
			{"goals", "outcomes"},
			{"lineage", "recall", "outcomes"},
		} {
			status, reason := validateOmissionCell(byID, pair)
			if status != "unknown" || !strings.Contains(reason, "unsupported_multi_omission") {
				t.Fatalf("pair %v got status=%q reason=%q, want unknown/unsupported_multi_omission", pair, status, reason)
			}
		}
	})
}
