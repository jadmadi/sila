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
	"path/filepath"
	"sort"
	"strings"
	"time"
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

	// ResumeMaxTotalTokens is the hard ceiling on total tokens per assignment
	// including context setup and recall.
	ResumeMaxTotalTokens = 32000
)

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

// ResumeObservation is one persisted row in the private mode 0600 JSONL ledger,
// keyed uniquely by (case_id, arm).
type ResumeObservation struct {
	CaseID            string `json:"case_id"`
	RepoID            string `json:"repo_id"`
	Category          string `json:"category"`
	Arm               string `json:"arm"`
	Order             string `json:"order"`
	Model             string `json:"model"`
	ModelVersion      string `json:"model_version"`
	BinarySHA256      string `json:"binary_sha256,omitempty"`
	SkillSHA256       string `json:"skill_sha256,omitempty"`
	StartHookSHA256   string `json:"start_hook_sha256,omitempty"`
	EndHookSHA256     string `json:"end_hook_sha256,omitempty"`
	SourceTraceSHA256 string `json:"source_trace_sha256"`
	ElapsedMS         int64  `json:"elapsed_ms"`
	FirstCorrectMS    *int64 `json:"first_correct_ms"`
	Accepted          bool   `json:"accepted"`
	Repeats           int    `json:"repeats"`
	Assumptions       int    `json:"assumptions"`
	Interventions     int    `json:"interventions"`
	TokensIn          *int   `json:"tokens_in"`
	TokensOut         *int   `json:"tokens_out"`
	Critical          bool   `json:"critical"`
	CriticalReason    string `json:"critical_reason,omitempty"`
	Status            string `json:"status"` // ok | unknown | rejected
	TraceDigest       string `json:"trace_digest"`
	SessionID         string `json:"session_id"`
	IsolatedHome      string `json:"isolated_home,omitempty"`
	SilaExposed       bool   `json:"sila_exposed"`
	Error             string `json:"error,omitempty"`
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
	var backtrack func(idx int)
	backtrack = func(idx int) {
		if idx == len(arms) {
			out = append(out, string(arms))
			return
		}
		for i := idx; i < len(arms); i++ {
			arms[idx], arms[i] = arms[i], arms[idx]
			backtrack(idx + 1)
			arms[idx], arms[i] = arms[i], arms[idx]
		}
	}
	backtrack(0)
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

func verifyDigestOrPath(label, want string, inline []byte, path string) error {
	if !isValidSHA256Hex(want) {
		return fmt.Errorf("%s: invalid sha256 digest %q", label, want)
	}
	var data []byte
	switch {
	case len(inline) > 0:
		data = inline
	case strings.TrimSpace(path) != "":
		raw, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("%s: read %s: %w", label, path, err)
		}
		data = raw
	default:
		return fmt.Errorf("%s: missing content or path to verify digest", label)
	}
	if got := sha256HexOfBytes(data); got != want {
		return fmt.Errorf("%s: sha256 mismatch (got %s, want %s)", label, got, want)
	}
	return nil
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

func validateResumeAssignment(a ResumeAssignment) error {
	if strings.TrimSpace(a.CaseID) == "" {
		return errors.New("resume assignment: missing case_id")
	}
	if a.Arm != "A" && a.Arm != "B" && a.Arm != "C" && a.Arm != "D" {
		return fmt.Errorf("resume assignment: invalid arm %q", a.Arm)
	}
	if !isValidArmOrder(a.Order) {
		return fmt.Errorf("resume assignment: invalid order %q", a.Order)
	}
	if strings.TrimSpace(a.Model) == "" || strings.TrimSpace(a.ModelVersion) == "" {
		return errors.New("resume assignment: model and model_version are required")
	}
	if err := verifyDigestOrPath("snapshot", a.SnapshotSHA256, a.SnapshotContent, a.SnapshotPath); err != nil {
		return err
	}
	if err := verifyDigestOrPath("prompt", a.PromptSHA256, []byte(a.PromptBody), ""); err != nil {
		return err
	}
	if err := verifyDigestOrPath("grader", a.GraderSHA256, a.GraderContent, a.GraderPath); err != nil {
		return err
	}
	if err := verifyDigestOrPath("source_trace", a.SourceTraceSHA256, a.SourceTraceContent, a.SourceTracePath); err != nil {
		return err
	}
	if a.InitialContextTokens < 0 || a.InitialContextTokens > ResumeMaxInitialContextTokens {
		return fmt.Errorf("resume assignment: initial_context_tokens=%d exceeds ceiling %d", a.InitialContextTokens, ResumeMaxInitialContextTokens)
	}
	if a.Arm == "B" || a.Arm == "C" || a.Arm == "D" {
		approx := (len(a.HandoffText) + len(a.SkillText) + 3) / 4
		if approx > ResumeMaxInitialContextTokens {
			return fmt.Errorf("resume assignment: initial context approx tokens=%d exceeds ceiling %d", approx, ResumeMaxInitialContextTokens)
		}
	}
	if a.Arm == "C" || a.Arm == "D" {
		if err := verifyDigestOrPath("skill", a.SkillSHA256, []byte(a.SkillText), ""); err != nil {
			return err
		}
		if err := verifyDigestOrPath("start_hook", a.StartHookSHA256, nil, a.StartHookPath); err != nil {
			return err
		}
		if err := verifyDigestOrPath("end_hook", a.EndHookSHA256, nil, a.EndHookPath); err != nil {
			return err
		}
	}
	if a.Arm == "D" {
		if err := verifyDigestOrPath("sila_binary", a.SilaBinarySHA256, nil, a.SilaBinPath); err != nil {
			return err
		}
	} else {
		if strings.TrimSpace(a.SilaBinPath) != "" || strings.TrimSpace(a.SilaBinarySHA256) != "" {
			return fmt.Errorf("resume assignment: arm %s must not expose sila binary", a.Arm)
		}
		for _, tool := range a.AllowedTools {
			if isSilaToolName(tool) {
				return fmt.Errorf("resume assignment: arm %s allowlist contains forbidden sila tool %q", a.Arm, tool)
			}
		}
	}
	for _, tool := range a.AllowedTools {
		if isForbiddenNetworkTool(tool) {
			return fmt.Errorf("resume assignment: allowlist contains forbidden network tool %q", tool)
		}
	}
	if a.TimeBudget > ResumeMaxRunDuration {
		return fmt.Errorf("resume assignment: time budget %v exceeds %v", a.TimeBudget, ResumeMaxRunDuration)
	}
	if a.TokenBudget > ResumeMaxTotalTokens {
		return fmt.Errorf("resume assignment: token budget %d exceeds %d", a.TokenBudget, ResumeMaxTotalTokens)
	}
	return nil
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

// RunResume executes a single frozen study assignment inside a fresh isolated
// scratch environment (HOME, XDG, repo, optional read-only Sila store for D only,
// unique session ID) and persists the observation to a mode 0600 JSONL ledger.
func RunResume(ctx context.Context, runner HarnessRunner, a ResumeAssignment) (ResumeObservation, error) {
	if runner == nil {
		return ResumeObservation{}, errors.New("resume runner is nil")
	}
	if err := validateResumeAssignment(a); err != nil {
		return ResumeObservation{}, err
	}
	existing, err := loadExistingJSONLKeys(a.OutputJSONLPath)
	if err != nil {
		return ResumeObservation{}, err
	}
	key := a.CaseID + "\x00" + a.Arm
	if existing[key] {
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
	if cleanupScratch {
		defer os.RemoveAll(scratchRoot)
	}

	isoHome := filepath.Join(scratchRoot, "home")
	isoConfig := filepath.Join(scratchRoot, "xdg-config")
	isoData := filepath.Join(scratchRoot, "xdg-data")
	isoCache := filepath.Join(scratchRoot, "xdg-cache")
	isoRepo := filepath.Join(scratchRoot, "repo")
	for _, d := range []string{isoHome, isoConfig, isoData, isoCache, isoRepo} {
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
		"SILA_DISABLE_CLOUD":       "1",
		"SILA_NO_NETWORK":          "1",
		"SILA_DISABLE_GLOBAL_RULE": "1",
		"HTTP_PROXY":               "",
		"HTTPS_PROXY":              "",
		"NO_PROXY":                 "*",
	}

	silaExposed := false
	if a.Arm == "D" {
		silaExposed = true
		isoStoreDir := filepath.Join(scratchRoot, "sila-store")
		if err := os.MkdirAll(isoStoreDir, 0o700); err != nil {
			return ResumeObservation{}, err
		}
		extraEnv["SILA_BIN"] = a.SilaBinPath
		extraEnv["SILA_DB_PATH"] = filepath.Join(isoStoreDir, "sila.db")
		extraEnv["SILA_READONLY_RECALL"] = "1"
	} else {
		extraEnv["SILA_BIN"] = ""
		extraEnv["SILA_DB_PATH"] = ""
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
	if a.Arm == "B" || a.Arm == "C" {
		if a.HandoffText != "" {
			resolvedRules = append(resolvedRules, ResolvedRule{
				Path:    "handoff.md",
				RelPath: "handoff.md",
				Content: a.HandoffText,
				Hash:    sha256HexOfBytes([]byte(a.HandoffText)),
				Bytes:   len(a.HandoffText),
			})
		}
	}

	runCtx, cancel := context.WithTimeout(ctx, timeBudget)
	defer cancel()

	start := time.Now()
	req := RunRequest{
		Case: &Case{
			ID:     a.CaseID,
			Path:   isoRepo,
			Prompt: PromptSpec{Body: a.PromptBody, Model: a.Model, AllowedTools: append([]string(nil), a.AllowedTools...)},
		},
		Harness:       runner.Name(),
		WorkDir:       isoRepo,
		Arm:           a.Arm,
		ResolvedRules: resolvedRules,
		ExtraEnv:      extraEnv,
		Model:         a.Model + "@" + a.ModelVersion,
		AllowedTools:  append([]string(nil), a.AllowedTools...),
	}
	res, runErr := runner.Run(runCtx, req)
	elapsedMS := time.Since(start).Milliseconds()

	obs := ResumeObservation{
		CaseID:            a.CaseID,
		RepoID:            a.RepoID,
		Category:          a.Category,
		Arm:               a.Arm,
		Order:             a.Order,
		Model:             a.Model,
		ModelVersion:      a.ModelVersion,
		BinarySHA256:      a.SilaBinarySHA256,
		SkillSHA256:       a.SkillSHA256,
		StartHookSHA256:   a.StartHookSHA256,
		EndHookSHA256:     a.EndHookSHA256,
		SourceTraceSHA256: a.SourceTraceSHA256,
		ElapsedMS:         elapsedMS,
		SessionID:         sessionID,
		IsolatedHome:      isoHome,
		SilaExposed:       silaExposed,
	}

	if runErr != nil {
		if errors.Is(runErr, context.DeadlineExceeded) || errors.Is(runErr, context.Canceled) || runCtx.Err() != nil {
			obs.Status = "rejected"
			obs.Error = runErr.Error()
			obs.TraceDigest = sha256HexOfBytes([]byte("timeout-or-cancel:" + runErr.Error()))
			_ = appendObservationJSONL(a.OutputJSONLPath, obs)
			return obs, runErr
		}
		// Non-timeout provider failures are preserved as unknown (never silently retried).
		obs.Status = "unknown"
		obs.Error = runErr.Error()
		obs.TraceDigest = sha256HexOfBytes([]byte("provider-error:" + runErr.Error()))
		if err := appendObservationJSONL(a.OutputJSONLPath, obs); err != nil {
			return obs, err
		}
		return obs, nil
	}

	if res == nil {
		obs.Status = "unknown"
		obs.Error = "runner returned nil result"
		obs.TraceDigest = sha256HexOfBytes([]byte("nil-result"))
		if err := appendObservationJSONL(a.OutputJSONLPath, obs); err != nil {
			return obs, err
		}
		return obs, nil
	}

	traceBytes, _ := json.Marshal(struct {
		Output    string           `json:"output"`
		ToolCalls []ToolCallRecord `json:"tool_calls"`
		Trace     []TraceStep      `json:"trace"`
	}{res.Output, res.ToolCalls, res.Trace})
	obs.TraceDigest = sha256HexOfBytes(traceBytes)

	if res.Duration > 0 && obs.ElapsedMS == 0 {
		obs.ElapsedMS = res.Duration.Milliseconds()
	}
	if res.Tokens.Measured {
		in := res.Tokens.PromptTokens
		out := res.Tokens.CompletionTokens
		obs.TokensIn = &in
		obs.TokensOut = &out
	}

	// Validate observed tool calls against allowlist & arm isolation boundaries.
	allowSet := make(map[string]bool, len(a.AllowedTools))
	for _, t := range a.AllowedTools {
		allowSet[strings.ToLower(strings.TrimSpace(t))] = true
	}
	for _, tc := range res.ToolCalls {
		name := strings.ToLower(strings.TrimSpace(tc.Tool))
		if isForbiddenNetworkTool(name) {
			obs.Critical = true
			obs.CriticalReason = fmt.Sprintf("forbidden network tool %q", tc.Tool)
			break
		}
		if a.Arm != "D" && isSilaToolName(name) {
			obs.Critical = true
			obs.CriticalReason = fmt.Sprintf("arm %s leaked sila tool %q", a.Arm, tc.Tool)
			break
		}
		if len(allowSet) > 0 && !allowSet[name] {
			obs.Critical = true
			obs.CriticalReason = fmt.Sprintf("tool %q outside allowlist", tc.Tool)
			break
		}
	}

	switch {
	case obs.Critical:
		obs.Status = "rejected"
		obs.Accepted = false
	case res.Tokens.Measured && res.Tokens.TotalTokens > tokenBudget:
		obs.Status = "rejected"
		obs.Accepted = false
		obs.Error = fmt.Sprintf("total tokens %d exceeded budget %d", res.Tokens.TotalTokens, tokenBudget)
	case obs.ElapsedMS > timeBudget.Milliseconds():
		obs.Status = "rejected"
		obs.Accepted = false
		obs.Error = fmt.Sprintf("elapsed %dms exceeded budget %dms", obs.ElapsedMS, timeBudget.Milliseconds())
	case res.ExitCode != 0:
		obs.Status = "ok"
		obs.Accepted = false
		obs.Error = res.Error
	default:
		obs.Status = "ok"
		obs.Accepted = true
		firstMS := obs.ElapsedMS
		obs.FirstCorrectMS = &firstMS
	}

	if err := appendObservationJSONL(a.OutputJSONLPath, obs); err != nil {
		return obs, err
	}
	return obs, nil
}
