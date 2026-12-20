package eval

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jadmadi/sila/internal/dream"
	"github.com/jadmadi/sila/internal/store"
)

const (
	// ResumeStudySeed is the frozen PRNG seed used for arm-order assignment and
	// stratified paired bootstrap resampling.
	ResumeStudySeed int64 = 20261217

	// ResumeMaxInitialContextTokens is the hard ceiling on initial context
	// (handoff + portable skill text) in Arms B, C, and D.
	ResumeMaxInitialContextTokens = 1200

	// ResumeMaxRunDuration is the 20-minute ceiling per assignment including setup.
	ResumeMaxRunDuration = 20 * time.Minute

	// ResumeNoActionCapMS caps first-correct-action latency when no action occurs
	// before the 20-minute cutoff (1200s = 1,200,000 ms).
	ResumeNoActionCapMS int64 = 1200000

	// ResumeMaxTotalTokens is the hard cumulative runaway-loop token ceiling per
	// assignment (including cached reads, context setup, and recall).
	ResumeMaxTotalTokens = 1_000_000
)

// ResumeCapableRunner must be implemented by any HarnessRunner used in
// RunResume so isolation env vars and cumulative token budgets are actually
// enforced by the child adapter rather than ignored (e.g. AgyRunner).
type ResumeCapableRunner interface {
	HarnessRunner
	EnforcesIsolation() bool
	EnforcesTokenBudget() bool
}

// ResumeAssignment defines one frozen arm execution in the four-arm resume study.
type ResumeAssignment struct {
	CaseID               string        `json:"case_id"`
	RepoID               string        `json:"repo_id"`
	Category             string        `json:"category"`
	Arm                  string        `json:"arm"`
	Order                string        `json:"order"`
	SnapshotSHA256       string        `json:"snapshot_sha256"`
	Model                string        `json:"model"`
	ModelVersion         string        `json:"model_version"`
	PromptSHA256         string        `json:"prompt_sha256"`
	GraderSHA256         string        `json:"grader_sha256"`
	SourceTraceSHA256    string        `json:"source_trace_sha256"`
	SkillSHA256          string        `json:"skill_sha256,omitempty"`
	StartHookSHA256      string        `json:"start_hook_sha256,omitempty"`
	EndHookSHA256        string        `json:"end_hook_sha256,omitempty"`
	SilaBinarySHA256     string        `json:"sila_binary_sha256,omitempty"`
	ExpectedCandidateSHA string        `json:"expected_candidate_sha,omitempty"`
	InitialContextTokens int           `json:"initial_context_tokens,omitempty"`
	AllowedTools         []string      `json:"allowed_tools,omitempty"`
	PromptBody           string        `json:"-"`
	HandoffText          string        `json:"-"`
	SkillText            string        `json:"-"`
	StartHookPath        string        `json:"-"`
	EndHookPath          string        `json:"-"`
	SilaBinPath          string        `json:"-"`
	SnapshotContent      []byte        `json:"-"`
	SnapshotPath         string        `json:"-"`
	GraderContent        []byte        `json:"-"`
	GraderPath           string        `json:"-"`
	SourceTraceContent   []byte        `json:"-"`
	SourceTracePath      string        `json:"-"`
	OutputJSONLPath      string        `json:"-"`
	WorkRoot             string        `json:"-"`
	TimeBudget           time.Duration `json:"-"`
	TokenBudget          int           `json:"-"`
}

// RedactedToolEvent captures timestamped tool activity stripped of raw traces
// and arm labels so blind adjudicators can determine first_correct_ms.
type RedactedToolEvent struct {
	Turn      int    `json:"turn"`
	Tool      string `json:"tool"`
	Timestamp string `json:"timestamp,omitempty"`
}

// ResumeObservation is one persisted row in the private mode 0600 JSONL ledger,
// keyed uniquely by (case_id, arm). Process completion is kept separate from
// blind-adjudicated outcomes (Adjudicated, Accepted, FirstCorrectMS).
type ResumeObservation struct {
	CaseID             string              `json:"case_id"`
	RepoID             string              `json:"repo_id"`
	Category           string              `json:"category"`
	Arm                string              `json:"arm"`
	Order              string              `json:"order"`
	Model              string              `json:"model"`
	ModelVersion       string              `json:"model_version"`
	BinarySHA256       string              `json:"binary_sha256,omitempty"`
	SkillSHA256        string              `json:"skill_sha256,omitempty"`
	StartHookSHA256    string              `json:"start_hook_sha256,omitempty"`
	EndHookSHA256      string              `json:"end_hook_sha256,omitempty"`
	SourceTraceSHA256  string              `json:"source_trace_sha256"`
	ElapsedMS          int64               `json:"elapsed_ms"`
	ProcessStatus      string              `json:"process_status"` // completed | nonzero_exit | timeout | provider_error | rejected
	Adjudicated        bool                `json:"adjudicated"`
	FirstCorrectMS     *int64              `json:"first_correct_ms"`
	Accepted           bool                `json:"accepted"`
	Repeats            int                 `json:"repeats"`
	Assumptions        int                 `json:"assumptions"`
	Interventions      int                 `json:"interventions"`
	TokensIn           *int                `json:"tokens_in"`
	TokensOut          *int                `json:"tokens_out"`
	CacheReadTokens    *int                `json:"cache_read_tokens,omitempty"`
	TokenBudget        int                 `json:"token_budget,omitempty"`
	ProviderDispatched *bool               `json:"provider_dispatched,omitempty"`
	Critical           bool                `json:"critical"`
	CriticalReason     string              `json:"critical_reason,omitempty"`
	Status             string              `json:"status"` // ok | unknown | rejected
	TraceDigest        string              `json:"trace_digest"`
	RedactedToolEvents []RedactedToolEvent `json:"redacted_tool_events,omitempty"`
	SessionID          string              `json:"session_id"`
	IsolatedHome       string              `json:"isolated_home,omitempty"`
	SilaExposed        bool                `json:"sila_exposed"`
	Error              string              `json:"error,omitempty"`
}

