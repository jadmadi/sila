package eval

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultGrokBuildModel is the refrozen 576 study coding model identifier
	// verified against docs.grok.com/developers/models.
	DefaultGrokBuildModel = "grok-4.7"

	// GrokBuildHarness is the canonical harness identifier for Grok Build CLI.
	GrokBuildHarness = "grok-build"
)

var (
	// AllowedResumeHarnesses lists the owner-approved non-Claude harnesses for 576.
	AllowedResumeHarnesses = []string{
		"grok-build",
		"antigravity",
		"opencode",
		"command-code",
	}

	uuidSessionRE = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

// isForbiddenClaudeRef reports whether s names Claude or Anthropic, which are
// excluded from the 576 study path (targets, models, providers, and fallbacks).
func isForbiddenClaudeRef(s string) bool {
	low := strings.ToLower(strings.TrimSpace(s))
	return strings.Contains(low, "claude") || strings.Contains(low, "anthropic")
}

// ValidateResumeHarnessAllowed enforces the owner-approved non-Claude harness
// scope and rejects any Claude or Anthropic target, provider, or model.
func ValidateResumeHarnessAllowed(harness, model string) error {
	h := strings.ToLower(strings.TrimSpace(harness))
	if h == "" {
		return errors.New("resume harness is required")
	}
	if isForbiddenClaudeRef(h) {
		return fmt.Errorf("forbidden harness/provider %q: Claude/Anthropic is excluded from the 576 study", harness)
	}
	if isForbiddenClaudeRef(model) {
		return fmt.Errorf("forbidden model %q: Claude/Anthropic is excluded from the 576 study", model)
	}
	for _, allowed := range AllowedResumeHarnesses {
		if h == allowed {
			return nil
		}
	}
	return fmt.Errorf("unsupported resume harness %q (allowed: %s)", harness, strings.Join(AllowedResumeHarnesses, ", "))
}

// GrokBuildRunner executes isolated, token-capped non-interactive prompts via
// the Grok Build CLI (`grok --no-auto-update -p ... --output-format streaming-json`).
// Flag names and event shapes match live grok 2.0.25 probes recorded on #73.
type GrokBuildRunner struct {
	BinPath      string
	Harness      string
	DefaultModel string
	CmdFactory   func(ctx context.Context, name string, args ...string) *exec.Cmd
}

func (g *GrokBuildRunner) Name() string {
	if h := strings.ToLower(strings.TrimSpace(g.Harness)); h != "" {
		return h
	}
	return GrokBuildHarness
}

func (g *GrokBuildRunner) getBin() string {
	if strings.TrimSpace(g.BinPath) != "" {
		return strings.TrimSpace(g.BinPath)
	}
	if p, err := exec.LookPath("grok"); err == nil {
		return p
	}
	return "grok"
}

func (g *GrokBuildRunner) IsAvailable() bool {
	_, err := exec.LookPath(g.getBin())
	return err == nil
}

// EnforcesIsolation reports true because Run strips inherited HOME, XDG_*,
// SILA_*, and ANTHROPIC_*/CLAUDE_* variables and requires isolated ExtraEnv.
func (g *GrokBuildRunner) EnforcesIsolation() bool { return true }

// EnforcesTokenBudget reports true because Run requires measured token usage
// from Grok JSON output and fails closed when usage is absent or exceeds the
// per-run budget (post-execution enforcement; mid-stream abort awaits live
// streaming CLI verification in #74).
func (g *GrokBuildRunner) EnforcesTokenBudget() bool { return true }

// NewResumeHarnessRunner constructs a verified ResumeCapableRunner for the
// selected owner-approved non-Claude harness. Claude/Anthropic is always rejected.
func NewResumeHarnessRunner(provider, binPath string) (ResumeCapableRunner, error) {
	if err := ValidateResumeHarnessAllowed(provider, ""); err != nil {
		return nil, err
	}
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case GrokBuildHarness:
		r := &GrokBuildRunner{
			BinPath:      strings.TrimSpace(binPath),
			Harness:      GrokBuildHarness,
			DefaultModel: DefaultGrokBuildModel,
		}
		resolved, err := exec.LookPath(r.getBin())
		if err != nil {
			return nil, fmt.Errorf("grok-build executable %q is not available: %w", r.getBin(), err)
		}
		abs, err := filepath.Abs(resolved)
		if err != nil {
			return nil, fmt.Errorf("resolve grok-build executable %q: %w", resolved, err)
		}
		r.BinPath = abs
		return r, nil
	case "antigravity", "opencode", "command-code":
		return nil, fmt.Errorf("owner-approved harness %q does not yet have a verified headless JSON token-usage adapter; use %q for 576 live runs", provider, GrokBuildHarness)
	default:
		return nil, fmt.Errorf("unsupported resume harness %q", provider)
	}
}

