package eval

import (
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
// the Grok Build CLI (`grok --no-auto-update -p ... --output-format json`).
// Flag names match docs.grok.com/build/cli/headless-scripting.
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
		"--output-format", "json",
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
	PromptTokens     *int     `json:"prompt_tokens"`
	CompletionTokens *int     `json:"completion_tokens"`
	InputTokens      *int     `json:"input_tokens"`
	OutputTokens     *int     `json:"output_tokens"`
	TotalTokens      *int     `json:"total_tokens"`
	CostUSD          *float64 `json:"cost_usd"`
	CostUSDTicks     *int64   `json:"costUsdTicks"`
}

type grokToolCallPayload struct {
	Tool      string `json:"tool"`
	Name      string `json:"name"`
	Input     string `json:"input"`
	Turn      int    `json:"turn"`
	Timestamp string `json:"timestamp"`
}

type grokJSONEnvelope struct {
	Result       string                      `json:"result"`
	Output       string                      `json:"output"`
	Text         string                      `json:"text"`
	Usage        *grokUsagePayload           `json:"usage"`
	ModelUsage   map[string]grokUsagePayload `json:"modelUsage"`
	ToolCalls    []grokToolCallPayload       `json:"tool_calls"`
	CostUSDTicks *int64                      `json:"costUsdTicks"`
}

func addNonNegIntChecked(a, b int) (int, bool) {
	if a < 0 || b < 0 || a > math.MaxInt-b {
		return 0, false
	}
	return a + b, true
}

func extractGrokUsage(u grokUsagePayload) (TokenUsage, bool) {
	var inTok, outTok int
	var haveIn, haveOut bool
	if u.PromptTokens != nil {
		inTok, haveIn = *u.PromptTokens, true
	} else if u.InputTokens != nil {
		inTok, haveIn = *u.InputTokens, true
	}
	if u.CompletionTokens != nil {
		outTok, haveOut = *u.CompletionTokens, true
	} else if u.OutputTokens != nil {
		outTok, haveOut = *u.OutputTokens, true
	}
	if !haveIn || !haveOut || inTok < 0 || outTok < 0 {
		return TokenUsage{}, false
	}
	total, ok := addNonNegIntChecked(inTok, outTok)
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
		PromptTokens:     inTok,
		CompletionTokens: outTok,
		TotalTokens:      total,
		EstimatedCost:    cost,
		Measured:         true,
	}, true
}

func parseGrokJSONOutput(raw []byte) (string, TokenUsage, []ToolCallRecord, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", TokenUsage{}, nil, errors.New("empty stdout from grok-build")
	}
	var env grokJSONEnvelope
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return "", TokenUsage{}, nil, fmt.Errorf("invalid JSON stdout from grok-build: %w", err)
	}
	text := env.Result
	if text == "" {
		text = env.Output
	}
	if text == "" {
		text = env.Text
	}
	calls := make([]ToolCallRecord, 0, len(env.ToolCalls))
	for _, tc := range env.ToolCalls {
		name := strings.TrimSpace(tc.Tool)
		if name == "" {
			name = strings.TrimSpace(tc.Name)
		}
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
	var tokens TokenUsage
	var ok bool
	if env.Usage != nil {
		tokens, ok = extractGrokUsage(*env.Usage)
	}
	if !ok && len(env.ModelUsage) > 0 {
		var agg TokenUsage
		for _, mu := range env.ModelUsage {
			part, partOK := extractGrokUsage(mu)
			if !partOK {
				return text, TokenUsage{}, calls, errors.New("incomplete modelUsage token counters in grok-build output")
			}
			inSum, ok1 := addNonNegIntChecked(agg.PromptTokens, part.PromptTokens)
			outSum, ok2 := addNonNegIntChecked(agg.CompletionTokens, part.CompletionTokens)
			totSum, ok3 := addNonNegIntChecked(agg.TotalTokens, part.TotalTokens)
			if !ok1 || !ok2 || !ok3 {
				return text, TokenUsage{}, calls, errors.New("overflow aggregating modelUsage token counters in grok-build output")
			}
			agg.PromptTokens = inSum
			agg.CompletionTokens = outSum
			agg.TotalTokens = totSum
			agg.EstimatedCost += part.EstimatedCost
			agg.Measured = true
		}
		tokens, ok = agg, agg.Measured
	}
	if !ok {
		return text, TokenUsage{}, calls, errors.New("missing measured token usage in grok-build JSON output")
	}
	if tokens.EstimatedCost == 0 && env.CostUSDTicks != nil && *env.CostUSDTicks >= 0 {
		tokens.EstimatedCost = float64(*env.CostUSDTicks) / 1e10
	}
	return text, tokens, calls, nil
}