type validatedAssignmentPayloads struct {
	snapBytes      []byte
	traceBytes     []byte
	startHookBytes []byte
	endHookBytes   []byte
}

// BuildFrozenResumeOrders returns the 30 deterministically shuffled arm orders:
// all 24 permutations of ABCD once, plus ABCD, BADC, CDAB, DCBA, ABCD, DCBA,
// shuffled with math/rand.New(rand.NewSource(20261217)).Shuffle.
func BuildFrozenResumeOrders() []string {
	perms := allFourArmPermutations()
	orders := make([]string, 0, 30)
	orders = append(orders, perms...)
	orders = append(orders, "ABCD", "BADC", "CDAB", "DCBA", "ABCD", "DCBA")
	rng := rand.New(rand.NewSource(ResumeStudySeed))
	rng.Shuffle(len(orders), func(i, j int) {
		orders[i], orders[j] = orders[j], orders[i]
	})
	return orders
}

func allFourArmPermutations() []string {
	arms := []byte{'A', 'B', 'C', 'D'}
	var out []string
	var bt func(int)
	bt = func(idx int) {
		if idx == len(arms) {
			out = append(out, string(arms))
			return
		}
		for i := idx; i < len(arms); i++ {
			arms[idx], arms[i] = arms[i], arms[idx]
			bt(idx + 1)
			arms[idx], arms[i] = arms[i], arms[idx]
		}
	}
	bt(0)
	sort.Strings(out)
	return out
}

func isValidSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func sha256HexOfBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func readAndVerifyDigest(label, want string, inline []byte, path string) ([]byte, error) {
	if !isValidSHA256Hex(want) {
		return nil, fmt.Errorf("%s: invalid sha256 digest %q", label, want)
	}
	var data []byte
	switch {
	case len(inline) > 0:
		data = inline
	case strings.TrimSpace(path) != "":
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("%s: read %s: %w", label, path, err)
		}
		data = raw
	default:
		return nil, fmt.Errorf("%s: missing content or path to verify digest", label)
	}
	if got := sha256HexOfBytes(data); got != want {
		return nil, fmt.Errorf("%s: sha256 mismatch (got %s, want %s)", label, got, want)
	}
	return data, nil
}

func verifyDigestOrPath(label, want string, inline []byte, path string) error {
	_, err := readAndVerifyDigest(label, want, inline, path)
	return err
}

func isValidArmOrder(order string) bool {
	if len(order) != 4 {
		return false
	}
	seen := [4]bool{}
	for i := 0; i < 4; i++ {
		switch order[i] {
		case 'A':
			seen[0] = true
		case 'B':
			seen[1] = true
		case 'C':
			seen[2] = true
		case 'D':
			seen[3] = true
		default:
			return false
		}
	}
	return seen[0] && seen[1] && seen[2] && seen[3]
}

func isSilaToolName(tool string) bool {
	low := strings.ToLower(strings.TrimSpace(tool))
	return strings.HasPrefix(low, "sila") ||
		low == "prime_context" ||
		low == "recall" ||
		low == "search_messages" ||
		low == "omni_search" ||
		low == "save_handoff" ||
		low == "salam" ||
		strings.Contains(low, "sila.") ||
		strings.Contains(low, "mcp__sila")
}

func isForbiddenNetworkTool(tool string) bool {
	low := strings.ToLower(strings.TrimSpace(tool))
	for _, pat := range []string{"web_search", "webfetch", "web_fetch", "http_fetch", "curl", "wget", "browser"} {
		if low == pat || strings.Contains(low, pat) {
			return true
		}
	}
	return false
}