func buildIsolatedResumeEnv(base []string, extra map[string]string) ([]string, error) {
	for _, key := range []string{"HOME", "SILA_TOKEN_BUDGET", "SILA_DISABLE_CLOUD", "SILA_NO_NETWORK"} {
		if strings.TrimSpace(extra[key]) == "" {
			return nil, fmt.Errorf("isolation env missing required key %q", key)
		}
	}
	if _, injected := extra["XAI_API_KEY"]; injected {
		return nil, errors.New("XAI_API_KEY must not be supplied via ExtraEnv; inherit from process environment only")
	}
	env := make([]string, 0, len(base)+len(extra))
	for _, kv := range base {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if _, overridden := extra[k]; overridden {
			continue
		}
		switch {
		case k == "HOME",
			strings.HasPrefix(k, "XDG_"),
			strings.HasPrefix(k, "SILA_"),
			strings.HasPrefix(k, "ANTHROPIC_"),
			strings.HasPrefix(k, "CLAUDE_"):
			continue
		default:
			env = append(env, kv)
		}
	}
	keys := make([]string, 0, len(extra))
	for k := range extra {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		env = append(env, k+"="+extra[k])
	}
	return env, nil
}

func parseResumeTokenBudget(extra map[string]string) (int, error) {
	raw := strings.TrimSpace(extra["SILA_TOKEN_BUDGET"])
	if raw == "" {
		return 0, errors.New("SILA_TOKEN_BUDGET is required")
	}
	budget, err := strconv.Atoi(raw)
	if err != nil || budget <= 0 {
		return 0, fmt.Errorf("invalid SILA_TOKEN_BUDGET %q", raw)
	}
	if budget > ResumeMaxTotalTokens {
		budget = ResumeMaxTotalTokens
	}
	return budget, nil
}

func (g *GrokBuildRunner) buildArgs(req RunRequest, model string) []string {
	body := ""
	if req.Case != nil {
		body = req.Case.Prompt.Body
	}
	prompt, _ := buildPromptWithResolvedRules(body, req.ResolvedRules)
	args := []string{
		"--no-auto-update",
		"-p", prompt,
		"-m", model,
		"--output-format", "streaming-json",
		"--always-approve",
	}
	if strings.TrimSpace(req.WorkDir) != "" {
		args = append(args, "--cwd", req.WorkDir)
	}
	if sid := strings.TrimSpace(req.ExtraEnv["SILA_SESSION_ID"]); uuidSessionRE.MatchString(sid) {
		args = append(args, "--session-id", sid)
	}
	return args
}

