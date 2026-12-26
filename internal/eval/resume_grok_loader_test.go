package eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeFakeGrokScript(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "grok")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestResumeGrokRunnerIsolationAndBudget(t *testing.T) {
	t.Setenv("HOME", "/tmp/host-home-canary")
	t.Setenv("XDG_DATA_HOME", "/tmp/host-xdg-canary")
	t.Setenv("SILA_DB", "/tmp/host-sila-canary.db")
	t.Setenv("ANTHROPIC_API_KEY", "sk-forbidden-host")
	t.Setenv("CLAUDE_CODE_SESSION", "forbidden-claude")
	t.Setenv("XAI_API_KEY", "xai-runtime-secret")

	isoHome := t.TempDir()
	workDir := t.TempDir()
	sessionUUID := "11111111-2222-3333-4444-555555555555"

	argsFile := filepath.Join(t.TempDir(), "args.txt")
	envFile := filepath.Join(t.TempDir(), "env.txt")
	script := writeFakeGrokScript(t, fmt.Sprintf(`umask 077
printf '%%s\n' "$@" > %q
env > %q
printf '%%s\n' '{"result":"ok","usage":{"prompt_tokens":120,"completion_tokens":30,"total_tokens":150,"costUsdTicks":4200000},"tool_calls":[{"tool":"git_status","turn":1,"timestamp":"2026-12-20T00:00:01Z"}]}'`, argsFile, envFile))

	runner := &GrokBuildRunner{BinPath: script}
	if !runner.EnforcesIsolation() || !runner.EnforcesTokenBudget() {
		t.Fatal("GrokBuildRunner must report both EnforcesIsolation and EnforcesTokenBudget true")
	}

	req := RunRequest{
		Case:    &Case{ID: "R01-C01", Prompt: PromptSpec{Body: "Continue."}},
		Harness: GrokBuildHarness,
		WorkDir: workDir,
		Arm:     "D",
		Model:   DefaultGrokBuildModel,
		ExtraEnv: map[string]string{
			"HOME":               isoHome,
			"XDG_CONFIG_HOME":    filepath.Join(isoHome, ".config"),
			"SILA_DB":            filepath.Join(isoHome, "sila.db"),
			"SILA_SESSION_ID":    sessionUUID,
			"SILA_TOKEN_BUDGET":  "32000",
			"SILA_DISABLE_CLOUD": "1",
			"SILA_NO_NETWORK":    "1",
		},
	}

	res, err := runner.Run(context.Background(), req)
	if err != nil {
		t.Fatalf("GrokBuildRunner.Run: %v", err)
	}
	if !res.Tokens.Measured || res.Tokens.TotalTokens != 150 || res.Tokens.PromptTokens != 120 || res.Tokens.CompletionTokens != 30 {
		t.Fatalf("unexpected token usage: %+v", res.Tokens)
	}
	if res.Tokens.EstimatedCost <= 0 || len(res.ToolCalls) != 1 || res.ToolCalls[0].Tool != "git_status" {
		t.Fatalf("unexpected cost/tool calls: cost=%v calls=%+v", res.Tokens.EstimatedCost, res.ToolCalls)
	}

	// Verify env capture file uses mode 0600 and child process environment & CLI flags.
	envInfo, err := os.Stat(envFile)
	if err != nil {
		t.Fatal(err)
	}
	if envInfo.Mode().Perm() != 0o600 {
		t.Fatalf("expected env capture mode 0600, got %o", envInfo.Mode().Perm())
	}
	rawEnv, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatal(err)
	}
	envMap := map[string]string{}
	for _, line := range strings.Split(string(rawEnv), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			envMap[k] = v
		}
	}
	if envMap["HOME"] != isoHome || envMap["XDG_DATA_HOME"] != "" || envMap["ANTHROPIC_API_KEY"] != "" || envMap["CLAUDE_CODE_SESSION"] != "" {
		t.Fatalf("child isolation env leak detected: HOME=%q XDG_DATA_HOME=%q ANTHROPIC=%q CLAUDE=%q",
			envMap["HOME"], envMap["XDG_DATA_HOME"], envMap["ANTHROPIC_API_KEY"], envMap["CLAUDE_CODE_SESSION"])
	}
	if envMap["XAI_API_KEY"] != "xai-runtime-secret" {
		t.Fatalf("expected runtime XAI_API_KEY to pass through to child")
	}

	rawArgs, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	joinedArgs := strings.ReplaceAll(string(rawArgs), "\n", " ")
	for _, want := range []string{"--no-auto-update", "-p Continue.", "-m grok-4.7", "--output-format streaming-json", "--always-approve", "--cwd " + workDir, "--session-id " + sessionUUID} {
		if !strings.Contains(joinedArgs, want) {
			t.Fatalf("args %q missing %q", joinedArgs, want)
		}
	}

	t.Run("over_budget_fails_closed", func(t *testing.T) {
		over := &GrokBuildRunner{
			BinPath: writeFakeGrokScript(t, `printf '%s\n' '{"result":"done","usage":{"input_tokens":500,"output_tokens":600,"total_tokens":1100}}'`),
		}
		badReq := req
		badReq.ExtraEnv = map[string]string{
			"HOME":               isoHome,
			"SILA_TOKEN_BUDGET":  "1000",
			"SILA_DISABLE_CLOUD": "1",
			"SILA_NO_NETWORK":    "1",
		}
		if _, err := over.Run(context.Background(), badReq); err == nil || !strings.Contains(err.Error(), "exceeds budget") {
			t.Fatalf("expected budget exceeded error, got %v", err)
		}
	})

	t.Run("unmeasured_output_fails_closed", func(t *testing.T) {
		noUsage := &GrokBuildRunner{
			BinPath: writeFakeGrokScript(t, `printf '%s\n' '{"result":"done"}'`),
		}
		if _, err := noUsage.Run(context.Background(), req); err == nil || !strings.Contains(err.Error(), "missing measured token usage") {
			t.Fatalf("expected unmeasured token error, got %v", err)
		}
	})

	t.Run("missing_and_mismatched_token_counters", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			payload string
			wantErr bool
		}{
			{"total_only_zero", `{"result":"done","usage":{"total_tokens":0}}`, true},
			{"missing_output_counter", `{"result":"done","usage":{"input_tokens":10,"total_tokens":20}}`, true},
			{"sum_mismatch", `{"result":"done","usage":{"input_tokens":10,"output_tokens":5,"total_tokens":20}}`, true},
			{"usage_overflow", `{"result":"done","usage":{"input_tokens":9223372036854775807,"output_tokens":1}}`, true},
			{"model_usage_overflow", `{"result":"done","modelUsage":{"m1":{"input_tokens":9223372036854775807,"output_tokens":0},"m2":{"input_tokens":1,"output_tokens":0}}}`, true},
			{"measured_zeroes_ok", `{"result":"done","usage":{"input_tokens":0,"output_tokens":0,"total_tokens":0}}`, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				r := &GrokBuildRunner{
					BinPath: writeFakeGrokScript(t, fmt.Sprintf(`printf '%%s\n' '%s'`, tc.payload)),
				}
				res, err := r.Run(context.Background(), req)
				if tc.wantErr && err == nil {
					t.Fatalf("expected error for %s, got res=%+v", tc.name, res)
				}
				if !tc.wantErr && (err != nil || !res.Tokens.Measured || res.Tokens.TotalTokens != 0) {
					t.Fatalf("expected measured zero ok for %s, got res=%+v err=%v", tc.name, res, err)
				}
			})
		}
	})

	t.Run("retains_tool_calls_on_usage_validation_error", func(t *testing.T) {
		r := &GrokBuildRunner{
			BinPath: writeFakeGrokScript(t, `printf '%s\n' '{"result":"done","usage":{"input_tokens":10,"total_tokens":20},"tool_calls":[{"tool":"forbidden_sila_prime","turn":1}]}'`),
		}
		res, err := r.Run(context.Background(), req)
		if err == nil {
			t.Fatal("expected usage validation error")
		}
		if len(res.ToolCalls) != 1 || res.ToolCalls[0].Tool != "forbidden_sila_prime" {
			t.Fatalf("expected tool calls retained on usage error, got %+v", res.ToolCalls)
		}
	})

	t.Run("cancel_kills_same_group_descendant", func(t *testing.T) {
		r := &GrokBuildRunner{
			BinPath: writeFakeGrokScript(t, `sleep 10 &
wait`),
		}
		cctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		defer cancel()
		start := time.Now()
		_, err := r.Run(cctx, req)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context deadline error, got %v", err)
		}
		if elapsed := time.Since(start); elapsed > 5*time.Second {
			t.Fatalf("expected prompt cancellation via process group, took %v", elapsed)
		}
	})

	t.Run("xai_api_key_in_extra_env_rejected", func(t *testing.T) {
		badReq := req
		badReq.ExtraEnv = map[string]string{
			"HOME":               isoHome,
			"SILA_TOKEN_BUDGET":  "32000",
			"SILA_DISABLE_CLOUD": "1",
			"SILA_NO_NETWORK":    "1",
			"XAI_API_KEY":        "injected-key",
		}
		if _, err := runner.Run(context.Background(), badReq); err == nil || !strings.Contains(err.Error(), "XAI_API_KEY") {
			t.Fatalf("expected XAI_API_KEY ExtraEnv rejection, got %v", err)
		}
	})

	t.Run("missing_isolation_env_fails_closed", func(t *testing.T) {
		badReq := req
		badReq.ExtraEnv = map[string]string{"SILA_TOKEN_BUDGET": "32000"}
		if _, err := runner.Run(context.Background(), badReq); err == nil || !strings.Contains(err.Error(), "HOME") {
			t.Fatalf("expected missing HOME error, got %v", err)
		}
	})

	t.Run("model_usage_envelope_parsed", func(t *testing.T) {
		mu := &GrokBuildRunner{
			BinPath: writeFakeGrokScript(t, `printf '%s\n' '{"output":"ok","modelUsage":{"grok-4.7":{"input_tokens":80,"output_tokens":20,"total_tokens":100,"costUsdTicks":1000000}}}'`),
		}
		r, err := mu.Run(context.Background(), req)
		if err != nil || !r.Tokens.Measured || r.Tokens.TotalTokens != 100 || r.Output != "ok" {
			t.Fatalf("modelUsage parse failed: res=%+v err=%v", r, err)
		}
	})

	t.Run("grok_2_0_25_live_shapes", func(t *testing.T) {
		// Exact token arithmetic captured from live grok 2.0.25 --output-format json (#73).
		jsonCap := `{
  "type": "result",
  "subtype": "success",
  "result": "done",
  "usage": {
    "input_tokens": 87377,
    "output_tokens": 838,
    "cache_read_input_tokens": 179712,
    "cache_creation_input_tokens": 0,
    "total_tokens": 267927
  },
  "modelUsage": {
    "grok-4.7": {
      "inputTokens": 87377,
      "outputTokens": 838,
      "cacheReadInputTokens": 179712,
      "cacheCreationInputTokens": 0,
      "modelCalls": 3
    }
  }
}`
		txt, tok, calls, err := parseGrokJSONOutput([]byte(jsonCap))
		if err != nil {
			t.Fatalf("parseGrokJSONOutput(jsonCap): %v", err)
		}
		if txt != "done" || !tok.Measured || tok.PromptTokens != 267089 || tok.CompletionTokens != 838 || tok.CacheReadTokens != 179712 || tok.TotalTokens != 267927 || len(calls) != 0 {
			t.Fatalf("unexpected live JSON parse result: txt=%q tok=%+v calls=%+v", txt, tok, calls)
		}

		// Single-envelope response text must stay untrimmed and skip whitespace-only fallbacks.
		untrimmed := `{"result":"  padded output\n","usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}`
		utxt, _, _, err := parseGrokJSONOutput([]byte(untrimmed))
		if err != nil || utxt != "  padded output\n" {
			t.Fatalf("expected untrimmed envelope text, got %q err=%v", utxt, err)
		}
		fbOut := `{"result":"  \t\n ","output":"  from-output\n","text":"from-text","usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`
		if got, _, _, err := parseGrokJSONOutput([]byte(fbOut)); err != nil || got != "  from-output\n" {
			t.Fatalf("expected whitespace result to fall back to untrimmed output, got %q err=%v", got, err)
		}
		fbText := `{"result":"   ","output":"\n\t","text":"  from-text ","usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`
		if got, _, _, err := parseGrokJSONOutput([]byte(fbText)); err != nil || got != "  from-text " {
			t.Fatalf("expected whitespace result/output to fall back to untrimmed text, got %q err=%v", got, err)
		}

		// CamelCase modelUsage without top-level usage or total_tokens.
		muOnly := `{"result":"ok","modelUsage":{"grok-4.7":{"inputTokens":87377,"outputTokens":838,"cacheReadInputTokens":179712,"cacheCreationInputTokens":0,"modelCalls":3}}}`
		_, tokMU, _, err := parseGrokJSONOutput([]byte(muOnly))
		if err != nil || tokMU.TotalTokens != 267927 || tokMU.PromptTokens != 267089 || tokMU.CacheReadTokens != 179712 || tokMU.CompletionTokens != 838 {
			t.Fatalf("camelCase modelUsage parse failed: tok=%+v err=%v", tokMU, err)
		}

		// Exact streaming-json event shape captured from live grok 2.0.25 (#73).
		stream := strings.Join([]string{
			`{"type":"available_commands"}`,
			`{"type":"thought","data":"thinking..."}`,
			`{"type":"usage","stopReason":null,"usage":{"input_tokens":0,"output_tokens":0,"cache_read_input_tokens":0,"total_tokens":null}}`,
			`{"type":"tool_call","toolName":"read_file","status":"pending","kind":"read"}`,
			`{"type":"tool_call","toolName":"search_tool","status":"pending","kind":"search_tool"}`,
			`{"type":"tool_call","toolName":"use_tool","status":"pending","kind":"use_tool"}`,
			`{"type":"text","data":"hello "}`,
			`{"type":"text","data":"world"}`,
			`{"type":"usage","stopReason":null,"usage":{"input_tokens":90573,"output_tokens":948,"cache_read_input_tokens":180224,"total_tokens":null}}`,
			`{"type":"end","stopReason":"end_turn","num_turns":3}`,
		}, "\n")
		stxt, stok, scalls, err := parseGrokJSONOutput([]byte(stream))
		if err != nil {
			t.Fatalf("parseGrokJSONOutput(stream): %v", err)
		}
		if stxt != "hello world" || !stok.Measured || stok.TotalTokens != 271745 || stok.PromptTokens != 270797 || stok.CacheReadTokens != 180224 || stok.CompletionTokens != 948 {
			t.Fatalf("unexpected streaming parse result: txt=%q tok=%+v", stxt, stok)
		}
		if len(scalls) != 3 || scalls[0].Tool != "read_file" || scalls[1].Tool != "search_tool" || scalls[2].Tool != "use_tool" {
			t.Fatalf("unexpected streaming tool calls: %+v", scalls)
		}

		// Cache-inclusive mismatch must still fail closed.
		badTotal := `{"result":"done","usage":{"input_tokens":87377,"output_tokens":838,"cache_read_input_tokens":179712,"total_tokens":88215}}`
		if _, _, _, err := parseGrokJSONOutput([]byte(badTotal)); err == nil {
			t.Fatal("expected mismatch error when total_tokens excludes non-zero cache tokens")
		}
		// Negative cache counter must fail closed.
		negCache := `{"result":"done","usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":-1}}`
		if _, _, _, err := parseGrokJSONOutput([]byte(negCache)); err == nil {
			t.Fatal("expected rejection of negative cache_read_input_tokens")
		}
		// Corrupt streaming line must fail closed while retaining earlier tool_call events.
		corrupt := "{\"type\":\"tool_call\",\"toolName\":\"forbidden_sila_prime\"}\n{not-json"
		_, _, rcalls, err := parseGrokJSONOutput([]byte(corrupt))
		if err == nil || len(rcalls) != 1 || rcalls[0].Tool != "forbidden_sila_prime" {
			t.Fatalf("expected error with retained tool call, got calls=%+v err=%v", rcalls, err)
		}
	})
}