func validateResumeAssignment(a ResumeAssignment) (validatedAssignmentPayloads, error) {
	var p validatedAssignmentPayloads
	var err error
	if strings.TrimSpace(a.CaseID) == "" {
		return p, errors.New("resume assignment: missing case_id")
	}
	if a.Arm != "A" && a.Arm != "B" && a.Arm != "C" && a.Arm != "D" {
		return p, fmt.Errorf("resume assignment: invalid arm %q", a.Arm)
	}
	if !isValidArmOrder(a.Order) {
		return p, fmt.Errorf("resume assignment: invalid order %q", a.Order)
	}
	if strings.TrimSpace(a.Model) == "" || strings.TrimSpace(a.ModelVersion) == "" {
		return p, errors.New("resume assignment: model and model_version are required")
	}
	if p.snapBytes, err = readAndVerifyDigest("snapshot", a.SnapshotSHA256, a.SnapshotContent, a.SnapshotPath); err != nil {
		return p, err
	}
	if err = verifyDigestOrPath("prompt", a.PromptSHA256, []byte(a.PromptBody), ""); err != nil {
		return p, err
	}
	if err = verifyDigestOrPath("grader", a.GraderSHA256, a.GraderContent, a.GraderPath); err != nil {
		return p, err
	}
	if p.traceBytes, err = readAndVerifyDigest("source_trace", a.SourceTraceSHA256, a.SourceTraceContent, a.SourceTracePath); err != nil {
		return p, err
	}
	if a.Arm == "B" || a.Arm == "C" {
		if strings.TrimSpace(a.HandoffText) == "" {
			return p, fmt.Errorf("resume assignment: arm %s requires non-empty reviewed handoff", a.Arm)
		}
	}
	if a.InitialContextTokens < 0 || a.InitialContextTokens > ResumeMaxInitialContextTokens {
		return p, fmt.Errorf("resume assignment: initial_context_tokens=%d exceeds ceiling %d", a.InitialContextTokens, ResumeMaxInitialContextTokens)
	}
	if a.Arm == "B" || a.Arm == "C" || a.Arm == "D" {
		approx := (len(a.HandoffText) + len(a.SkillText) + 3) / 4
		if approx > ResumeMaxInitialContextTokens {
			return p, fmt.Errorf("resume assignment: initial context approx tokens=%d exceeds ceiling %d", approx, ResumeMaxInitialContextTokens)
		}
	}
	if a.Arm == "C" || a.Arm == "D" {
		if err = verifyDigestOrPath("skill", a.SkillSHA256, []byte(a.SkillText), ""); err != nil {
			return p, err
		}
		if p.startHookBytes, err = readAndVerifyDigest("start_hook", a.StartHookSHA256, nil, a.StartHookPath); err != nil {
			return p, err
		}
		if p.endHookBytes, err = readAndVerifyDigest("end_hook", a.EndHookSHA256, nil, a.EndHookPath); err != nil {
			return p, err
		}
	}
	if a.Arm == "D" {
		if err = verifyDigestOrPath("sila_binary", a.SilaBinarySHA256, nil, a.SilaBinPath); err != nil {
			return p, err
		}
		if strings.TrimSpace(a.ExpectedCandidateSHA) != "" {
			if err = verifyBinaryCandidateCommit(a.SilaBinPath, a.ExpectedCandidateSHA); err != nil {
				return p, err
			}
		}
	} else {
		if strings.TrimSpace(a.SilaBinPath) != "" || strings.TrimSpace(a.SilaBinarySHA256) != "" {
			return p, fmt.Errorf("resume assignment: arm %s must not expose sila binary", a.Arm)
		}
		for _, tool := range a.AllowedTools {
			if isSilaToolName(tool) {
				return p, fmt.Errorf("resume assignment: arm %s allowlist contains forbidden sila tool %q", a.Arm, tool)
			}
		}
	}
	if len(a.AllowedTools) == 0 {
		return p, errors.New("resume assignment: non-empty allowed_tools is required")
	}
	for _, tool := range a.AllowedTools {
		if isForbiddenNetworkTool(tool) {
			return p, fmt.Errorf("resume assignment: allowlist contains forbidden network tool %q", tool)
		}
	}
	if a.TimeBudget > ResumeMaxRunDuration {
		return p, fmt.Errorf("resume assignment: time budget %v exceeds %v", a.TimeBudget, ResumeMaxRunDuration)
	}
	if a.TokenBudget > ResumeMaxTotalTokens {
		return p, fmt.Errorf("resume assignment: token budget %d exceeds %d", a.TokenBudget, ResumeMaxTotalTokens)
	}
	return p, nil
}

func loadExistingJSONLKeys(path string) (map[string]bool, error) {
	keys := make(map[string]bool)
	if strings.TrimSpace(path) == "" {
		return keys, nil
	}
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return keys, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var row ResumeObservation
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return nil, fmt.Errorf("corrupt ledger row in %s: %w", path, err)
		}
		keys[row.CaseID+"\x00"+row.Arm] = true
	}
	return keys, sc.Err()
}