// stageGrokAuthIfNeeded copies only the parent user's ~/.grok/auth.json into
// isoHome/.grok/auth.json (mode 0600 inside a 0700 dir) when XAI_API_KEY is
// unset, allowing interactive `grok login` sessions to run inside an isolated
// HOME without leaking transcripts, sessions, or Sila stores.
func stageGrokAuthIfNeeded(isoHome string) (func(), error) {
	noop := func() {}
	if strings.TrimSpace(os.Getenv("XAI_API_KEY")) != "" {
		return noop, nil
	}
	parentHome, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(parentHome) == "" {
		return noop, nil
	}
	isoClean := filepath.Clean(strings.TrimSpace(isoHome))
	if isoClean == "" || isoClean == "." || filepath.Clean(parentHome) == isoClean {
		return noop, nil
	}
	srcDir := filepath.Join(parentHome, ".grok")
	dirInfo, err := os.Lstat(srcDir)
	if err != nil {
		if os.IsNotExist(err) {
			return noop, nil
		}
		return noop, fmt.Errorf("stat parent .grok dir: %w", err)
	}
	if dirInfo.Mode()&os.ModeSymlink != 0 || !dirInfo.IsDir() {
		return noop, errors.New("parent .grok must be a real directory, not a symlink")
	}
	if err := verifyFileOwner(dirInfo, srcDir); err != nil {
		return noop, err
	}
	src := filepath.Join(srcDir, "auth.json")
	fileInfo, err := os.Lstat(src)
	if err != nil {
		if os.IsNotExist(err) {
			return noop, nil
		}
		return noop, fmt.Errorf("stat parent .grok/auth.json: %w", err)
	}
	if fileInfo.Mode()&os.ModeSymlink != 0 || !fileInfo.Mode().IsRegular() {
		return noop, errors.New("parent .grok/auth.json must be a regular file, not a symlink")
	}
	if err := verifyFileOwner(fileInfo, src); err != nil {
		return noop, err
	}
	raw, err := os.ReadFile(src)
	if err != nil {
		return noop, fmt.Errorf("read parent .grok/auth.json: %w", err)
	}
	dstDir := filepath.Join(isoClean, ".grok")
	if err := os.MkdirAll(dstDir, 0o700); err != nil {
		return noop, fmt.Errorf("create isolated .grok dir: %w", err)
	}
	if di, err := os.Lstat(dstDir); err != nil {
		return noop, fmt.Errorf("stat isolated .grok dir: %w", err)
	} else if di.Mode()&os.ModeSymlink != 0 || !di.IsDir() {
		return noop, errors.New("isolated .grok must be a real directory, not a symlink")
	}
	if err := os.Chmod(dstDir, 0o700); err != nil {
		return noop, fmt.Errorf("chmod isolated .grok dir: %w", err)
	}
	dst := filepath.Join(dstDir, "auth.json")
	if fi, err := os.Lstat(dst); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return noop, errors.New("isolated .grok/auth.json must not be a symlink")
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return noop, fmt.Errorf("create isolated .grok/auth.json: %w", err)
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		_ = os.Remove(dst)
		return noop, fmt.Errorf("chmod isolated .grok/auth.json: %w", err)
	}
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		_ = os.Remove(dst)
		return noop, fmt.Errorf("write isolated .grok/auth.json: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(dst)
		return noop, fmt.Errorf("close isolated .grok/auth.json: %w", err)
	}
	return func() { _ = os.Remove(dst) }, nil
}

