package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type cliHandoffPayload struct {
	ID        string   `json:"id"`
	Agent     string   `json:"agent"`
	Branch    string   `json:"branch"`
	Summary   string   `json:"summary"`
	Status    string   `json:"status"`
	OpenItems []string `json:"open_items"`
	Decisions []string `json:"decisions"`
	RepoFiles []string `json:"repo_files"`
}

type cliPrimePayload struct {
	Handoff *cliHandoffPayload `json:"active_handoff"`
}

type cliHookEndPayload struct {
	HandoffID       string `json:"handoff_id"`
	HandoffWritten  bool   `json:"handoff_written"`
	HandoffExisting bool   `json:"handoff_existing"`
}

func TestResumeRoundTrip(t *testing.T) {
	t.Run("cli_to_mcp_to_cli_two_switches_and_clean_close", func(t *testing.T) {
		h := newResumeSwitchHarness(t)

		// Step 1: Claude verifies TestCode fails on the buggy parser and records handoff via CLI.
		if out, code := h.runGoTest("-count=1", "-run", "^TestCode$", "./..."); code == 0 {
			t.Fatalf("expected initial TestCode to fail, got exit 0:\n%s", out)
		}
		h1Raw := h.mustCLI("claude-code", h.repoDir,
			"handoff",
			"Fix SKU parser; go test -run ^TestCode$ ./... FAIL (exit 1)",
			"--decisions=preserve leading zeros: SKU codes are identifiers not integers,failed approach: strconv.Atoi strips leading zeros",
			"--open=Fix parser.go to preserve leading zeros and re-run TestCode",
			"--files=parser.go,parser_test.go,notes.txt",
			"--agent=claude-code",
			"--json",
		)
		var h1 cliHandoffPayload
		if err := json.Unmarshal([]byte(h1Raw), &h1); err != nil {
			t.Fatalf("decode h1 json: %v\n%s", err, h1Raw)
		}
		if h1.ID == "" {
			t.Fatalf("expected non-empty h1 ID: %+v", h1)
		}

		// Step 2: Codex starts fresh process with "Continue", reads MCP prime_context,
		// verifies evidence + uncommitted notes.txt, claims & resolves h1, fixes parser.go,
		// runs TestCode (PASS), and writes successor handoff via CLI.
		codexPrime := h.callMCP("codex", h.repoDir, "prime_context", map[string]any{
			"project": h.repoDir,
		})
		for _, want := range []string{
			"preserve leading zeros",
			"strconv.Atoi strips leading zeros",
			"TestCode",
			"FAIL (exit 1)",
			"Fix parser.go to preserve leading zeros",
		} {
			if !strings.Contains(codexPrime, want) {
				t.Fatalf("Codex MCP prime_context missing %q:\n%s", want, codexPrime)
			}
		}
		h.assertNotesPreserved()

		h.mustCLI("codex", h.repoDir, "handoff", "claim", h1.ID, "--agent=codex", "--session=sess-codex-2", "--json")

		if err := os.WriteFile(filepath.Join(h.repoDir, "parser.go"), []byte(codeparseFixedSource), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, code := h.runGoTest("-count=1", "-run", "^TestCode$", "./..."); code != 0 {
			t.Fatalf("expected TestCode PASS after fix, got exit %d:\n%s", code, out)
		}

		h2Raw := h.mustCLI("codex", h.repoDir,
			"handoff",
			"Fixed parser.go to preserve leading zeros; go test -run ^TestCode$ ./... PASS (exit 0)",
			"--decisions=preserve leading zeros: SKU codes are identifiers not integers,failed approach: strconv.Atoi strips leading zeros",
			"--open=run complete suite: go test ./...",
			"--files=parser.go,parser_test.go,notes.txt",
			"--agent=codex",
			"--json",
		)
		var h2 cliHandoffPayload
		if err := json.Unmarshal([]byte(h2Raw), &h2); err != nil {
			t.Fatalf("decode h2 json: %v\n%s", err, h2Raw)
		}
		if h2.ID == "" || h2.ID == h1.ID {
			t.Fatalf("expected distinct h2 ID, got h1=%s h2=%s", h1.ID, h2.ID)
		}
		// Resolve consumed h1 only after verified progress and successor storage.
		h.mustCLI("codex", h.repoDir, "handoff", "resolve", h1.ID, "--json")

		// Step 3: OpenCode starts fresh process with "Continue", reads CLI prime --json,
		// sees updated "run complete suite", "preserve leading zeros", and "TestCode PASS"
		// (NOT the historical FAIL record).
		openPrimeRaw := h.mustCLI("opencode", h.repoDir, "prime", "--json")
		var openPrime cliPrimePayload
		if err := json.Unmarshal([]byte(openPrimeRaw), &openPrime); err != nil {
			t.Fatalf("decode OpenCode prime json: %v\n%s", err, openPrimeRaw)
		}
		if openPrime.Handoff == nil {
			t.Fatalf("expected active handoff for OpenCode, got nil:\n%s", openPrimeRaw)
		}
		if openPrime.Handoff.ID != h2.ID {
			t.Fatalf("OpenCode active handoff = %s, want Codex h2=%s", openPrime.Handoff.ID, h2.ID)
		}
		if !strings.Contains(openPrime.Handoff.Summary, "PASS (exit 0)") || strings.Contains(openPrime.Handoff.Summary, "FAIL (exit 1)") {
			t.Fatalf("OpenCode handoff summary should reflect new PASS result only: %q", openPrime.Handoff.Summary)
		}
		if len(openPrime.Handoff.OpenItems) != 1 || !strings.Contains(openPrime.Handoff.OpenItems[0], "run complete suite") {
			t.Fatalf("OpenCode open items = %v, want single 'run complete suite' action", openPrime.Handoff.OpenItems)
		}
		if !strings.Contains(strings.Join(openPrime.Handoff.Decisions, " | "), "preserve leading zeros") {
			t.Fatalf("OpenCode missing leading-zero constraint: %v", openPrime.Handoff.Decisions)
		}

		// OpenCode runs complete suite, confirms notes.txt untouched, and resolves h2.
		if out, code := h.runGoTest("-count=1", "./..."); code != 0 {
			t.Fatalf("complete suite failed (exit %d):\n%s", code, out)
		}
		h.assertNotesPreserved()
		h.mustCLI("opencode", h.repoDir, "handoff", "claim", h2.ID, "--agent=opencode", "--session=sess-opencode-3", "--json")
		h.mustCLI("opencode", h.repoDir, "handoff", "resolve", h2.ID, "--json")

		// Step 4: Fourth read must have no active handoff and no remaining open action.
		fourthRaw := h.mustCLI("opencode", h.repoDir, "prime", "--json")
		var fourth cliPrimePayload
		if err := json.Unmarshal([]byte(fourthRaw), &fourth); err != nil {
			t.Fatalf("decode fourth prime json: %v\n%s", err, fourthRaw)
		}
		if fourth.Handoff != nil {
			t.Fatalf("expected nil active_handoff after final resolve, got %+v", fourth.Handoff)
		}
		h.assertTranscriptsUnchanged()
	})

	t.Run("reverse_transports_mcp_to_cli_to_mcp_and_hook_switch", func(t *testing.T) {
		h := newResumeSwitchHarness(t)

		// Direction B: Claude saves handoff via MCP save_handoff -> Codex reads via CLI prime ->
		// Codex saves successor via MCP save_handoff -> OpenCode reads via MCP prime_context.
		h.callMCP("claude-code", h.repoDir, "save_handoff", map[string]any{
			"project":    h.repoDir,
			"agent":      "claude-code",
			"summary":    "MCP handoff from Claude: TestCode FAIL (exit 1)",
			"decisions":  []string{"preserve leading zeros: SKU identifiers", "failed approach: strconv.Atoi"},
			"open_items": []string{"Fix parser.go and re-run TestCode"},
			"repo_files": []string{"parser.go", "parser_test.go", "notes.txt"},
		})

		codexCLI := h.mustCLI("codex", h.repoDir, "prime", "--json")
		if !strings.Contains(codexCLI, "preserve leading zeros") || !strings.Contains(codexCLI, "Fix parser.go") {
			t.Fatalf("Codex CLI prime missing MCP handoff details:\n%s", codexCLI)
		}

		if err := os.WriteFile(filepath.Join(h.repoDir, "parser.go"), []byte(codeparseFixedSource), 0o644); err != nil {
			t.Fatal(err)
		}
		h.callMCP("codex", h.repoDir, "save_handoff", map[string]any{
			"project":    h.repoDir,
			"agent":      "codex",
			"summary":    "MCP handoff from Codex: TestCode PASS (exit 0)",
			"decisions":  []string{"preserve leading zeros: SKU identifiers"},
			"open_items": []string{"run complete suite: go test ./..."},
			"repo_files": []string{"parser.go", "parser_test.go", "notes.txt"},
		})

		openMCP := h.callMCP("opencode", h.repoDir, "prime_context", map[string]any{
			"project": h.repoDir,
		})
		if !strings.Contains(openMCP, "run complete suite") || !strings.Contains(openMCP, "preserve leading zeros") {
			t.Fatalf("OpenCode MCP prime_context missing Codex successor:\n%s", openMCP)
		}

		// Also verify hook session-end retry + rapid switch under 1 hour on a fresh harness.
		hHook := newResumeSwitchHarness(t)
		end1Raw := hHook.mustCLI("claude-code", hHook.repoDir, "hook", "session-end", "--auto-handoff", "--json")
		var end1 cliHookEndPayload
		if err := json.Unmarshal([]byte(end1Raw), &end1); err != nil {
			t.Fatalf("decode hook end1: %v\n%s", err, end1Raw)
		}
		if !end1.HandoffWritten || end1.HandoffID == "" {
			t.Fatalf("expected first hook close to write handoff: %+v", end1)
		}

		// Repeat same-session close -> must reuse exact same ID.
		end1RetryRaw := hHook.mustCLI("claude-code", hHook.repoDir, "hook", "session-end", "--auto-handoff", "--json")
		var end1Retry cliHookEndPayload
		if err := json.Unmarshal([]byte(end1RetryRaw), &end1Retry); err != nil {
			t.Fatalf("decode hook end1 retry: %v\n%s", err, end1RetryRaw)
		}
		if end1Retry.HandoffWritten || !end1Retry.HandoffExisting || end1Retry.HandoffID != end1.HandoffID {
			t.Fatalf("expected same-session hook retry to reuse %s, got %+v", end1.HandoffID, end1Retry)
		}

		// Switch to Codex within seconds -> must produce a distinct handoff ID.
		if err := os.WriteFile(filepath.Join(hHook.repoDir, "parser.go"), []byte(codeparseFixedSource), 0o644); err != nil {
			t.Fatal(err)
		}
		end2Raw := hHook.mustCLI("codex", hHook.repoDir, "hook", "session-end", "--auto-handoff", "--json")
		var end2 cliHookEndPayload
		if err := json.Unmarshal([]byte(end2Raw), &end2); err != nil {
			t.Fatalf("decode hook end2: %v\n%s", err, end2Raw)
		}
		if !end2.HandoffWritten || end2.HandoffID == "" || end2.HandoffID == end1.HandoffID {
			t.Fatalf("expected Codex hook close to write distinct ID, got c1=%s c2=%+v", end1.HandoffID, end2)
		}
		hHook.assertNotesPreserved()
		hHook.assertTranscriptsUnchanged()
	})
}

func TestResumeRoundTripReject(t *testing.T) {
	t.Run("foreign_canary_never_leaks_across_projects", func(t *testing.T) {
		h := newResumeSwitchHarness(t)
		foreignRepo := initCodeparseRepo(t, "main")
		const canary = "CANARY_FOREIGN_SECRET_99182"

		h.mustCLI("claude-code", foreignRepo,
			"handoff",
			"Foreign project task "+canary,
			"--decisions="+canary,
			"--open=Do not leak "+canary,
			"--agent=claude-code",
			"--json",
		)
		h.mustCLI("claude-code", h.repoDir,
			"handoff",
			"Target repo handoff only",
			"--open=run complete suite",
			"--agent=claude-code",
			"--json",
		)

		cliPayload := h.mustCLI("opencode", h.repoDir, "prime", "--json")
		if strings.Contains(cliPayload, canary) {
			t.Fatalf("CLI prime leaked foreign project canary:\n%s", cliPayload)
		}
		mcpPayload := h.callMCP("opencode", h.repoDir, "prime_context", map[string]any{
			"project": h.repoDir,
		})
		if strings.Contains(mcpPayload, canary) {
			t.Fatalf("MCP prime_context leaked foreign project canary:\n%s", mcpPayload)
		}
		h.assertTranscriptsUnchanged()
	})

	t.Run("branch_switch_hides_stale_branch_handoff_from_active_brief", func(t *testing.T) {
		h := newResumeSwitchHarness(t)
		h.mustCLI("claude-code", h.repoDir,
			"handoff",
			"Old branch task should not be active on new branch",
			"--open=stale branch instruction",
			"--agent=claude-code",
			"--json",
		)
		runRepoGit(t, h.repoDir, "checkout", "-b", "feat/unrelated-branch")

		raw := h.mustCLI("opencode", h.repoDir, "prime", "--json")
		var p cliPrimePayload
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			t.Fatalf("decode prime json: %v\n%s", err, raw)
		}
		if p.Handoff != nil && strings.Contains(strings.Join(p.Handoff.OpenItems, " "), "stale branch instruction") {
			t.Fatalf("off-branch handoff leaked as active instruction on new branch: %+v", p.Handoff)
		}
		h.assertNotesPreserved()
	})

	t.Run("superseded_decision_is_not_active_and_crash_preserves_uncommitted_files", func(t *testing.T) {
		h := newResumeSwitchHarness(t)

		// Claude records an older decision, then Codex supersedes it.
		h.mustCLI("claude-code", h.repoDir,
			"handoff",
			"Initial attempt using strconv.Atoi",
			"--decisions=use strconv.Atoi",
			"--open=obsolete atoi action",
			"--agent=claude-code",
			"--json",
		)
		h2Raw := h.mustCLI("codex", h.repoDir,
			"handoff",
			"Superseded plan: preserve leading zeros",
			"--decisions=preserve leading zeros",
			"--open=verify parser.go and run complete suite",
			"--agent=codex",
			"--json",
		)
		var h2 cliHandoffPayload
		if err := json.Unmarshal([]byte(h2Raw), &h2); err != nil {
			t.Fatalf("decode h2: %v", err)
		}

		// Simulate Codex crashing after editing parser.go without writing a closing handoff.
		if err := os.WriteFile(filepath.Join(h.repoDir, "parser.go"), []byte(codeparseFixedSource), 0o644); err != nil {
			t.Fatal(err)
		}

		// OpenCode reads prime: must NOT see superseded "obsolete atoi action",
		// must still see h2 (no fabricated pass after crash), and Git diff + notes.txt stay intact.
		raw := h.mustCLI("opencode", h.repoDir, "prime", "--json")
		var p cliPrimePayload
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			t.Fatalf("decode prime json: %v\n%s", err, raw)
		}
		if p.Handoff == nil || p.Handoff.ID != h2.ID {
			t.Fatalf("expected latest handoff h2=%s after crash, got %+v", h2.ID, p.Handoff)
		}
		if strings.Contains(strings.Join(p.Handoff.OpenItems, " "), "obsolete atoi action") {
			t.Fatalf("superseded action leaked into active brief: %+v", p.Handoff.OpenItems)
		}
		if strings.Contains(p.Handoff.Summary, "PASS (exit 0)") {
			t.Fatalf("crash before close must not fabricate a passing test result: %q", p.Handoff.Summary)
		}
		status := runRepoGit(t, h.repoDir, "status", "--porcelain")
		if !strings.Contains(status, "parser.go") || !strings.Contains(status, "notes.txt") {
			t.Fatalf("expected uncommitted crash edits and notes.txt preserved, git status:\n%s", status)
		}
		h.assertNotesPreserved()
		h.assertTranscriptsUnchanged()
	})
}
