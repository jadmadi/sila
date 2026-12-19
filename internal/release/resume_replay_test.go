package release

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/goals"
)

// shadowEnvAllowlist defines the strict set of environment variables allowed
// inside a deterministic shadow check cache key. Any variable outside this set
// fails closed and forbids cache reuse.
var shadowEnvAllowlist = map[string]bool{
	"CGO_ENABLED": true, "GOARCH": true, "GOCACHE": true, "GOFLAGS": true,
	"GOMODCACHE": true, "GOOS": true, "GOPATH": true, "GOTOOLCHAIN": true,
	"HOME": true, "LC_ALL": true, "PATH": true, "TZ": true,
	"XDG_CACHE_HOME": true, "XDG_CONFIG_HOME": true, "XDG_DATA_HOME": true,
}

type shadowCheckSpec struct {
	GoalSlug                                                                        string
	SubjectID                                                                       string
	TreeHash                                                                        string
	Binary                                                                          string
	Argv                                                                            []string
	Cwd                                                                             string
	Env                                                                             map[string]string
	InputDigests                                                                    map[string]string
	InputRoot                                                                       string
	Toolchain                                                                       string
	PolicyVersion                                                                   string
	Deterministic, NetworkAccess, TimeDependent, InputsComplete, RunCheckOnVerified bool
	EvidencePath                                                                    string
}

type shadowExecResult struct {
	Passed   bool
	ExitCode int
	Reason   string
}

type shadowExecutor func(ctx context.Context, spec shadowCheckSpec) (shadowExecResult, error)

type shadowDecision struct {
	GoalSlug       string                           `json:"goal_slug"`
	SubjectID      string                           `json:"subject_id"`
	Classification goals.VerificationClassification `json:"classification"`
	StaleReason    string                           `json:"stale_reason,omitempty"`
	CheckPassed    bool                             `json:"check_passed"`
	Verdict        string                           `json:"verdict"`
	Reason         string                           `json:"reason"`
	CacheKey       string                           `json:"cache_key,omitempty"`
	Reused         bool                             `json:"reused"`
	Executed       bool                             `json:"executed"`
	ElapsedMS      float64                          `json:"elapsed_ms"`
}

type shadowPlanner struct {
	cache map[string]shadowExecResult
}

func newShadowPlanner() *shadowPlanner {
	return &shadowPlanner{cache: make(map[string]shadowExecResult)}
}

func writeLenPrefixed(h hash.Hash, vals ...string) {
	var lenBuf [8]byte
	for _, s := range vals {
		binary.BigEndian.PutUint64(lenBuf[:], uint64(len(s)))
		_, _ = h.Write(lenBuf[:])
		_, _ = h.Write([]byte(s))
	}
}