// Run executes a single isolated Grok Build headless prompt, enforces child
// environment isolation and cumulative token budgets, and returns measured usage.
func (g *GrokBuildRunner) Run(ctx context.Context, req RunRequest) (*RunResult, error) {
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = strings.TrimSpace(g.DefaultModel)
	}
	if model == "" {
		model = DefaultGrokBuildModel
	}
	if err := ValidateResumeHarnessAllowed(g.Name(), model); err != nil {
		return nil, err
	}
	tokenBudget, err := parseResumeTokenBudget(req.ExtraEnv)
	if err != nil {
		return nil, fmt.Errorf("grok-build runner: %w", err)
	}
	childEnv, err := buildIsolatedResumeEnv(os.Environ(), req.ExtraEnv)
	if err != nil {
		return nil, fmt.Errorf("grok-build runner: %w", err)
	}
	cleanupAuth, err := stageGrokAuthIfNeeded(req.ExtraEnv["HOME"])
	if err != nil {
		return nil, fmt.Errorf("grok-build runner auth staging: %w", err)
	}
	defer cleanupAuth()

	caseID := ""
	if req.Case != nil {
		caseID = req.Case.ID
	}
	res := &RunResult{
		CaseID:  caseID,
		Harness: g.Name(),
		Arm:     req.Arm,
	}

	args := g.buildArgs(req, model)
	factory := g.CmdFactory
	if factory == nil {
		factory = exec.CommandContext
	}
	cmd := factory(ctx, g.getBin(), args...)
	configureProcessGroup(cmd)
	cmd.Env = childEnv
	if strings.TrimSpace(req.WorkDir) != "" {
		cmd.Dir = req.WorkDir
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	start := time.Now()
	runErr := cmd.Run()
	res.Duration = time.Since(start)

	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			res.ExitCode = exitErr.ExitCode()
		} else {
			res.ExitCode = 1
		}
		res.Error = strings.TrimSpace(stderr.String())
		if res.Error == "" {
			res.Error = runErr.Error()
		}
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		return res, fmt.Errorf("grok-build invocation failed (exit %d): %s", res.ExitCode, res.Error)
	}

	outputText, tokens, toolCalls, parseErr := parseGrokJSONOutput(stdout.Bytes())
	res.Output = outputText
	res.Tokens = tokens
	res.ToolCalls = toolCalls
	if parseErr != nil {
		res.Error = parseErr.Error()
		return res, fmt.Errorf("grok-build unmeasurable output: %w", parseErr)
	}

	if !tokens.Measured {
		return res, errors.New("grok-build runner: token usage was not measured; failing closed")
	}
	if tokens.TotalTokens > tokenBudget {
		res.Error = fmt.Sprintf("token usage %d exceeds budget %d", tokens.TotalTokens, tokenBudget)
		return res, fmt.Errorf("grok-build runner: %s", res.Error)
	}
	return res, nil
}

type grokUsagePayload struct {
	PromptTokens                  *int     `json:"prompt_tokens"`
	CompletionTokens              *int     `json:"completion_tokens"`
	InputTokens                   *int     `json:"input_tokens"`
	InputTokensCamel              *int     `json:"inputTokens"`
	OutputTokens                  *int     `json:"output_tokens"`
	OutputTokensCamel             *int     `json:"outputTokens"`
	CacheReadInputTokens          *int     `json:"cache_read_input_tokens"`
	CacheReadInputTokensCamel     *int     `json:"cacheReadInputTokens"`
	CacheCreationInputTokens      *int     `json:"cache_creation_input_tokens"`
	CacheCreationInputTokensCamel *int     `json:"cacheCreationInputTokens"`
	TotalTokens                   *int     `json:"total_tokens"`
	CostUSD                       *float64 `json:"cost_usd"`
	CostUSDTicks                  *int64   `json:"costUsdTicks"`
}

type grokToolCallPayload struct {
	Tool      string `json:"tool"`
	ToolName  string `json:"toolName"`
	Name      string `json:"name"`
	Input     string `json:"input"`
	Turn      int    `json:"turn"`
	Timestamp string `json:"timestamp"`
}

type grokJSONEnvelope struct {
	Type         string                      `json:"type"`
	Result       string                      `json:"result"`
	Output       string                      `json:"output"`
	Text         string                      `json:"text"`
	Usage        *grokUsagePayload           `json:"usage"`
	ModelUsage   map[string]grokUsagePayload `json:"modelUsage"`
	ToolCalls    []grokToolCallPayload       `json:"tool_calls"`
	CostUSDTicks *int64                      `json:"costUsdTicks"`
}

type grokStreamEvent struct {
	Type         string                      `json:"type"`
	Data         string                      `json:"data"`
	Text         string                      `json:"text"`
	Delta        string                      `json:"delta"`
	Result       string                      `json:"result"`
	Output       string                      `json:"output"`
	ToolName     string                      `json:"toolName"`
	Tool         string                      `json:"tool"`
	Name         string                      `json:"name"`
	Input        string                      `json:"input"`
	Turn         int                         `json:"turn"`
	Timestamp    string                      `json:"timestamp"`
	Usage        *grokUsagePayload           `json:"usage"`
	ModelUsage   map[string]grokUsagePayload `json:"modelUsage"`
	CostUSDTicks *int64                      `json:"costUsdTicks"`
}

func addNonNegIntChecked(a, b int) (int, bool) {
	if a < 0 || b < 0 || a > math.MaxInt-b {
		return 0, false
	}
	return a + b, true
}