func TestResumeCacheAwareCostAndReconciliation(t *testing.T) {
	if ResumeMaxTotalTokens != 1_000_000 {
		t.Fatalf("expected ResumeMaxTotalTokens=1000000, got %d", ResumeMaxTotalTokens)
	}
	price := resumeModelPrice{
		InputPer1M:     2.0,
		OutputPer1M:    6.0,
		CacheReadPer1M: float64Ptr(0.2),
		MaxCallCostUSD: 0.80,
	}
	if err := validateResumeModelPrice("grok-4.7", price); err != nil {
		t.Fatalf("valid price rejected: %v", err)
	}
	for _, bad := range []resumeModelPrice{
		{InputPer1M: -1, OutputPer1M: 6},
		{InputPer1M: 2, OutputPer1M: 6, CacheReadPer1M: float64Ptr(-0.1)},
		{InputPer1M: 2, OutputPer1M: 6, MaxCallCostUSD: -1},
		{InputPer1M: 0, OutputPer1M: 0},
	} {
		if err := validateResumeModelPrice("grok-4.7", bad); err == nil {
			t.Fatalf("expected invalid price %+v to be rejected", bad)
		}
	}
	if got := worstCaseCallCostUSD(price, ResumeMaxTotalTokens); got != 0.80 {
		t.Fatalf("expected MaxCallCostUSD cap 0.80, got %.4f", got)
	}
	noCap := resumeModelPrice{InputPer1M: 2.0, OutputPer1M: 6.0}
	if got := worstCaseCallCostUSD(noCap, ResumeMaxTotalTokens); got != 6.0 {
		t.Fatalf("expected uncapped 1M rate cap 6.0, got %.4f", got)
	}

	// Verify exact live probe #73 cost with cache_read_per_1m_usd=0.2, explicit 0.0, and omitted nil.
	inTok, outTok, cacheRead := 267089, 838, 179712
	obs := ResumeObservation{TokensIn: &inTok, TokensOut: &outTok, CacheReadTokens: &cacheRead}
	actual, ok := actualCallCostUSD(price, obs)
	if !ok || actual < 0.215 || actual > 0.216 {
		t.Fatalf("unexpected cache-aware actual cost: ok=%v actual=%.6f", ok, actual)
	}
	zeroCachePrice := resumeModelPrice{InputPer1M: 2.0, OutputPer1M: 6.0, CacheReadPer1M: float64Ptr(0.0)}
	if zeroCost, ok := actualCallCostUSD(zeroCachePrice, obs); !ok || zeroCost < 0.179 || zeroCost > 0.180 {
		t.Fatalf("expected explicit 0.0 cache rate (~$0.179782), got ok=%v cost=%.6f", ok, zeroCost)
	}
	if omitCost, ok := actualCallCostUSD(noCap, obs); !ok || omitCost < 0.539 || omitCost > 0.540 {
		t.Fatalf("expected omitted cache rate fallback to InputPer1M (~$0.539206), got ok=%v cost=%.6f", ok, omitCost)
	}

	// Post-run overspend reconciliation must persist actual spend, halt batch, and block zero-delta reuse.
	cfg, app := newDriverFixtureEnv(t, 1.00, "2027-01-01T00:00:00Z")
	app.ModelPrices["grok-4.7"] = resumeModelPrice{InputPer1M: 2.0, OutputPer1M: 6.0, CacheReadPer1M: float64Ptr(0.2), MaxCallCostUSD: 0.40}
	if err := writePrivateJSON0600(filepath.Join(cfg.PrivateDir, "approval.json"), app); err != nil {
		t.Fatal(err)
	}
	if _, err := reserveSpendAtomically(cfg.PrivateDir, app.CandidateSHA, "R01-C02", "B", 0.40, app.MaxCostUSD); err != nil {
		t.Fatalf("pre-reserve R01-C02/B: %v", err)
	}
	heavyRunner := &fakeResumeRunner{
		fn: func(_ context.Context, req RunRequest) (*RunResult, error) {
			return &RunResult{
				CaseID: req.Case.ID, Harness: "fake-resume", Arm: req.Arm, Output: "done",
				Tokens: TokenUsage{PromptTokens: 400000, CacheReadTokens: 0, CompletionTokens: 100000, TotalTokens: 500000, Measured: true},
			}, nil
		},
	}
	_, reserved, err := runResumeDriverRunPhase(context.Background(), cfg, heavyRunner, []ResumeAssignment{
		makeFixtureAssignment(t, "D", ""),
		makeFixtureAssignment(t, "A", ""),
	})
	if err == nil || !strings.Contains(err.Error(), "spend cap exceeded after actual spend reconciliation") {
		t.Fatalf("expected post-run overspend error, got err=%v reserved=%.4f", err, reserved)
	}
	if len(heavyRunner.requests) != 1 || reserved < 1.79 || reserved > 1.81 {
		t.Fatalf("expected 1 dispatched run and persisted $1.80 spend, got calls=%d reserved=%.4f", len(heavyRunner.requests), reserved)
	}
	// Existing zero-delta reservation (R01-C02/B at $0.40) must now be rejected while cumulative spend > maxCostUSD.
	if _, err := reserveSpendAtomically(cfg.PrivateDir, app.CandidateSHA, "R01-C02", "B", 0.40, app.MaxCostUSD); err == nil || !strings.Contains(err.Error(), "spend cap") {
		t.Fatalf("expected zero-delta reuse to fail while over cap, got %v", err)
	}

	// Failed/over-budget call with measured tokens preserves usage and reconciles; unmeasured timeout settles at rate ceiling.
	cfgFail, appFail := newDriverFixtureEnv(t, 1.00, "2027-01-01T00:00:00Z")
	appFail.ModelPrices["grok-4.7"] = resumeModelPrice{InputPer1M: 2.0, OutputPer1M: 6.0, CacheReadPer1M: float64Ptr(0.2), MaxCallCostUSD: 0.40}
	if err := writePrivateJSON0600(filepath.Join(cfgFail.PrivateDir, "approval.json"), appFail); err != nil {
		t.Fatal(err)
	}
	timeoutRunner := &fakeResumeRunner{
		fn: func(_ context.Context, _ RunRequest) (*RunResult, error) {
			return nil, context.DeadlineExceeded
		},
	}
	aTimeout := makeFixtureAssignment(t, "D", "")
	aTimeout.TokenBudget = 200_000 // rate ceiling = $1.20 > $1.00 cap
	_, reservedFail, errFail := runResumeDriverRunPhase(context.Background(), cfgFail, timeoutRunner, []ResumeAssignment{aTimeout})
	if errFail == nil || !errors.Is(errFail, context.DeadlineExceeded) || !strings.Contains(errFail.Error(), "spend cap exceeded") || reservedFail < 1.19 {
		t.Fatalf("expected unmeasured timeout to settle at rate ceiling $1.20 and report both errors, got err=%v reserved=%.4f", errFail, reservedFail)
	}

	// Restart recovery must reconcile an unreconciled persisted observation before skipping recorded calls.
	cfgRec, appRec := newDriverFixtureEnv(t, 1.00, "2027-01-01T00:00:00Z")
	appRec.ModelPrices["grok-4.7"] = resumeModelPrice{InputPer1M: 2.0, OutputPer1M: 6.0, CacheReadPer1M: float64Ptr(0.2), MaxCallCostUSD: 0.40}
	if err := writePrivateJSON0600(filepath.Join(cfgRec.PrivateDir, "approval.json"), appRec); err != nil {
		t.Fatal(err)
	}
	if _, err := reserveSpendAtomically(cfgRec.PrivateDir, appRec.CandidateSHA, "R01-C01", "D", 0.40, appRec.MaxCostUSD); err != nil {
		t.Fatal(err)
	}
	boolPtr := func(v bool) *bool { return &v }
	bigIn, bigOut := 500_000, 100_000 // $1.60 > $1.00 cap
	persisted := ResumeObservation{CaseID: "R01-C01", Arm: "D", Model: "grok-4.7", ProcessStatus: "completed", Status: "ok", ProviderDispatched: boolPtr(true), TokenBudget: 200_000, TokensIn: &bigIn, TokensOut: &bigOut}
	line, _ := json.Marshal(persisted)
	if err := os.WriteFile(filepath.Join(cfgRec.PrivateDir, "observations.jsonl"), append(line, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	recRunner := &fakeResumeRunner{}
	_, recTotal, recErr := runResumeDriverRunPhase(context.Background(), cfgRec, recRunner, []ResumeAssignment{
		makeFixtureAssignment(t, "D", ""),
		makeFixtureAssignment(t, "A", ""),
	})
	if recErr == nil || !strings.Contains(recErr.Error(), "spend cap exceeded") || len(recRunner.requests) != 0 || recTotal < 1.59 {
		t.Fatalf("expected restart recovery to reconcile $1.60 and halt before Arm A, got err=%v calls=%d total=%.4f", recErr, len(recRunner.requests), recTotal)
	}

	// Missing model price on a recorded observation must fail closed on restart.
	missingModelObs := ResumeObservation{CaseID: "R01-C01", Arm: "D", Model: "unpriced-model", ProcessStatus: "completed", Status: "ok", ProviderDispatched: boolPtr(true), TokensIn: &bigIn, TokensOut: &bigOut}
	ml, _ := json.Marshal(missingModelObs)
	if err := os.WriteFile(filepath.Join(cfgRec.PrivateDir, "observations.jsonl"), append(ml, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, merr := runResumeDriverRunPhase(context.Background(), cfgRec, recRunner, []ResumeAssignment{makeFixtureAssignment(t, "A", "")}); merr == nil || !strings.Contains(merr.Error(), "missing from approval model_prices") {
		t.Fatalf("expected missing model price error on restart recovery, got %v", merr)
	}

	// Confirmed setup-only timeout (ProviderDispatched=false, TokensIn=nil) must NOT settle at $6 rate ceiling.
	cfgSub, appSub := newDriverFixtureEnv(t, 2.00, "2027-01-01T00:00:00Z")
	appSub.ModelPrices["grok-4.7"] = resumeModelPrice{InputPer1M: 2.0, OutputPer1M: 6.0, CacheReadPer1M: float64Ptr(0.2), MaxCallCostUSD: 0.40}
	if err := writePrivateJSON0600(filepath.Join(cfgSub.PrivateDir, "approval.json"), appSub); err != nil {
		t.Fatal(err)
	}
	if _, err := reserveSpendAtomically(cfgSub.PrivateDir, appSub.CandidateSHA, "R01-C01", "D", 0.40, appSub.MaxCostUSD); err != nil {
		t.Fatal(err)
	}
	setupTimeoutObs := ResumeObservation{CaseID: "R01-C01", Arm: "D", Model: "grok-4.7", ProcessStatus: "timeout", Status: "rejected", ProviderDispatched: boolPtr(false), TokenBudget: 1_000_000}
	stl, _ := json.Marshal(setupTimeoutObs)
	if err := os.WriteFile(filepath.Join(cfgSub.PrivateDir, "observations.jsonl"), append(stl, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	subRunner := &fakeResumeRunner{}
	_, subTotal, subErr := runResumeDriverRunPhase(context.Background(), cfgSub, subRunner, []ResumeAssignment{makeFixtureAssignment(t, "A", "")})
	if subErr != nil || len(subRunner.requests) != 1 || subTotal > 0.81 {
		t.Fatalf("expected pre-dispatch setup timeout to stay at $0.40 and Arm A to run ($0.80 total), got err=%v calls=%d total=%.4f", subErr, len(subRunner.requests), subTotal)
	}
	// Persisted small TokenBudget (100k => $0.60 rate ceiling) on a dispatched unmeasured timeout absent from the batch.
	cfgBud, appBud := newDriverFixtureEnv(t, 2.00, "2027-01-01T00:00:00Z")
	appBud.ModelPrices["grok-4.7"] = resumeModelPrice{InputPer1M: 2.0, OutputPer1M: 6.0, CacheReadPer1M: float64Ptr(0.2), MaxCallCostUSD: 0.40}
	if err := writePrivateJSON0600(filepath.Join(cfgBud.PrivateDir, "approval.json"), appBud); err != nil {
		t.Fatal(err)
	}
	if _, err := reserveSpendAtomically(cfgBud.PrivateDir, appBud.CandidateSHA, "R01-C01", "D", 0.40, appBud.MaxCostUSD); err != nil {
		t.Fatal(err)
	}
	dispatchedTimeout := ResumeObservation{CaseID: "R01-C01", Arm: "D", Model: "grok-4.7", ProcessStatus: "timeout", Status: "rejected", ProviderDispatched: boolPtr(true), TokenBudget: 100_000}
	dtl, _ := json.Marshal(dispatchedTimeout)
	if err := os.WriteFile(filepath.Join(cfgBud.PrivateDir, "observations.jsonl"), append(dtl, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	budRunner := &fakeResumeRunner{}
	_, subTotal2, subErr2 := runResumeDriverRunPhase(context.Background(), cfgBud, budRunner, []ResumeAssignment{makeFixtureAssignment(t, "A", "")})
	if subErr2 != nil || len(budRunner.requests) != 1 || subTotal2 < 0.99 || subTotal2 > 1.01 {
		t.Fatalf("expected persisted 100k budget to settle D at $0.60 (+$0.40 A = $1.00 <= $2.00), got err=%v calls=%d total=%.4f", subErr2, len(budRunner.requests), subTotal2)
	}
	// Legacy observation missing provider_dispatched (nil) must be reconciled conservatively, not skipped.
	cfgLeg, appLeg := newDriverFixtureEnv(t, 1.00, "2027-01-01T00:00:00Z")
	appLeg.ModelPrices["grok-4.7"] = resumeModelPrice{InputPer1M: 2.0, OutputPer1M: 6.0, CacheReadPer1M: float64Ptr(0.2), MaxCallCostUSD: 0.40}
	if err := writePrivateJSON0600(filepath.Join(cfgLeg.PrivateDir, "approval.json"), appLeg); err != nil {
		t.Fatal(err)
	}
	if _, err := reserveSpendAtomically(cfgLeg.PrivateDir, appLeg.CandidateSHA, "R01-C01", "D", 0.40, appLeg.MaxCostUSD); err != nil {
		t.Fatal(err)
	}
	legacyTimeout := ResumeObservation{CaseID: "R01-C01", Arm: "D", Model: "grok-4.7", ProcessStatus: "timeout", Status: "rejected", ProviderDispatched: nil}
	ltl, _ := json.Marshal(legacyTimeout)
	if err := os.WriteFile(filepath.Join(cfgLeg.PrivateDir, "observations.jsonl"), append(ltl, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	legRunner := &fakeResumeRunner{}
	if _, legTotal, legErr := runResumeDriverRunPhase(context.Background(), cfgLeg, legRunner, []ResumeAssignment{makeFixtureAssignment(t, "A", "")}); legErr == nil || !strings.Contains(legErr.Error(), "spend cap exceeded") || len(legRunner.requests) != 0 || legTotal < 5.99 {
		t.Fatalf("expected legacy nil provider_dispatched to settle conservatively at $6.00 and halt, got err=%v calls=%d total=%.4f", legErr, len(legRunner.requests), legTotal)
	}
}

func TestResumeNoClaudeAndHarnessPolicy(t *testing.T) {
	for _, bad := range []string{"claude", "claude-code", "Anthropic", "CLAUDE-SONNET-4-5"} {
		if err := ValidateResumeHarnessAllowed(bad, ""); err == nil {
			t.Fatalf("expected forbidden error for harness %q", bad)
		}
		if _, err := NewResumeHarnessRunner(bad, ""); err == nil {
			t.Fatalf("expected NewResumeHarnessRunner rejection for %q", bad)
		}
	}
	if err := ValidateResumeHarnessAllowed("grok-build", "claude-sonnet-4-5-20250929"); err == nil {
		t.Fatal("expected forbidden Claude model error")
	}
	fakeGrok := writeFakeGrokScript(t, `printf '%s\n' '{"result":"ok","usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}'`)
	if _, err := NewResumeHarnessRunner("grok-build", fakeGrok); err != nil {
		t.Fatalf("expected grok-build runner, got %v", err)
	}
	t.Run("relative_executable_resolves_abs", func(t *testing.T) {
		origWD, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		binDir := filepath.Dir(fakeGrok)
		if err := os.Chdir(binDir); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = os.Chdir(origWD) }()
		relRunner, err := NewResumeHarnessRunner("grok-build", "./"+filepath.Base(fakeGrok))
		if err != nil {
			t.Fatalf("expected relative executable resolution to succeed, got %v", err)
		}
		gRel := relRunner.(*GrokBuildRunner)
		if !filepath.IsAbs(gRel.BinPath) {
			t.Fatalf("expected absolute BinPath, got %q", gRel.BinPath)
		}
		isoHome := t.TempDir()
		if _, err := gRel.Run(context.Background(), RunRequest{
			Case:    &Case{ID: "R01-C01", Prompt: PromptSpec{Body: "Hi"}},
			WorkDir: t.TempDir(),
			Arm:     "A",
			Model:   DefaultGrokBuildModel,
			ExtraEnv: map[string]string{
				"HOME":               isoHome,
				"SILA_TOKEN_BUDGET":  "100",
				"SILA_DISABLE_CLOUD": "1",
				"SILA_NO_NETWORK":    "1",
			},
		}); err != nil {
			t.Fatalf("relative executable runner failed from separate WorkDir: %v", err)
		}
	})
	if _, err := NewResumeHarnessRunner("grok-build", filepath.Join(t.TempDir(), "missing-grok")); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Fatalf("expected unavailable executable rejection, got %v", err)
	}
	for _, pending := range []string{"antigravity", "opencode", "command-code"} {
		if err := ValidateResumeHarnessAllowed(pending, "grok-4.7"); err != nil {
			t.Fatalf("expected approved harness %q to validate: %v", pending, err)
		}
		if _, err := NewResumeHarnessRunner(pending, ""); err == nil {
			t.Fatalf("expected explicit unimplemented-adapter error for %q", pending)
		}
	}
	if _, err := NewResumeHarnessRunner("unknown-harness", ""); err == nil {
		t.Fatal("expected rejection for unknown harness")
	}

	// Verify validateApproval rejects Claude in allowed_providers and model_prices.
	cfg, app := newDriverFixtureEnv(t, 5.0, "2027-01-01T00:00:00Z")
	appBadProv := app
	appBadProv.AllowedProviders = []string{"claude"}
	_ = writePrivateJSON0600(filepath.Join(cfg.PrivateDir, "approval.json"), appBadProv)
	if _, err := validateApproval(cfg); err == nil || !strings.Contains(err.Error(), "Claude") {
		t.Fatalf("expected approval forbidden provider error, got %v", err)
	}
	appBadModel := app
	appBadModel.ModelPrices = map[string]resumeModelPrice{"claude-sonnet-4-5-20250929": {InputPer1M: 3, OutputPer1M: 15}}
	_ = writePrivateJSON0600(filepath.Join(cfg.PrivateDir, "approval.json"), appBadModel)
	if _, err := validateApproval(cfg); err == nil || !strings.Contains(err.Error(), "Claude") {
		t.Fatalf("expected approval forbidden model error, got %v", err)
	}

	// Verify dispatchResumeDriverLive fails closed on nil runner or non-capable runner.
	t.Setenv("SILA_RESUME_LIVE", "1")
	if _, _, err := dispatchResumeDriverLive(context.Background(), cfg, nil, nil); err == nil {
		t.Fatal("expected nil runner error")
	}
	if _, _, err := dispatchResumeDriverLive(context.Background(), cfg, &ClaudeRunner{}, []ResumeAssignment{makeFixtureAssignment(t, "D", "")}); err == nil {
		t.Fatal("expected non-capable ClaudeRunner rejection")
	}
}

func buildStampedTestBinary(t *testing.T, dirty bool) (binPath, commitSHA string) {
	t.Helper()
	repo := t.TempDir()
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module example.com/stamp\n\ngo 1.24\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\nfunc main() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit("add", ".")
	runGit("-c", "commit.gpgsign=false", "commit", "-m", "init")
	commitSHA = runGit("rev-parse", "HEAD")
	if dirty {
		if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\nfunc main() { /* dirty */ }\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	binPath = filepath.Join(t.TempDir(), "sila")
	cmd := exec.Command("go", "build", "-buildvcs=true", "-o", binPath, ".")
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build -buildvcs=true: %v\n%s", err, out)
	}
	return binPath, commitSHA
}

func TestResumeBinaryCandidateCommit(t *testing.T) {
	cleanBin, cleanSHA := buildStampedTestBinary(t, false)
	if err := verifyBinaryCandidateCommit(cleanBin, cleanSHA); err != nil {
		t.Fatalf("clean matching binary rejected: %v", err)
	}
	if err := verifyBinaryCandidateCommit(cleanBin, cleanSHA[:12]); err != nil {
		t.Fatalf("prefix matching binary rejected: %v", err)
	}
	if err := verifyBinaryCandidateCommit(cleanBin, strings.Repeat("a", 40)); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("expected commit mismatch error, got %v", err)
	}
	dirtyBin, dirtySHA := buildStampedTestBinary(t, true)
	if err := verifyBinaryCandidateCommit(dirtyBin, dirtySHA); err == nil || !strings.Contains(err.Error(), "dirty checkout") {
		t.Fatalf("expected dirty binary rejection, got %v", err)
	}
	script := filepath.Join(t.TempDir(), "fake-sila")
	_ = os.WriteFile(script, []byte("#!/bin/sh\necho fake\n"), 0o755)
	if err := verifyBinaryCandidateCommit(script, cleanSHA); err == nil {
		t.Fatal("expected shell script without buildinfo to be rejected")
	}
}

func TestResumePrivateAssignmentsLoader(t *testing.T) {
	cleanBin, cleanSHA := buildStampedTestBinary(t, false)
	binBytes, err := os.ReadFile(cleanBin)
	if err != nil {
		t.Fatal(err)
	}
	binSHA := sha256HexOfBytes(binBytes)

	skillPath := filepath.Join("..", "..", "evals", "resume-skill.md")
	startPath := filepath.Join("..", "..", "evals", "resume-start.sh")
	endPath := filepath.Join("..", "..", "evals", "resume-end.sh")
	mustSHA := func(p string) string {
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		return sha256HexOfBytes(b)
	}

	privDir := t.TempDir()
	if err := os.Chmod(privDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"snapshots", "prompts", "graders", "traces", "handoffs"} {
		if err := os.MkdirAll(filepath.Join(privDir, sub), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(privDir, "sila"), binBytes, 0o755); err != nil {
		t.Fatal(err)
	}

	snap, snapBaseCommit, snapLaterCommit := initFrozenTestSnapshot(t)
	var snapSpec ResumeSnapshotSpec
	if err := json.Unmarshal(snap, &snapSpec); err != nil {
		t.Fatal(err)
	}
	snapPartialDigest := sha256HexOfBytes([]byte(snapSpec.PartialDiff))
	snapSHA := sha256HexOfBytes(snap)
	prompt := []byte("Continue fixing the failing test.")
	promptSHA := sha256HexOfBytes(prompt)
	grader := []byte("go test ./...")
	graderSHA := sha256HexOfBytes(grader)
	trace := []byte("trace-v1")
	traceSHA := sha256HexOfBytes(trace)
	handoff := []byte("# Handoff\nNext: fix bug.")

	_ = os.WriteFile(filepath.Join(privDir, "snapshots", "s.bundle"), snap, 0o600)
	_ = os.WriteFile(filepath.Join(privDir, "prompts", "p.md"), prompt, 0o600)
	_ = os.WriteFile(filepath.Join(privDir, "graders", "g.sh"), grader, 0o600)
	_ = os.WriteFile(filepath.Join(privDir, "traces", "t.jsonl"), trace, 0o600)
	_ = os.WriteFile(filepath.Join(privDir, "handoffs", "h.md"), handoff, 0o600)

	orders := BuildFrozenResumeOrders()
	cats := []string{"bug", "feature", "refactor", "stale_handoff", "branch_divergence", "superseded_decision"}
	var manifestCases []manifestCaseEntry
	var entries []privateAssignmentEntry
	idx := 0
	for r := 1; r <= 5; r++ {
		repo := fmt.Sprintf("R%02d", r)
		for c := 1; c <= 6; c++ {
			cid := fmt.Sprintf("%s-C%02d", repo, c)
			ord := orders[idx]
			idx++
			arms := []string{string(ord[0]), string(ord[1]), string(ord[2]), string(ord[3])}
			manifestCases = append(manifestCases, manifestCaseEntry{
				CaseID: cid, RepoID: repo, Category: cats[c-1], Order: ord, Arms: arms,
				TargetAgent: GrokBuildHarness, TargetModel: DefaultGrokBuildModel,
				BaseSHA: snapBaseCommit, PartialTreeDigest: snapPartialDigest,
				PromptSHA256: promptSHA, GraderSHA256: graderSHA, SourceTraceDigest: traceSHA,
			})
			for _, arm := range arms {
				tools := []string{"git_status", "read_file", "edit_file", "go_test"}
				ent := privateAssignmentEntry{
					CaseID: cid, RepoID: repo, Category: cats[c-1], Arm: arm, Order: ord,
					TargetAgent: GrokBuildHarness, Model: DefaultGrokBuildModel, ModelVersion: "2026-12-07",
					SnapshotPath: "snapshots/s.bundle", SnapshotSHA256: snapSHA,
					PromptPath: "prompts/p.md", PromptSHA256: promptSHA,
					GraderPath: "graders/g.sh", GraderSHA256: graderSHA,
					SourceTracePath: "traces/t.jsonl", SourceTraceSHA256: traceSHA,
					InitialContextTokens: 200, AllowedTools: tools,
					TimeBudgetSeconds: 60, TokenBudget: ResumeMaxTotalTokens,
				}
				if arm == "B" || arm == "C" {
					ent.HandoffPath = "handoffs/h.md"
				}
				if arm == "D" {
					ent.SilaBinPath = "sila"
					ent.SilaBinarySHA256 = binSHA
					ent.AllowedTools = append(ent.AllowedTools, "sila_prime", "sila_recall")
				}
				entries = append(entries, ent)
			}
		}
	}

	mfPath := filepath.Join(t.TempDir(), "manifest.json")
	mf := manifestFile{
		Schema: "sila/resume-study-manifest/v1", CandidateSHA: cleanSHA,
		TotalCases: 30, TotalAssignments: 120,
		ControlDigests: resumeControlDigests{
			SkillSHA256: mustSHA(skillPath), StartHookSHA256: mustSHA(startPath), EndHookSHA256: mustSHA(endPath),
		},
		Cases: manifestCases,
	}
	if err := writePrivateJSON0600(mfPath, mf); err != nil {
		t.Fatal(err)
	}
	writeAssignments := func(list []privateAssignmentEntry) {
		t.Helper()
		pf := privateAssignmentsFile{Schema: "sila/resume-private-assignments/v1", Assignments: list}
		if err := writePrivateJSON0600(filepath.Join(privDir, "assignments.json"), pf); err != nil {
			t.Fatal(err)
		}
	}
	writeAssignments(entries)

	loaded, err := LoadPrivateResumeAssignments(privDir, mfPath, skillPath, startPath, endPath, cleanSHA)
	if err != nil {
		t.Fatalf("LoadPrivateResumeAssignments: %v", err)
	}
	if len(loaded) != 120 {
		t.Fatalf("loaded %d assignments, want 120", len(loaded))
	}
	if loaded[0].CaseID != "R01-C01" || loaded[0].Arm != string(orders[0][0]) {
		t.Fatalf("unexpected canonical order: first=(%s,%s)", loaded[0].CaseID, loaded[0].Arm)
	}

	t.Run("partial_resume_skips_recorded_keys", func(t *testing.T) {
		ledgerPath := filepath.Join(privDir, "observations.jsonl")
		obs := ResumeObservation{CaseID: loaded[0].CaseID, Arm: loaded[0].Arm, Status: "ok"}
		line, _ := json.Marshal(obs)
		_ = os.WriteFile(ledgerPath, append(line, '\n'), 0o600)
		keys, err := loadExistingJSONLKeys(ledgerPath)
		if err != nil || !keys[loaded[0].CaseID+"\x00"+loaded[0].Arm] || len(keys) != 1 {
			t.Fatalf("expected 1 existing key for resume skip, got keys=%v err=%v", keys, err)
		}
	})

	t.Run("reject_wrong_candidate_commit", func(t *testing.T) {
		if _, err := LoadPrivateResumeAssignments(privDir, mfPath, skillPath, startPath, endPath, strings.Repeat("b", 40)); err == nil {
			t.Fatal("expected candidate_sha mismatch error")
		}
	})

	t.Run("empty_expected_candidate_still_enforces_manifest_pin", func(t *testing.T) {
		got, err := LoadPrivateResumeAssignments(privDir, mfPath, skillPath, startPath, endPath, "")
		if err != nil {
			t.Fatalf("expected empty candidate arg to fall back to manifest pin: %v", err)
		}
		for _, a := range got {
			if a.Arm == "D" && a.ExpectedCandidateSHA != cleanSHA {
				t.Fatalf("expected Arm D ExpectedCandidateSHA=%s, got %q", cleanSHA, a.ExpectedCandidateSHA)
			}
		}
		badMF := mf
		badMF.CandidateSHA = strings.Repeat("c", 40)
		badMFPath := filepath.Join(t.TempDir(), "bad-manifest.json")
		if err := writePrivateJSON0600(badMFPath, badMF); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadPrivateResumeAssignments(privDir, badMFPath, skillPath, startPath, endPath, ""); err == nil || !strings.Contains(err.Error(), "does not match approved candidate") {
			t.Fatalf("expected binary commit mismatch against manifest pin when arg empty, got %v", err)
		}
	})

	t.Run("reject_snapshot_manifest_mismatch", func(t *testing.T) {
		wrongSnap, err := json.Marshal(ResumeSnapshotSpec{
			BaseRepo:    snapSpec.BaseRepo,
			BaseCommit:  snapLaterCommit,
			PartialDiff: snapSpec.PartialDiff,
		})
		if err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(privDir, "snapshots", "wrong.bundle"), wrongSnap, 0o600)
		mod := append([]privateAssignmentEntry(nil), entries...)
		mod[0].SnapshotPath = "snapshots/wrong.bundle"
		mod[0].SnapshotSHA256 = sha256HexOfBytes(wrongSnap)
		writeAssignments(mod)
		defer writeAssignments(entries)
		if _, err := LoadPrivateResumeAssignments(privDir, mfPath, skillPath, startPath, endPath, cleanSHA); err == nil || !strings.Contains(err.Error(), "base_commit") {
			t.Fatalf("expected snapshot base_commit mismatch error, got %v", err)
		}

		wrongDiffSnap, err := json.Marshal(ResumeSnapshotSpec{
			BaseRepo:    snapSpec.BaseRepo,
			BaseCommit:  snapBaseCommit,
			PartialDiff: snapSpec.PartialDiff + "\n",
		})
		if err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(privDir, "snapshots", "wrong-diff.bundle"), wrongDiffSnap, 0o600)
		modDiff := append([]privateAssignmentEntry(nil), entries...)
		modDiff[0].SnapshotPath = "snapshots/wrong-diff.bundle"
		modDiff[0].SnapshotSHA256 = sha256HexOfBytes(wrongDiffSnap)
		writeAssignments(modDiff)
		if _, err := LoadPrivateResumeAssignments(privDir, mfPath, skillPath, startPath, endPath, cleanSHA); err == nil || !strings.Contains(err.Error(), "partial_diff digest") {
			t.Fatalf("expected snapshot partial_diff mismatch error, got %v", err)
		}
	})

	t.Run("handoff_equality_between_arms_b_and_c", func(t *testing.T) {
		_ = os.WriteFile(filepath.Join(privDir, "handoffs", "h-copy.md"), handoff, 0o600)
		_ = os.WriteFile(filepath.Join(privDir, "handoffs", "h-diff.md"), []byte("# Handoff\nDifferent content."), 0o600)
		sameContent := append([]privateAssignmentEntry(nil), entries...)
		for i := range sameContent {
			if sameContent[i].CaseID == "R01-C01" && sameContent[i].Arm == "C" {
				sameContent[i].HandoffPath = "handoffs/h-copy.md"
			}
		}
		writeAssignments(sameContent)
		defer writeAssignments(entries)
		if _, err := LoadPrivateResumeAssignments(privDir, mfPath, skillPath, startPath, endPath, cleanSHA); err != nil {
			t.Fatalf("expected identical handoff content at different paths to succeed: %v", err)
		}

		diffContent := append([]privateAssignmentEntry(nil), entries...)
		for i := range diffContent {
			if diffContent[i].CaseID == "R01-C01" && diffContent[i].Arm == "C" {
				diffContent[i].HandoffPath = "handoffs/h-diff.md"
			}
		}
		writeAssignments(diffContent)
		if _, err := LoadPrivateResumeAssignments(privDir, mfPath, skillPath, startPath, endPath, cleanSHA); err == nil || !strings.Contains(err.Error(), "handoff content differs") {
			t.Fatalf("expected differing B/C handoff rejection, got %v", err)
		}
	})

	t.Run("reject_duplicate_and_bad_digest_and_traversal", func(t *testing.T) {
		dup := append([]privateAssignmentEntry(nil), entries...)
		dup[1] = dup[0]
		writeAssignments(dup)
		if _, err := LoadPrivateResumeAssignments(privDir, mfPath, skillPath, startPath, endPath, cleanSHA); err == nil {
			t.Fatal("expected duplicate assignment error")
		}
		badDig := append([]privateAssignmentEntry(nil), entries...)
		badDig[0].SnapshotSHA256 = strings.Repeat("0", 64)
		writeAssignments(badDig)
		if _, err := LoadPrivateResumeAssignments(privDir, mfPath, skillPath, startPath, endPath, cleanSHA); err == nil {
			t.Fatal("expected digest mismatch error")
		}
		trav := append([]privateAssignmentEntry(nil), entries...)
		trav[0].SnapshotPath = "../escape"
		writeAssignments(trav)
		if _, err := LoadPrivateResumeAssignments(privDir, mfPath, skillPath, startPath, endPath, cleanSHA); err == nil {
			t.Fatal("expected path traversal error")
		}
		writeAssignments(entries)
	})

	t.Run("reject_claude_and_non_arm_d_sila_binary_and_bad_mode", func(t *testing.T) {
		cl := append([]privateAssignmentEntry(nil), entries...)
		cl[0].Model = "claude-sonnet-4-5-20250929"
		writeAssignments(cl)
		if _, err := LoadPrivateResumeAssignments(privDir, mfPath, skillPath, startPath, endPath, cleanSHA); err == nil {
			t.Fatal("expected forbidden Claude model error")
		}
		leak := append([]privateAssignmentEntry(nil), entries...)
		for i := range leak {
			if leak[i].Arm == "A" {
				leak[i].SilaBinPath = "sila"
				leak[i].SilaBinarySHA256 = binSHA
				break
			}
		}
		writeAssignments(leak)
		if _, err := LoadPrivateResumeAssignments(privDir, mfPath, skillPath, startPath, endPath, cleanSHA); err == nil {
			t.Fatal("expected non-Arm-D sila_bin rejection")
		}
		writeAssignments(entries)

		_ = os.Chmod(privDir, 0o755)
		defer os.Chmod(privDir, 0o700)
		if _, err := LoadPrivateResumeAssignments(privDir, mfPath, skillPath, startPath, endPath, cleanSHA); err == nil {
			t.Fatal("expected non-0700 private dir rejection")
		}
	})

	t.Run("reject_symlink_private_file_and_intermediate_dir", func(t *testing.T) {
		targetDir := t.TempDir()
		target := filepath.Join(targetDir, "real.md")
		_ = os.WriteFile(target, prompt, 0o600)
		linkPath := filepath.Join(privDir, "prompts", "link.md")
		_ = os.Symlink(target, linkPath)
		defer os.Remove(linkPath)
		sym := append([]privateAssignmentEntry(nil), entries...)
		sym[0].PromptPath = "prompts/link.md"
		writeAssignments(sym)
		defer writeAssignments(entries)
		if _, err := LoadPrivateResumeAssignments(privDir, mfPath, skillPath, startPath, endPath, cleanSHA); err == nil {
			t.Fatal("expected symlink rejection")
		}

		dirLink := filepath.Join(privDir, "prompts_link")
		_ = os.Symlink(targetDir, dirLink)
		defer os.Remove(dirLink)
		inter := append([]privateAssignmentEntry(nil), entries...)
		inter[0].PromptPath = "prompts_link/real.md"
		writeAssignments(inter)
		if _, err := LoadPrivateResumeAssignments(privDir, mfPath, skillPath, startPath, endPath, cleanSHA); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("expected intermediate symlink dir rejection, got %v", err)
		}
	})
}

func TestResumeDriverLiveEnvOptIn(t *testing.T) {
	t.Setenv("SILA_RESUME_LIVE", "")
	if shouldRunLiveDriver() {
		t.Fatal("expected shouldRunLiveDriver() == false when unset")
	}
	t.Setenv("SILA_RESUME_LIVE", "1")
	if !shouldRunLiveDriver() {
		t.Fatal("expected shouldRunLiveDriver() == true when SILA_RESUME_LIVE=1")
	}
	cfg := resumeDriverConfig{
		PrivateDir: filepath.Join(t.TempDir(), "missing"), Phase: "run",
		ProtocolPath:  filepath.Join("..", "..", "docs", "resume-protocol.md"),
		ManifestPath:  filepath.Join("..", "..", "evals", "resume-cases.json"),
		SkillPath:     filepath.Join("..", "..", "evals", "resume-skill.md"),
		StartHookPath: filepath.Join("..", "..", "evals", "resume-start.sh"),
		EndHookPath:   filepath.Join("..", "..", "evals", "resume-end.sh"),
		Now:           time.Now().UTC(),
	}
	if _, err := validateApproval(cfg); err == nil {
		t.Fatal("expected missing approval.json error when SILA_RESUME_LIVE=1")
	}
}