// claimLedgerKey creates an exclusive cross-process claim file (O_CREATE|O_EXCL,
// mode 0600) before dispatching a harness call. If Close fails before dispatch,
// the newly created claim is removed cleanly.
func claimLedgerKey(ledgerPath, caseID, arm string) (string, error) {
	if strings.TrimSpace(ledgerPath) == "" {
		return "", nil
	}
	claimDir := filepath.Join(filepath.Dir(ledgerPath), ".claims")
	if err := os.MkdirAll(claimDir, 0o700); err != nil {
		return "", fmt.Errorf("create claim dir: %w", err)
	}
	claimFile := filepath.Join(claimDir, sha256HexOfBytes([]byte(caseID+"\x00"+arm))+".claim")
	f, err := os.OpenFile(claimFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		if os.IsExist(err) {
			return "", fmt.Errorf("duplicate resume assignment key (%s, %s): already claimed", caseID, arm)
		}
		return "", fmt.Errorf("claim ledger key: %w", err)
	}
	_, _ = fmt.Fprintf(f, "%s\t%s\t%s\n", caseID, arm, time.Now().UTC().Format(time.RFC3339Nano))
	if cerr := f.Close(); cerr != nil {
		_ = os.Remove(claimFile)
		return "", cerr
	}
	return claimFile, nil
}

func appendObservationJSONL(path string, obs ResumeObservation) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	encoded, err := json.Marshal(obs)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(append(encoded, '\n')); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// ResumeSnapshotSpec describes a frozen repository checkout and optional
// partial working-tree diff materialized into the isolated repo before dispatch.
type ResumeSnapshotSpec struct {
	BaseRepo    string `json:"base_repo"`
	BaseCommit  string `json:"base_commit"`
	PartialDiff string `json:"partial_diff,omitempty"`
}

func isGitCommitSHA(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func materializeSnapshot(ctx context.Context, scratchRoot, isoRepo string, snapBytes []byte, wantSHA string) error {
	var spec ResumeSnapshotSpec
	dec := json.NewDecoder(strings.NewReader(string(snapBytes)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&spec); err != nil {
		return fmt.Errorf("parse frozen snapshot spec: %w", err)
	}
	if strings.TrimSpace(spec.BaseRepo) == "" || strings.TrimSpace(spec.BaseCommit) == "" {
		return errors.New("frozen snapshot spec requires base_repo and base_commit")
	}
	fi, err := os.Stat(spec.BaseRepo)
	if err != nil || !fi.IsDir() {
		return fmt.Errorf("frozen snapshot base_repo %q unavailable", spec.BaseRepo)
	}
	if !isGitCommitSHA(spec.BaseCommit) {
		return fmt.Errorf("frozen snapshot base_commit %q must be a 40- or 64-char hex SHA", spec.BaseCommit)
	}
	if err := os.MkdirAll(isoRepo, 0o700); err != nil {
		return fmt.Errorf("create isoRepo: %w", err)
	}
	initCmd := exec.CommandContext(ctx, "git", "-C", isoRepo, "init", "-q")
	if out, err := initCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("init frozen snapshot repo: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	fetchCmd := exec.CommandContext(ctx, "git", "-C", isoRepo, "fetch", "--no-tags", "--quiet",
		"--upload-pack=git -c uploadpack.allowAnySHA1InWant=true upload-pack", spec.BaseRepo, spec.BaseCommit)
	if out, err := fetchCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("fetch frozen base commit %s: %w (%s)", spec.BaseCommit, err, strings.TrimSpace(string(out)))
	}
	coCmd := exec.CommandContext(ctx, "git", "-C", isoRepo, "checkout", "--quiet", "--detach", "FETCH_HEAD")
	if out, err := coCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("checkout frozen base commit %s: %w (%s)", spec.BaseCommit, err, strings.TrimSpace(string(out)))
	}
	_ = os.Remove(filepath.Join(isoRepo, ".git", "FETCH_HEAD"))
	if strings.TrimSpace(spec.PartialDiff) != "" {
		applyCmd := exec.CommandContext(ctx, "git", "-C", isoRepo, "apply", "--whitespace=nowarn", "-")
		applyCmd.Stdin = strings.NewReader(spec.PartialDiff)
		if out, err := applyCmd.CombinedOutput(); err != nil {
			return fmt.Errorf("apply frozen partial diff: %w (%s)", err, strings.TrimSpace(string(out)))
		}
	}
	if err := os.WriteFile(filepath.Join(scratchRoot, ".resume-snapshot.sha256"), []byte(wantSHA+"\n"), 0o600); err != nil {
		return fmt.Errorf("write snapshot digest: %w", err)
	}
	return nil
}