func firstNonNilInt(vals ...*int) (int, bool) {
	for _, v := range vals {
		if v != nil {
			return *v, true
		}
	}
	return 0, false
}

func firstNonEmptyString(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func firstNonEmptyText(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func extractGrokUsage(u grokUsagePayload) (TokenUsage, bool) {
	inTok, haveIn := firstNonNilInt(u.PromptTokens, u.InputTokens, u.InputTokensCamel)
	outTok, haveOut := firstNonNilInt(u.CompletionTokens, u.OutputTokens, u.OutputTokensCamel)
	cacheRead, _ := firstNonNilInt(u.CacheReadInputTokens, u.CacheReadInputTokensCamel)
	cacheCreate, _ := firstNonNilInt(u.CacheCreationInputTokens, u.CacheCreationInputTokensCamel)
	if !haveIn || !haveOut || inTok < 0 || outTok < 0 || cacheRead < 0 || cacheCreate < 0 {
		return TokenUsage{}, false
	}
	promptWithCache, ok := addNonNegIntChecked(inTok, cacheRead)
	if !ok {
		return TokenUsage{}, false
	}
	promptWithCache, ok = addNonNegIntChecked(promptWithCache, cacheCreate)
	if !ok {
		return TokenUsage{}, false
	}
	total, ok := addNonNegIntChecked(promptWithCache, outTok)
	if !ok {
		return TokenUsage{}, false
	}
	if u.TotalTokens != nil {
		if *u.TotalTokens < 0 || *u.TotalTokens != total {
			return TokenUsage{}, false
		}
		total = *u.TotalTokens
	}
	cost := 0.0
	if u.CostUSD != nil && *u.CostUSD >= 0 {
		cost = *u.CostUSD
	} else if u.CostUSDTicks != nil && *u.CostUSDTicks >= 0 {
		cost = float64(*u.CostUSDTicks) / 1e10
	}
	return TokenUsage{
		PromptTokens:        promptWithCache,
		CompletionTokens:    outTok,
		CacheReadTokens:     cacheRead,
		CacheCreationTokens: cacheCreate,
		TotalTokens:         total,
		EstimatedCost:       cost,
		Measured:            true,
	}, true
}

func resolveGrokUsage(usage *grokUsagePayload, modelUsage map[string]grokUsagePayload, costTicks *int64) (TokenUsage, error) {
	if usage != nil {
		tokens, ok := extractGrokUsage(*usage)
		if !ok {
			return TokenUsage{}, errors.New("invalid or incomplete usage token counters in grok-build output")
		}
		if tokens.EstimatedCost == 0 && costTicks != nil && *costTicks >= 0 {
			tokens.EstimatedCost = float64(*costTicks) / 1e10
		}
		return tokens, nil
	}
	if len(modelUsage) > 0 {
		var agg TokenUsage
		for _, mu := range modelUsage {
			part, partOK := extractGrokUsage(mu)
			if !partOK {
				return TokenUsage{}, errors.New("incomplete modelUsage token counters in grok-build output")
			}
			inSum, ok1 := addNonNegIntChecked(agg.PromptTokens, part.PromptTokens)
			outSum, ok2 := addNonNegIntChecked(agg.CompletionTokens, part.CompletionTokens)
			totSum, ok3 := addNonNegIntChecked(agg.TotalTokens, part.TotalTokens)
			crSum, ok4 := addNonNegIntChecked(agg.CacheReadTokens, part.CacheReadTokens)
			ccSum, ok5 := addNonNegIntChecked(agg.CacheCreationTokens, part.CacheCreationTokens)
			if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 {
				return TokenUsage{}, errors.New("overflow aggregating modelUsage token counters in grok-build output")
			}
			agg.PromptTokens = inSum
			agg.CompletionTokens = outSum
			agg.CacheReadTokens = crSum
			agg.CacheCreationTokens = ccSum
			agg.TotalTokens = totSum
			agg.EstimatedCost += part.EstimatedCost
			agg.Measured = true
		}
		if agg.Measured {
			if agg.EstimatedCost == 0 && costTicks != nil && *costTicks >= 0 {
				agg.EstimatedCost = float64(*costTicks) / 1e10
			}
			return agg, nil
		}
	}
	return TokenUsage{}, errors.New("missing measured token usage in grok-build JSON output")
}

func isGrokStreamEventType(t string) bool {
	switch t {
	case "available_commands", "thought", "text", "tool_call", "tool_call_update", "usage", "end":
		return true
	default:
		return false
	}
}

func parseGrokStreamingOutput(raw []byte) (string, TokenUsage, []ToolCallRecord, error) {
	var textBuf strings.Builder
	var calls []ToolCallRecord
	var endText string
	var endUsage, lastUsage *grokUsagePayload
	var endModelUsage map[string]grokUsagePayload
	var endCostTicks *int64

	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	lineNo := 0
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		lineNo++
		var ev grokStreamEvent
		if err := json.Unmarshal(line, &ev); err != nil {
			return textBuf.String(), TokenUsage{}, calls, fmt.Errorf("invalid streaming JSON line %d from grok-build: %w", lineNo, err)
		}
		switch ev.Type {
		case "text":
			chunk := ev.Data
			if chunk == "" {
				chunk = ev.Text
			}
			if chunk == "" {
				chunk = ev.Delta
			}
			textBuf.WriteString(chunk)
		case "tool_call":
			if name := firstNonEmptyString(ev.ToolName, ev.Tool, ev.Name); name != "" {
				calls = append(calls, ToolCallRecord{
					Tool:      name,
					Input:     ev.Input,
					Turn:      ev.Turn,
					Timestamp: ev.Timestamp,
				})
			}
		case "usage":
			if ev.Usage != nil {
				u := *ev.Usage
				lastUsage = &u
			}
		case "end":
			if ev.Usage != nil {
				u := *ev.Usage
				endUsage = &u
			}
			if len(ev.ModelUsage) > 0 {
				endModelUsage = ev.ModelUsage
			}
			if ev.CostUSDTicks != nil {
				endCostTicks = ev.CostUSDTicks
			}
			endText = firstNonEmptyText(ev.Result, ev.Output, ev.Text)
		}
	}
	text := textBuf.String()
	if text == "" {
		text = endText
	}
	if err := scanner.Err(); err != nil {
		return text, TokenUsage{}, calls, fmt.Errorf("scan streaming JSON from grok-build: %w", err)
	}
	usage := endUsage
	if usage == nil && len(endModelUsage) == 0 {
		usage = lastUsage
	}
	tokens, err := resolveGrokUsage(usage, endModelUsage, endCostTicks)
	if err != nil {
		return text, TokenUsage{}, calls, err
	}
	return text, tokens, calls, nil
}

func parseGrokJSONOutput(raw []byte) (string, TokenUsage, []ToolCallRecord, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", TokenUsage{}, nil, errors.New("empty stdout from grok-build")
	}
	var env grokJSONEnvelope
	if err := json.Unmarshal(trimmed, &env); err == nil {
		if isGrokStreamEventType(env.Type) {
			return parseGrokStreamingOutput(trimmed)
		}
		text := firstNonEmptyText(env.Result, env.Output, env.Text)
		calls := make([]ToolCallRecord, 0, len(env.ToolCalls))
		for _, tc := range env.ToolCalls {
			name := firstNonEmptyString(tc.ToolName, tc.Tool, tc.Name)
			if name == "" {
				continue
			}
			calls = append(calls, ToolCallRecord{
				Tool:      name,
				Input:     tc.Input,
				Turn:      tc.Turn,
				Timestamp: tc.Timestamp,
			})
		}
		tokens, err := resolveGrokUsage(env.Usage, env.ModelUsage, env.CostUSDTicks)
		if err != nil {
			return text, TokenUsage{}, calls, err
		}
		return text, tokens, calls, nil
	}
	if bytes.ContainsRune(trimmed, '\n') {
		return parseGrokStreamingOutput(trimmed)
	}
	return "", TokenUsage{}, nil, fmt.Errorf("invalid JSON stdout from grok-build")
}