func sha256HexBytes(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// computeShadowCacheKey builds a collision-resistant SHA-256 over length-delimited
// tree, binary, argv, cwd, allowlisted env, complete input digests, toolchain, and policy.
func computeShadowCacheKey(spec shadowCheckSpec) (string, error) {
	if !spec.Deterministic || spec.NetworkAccess || spec.TimeDependent || !spec.InputsComplete {
		return "", errors.New("non-deterministic or incomplete check inputs")
	}
	if strings.TrimSpace(spec.TreeHash) == "" || strings.TrimSpace(spec.Binary) == "" || strings.TrimSpace(spec.Cwd) == "" ||
		strings.TrimSpace(spec.Toolchain) == "" || strings.TrimSpace(spec.PolicyVersion) == "" || len(spec.InputDigests) == 0 {
		return "", errors.New("missing required tree, binary, cwd, toolchain, policy, or inputs")
	}
	envKeys := make([]string, 0, len(spec.Env))
	for k := range spec.Env {
		if !shadowEnvAllowlist[k] {
			return "", fmt.Errorf("disallowed environment variable %q", k)
		}
		envKeys = append(envKeys, k)
	}
	sort.Strings(envKeys)
	inputKeys := make([]string, 0, len(spec.InputDigests))
	for k, digest := range spec.InputDigests {
		if strings.TrimSpace(k) == "" || strings.TrimSpace(digest) == "" {
			return "", fmt.Errorf("incomplete input digest for %q", k)
		}
		inputKeys = append(inputKeys, k)
	}
	sort.Strings(inputKeys)

	h := sha256.New()
	writeLenPrefixed(h, "shadow-key-v1", "tree", spec.TreeHash, "binary", spec.Binary, "argv", fmt.Sprintf("%d", len(spec.Argv)))
	writeLenPrefixed(h, spec.Argv...)
	writeLenPrefixed(h, "cwd", filepath.Clean(spec.Cwd), "env", fmt.Sprintf("%d", len(envKeys)))
	for _, k := range envKeys {
		writeLenPrefixed(h, k, spec.Env[k])
	}
	writeLenPrefixed(h, "inputs", fmt.Sprintf("%d", len(inputKeys)))
	for _, k := range inputKeys {
		writeLenPrefixed(h, k, spec.InputDigests[k])
	}
	writeLenPrefixed(h, "toolchain", spec.Toolchain, "policy", spec.PolicyVersion)
	return hex.EncodeToString(h.Sum(nil)), nil
}

// verifyLiveInputs checks that every declared input file on disk still matches
// its pinned SHA-256 digest before and after execution to catch mid-run mutations.
func verifyLiveInputs(spec shadowCheckSpec) error {
	if spec.InputRoot == "" {
		return errors.New("missing input root")
	}
	keys := make([]string, 0, len(spec.InputDigests))
	for k := range spec.InputDigests {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, rel := range keys {
		want := spec.InputDigests[rel]
		raw, err := os.ReadFile(filepath.Join(spec.InputRoot, filepath.FromSlash(rel)))
		if err != nil {
			return fmt.Errorf("input %s unreadable: %w", rel, err)
		}
		if got := sha256HexBytes(raw); got != want {
			return fmt.Errorf("input %s mutated mid-run (got %s, want %s)", rel, got[:12], want[:12])
		}
	}
	return nil
}

// verifyReceiptSelfDigest recomputes Subject.Hash from Subject.Paths to catch
// receipts whose top-level subject digest was tampered with independently.
func verifyReceiptSelfDigest(rec *goals.VerificationRecord) bool {
	if rec == nil || len(rec.Subject.Paths) == 0 {
		return false
	}
	h := sha256.New()
	for _, p := range rec.Subject.Paths {
		_, _ = h.Write([]byte(p.Path + "\x00" + p.Kind + "\x00" + p.Hash + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil)) == rec.Subject.Hash
}

// evaluateGoal evaluates one goal either via uncached reference execution or
// through the test-only shadow planner (when planner != nil).
func evaluateGoal(
	ctx context.Context,
	repoDir string,
	spec shadowCheckSpec,
	planner *shadowPlanner,
	execFn shadowExecutor,
) shadowDecision {
	start := time.Now()
	finish := func(dec shadowDecision) shadowDecision {
		dec.ElapsedMS = float64(time.Since(start).Microseconds()) / 1000.0
		return dec
	}

	cls := goals.ClassifyGoalVerification(repoDir, spec.GoalSlug)
	dec := shadowDecision{
		GoalSlug:       spec.GoalSlug,
		SubjectID:      spec.SubjectID,
		Classification: cls,
	}

	if cls.State == goals.ReconcileUnbound || cls.State == goals.ReconcileLegacyAudit || cls.State == goals.ReconcileLegacyCert {
		dec.Verdict = "rejected_evidence"
		dec.Reason = cls.Reason
		return finish(dec)
	}

	rec, err := goals.LoadVerification(repoDir, spec.GoalSlug)
	if err != nil || rec == nil {
		dec.Verdict = "rejected_evidence"
		if err != nil {
			dec.Reason = err.Error()
		} else {
			dec.Reason = "missing verification record"
		}
		return finish(dec)
	}
	if !verifyReceiptSelfDigest(rec) {
		dec.Verdict = "rejected_tampered"
		dec.Reason = "tampered verification subject digest"
		return finish(dec)
	}

	isStale := cls.State != goals.StateVerified
	if !isStale && !spec.RunCheckOnVerified {
		dec.CheckPassed = true
		dec.Verdict = "verified_unchanged"
		dec.Reason = "receipt content matches HEAD; no recheck required"
		return finish(dec)
	}
	if isStale {
		if strings.HasPrefix(cls.Reason, "changed: ") {
			dec.StaleReason = goals.ClassifyStaleReason(strings.Split(strings.TrimPrefix(cls.Reason, "changed: "), ", "))
		} else {
			dec.StaleReason = goals.ClassifyStaleReason(nil)
		}
	}

	if err := verifyLiveInputs(spec); err != nil {
		dec.Verdict = "rejected_mutated"
		dec.Reason = err.Error()
		return finish(dec)
	}

	key, keyErr := computeShadowCacheKey(spec)
	if keyErr != nil && strings.Contains(keyErr.Error(), "disallowed environment") {
		dec.Verdict = "rejected_env"
		dec.Reason = keyErr.Error()
		return finish(dec)
	}
	dec.CacheKey = key

	formatPass := func(reason string) (string, string) {
		if isStale {
			return "stale_recheck_passed", fmt.Sprintf("stale(%s): %s", dec.StaleReason, reason)
		}
		return "verified", reason
	}

	if planner != nil && key != "" {
		if cached, ok := planner.cache[key]; ok && cached.Passed {
			dec.CheckPassed = true
			dec.Verdict, dec.Reason = formatPass(cached.Reason)
			dec.Reused = true
			return finish(dec)
		}
	}

	res, err := execFn(ctx, spec)
	dec.Executed = true
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			dec.Verdict = "rejected_timeout"
		} else {
			dec.Verdict = "recheck_failed"
		}
		dec.Reason = err.Error()
		return finish(dec)
	}
	if err := verifyLiveInputs(spec); err != nil {
		dec.Verdict = "rejected_mutated"
		dec.Reason = err.Error()
		return finish(dec)
	}
	if !res.Passed {
		dec.Verdict = "recheck_failed"
		dec.Reason = res.Reason
		return finish(dec)
	}
	if planner != nil && key != "" {
		planner.cache[key] = res
	}
	dec.CheckPassed = true
	dec.Verdict, dec.Reason = formatPass(res.Reason)
	return finish(dec)
}

type decisionMismatch struct {
	Index  int
	Field  string
	Ref    string
	Shadow string
}

func compareShadowDecisions(ref, shadow []shadowDecision) []decisionMismatch {
	if len(ref) != len(shadow) {
		return []decisionMismatch{{-1, "length", fmt.Sprintf("%d", len(ref)), fmt.Sprintf("%d", len(shadow))}}
	}
	var out []decisionMismatch
	for i := range ref {
		r, s := ref[i], shadow[i]
		checks := [][3]string{
			{"goal_slug", r.GoalSlug, s.GoalSlug},
			{"subject_id", r.SubjectID, s.SubjectID},
			{"classification.state", r.Classification.State, s.Classification.State},
			{"classification.reason", r.Classification.Reason, s.Classification.Reason},
			{"stale_reason", r.StaleReason, s.StaleReason},
			{"check_passed", fmt.Sprintf("%v", r.CheckPassed), fmt.Sprintf("%v", s.CheckPassed)},
			{"verdict", r.Verdict, s.Verdict},
			{"reason", r.Reason, s.Reason},
		}
		for _, c := range checks {
			if c[1] != c[2] {
				out = append(out, decisionMismatch{i, c[0], c[1], c[2]})
			}
		}
	}
	return out
}

func syntheticFiveGoalCorpus(t *testing.T) (string, []string) {
	t.Helper()
	root := t.TempDir()
	slugs := []string{"goal-01", "goal-02", "goal-03", "goal-04", "goal-05"}
	baseFiles := map[string]string{
		"go.mod":                "module example.test/synthetic\n\ngo 1.27\n",
		"go.sum":                "",
		"AGENTS.md":             "# Agents\nPolicy v1\n",
		"docs/guide.md":         "# Guide\nInitial guide text.\n",
		"pkg/core/core.go":      "package core\n\nfunc Value() int { return 42 }\n",
		"pkg/core/core_test.go": "package core\n\nimport \"testing\"\n\nfunc TestValue(t *testing.T) {\n\tif Value() != 42 {\n\t\tt.Fatalf(\"got %d, want 42\", Value())\n\t}\n}\n",
	}
	touchBySlug := map[string][]string{
		"goal-01": {"pkg/core/core.go", "docs/guide.md", "AGENTS.md"},
		"goal-02": {"pkg/core/core.go", "docs/guide.md", "AGENTS.md"},
		"goal-03": {"pkg/core/core.go", "docs/guide.md", "AGENTS.md"},
		"goal-04": {"pkg/core/core.go"},
		"goal-05": {"pkg/core/core.go"},
	}
	for rel, body := range baseFiles {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, slug := range slugs {
		gdir := filepath.Join(root, "goals", slug)
		if err := os.MkdirAll(gdir, 0o755); err != nil {
			t.Fatal(err)
		}
		goalMD := fmt.Sprintf("# %s\n\n- **Files To Touch**: %s\n", slug, strings.Join(touchBySlug[slug], ", "))
		for name, body := range map[string]string{
			"goal.md":  goalMD,
			"facts.md": "# Facts\nSynthetic fixture.\n",
			"plan.md":  "- [x] Synthetic task\n",
		} {
			if err := os.WriteFile(filepath.Join(gdir, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}

	gitRun := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=synthetic", "GIT_AUTHOR_EMAIL=synthetic@example.test",
			"GIT_COMMITTER_NAME=synthetic", "GIT_COMMITTER_EMAIL=synthetic@example.test",
			"GIT_AUTHOR_DATE=2027-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2027-01-01T00:00:00Z",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	gitRun("init", "-q")
	gitRun("add", ".")
	msgParts := make([]string, 0, len(slugs))
	for _, slug := range slugs {
		msgParts = append(msgParts, "(goals/"+slug+"/goal.md)")
	}
	gitRun("commit", "-q", "-m", "feat: implement synthetic goals "+strings.Join(msgParts, " "))
	for _, slug := range slugs {
		if _, err := goals.RecordVerification(root, slug, goals.LevelL2, "verify"); err != nil {
			t.Fatalf("RecordVerification(%s): %v", slug, err)
		}
	}
	gitRun("add", ".")
	gitRun("commit", "-q", "-m", "chore: bind L2 receipts for synthetic base commit")
	return root, slugs
}

func cloneTempRepo(t *testing.T, src string) string {
	t.Helper()
	dst := t.TempDir()
	if out, err := exec.Command("git", "clone", "-q", src, dst).CombinedOutput(); err != nil {
		t.Fatalf("git clone: %v\n%s", err, out)
	}
	return dst
}

func gitTreeHash(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD^{tree}").Output()
	if err != nil {
		t.Fatalf("git rev-parse HEAD^{tree}: %v", err)
	}
	return strings.TrimSpace(string(out))
}

func gitCommitAll(t *testing.T, dir, msg string) {
	t.Helper()
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", msg}} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=synthetic", "GIT_AUTHOR_EMAIL=synthetic@example.test",
			"GIT_COMMITTER_NAME=synthetic", "GIT_COMMITTER_EMAIL=synthetic@example.test",
			"GIT_AUTHOR_DATE=2027-01-02T00:00:00Z", "GIT_COMMITTER_DATE=2027-01-02T00:00:00Z",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

func collectInputDigests(t *testing.T, repoDir string, relPaths []string) map[string]string {
	t.Helper()
	out := make(map[string]string, len(relPaths))
	for _, rel := range relPaths {
		raw, err := os.ReadFile(filepath.Join(repoDir, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read input %s: %v", rel, err)
		}
		out[rel] = sha256HexBytes(raw)
	}
	return out
}

type receiptBaselineSummary struct {
	Command     string `json:"command"`
	Total       int    `json:"total"`
	Implemented int    `json:"implemented"`
	Verified    int    `json:"verified"`
	Unverified  int    `json:"unverified"`
}

type receiptCostReport struct {
	Schema                string                  `json:"schema"`
	CandidateSHA          string                  `json:"candidate_sha"`
	GoVersion             string                  `json:"go_version"`
	DecisionRule          string                  `json:"decision_rule"`
	Baseline              receiptBaselineSummary  `json:"baseline"`
	GoalCount             int                     `json:"goal_count"`
	ScenarioCount         int                     `json:"scenario_count"`
	UncachedTotalCommands int                     `json:"uncached_total_commands"`
	ShadowTotalCommands   int                     `json:"shadow_total_commands"`
	CommandReductionPct   float64                 `json:"command_reduction_pct"`
	UncachedTotalWallMS   float64                 `json:"uncached_total_wall_ms"`
	ShadowTotalWallMS     float64                 `json:"shadow_total_wall_ms"`
	VerdictDiscrepancies  int                     `json:"verdict_discrepancies"`
	Recommendation        string                  `json:"recommendation"`
	HistoricalLaborStatus string                  `json:"historical_labor_status"`
	Scenarios             []receiptScenarioReport `json:"scenarios"`
}

type receiptScenarioReport struct {
	Name                  string         `json:"name"`
	PreflightStatus       string         `json:"preflight_status"`
	ImpactedGoals         int            `json:"impacted_goals"`
	SubjectFiles          int            `json:"subject_files"`
	EligibleDryRunRebinds int            `json:"eligible_dry_run_rebinds"`
	ReasonCounts          map[string]int `json:"reason_counts"`
	UncachedCommands      int            `json:"uncached_commands"`
	ShadowCommands        int            `json:"shadow_commands"`
	ShadowCacheHits       int            `json:"shadow_cache_hits"`
	ShadowCacheMisses     int            `json:"shadow_cache_misses"`
	VerdictDiscrepancies  int            `json:"verdict_discrepancies"`
	UncachedWallMS        float64        `json:"uncached_wall_ms"`
	ShadowWallMS          float64        `json:"shadow_wall_ms"`
}

func captureBaselineGoalsJSON(t *testing.T, repoDir string) receiptBaselineSummary {
	t.Helper()
	binDir := t.TempDir()
	binPath := filepath.Join(binDir, "sila")
	if out, err := exec.Command("go", "build", "-o", binPath, "../../cmd/sila").CombinedOutput(); err != nil {
		t.Fatalf("build candidate sila binary: %v\n%s", err, out)
	}
	isoHome := t.TempDir()
	cmd := exec.Command(binPath, "goals", "--no-sync", "--json")
	cmd.Dir = repoDir
	cmd.Env = []string{
		"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HOME=" + isoHome,
		"XDG_CONFIG_HOME=" + filepath.Join(isoHome, "config"),
		"XDG_DATA_HOME=" + filepath.Join(isoHome, "data"),
		"XDG_CACHE_HOME=" + filepath.Join(isoHome, "cache"),
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("sila goals --no-sync --json: %v\n%s", err, out)
	}
	var parsed struct {
		Total int `json:"total"`
		Goals []struct {
			Status             string `json:"status"`
			VerificationStatus string `json:"verification_status"`
		} `json:"goals"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		t.Fatalf("parse sila goals --no-sync --json: %v\n%s", err, out)
	}
	implCount, verCount, unverCount := 0, 0, 0
	for _, g := range parsed.Goals {
		if g.Status == "implemented" {
			implCount++
			if g.VerificationStatus == "verified" {
				verCount++
			} else {
				unverCount++
			}
		}
	}
	total := parsed.Total
	if total == 0 {
		total = len(parsed.Goals)
	}
	return receiptBaselineSummary{
		Command: "sila goals --no-sync --json", Total: total,
		Implemented: implCount, Verified: verCount, Unverified: unverCount,
	}
}

func buildReplaySpecsForRepo(t *testing.T, repoDir string, slugs []string, allowEnv map[string]string, runOnVerified bool) []shadowCheckSpec {
	t.Helper()
	tree := gitTreeHash(t, repoDir)
	inputs := collectInputDigests(t, repoDir, []string{"go.mod", "pkg/core/core.go", "pkg/core/core_test.go"})
	toolchain := runtime.Version() + "|" + runtime.GOOS + "/" + runtime.GOARCH
	policy := goals.VerificationVersion + "|" + GoalVerificationCutoff

	specs := make([]shadowCheckSpec, 0, len(slugs))
	for _, slug := range slugs {
		subjectID := "goals/" + slug + "/verification.json"
		if rec, err := goals.LoadVerification(repoDir, slug); err == nil && rec != nil && rec.Subject.Hash != "" {
			subjectID = slug + ":" + rec.Subject.Hash
		}
		specs = append(specs, shadowCheckSpec{
			GoalSlug: slug, SubjectID: subjectID, TreeHash: tree,
			Binary: "go", Argv: []string{"test", "-count=1", "./pkg/core"},
			Cwd: repoDir, Env: allowEnv, InputDigests: inputs, InputRoot: repoDir,
			Toolchain: toolchain, PolicyVersion: policy,
			Deterministic: true, InputsComplete: true,
			EvidencePath:       goals.VerificationPath(repoDir, slug),
			RunCheckOnVerified: runOnVerified,
		})
	}
	return specs
}

func TestResumeReplay(t *testing.T) {
	// 1. Prerequisite gate: verify docs/resume-receipts.json exists, has zero
	// verdict discrepancies, and achieves >= 30% repeated command reduction.
	reportPath := filepath.Join("..", "..", "docs", "resume-receipts.json")
	if raw, err := os.ReadFile(reportPath); err == nil {
		var rep receiptCostReport
		if err := json.Unmarshal(raw, &rep); err != nil {
			t.Fatalf("parse docs/resume-receipts.json: %v", err)
		}
		if rep.VerdictDiscrepancies != 0 {
			t.Fatalf("prerequisite report has %d verdict discrepancies, want 0", rep.VerdictDiscrepancies)
		}
		if rep.CommandReductionPct < 30.0 {
			t.Fatalf("prerequisite report command_reduction_pct = %.2f%%, want >= 30%%", rep.CommandReductionPct)
		}
	} else if os.Getenv("SILA_GENERATE_RECEIPT_REPORT") == "" {
		t.Fatalf("prerequisite docs/resume-receipts.json missing: %v", err)
	}

	baseRepo, slugs := syntheticFiveGoalCorpus(t)
	if res := checkGoalVerificationLevels(baseRepo, false); res.Status != StatusPass {
		t.Fatalf("base synthetic repo preflight = %s (%s), want PASS", res.Status, res.Detail)
	}
	baseline := captureBaselineGoalsJSON(t, baseRepo)
	if baseline.Total != 5 || baseline.Implemented != 5 || baseline.Verified != 5 || baseline.Unverified != 0 {
		t.Fatalf("unexpected baseline from sila goals --no-sync --json: %+v", baseline)
	}

	allowEnv := map[string]string{"CGO_ENABLED": "0", "LC_ALL": "C", "TZ": "UTC"}

	// 2. AC-001 core scenario: two identical deterministic checks with two
	// independently valid receipts execute once and match reference decisions.
	t.Run("two_identical_checks_one_execution", func(t *testing.T) {
		specs := buildReplaySpecsForRepo(t, baseRepo, slugs[:2], allowEnv, true)
		if specs[0].SubjectID == specs[1].SubjectID {
			t.Fatalf("expected distinct original subject IDs, got %q", specs[0].SubjectID)
		}
		var refCalls, shadowCalls atomic.Int32
		mkExec := func(c *atomic.Int32) shadowExecutor {
			return func(ctx context.Context, spec shadowCheckSpec) (shadowExecResult, error) {
				c.Add(1)
				return shadowExecResult{Passed: true, Reason: "deterministic check passed"}, nil
			}
		}
		ref := []shadowDecision{
			evaluateGoal(context.Background(), baseRepo, specs[0], nil, mkExec(&refCalls)),
			evaluateGoal(context.Background(), baseRepo, specs[1], nil, mkExec(&refCalls)),
		}
		planner := newShadowPlanner()
		shadow := []shadowDecision{
			evaluateGoal(context.Background(), baseRepo, specs[0], planner, mkExec(&shadowCalls)),
			evaluateGoal(context.Background(), baseRepo, specs[1], planner, mkExec(&shadowCalls)),
		}
		if refCalls.Load() != 2 || shadowCalls.Load() != 1 {
			t.Fatalf("calls ref=%d shadow=%d, want 2 and 1", refCalls.Load(), shadowCalls.Load())
		}
		if shadow[0].Reused || !shadow[1].Reused {
			t.Fatalf("reused flags = (%v, %v), want (false, true)", shadow[0].Reused, shadow[1].Reused)
		}
		if mismatches := compareShadowDecisions(ref, shadow); len(mismatches) > 0 {
			t.Fatalf("shadow diverged: %+v", mismatches)
		}
		if shadow[0].SubjectID != specs[0].SubjectID || shadow[1].SubjectID != specs[1].SubjectID {
			t.Fatalf("subject IDs altered: got (%q, %q)", shadow[0].SubjectID, shadow[1].SubjectID)
		}
	})

	// 3. Full 7-scenario invalidation replay comparing uncached vs shadow planner.
	t.Run("seven_scenario_corpus_replay", func(t *testing.T) {
		scenarios := []struct {
			name   string
			mutate func(t *testing.T, dir string)
		}{
			{"docs_only", func(t *testing.T, dir string) {
				_ = os.WriteFile(filepath.Join(dir, "docs", "guide.md"), []byte("# Guide\nUpdated docs.\n"), 0o644)
				gitCommitAll(t, dir, "docs: update guide")
			}},
			{"mixed", func(t *testing.T, dir string) {
				_ = os.WriteFile(filepath.Join(dir, "docs", "guide.md"), []byte("# Guide\nMixed update.\n"), 0o644)
				_ = os.WriteFile(filepath.Join(dir, "pkg", "core", "core.go"), []byte("package core\n\n// updated\nfunc Value() int { return 42 }\n"), 0o644)
				gitCommitAll(t, dir, "feat: mixed docs and code update")
			}},
			{"code_only", func(t *testing.T, dir string) {
				_ = os.WriteFile(filepath.Join(dir, "pkg", "core", "core.go"), []byte("package core\n\n// code-only\nfunc Value() int { return 42 }\n"), 0o644)
				gitCommitAll(t, dir, "refactor: code-only change")
			}},
			{"policy", func(t *testing.T, dir string) {
				_ = os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("# Agents\nPolicy v2\n"), 0o644)
				gitCommitAll(t, dir, "chore: update AGENTS policy")
			}},
			{"lockfile", func(t *testing.T, dir string) {
				_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.test/synthetic\n\ngo 1.27\n// lockfile bump\n"), 0o644)
				gitCommitAll(t, dir, "chore(deps): touch go.mod")
			}},
			{"missing_evidence", func(t *testing.T, dir string) {
				for _, slug := range []string{"goal-01", "goal-02"} {
					if err := os.Remove(goals.VerificationPath(dir, slug)); err != nil {
						t.Fatal(err)
					}
				}
				gitCommitAll(t, dir, "test: remove receipts for two goals")
			}},
			{"tampered_evidence", func(t *testing.T, dir string) {
				rec, err := goals.LoadVerification(dir, "goal-03")
				if err != nil || rec == nil {
					t.Fatalf("load goal-03: %v", err)
				}
				rec.Subject.Hash = strings.Repeat("0", 64)
				if err := goals.SaveVerification(dir, "goal-03", rec); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(goals.VerificationPath(dir, "goal-04"), []byte("{malformed json"), 0o644); err != nil {
					t.Fatal(err)
				}
				gitCommitAll(t, dir, "test: tamper receipts")
			}},
		}

		goBin, err := exec.LookPath("go")
		if err != nil {
			t.Fatalf("lookpath go: %v", err)
		}
		realExec := func(counter *atomic.Int32) shadowExecutor {
			return func(ctx context.Context, spec shadowCheckSpec) (shadowExecResult, error) {
				counter.Add(1)
				cmd := exec.CommandContext(ctx, goBin, spec.Argv...)
				cmd.Dir = spec.Cwd
				cmd.Env = []string{
					"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"),
					"GOCACHE=" + os.Getenv("GOCACHE"), "GOMODCACHE=" + os.Getenv("GOMODCACHE"),
					"GOPATH=" + os.Getenv("GOPATH"), "GOTOOLCHAIN=local",
					"CGO_ENABLED=0", "LC_ALL=C", "TZ=UTC",
				}
				if out, err := cmd.CombinedOutput(); err != nil {
					return shadowExecResult{Passed: false, ExitCode: 1, Reason: strings.TrimSpace(string(out))}, nil
				}
				return shadowExecResult{Passed: true, Reason: "go test -count=1 ./pkg/core passed"}, nil
			}
		}

		var totalUncached, totalShadow, totalDiscrepancies int
		var totalUncachedWall, totalShadowWall float64
		var scenarioReports []receiptScenarioReport

		for _, sc := range scenarios {
			dir := cloneTempRepo(t, baseRepo)
			sc.mutate(t, dir)

			preflight := checkGoalVerificationLevels(dir, false)
			dryRebind, err := goals.RebindSharedFilesAllDryRun(dir)
			if err != nil {
				t.Fatalf("dry rebind (%s): %v", sc.name, err)
			}

			reasonCounts := map[string]int{}
			impacted := 0
			subjectFiles := map[string]bool{}
			for _, slug := range slugs {
				cls := goals.ClassifyGoalVerification(dir, slug)
				if cls.State != goals.StateVerified {
					impacted++
					if strings.HasPrefix(cls.Reason, "changed: ") {
						changed := strings.Split(strings.TrimPrefix(cls.Reason, "changed: "), ", ")
						reasonCounts[goals.ClassifyStaleReason(changed)]++
						for _, p := range changed {
							subjectFiles[p] = true
						}
					} else {
						reasonCounts[cls.State]++
					}
				} else if rec, rerr := goals.LoadVerification(dir, slug); rerr == nil && rec != nil && !verifyReceiptSelfDigest(rec) {
					impacted++
					reasonCounts["tampered_digest"]++
				}
			}

			specs := buildReplaySpecsForRepo(t, dir, slugs, allowEnv, false)

			var uncachedCalls, shadowCalls atomic.Int32
			uStart := time.Now()
			refDecisions := make([]shadowDecision, 0, len(specs))
			for _, spec := range specs {
				refDecisions = append(refDecisions, evaluateGoal(context.Background(), dir, spec, nil, realExec(&uncachedCalls)))
			}
			uWall := float64(time.Since(uStart).Microseconds()) / 1000.0

			planner := newShadowPlanner()
			sStart := time.Now()
			shadowDecisions := make([]shadowDecision, 0, len(specs))
			var hits, misses int
			for _, spec := range specs {
				d := evaluateGoal(context.Background(), dir, spec, planner, realExec(&shadowCalls))
				if d.Reused {
					hits++
				} else if d.Executed {
					misses++
				}
				shadowDecisions = append(shadowDecisions, d)
			}
			sWall := float64(time.Since(sStart).Microseconds()) / 1000.0

			mismatches := compareShadowDecisions(refDecisions, shadowDecisions)
			if len(mismatches) > 0 {
				t.Fatalf("scenario %s diverged: %+v", sc.name, mismatches)
			}

			totalUncached += int(uncachedCalls.Load())
			totalShadow += int(shadowCalls.Load())
			totalDiscrepancies += len(mismatches)
			totalUncachedWall += uWall
			totalShadowWall += sWall

			scenarioReports = append(scenarioReports, receiptScenarioReport{
				Name: sc.name, PreflightStatus: string(preflight.Status),
				ImpactedGoals: impacted, SubjectFiles: len(subjectFiles),
				EligibleDryRunRebinds: dryRebind.Reanchored, ReasonCounts: reasonCounts,
				UncachedCommands: int(uncachedCalls.Load()), ShadowCommands: int(shadowCalls.Load()),
				ShadowCacheHits: hits, ShadowCacheMisses: misses,
				VerdictDiscrepancies: len(mismatches), UncachedWallMS: uWall, ShadowWallMS: sWall,
			})
		}

		reduction := float64(totalUncached-totalShadow) / float64(totalUncached) * 100.0
		t.Logf("corpus replay: uncached_cmds=%d shadow_cmds=%d reduction=%.1f%% discrepancies=%d uncached_wall_ms=%.1f shadow_wall_ms=%.1f",
			totalUncached, totalShadow, reduction, totalDiscrepancies, totalUncachedWall, totalShadowWall)

		if totalDiscrepancies != 0 || reduction < 30.0 {
			t.Fatalf("gate failed: discrepancies=%d reduction=%.2f%%", totalDiscrepancies, reduction)
		}

		if dumpPath := os.Getenv("SILA_GENERATE_RECEIPT_REPORT"); dumpPath != "" {
			headOut, _ := exec.Command("git", "rev-parse", "HEAD").Output()
			rep := receiptCostReport{
				Schema:                "sila/resume-receipt-cost/v1",
				CandidateSHA:          strings.TrimSpace(string(headOut)),
				GoVersion:             runtime.Version(),
				DecisionRule:          "recommend shadow replay only when verdict_discrepancies == 0 and command_reduction_pct >= 30.0",
				Baseline:              baseline,
				GoalCount:             len(slugs),
				ScenarioCount:         len(scenarioReports),
				UncachedTotalCommands: totalUncached,
				ShadowTotalCommands:   totalShadow,
				CommandReductionPct:   reduction,
				UncachedTotalWallMS:   totalUncachedWall,
				ShadowTotalWallMS:     totalShadowWall,
				VerdictDiscrepancies:  totalDiscrepancies,
				Recommendation:        "proceed_to_shadow_replay",
				HistoricalLaborStatus: "unknown (not inferred from commit counts)",
				Scenarios:             scenarioReports,
			}
			var buf bytes.Buffer
			enc := json.NewEncoder(&buf)
			enc.SetEscapeHTML(false)
			enc.SetIndent("", "  ")
			if err := enc.Encode(rep); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(dumpPath, buf.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func TestResumeReplayReject(t *testing.T) {
	baseRepo, slugs := syntheticFiveGoalCorpus(t)
	allowEnv := map[string]string{"CGO_ENABLED": "0", "LC_ALL": "C", "TZ": "UTC"}
	mkOK := func(c *atomic.Int32) shadowExecutor {
		return func(ctx context.Context, spec shadowCheckSpec) (shadowExecResult, error) {
			c.Add(1)
			return shadowExecResult{Passed: true, Reason: "ok"}, nil
		}
	}

	t.Run("different_cwd_never_reuses", func(t *testing.T) {
		specs := buildReplaySpecsForRepo(t, baseRepo, slugs[:2], allowEnv, true)
		specs[1].Cwd = filepath.Join(baseRepo, "pkg", "core")
		var calls atomic.Int32
		planner := newShadowPlanner()
		d0 := evaluateGoal(context.Background(), baseRepo, specs[0], planner, mkOK(&calls))
		d1 := evaluateGoal(context.Background(), baseRepo, specs[1], planner, mkOK(&calls))
		if d0.CacheKey == d1.CacheKey || d1.Reused || calls.Load() != 2 {
			t.Fatalf("different cwd must not reuse (sameKey=%v reused=%v calls=%d)", d0.CacheKey == d1.CacheKey, d1.Reused, calls.Load())
		}
	})

	t.Run("mutated_file_mid_run_fails_closed", func(t *testing.T) {
		repo := cloneTempRepo(t, baseRepo)
		specs := buildReplaySpecsForRepo(t, repo, slugs[:2], allowEnv, true)
		evidenceBefore, err := os.ReadFile(specs[1].EvidencePath)
		if err != nil {
			t.Fatal(err)
		}
		var calls atomic.Int32
		planner := newShadowPlanner()
		_ = evaluateGoal(context.Background(), repo, specs[0], planner, mkOK(&calls))
		if err := os.WriteFile(filepath.Join(repo, "pkg", "core", "core.go"), []byte("package core\n\nfunc Value() int { return 999 }\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		d1 := evaluateGoal(context.Background(), repo, specs[1], planner, mkOK(&calls))
		if d1.Reused || d1.CheckPassed || d1.Verdict != "rejected_mutated" {
			t.Fatalf("expected rejected_mutated without reuse, got %+v", d1)
		}
		if after, _ := os.ReadFile(specs[1].EvidencePath); !bytes.Equal(evidenceBefore, after) {
			t.Fatalf("evidence file mutated on rejected check")
		}
	})

	t.Run("failed_check_never_cached", func(t *testing.T) {
		specs := buildReplaySpecsForRepo(t, baseRepo, slugs[:2], allowEnv, true)
		var calls atomic.Int32
		failExec := func(ctx context.Context, spec shadowCheckSpec) (shadowExecResult, error) {
			calls.Add(1)
			return shadowExecResult{Passed: false, ExitCode: 1, Reason: "unit test failed"}, nil
		}
		planner := newShadowPlanner()
		d0 := evaluateGoal(context.Background(), baseRepo, specs[0], planner, failExec)
		d1 := evaluateGoal(context.Background(), baseRepo, specs[1], planner, failExec)
		if d0.CheckPassed || d1.CheckPassed || d1.Reused || calls.Load() != 2 {
			t.Fatalf("failed check must not reuse (calls=%d)", calls.Load())
		}
	})

	t.Run("timeout_fails_closed", func(t *testing.T) {
		specs := buildReplaySpecsForRepo(t, baseRepo, slugs[:2], allowEnv, true)
		var calls atomic.Int32
		toExec := func(ctx context.Context, spec shadowCheckSpec) (shadowExecResult, error) {
			calls.Add(1)
			return shadowExecResult{}, context.DeadlineExceeded
		}
		planner := newShadowPlanner()
		d0 := evaluateGoal(context.Background(), baseRepo, specs[0], planner, toExec)
		d1 := evaluateGoal(context.Background(), baseRepo, specs[1], planner, toExec)
		if d0.Verdict != "rejected_timeout" || d1.Verdict != "rejected_timeout" || d1.Reused || calls.Load() != 2 {
			t.Fatalf("timeout must fail closed without reuse (calls=%d)", calls.Load())
		}
	})

	t.Run("malformed_and_tampered_evidence_preserved", func(t *testing.T) {
		repo := cloneTempRepo(t, baseRepo)
		malformed := []byte("{not valid json")
		p1 := goals.VerificationPath(repo, "goal-01")
		if err := os.WriteFile(p1, malformed, 0o644); err != nil {
			t.Fatal(err)
		}
		rec2, err := goals.LoadVerification(repo, "goal-02")
		if err != nil || rec2 == nil {
			t.Fatalf("load goal-02: %v", err)
		}
		rec2.Subject.Hash = strings.Repeat("f", 64)
		if err := goals.SaveVerification(repo, "goal-02", rec2); err != nil {
			t.Fatal(err)
		}
		p2 := goals.VerificationPath(repo, "goal-02")
		tamperedBefore, err := os.ReadFile(p2)
		if err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(repo, "pkg", "core", "core.go"), []byte("package core\n\nfunc Value() int { return 42 }\n// drift\n"), 0o644)
		gitCommitAll(t, repo, "test: drift with malformed and tampered evidence")

		specs := buildReplaySpecsForRepo(t, repo, slugs[:3], allowEnv, false)
		planner := newShadowPlanner()
		var calls atomic.Int32
		if d3 := evaluateGoal(context.Background(), repo, specs[2], planner, mkOK(&calls)); !d3.CheckPassed {
			t.Fatalf("expected goal-03 stale recheck to pass, got %+v", d3)
		}
		d1 := evaluateGoal(context.Background(), repo, specs[0], planner, mkOK(&calls))
		d2 := evaluateGoal(context.Background(), repo, specs[1], planner, mkOK(&calls))
		if d1.Verdict != "rejected_evidence" || d1.CheckPassed || d1.Reused {
			t.Fatalf("malformed evidence must fail closed, got %+v", d1)
		}
		if d2.Verdict != "rejected_tampered" || d2.CheckPassed || d2.Reused {
			t.Fatalf("tampered digest must fail closed, got %+v", d2)
		}
		if calls.Load() != 1 {
			t.Fatalf("expected only goal-03 to execute (1 call), got %d", calls.Load())
		}
		if got1, _ := os.ReadFile(p1); !bytes.Equal(got1, malformed) {
			t.Fatalf("malformed evidence bytes changed")
		}
		if got2, _ := os.ReadFile(p2); !bytes.Equal(got2, tamperedBefore) {
			t.Fatalf("tampered evidence bytes changed")
		}
	})

	t.Run("unknown_environment_fails_closed", func(t *testing.T) {
		specs := buildReplaySpecsForRepo(t, baseRepo, slugs[:2], allowEnv, true)
		specs[1].Env = map[string]string{"CGO_ENABLED": "0", "UNTRUSTED_FEATURE": "1"}
		var calls atomic.Int32
		planner := newShadowPlanner()
		_ = evaluateGoal(context.Background(), baseRepo, specs[0], planner, mkOK(&calls))
		d1 := evaluateGoal(context.Background(), baseRepo, specs[1], planner, mkOK(&calls))
		if d1.Verdict != "rejected_env" || d1.CheckPassed || d1.Reused || calls.Load() != 1 {
			t.Fatalf("unknown env must fail closed without execution (calls=%d d1=%+v)", calls.Load(), d1)
		}
	})

	t.Run("nondeterministic_never_reuses", func(t *testing.T) {
		for _, mode := range []string{"network", "time", "incomplete"} {
			t.Run(mode, func(t *testing.T) {
				specs := buildReplaySpecsForRepo(t, baseRepo, slugs[:2], allowEnv, true)
				for i := range specs {
					switch mode {
					case "network":
						specs[i].NetworkAccess = true
					case "time":
						specs[i].TimeDependent = true
					case "incomplete":
						specs[i].InputsComplete = false
					}
				}
				var calls atomic.Int32
				planner := newShadowPlanner()
				_ = evaluateGoal(context.Background(), baseRepo, specs[0], planner, mkOK(&calls))
				d1 := evaluateGoal(context.Background(), baseRepo, specs[1], planner, mkOK(&calls))
				if d1.Reused || calls.Load() != 2 {
					t.Fatalf("%s check must never reuse (calls=%d reused=%v)", mode, calls.Load(), d1.Reused)
				}
			})
		}
	})

	t.Run("mismatch_reported", func(t *testing.T) {
		ref := []shadowDecision{{GoalSlug: "goal-01", SubjectID: "sub-a", Verdict: "verified", Reason: "ok", CheckPassed: true}}
		bad := []shadowDecision{{GoalSlug: "goal-01", SubjectID: "sub-b", Verdict: "stale_recheck_passed", Reason: "drift", CheckPassed: false}}
		if mismatches := compareShadowDecisions(ref, bad); len(mismatches) < 3 {
			t.Fatalf("expected >= 3 reported mismatches, got %+v", mismatches)
		}
	})
}