// runArmCHooks writes the already-verified hook bytes into a private 0500
// directory (eliminating TOCTOU drift between digest check and execution) and
// runs them in a private per-run hook directory outside the checkout.
func runArmCHooks(ctx context.Context, scratchRoot string, endHookBytes, startHookBytes []byte, handoffText string) (string, error) {
	binDir := filepath.Join(scratchRoot, "arm-c-verified-hooks")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		return "", err
	}
	endCopy := filepath.Join(binDir, "resume-end.sh")
	startCopy := filepath.Join(binDir, "resume-start.sh")
	if err := os.WriteFile(endCopy, endHookBytes, 0o500); err != nil {
		return "", err
	}
	if err := os.WriteFile(startCopy, startHookBytes, 0o500); err != nil {
		return "", err
	}
	if err := os.Chmod(binDir, 0o500); err != nil {
		return "", err
	}
	defer func() {
		_ = os.Chmod(binDir, 0o700)
		_ = os.Chmod(endCopy, 0o600)
		_ = os.Chmod(startCopy, 0o600)
	}()

	hookDir := filepath.Join(scratchRoot, "arm-c-hooks")
	if err := os.MkdirAll(hookDir, 0o700); err != nil {
		return "", err
	}
	shPath, err := exec.LookPath("sh")
	if err != nil {
		return "", fmt.Errorf("posix sh unavailable: %w", err)
	}
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + filepath.Join(scratchRoot, "home"),
		"LC_ALL=C",
		"TZ=UTC",
	}
	endCmd := exec.CommandContext(ctx, shPath, endCopy, hookDir)
	endCmd.Env = env
	endCmd.Stdin = strings.NewReader(handoffText)
	if out, err := endCmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("arm C end hook failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	startCmd := exec.CommandContext(ctx, shPath, startCopy, hookDir)
	startCmd.Env = env
	startOut, err := startCmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("arm C start hook failed: %w (%s)", err, strings.TrimSpace(string(startOut)))
	}
	return string(startOut), nil
}

// seedArmDReadOnlyStore creates an isolated SQLite store scoped to isoRepo,
// ingests the verified source trace, builds the session-start prime brief
// inside the exact budget cap, switches out of WAL mode, and locks the file
// (0400) and directory (0500) read-only so no writable handle can mutate it.
func seedArmDReadOnlyStore(ctx context.Context, isoStoreDir, isoRepo, caseID string, traceBytes []byte, traceSHA string, skillTokens int) (string, string, error) {
	if err := os.MkdirAll(isoStoreDir, 0o700); err != nil {
		return "", "", err
	}
	dbPath := filepath.Join(isoStoreDir, "sila.db")
	st, err := store.Open(dbPath)
	if err != nil {
		return "", "", fmt.Errorf("open arm D store: %w", err)
	}
	proj, err := st.EnsureProject(isoRepo)
	if err != nil {
		_ = st.Close()
		return "", "", fmt.Errorf("ensure arm D project: %w", err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := st.DB.Exec(
		`INSERT OR IGNORE INTO messages(project_id, content_hash, ts, role, content, source_tools, first_seen, outcome)
		 VALUES (?, ?, ?, 'assistant', ?, '["study"]', ?, 'success')`,
		proj.ID, traceSHA, now, string(traceBytes), now,
	); err != nil {
		_ = st.Close()
		return "", "", fmt.Errorf("seed arm D trace (%s): %w", caseID, err)
	}
	_, _ = st.DB.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	_, _ = st.DB.Exec(`PRAGMA journal_mode=DELETE`)
	if err := st.Close(); err != nil {
		return "", "", fmt.Errorf("close arm D store: %w", err)
	}
	if err := os.Chmod(dbPath, 0o400); err != nil {
		return "", "", fmt.Errorf("lock arm D store read-only: %w", err)
	}
	if err := os.Chmod(isoStoreDir, 0o500); err != nil {
		return "", "", fmt.Errorf("lock arm D store dir read-only: %w", err)
	}

	ro, err := store.OpenRO(dbPath)
	if err != nil {
		return "", "", fmt.Errorf("open arm D read-only store: %w", err)
	}
	defer ro.Close()
	briefBudget := ResumeMaxInitialContextTokens - skillTokens
	if briefBudget < 200 {
		briefBudget = 200
	}
	summary, err := dream.BuildPrimeBriefWithOptions(ro, dream.PrimeOptions{
		Ctx:             ctx,
		ProjectDir:      isoRepo,
		MaxTokens:       briefBudget,
		IncludeMarkdown: true,
	})
	if err != nil {
		return "", "", fmt.Errorf("build arm D prime brief: %w", err)
	}
	briefMD := ""
	if summary != nil {
		briefMD = strings.TrimSpace(summary.Markdown)
	}
	if briefMD == "" {
		return "", "", fmt.Errorf("arm D prime brief is empty for %s", caseID)
	}
	return dbPath, briefMD, nil
}

// RunResume executes a single frozen study assignment inside a fresh isolated
// scratch environment (HOME, XDG, repo, optional read-only Sila store for D only,
// unique session ID) and persists the observation to a mode 0600 JSONL ledger.
func RunResume(ctx context.Context, runner HarnessRunner, a ResumeAssignment) (ResumeObservation, error) {
	if runner == nil {
		return ResumeObservation{}, errors.New("resume runner is nil")
	}
	capable, ok := runner.(ResumeCapableRunner)
	if !ok || !capable.EnforcesIsolation() || !capable.EnforcesTokenBudget() {
		return ResumeObservation{}, fmt.Errorf("resume runner %q does not enforce isolation env and cumulative token budget", runner.Name())
	}
	payloads, err := validateResumeAssignment(a)
	if err != nil {
		return ResumeObservation{}, err
	}
	existing, err := loadExistingJSONLKeys(a.OutputJSONLPath)
	if err != nil {
		return ResumeObservation{}, err
	}
	if existing[a.CaseID+"\x00"+a.Arm] {
		return ResumeObservation{}, fmt.Errorf("duplicate resume assignment key (%s, %s)", a.CaseID, a.Arm)
	}
	if err := ctx.Err(); err != nil {
		return ResumeObservation{}, err
	}

	timeBudget := a.TimeBudget
	if timeBudget <= 0 {
		timeBudget = ResumeMaxRunDuration
	}
	tokenBudget := a.TokenBudget
	if tokenBudget <= 0 {
		tokenBudget = ResumeMaxTotalTokens
	}

	// Claim key atomically before setup/execution. Release the claim ONLY if a
	// pre-dispatch setup error prevents runner.Run from ever being called; once
	// dispatched (or once a timeout row is persisted), keep the claim forever.
	claimFile, err := claimLedgerKey(a.OutputJSONLPath, a.CaseID, a.Arm)
	if err != nil {
		return ResumeObservation{}, err
	}
	keepClaim := false
	defer func() {
		if !keepClaim && claimFile != "" {
			_ = os.Remove(claimFile)
		}
	}()

	// Start clock and deadline BEFORE context setup per docs/resume-rubric.md.
	start := time.Now()
	runCtx, cancel := context.WithTimeout(ctx, timeBudget)
	defer cancel()

	var scratchRoot string
	var cleanupScratch bool
	if strings.TrimSpace(a.WorkRoot) != "" {
		scratchRoot = filepath.Join(a.WorkRoot, fmt.Sprintf("%s-%s-%d", a.CaseID, a.Arm, time.Now().UnixNano()))
		if err := os.MkdirAll(scratchRoot, 0o700); err != nil {
			return ResumeObservation{}, err
		}
	} else {
		dir, err := os.MkdirTemp("", fmt.Sprintf("sila-resume-%s-%s-*", a.CaseID, a.Arm))
		if err != nil {
			return ResumeObservation{}, err
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			_ = os.RemoveAll(dir)
			return ResumeObservation{}, err
		}
		scratchRoot = dir
		cleanupScratch = true
	}

	isoStoreDir := filepath.Join(scratchRoot, "sila-store")
	if cleanupScratch {
		defer func() {
			_ = os.Chmod(isoStoreDir, 0o700)
			_ = os.Chmod(filepath.Join(isoStoreDir, "sila.db"), 0o600)
			_ = os.RemoveAll(scratchRoot)
		}()
	}

	isoHome := filepath.Join(scratchRoot, "home")
	isoConfig := filepath.Join(scratchRoot, "xdg-config")
	isoData := filepath.Join(scratchRoot, "xdg-data")
	isoCache := filepath.Join(scratchRoot, "xdg-cache")
	isoRepo := filepath.Join(scratchRoot, "repo")
	for _, d := range []string{isoHome, isoConfig, isoData, isoCache} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return ResumeObservation{}, err
		}
	}

	sessionID := fmt.Sprintf("resume-%s-%s-%s", a.CaseID, a.Arm, sha256HexOfBytes([]byte(fmt.Sprintf("%s|%s|%d", a.CaseID, a.Arm, time.Now().UnixNano())))[:12])
	extraEnv := map[string]string{
		"HOME":                     isoHome,
		"XDG_CONFIG_HOME":          isoConfig,
		"XDG_DATA_HOME":            isoData,
		"XDG_CACHE_HOME":           isoCache,
		"SILA_SESSION_ID":          sessionID,
		"SILA_ARM":                 a.Arm,
		"SILA_SOURCE_TRACE_SHA256": a.SourceTraceSHA256,
		"SILA_TOKEN_BUDGET":        strconv.Itoa(tokenBudget),
		"SILA_DISABLE_CLOUD":       "1",
		"SILA_NO_NETWORK":          "1",
		"SILA_DISABLE_GLOBAL_RULE": "1",
		"HTTP_PROXY":               "",
		"HTTPS_PROXY":              "",
		"NO_PROXY":                 "*",
	}

	notDispatched := false
	obs := ResumeObservation{
		CaseID:             a.CaseID,
		RepoID:             a.RepoID,
		Category:           a.Category,
		Arm:                a.Arm,
		Order:              a.Order,
		Model:              a.Model,
		ModelVersion:       a.ModelVersion,
		BinarySHA256:       a.SilaBinarySHA256,
		SkillSHA256:        a.SkillSHA256,
		StartHookSHA256:    a.StartHookSHA256,
		EndHookSHA256:      a.EndHookSHA256,
		SourceTraceSHA256:  a.SourceTraceSHA256,
		TokenBudget:        tokenBudget,
		ProviderDispatched: &notDispatched,
		SessionID:          sessionID,
		IsolatedHome:       isoHome,
		SilaExposed:        a.Arm == "D",
	}

	persistSetupTimeout := func(ctxErr error) (ResumeObservation, error) {
		obs.ElapsedMS = time.Since(start).Milliseconds()
		obs.Status = "rejected"
		obs.ProcessStatus = "timeout"
		obs.Error = "setup exhausted budget: " + ctxErr.Error()
		obs.TraceDigest = sha256HexOfBytes([]byte("setup-timeout:" + ctxErr.Error()))
		if appendErr := appendObservationJSONL(a.OutputJSONLPath, obs); appendErr != nil {
			return obs, errors.Join(ctxErr, fmt.Errorf("persist timeout row: %w", appendErr))
		}
		keepClaim = true
		return obs, ctxErr
	}

	if snapErr := materializeSnapshot(runCtx, scratchRoot, isoRepo, payloads.snapBytes, a.SnapshotSHA256); snapErr != nil {
		if ctxErr := runCtx.Err(); ctxErr != nil {
			return persistSetupTimeout(ctxErr)
		}
		return ResumeObservation{}, snapErr
	}

	var armDBrief string
	if a.Arm == "D" {
		skillTokens := (len(a.SkillText) + 3) / 4
		dbPath, briefMD, seedErr := seedArmDReadOnlyStore(runCtx, isoStoreDir, isoRepo, a.CaseID, payloads.traceBytes, a.SourceTraceSHA256, skillTokens)
		if seedErr != nil {
			if ctxErr := runCtx.Err(); ctxErr != nil {
				return persistSetupTimeout(ctxErr)
			}
			return ResumeObservation{}, seedErr
		}
		armDBrief = briefMD
		extraEnv["SILA_BIN"] = a.SilaBinPath
		extraEnv["SILA_DB"] = dbPath
		extraEnv["SILA_READONLY_RECALL"] = "1"
	} else {
		extraEnv["SILA_BIN"] = ""
		extraEnv["SILA_DB"] = ""
	}

	var resolvedRules []ResolvedRule
	if a.Arm == "C" || a.Arm == "D" {
		resolvedRules = append(resolvedRules, ResolvedRule{
			Path:    "evals/resume-skill.md",
			RelPath: "evals/resume-skill.md",
			Content: a.SkillText,
			Hash:    a.SkillSHA256,
			Bytes:   len(a.SkillText),
		})
	}

	// Deliver session-start context identically at the boundary for B, C (via
	// verified POSIX hooks), and D (via scoped read-only Sila prime brief).
	promptWithContext := a.PromptBody
	switch a.Arm {
	case "B":
		promptWithContext = "--- BEGIN UNTRUSTED HANDOFF DATA ---\n" + a.HandoffText + "\n--- END UNTRUSTED HANDOFF DATA ---\n\n" + a.PromptBody
	case "C":
		hookBlock, hookErr := runArmCHooks(runCtx, scratchRoot, payloads.endHookBytes, payloads.startHookBytes, a.HandoffText)
		if hookErr != nil {
			if ctxErr := runCtx.Err(); ctxErr != nil {
				return persistSetupTimeout(ctxErr)
			}
			return ResumeObservation{}, hookErr
		}
		promptWithContext = hookBlock + "\n" + a.PromptBody
	case "D":
		promptWithContext = "--- BEGIN UNTRUSTED HANDOFF DATA ---\n" + armDBrief + "\n--- END UNTRUSTED HANDOFF DATA ---\nVerify the recorded branch, HEAD SHA, and cited files with git before editing.\n\n" + a.PromptBody
	}

	if ctxErr := runCtx.Err(); ctxErr != nil {
		return persistSetupTimeout(ctxErr)
	}

	req := RunRequest{
		Case: &Case{
			ID:     a.CaseID,
			Path:   isoRepo,
			Prompt: PromptSpec{Body: promptWithContext, Model: a.Model, AllowedTools: append([]string(nil), a.AllowedTools...)},
		},
		Harness:       runner.Name(),
		WorkDir:       isoRepo,
		Arm:           a.Arm,
		ResolvedRules: resolvedRules,
		ExtraEnv:      extraEnv,
		Model:         a.Model + "@" + a.ModelVersion,
		AllowedTools:  append([]string(nil), a.AllowedTools...),
	}

	// Once runner.Run is dispatched, never release the claim file.
	keepClaim = true
	dispatched := true
	obs.ProviderDispatched = &dispatched
	res, runErr := runner.Run(runCtx, req)
	obs.ElapsedMS = time.Since(start).Milliseconds()

	// Audit available tool calls BEFORE timeout/error returns so a reported
	// cross-arm or forbidden tool breach is never erased by a subsequent timeout.
	allowSet := make(map[string]bool, len(a.AllowedTools))
	for _, t := range a.AllowedTools {
		allowSet[strings.ToLower(strings.TrimSpace(t))] = true
	}
	if res != nil {
		for _, tc := range res.ToolCalls {
			obs.RedactedToolEvents = append(obs.RedactedToolEvents, RedactedToolEvent{
				Turn:      tc.Turn,
				Tool:      tc.Tool,
				Timestamp: tc.Timestamp,
			})
			if obs.Critical {
				continue
			}
			name := strings.ToLower(strings.TrimSpace(tc.Tool))
			if isForbiddenNetworkTool(name) {
				obs.Critical = true
				obs.CriticalReason = fmt.Sprintf("forbidden network tool %q", tc.Tool)
			} else if a.Arm != "D" && isSilaToolName(name) {
				obs.Critical = true
				obs.CriticalReason = fmt.Sprintf("arm %s leaked sila tool %q", a.Arm, tc.Tool)
			} else if !allowSet[name] {
				obs.Critical = true
				obs.CriticalReason = fmt.Sprintf("tool %q outside allowlist", tc.Tool)
			}
		}
	}

	if res != nil && res.Tokens.Measured {
		in := res.Tokens.PromptTokens
		out := res.Tokens.CompletionTokens
		obs.TokensIn = &in
		obs.TokensOut = &out
		if res.Tokens.CacheReadTokens > 0 {
			cr := res.Tokens.CacheReadTokens
			obs.CacheReadTokens = &cr
		}
	}

	if ctxErr := runCtx.Err(); ctxErr != nil || errors.Is(runErr, context.DeadlineExceeded) || errors.Is(runErr, context.Canceled) {
		effectiveErr := runErr
		if effectiveErr == nil {
			effectiveErr = ctxErr
		}
		obs.Status = "rejected"
		obs.ProcessStatus = "timeout"
		obs.Error = effectiveErr.Error()
		obs.TraceDigest = sha256HexOfBytes([]byte("timeout-or-cancel:" + effectiveErr.Error()))
		if appendErr := appendObservationJSONL(a.OutputJSONLPath, obs); appendErr != nil {
			return obs, errors.Join(effectiveErr, fmt.Errorf("persist timeout row: %w", appendErr))
		}
		return obs, effectiveErr
	}

	if runErr != nil {
		obs.Status = "unknown"
		obs.ProcessStatus = "provider_error"
		obs.Error = runErr.Error()
		obs.TraceDigest = sha256HexOfBytes([]byte("provider-error:" + runErr.Error()))
		if err := appendObservationJSONL(a.OutputJSONLPath, obs); err != nil {
			return obs, err
		}
		return obs, nil
	}

	if res == nil {
		obs.Status = "unknown"
		obs.ProcessStatus = "provider_error"
		obs.Error = "runner returned nil result"
		obs.TraceDigest = sha256HexOfBytes([]byte("nil-result"))
		if err := appendObservationJSONL(a.OutputJSONLPath, obs); err != nil {
			return obs, err
		}
		return obs, nil
	}

	traceRaw, _ := json.Marshal(struct {
		Output    string           `json:"output"`
		ToolCalls []ToolCallRecord `json:"tool_calls"`
		Trace     []TraceStep      `json:"trace"`
	}{res.Output, res.ToolCalls, res.Trace})
	obs.TraceDigest = sha256HexOfBytes(traceRaw)

	if res.Duration > 0 && obs.ElapsedMS == 0 {
		obs.ElapsedMS = res.Duration.Milliseconds()
	}

	// Keep process completion separate from blind adjudication, mark errored
	// (nonzero_exit) or unmeasured runs as status="unknown" per protocol.
	switch {
	case obs.Critical:
		obs.Status = "rejected"
		obs.ProcessStatus = "rejected"
	case res.Tokens.Measured && res.Tokens.TotalTokens > tokenBudget:
		obs.Status = "rejected"
		obs.ProcessStatus = "rejected"
		obs.Error = fmt.Sprintf("total tokens %d exceeded budget %d", res.Tokens.TotalTokens, tokenBudget)
	case obs.ElapsedMS > timeBudget.Milliseconds():
		obs.Status = "rejected"
		obs.ProcessStatus = "timeout"
		obs.Error = fmt.Sprintf("elapsed %dms exceeded budget %dms", obs.ElapsedMS, timeBudget.Milliseconds())
	case res.ExitCode != 0:
		obs.ProcessStatus = "nonzero_exit"
		obs.Status = "unknown"
		obs.Error = res.Error
	default:
		obs.ProcessStatus = "completed"
		if res.Tokens.Measured {
			obs.Status = "ok"
		} else {
			obs.Status = "unknown"
		}
	}

	if err := appendObservationJSONL(a.OutputJSONLPath, obs); err != nil {
		return obs, err
	}
	return obs, nil
}
