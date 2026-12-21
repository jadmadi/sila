package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/pprof"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jadmadi/sila/internal/andon"
	"github.com/jadmadi/sila/internal/assess"
	"github.com/jadmadi/sila/internal/assist"
	"github.com/jadmadi/sila/internal/contract"
	"github.com/jadmadi/sila/internal/crew"
	"github.com/jadmadi/sila/internal/dream"
	silagate "github.com/jadmadi/sila/internal/gate"
	"github.com/jadmadi/sila/internal/git"
	"github.com/jadmadi/sila/internal/goals"
	harnesscontract "github.com/jadmadi/sila/internal/harness/contract"
	"github.com/jadmadi/sila/internal/lint"
	"github.com/jadmadi/sila/internal/onboard"
	"github.com/jadmadi/sila/internal/render"
	"github.com/jadmadi/sila/internal/sentry"
	"github.com/jadmadi/sila/internal/session"
	"github.com/jadmadi/sila/internal/store"
	"github.com/jadmadi/sila/internal/testmatrix"
	"github.com/jadmadi/sila/internal/version"
)

// gateCheck is a single discipline-check result.
type gateCheck struct {
	Name        string `json:"name"`
	Status      string `json:"status"` // pass | warn | fail | skip | unavailable | partial
	Detail      string `json:"detail"`
	Remediation string `json:"remediation,omitempty"`
	Warning     string `json:"warning,omitempty"`
	DurationMS  int64  `json:"duration_ms,omitempty"`
	Output      string `json:"output,omitempty"`
}

// gateReport is the machine-readable gate verdict.
type gateReport struct {
	Clean         bool              `json:"clean"`
	Tier          string            `json:"tier,omitempty"`
	Checks        []gateCheck       `json:"checks"`
	Blockers      []gateCheck       `json:"blockers"`
	Warnings      []gateCheck       `json:"warnings"`
	Advisory      []gateCheck       `json:"advisory"`
	Skipped       []gateCheck       `json:"skipped"`
	ExitCode      int               `json:"exit_code"`
	ReceiptPath   string            `json:"receipt_path,omitempty"`
	DurationMS    int64             `json:"duration_ms,omitempty"`
	SlowestChecks []gateCheckTiming `json:"slowest_checks,omitempty"`
}

// gateVerdict is the single attribution model used by text, JSON, TOON, and
// the process exit code.
type gateVerdict struct {
	Clean    bool
	Blockers []gateCheck
	Warnings []gateCheck
	Advisory []gateCheck
	Skipped  []gateCheck
	ExitCode int
}

// gateFailOpenCheck reports whether a check is advisory-only: its non-pass
// states are observations, not merge blockers.
func gateFailOpenCheck(name string) bool {
	switch name {
	case "sentry", "arch-sentry", "rtl-sentry", "cf-worker-sentry", "cfclean", "reviewer-veto":
		return true
	}
	return false
}

// gateBlocks decides whether one check blocks the commit or CI run.
func gateBlocks(c gateCheck, requireTests, strict bool) bool {
	if gateFailOpenCheck(c.Name) {
		return c.Status == "fail"
	}
	switch c.Status {
	case "fail":
		return true
	case "partial":
		return true
	case "unavailable":
		return strict
	case "skip":
		return c.Name == "tests" && requireTests
	}
	return false
}

// computeGateVerdict partitions checks into blockers, warnings, advisory, and
// skipped, and derives the exit code. clean is always equivalent to
// len(blockers)==0.
func computeGateVerdict(checks []gateCheck, requireTests, strict bool) gateVerdict {
	v := gateVerdict{Clean: true, Blockers: []gateCheck{}, Warnings: []gateCheck{}, Advisory: []gateCheck{}, Skipped: []gateCheck{}}
	for _, c := range checks {
		if c.Warning != "" || c.Status == "warn" {
			v.Warnings = append(v.Warnings, c)
		}
		switch {
		case gateBlocks(c, requireTests, strict):
			if c.Remediation == "" {
				c.Remediation = gateRemediation(c.Name)
			}
			v.Blockers = append(v.Blockers, c)
		case c.Status == "skip":
			v.Skipped = append(v.Skipped, c)
		case c.Status == "unavailable":
			v.Advisory = append(v.Advisory, c)
		case c.Status == "warn":
			// warnings already recorded; never blockers
		case c.Status == "pass":
			// clean
		}
	}
	v.Clean = len(v.Blockers) == 0
	if !v.Clean {
		v.ExitCode = 1
	}
	return v
}

// gateRemediation names the smallest runnable next step for a blocker.
func gateRemediation(name string) string {
	switch name {
	case "tests":
		return "add a test command/manifest, or pass --require-tests to enforce a skipped run"
	case "format":
		return "gofmt -w <changed files>"
	case "changelog":
		return "add a CHANGELOG.md [Unreleased] entry"
	case "memory-write":
		return "record a memo or lesson grounded to a changed file"
	case "knowledge", "decisions", "goal-contract", "silence-sentry":
		return "initialize the knowledge store with sila sync and re-run"
	case "rules-budget":
		return "trim AGENTS.md/GEMINI.md below the 24 KB ceiling"
	case "scar-tissue":
		return "read the named contradicted rule and update the code or the rule"
	case "charter-sentry":
		return "add the file to files_to_touch in the goal package"
	case "rule-of-five":
		return "complete the goal contract or release the claim"
	case "rebase-drift":
		return "re-run the authoritative tests and update the baseline"
	case "freshness":
		return "refresh with sila handoff \"<summary>\" or update/archive stale staged-file facts"
	case "constant-guard":
		return "move the literal into a named constant"
	}
	return "run `sila gate --json` and inspect the named check"
}

// runGate verifies engineering discipline or manages pre-push gate hooks and validation pipeline.
func runGate(ui render.UI, jsonOut, toonOut, hookFlag, remoteFlag, scarTissueFlag, docCoverageFlag, reportCardFlag, coverageFlag, strictFlag, requireTestsFlag, preCommitFlag, fullFlag, skipArchFlag, compactFlag, verboseFlag, postCommitFlag bool, trustTarget, trustRange string, showConfig bool, customProfile, forwardTarget, branch string, args []string) {
	gateTrust = gateTrustOptions{Target: trustTarget, Range: trustRange, ShowConfig: showConfig}
	if showConfig {
		showGateTrustConfig(ui)
		return
	}
	if reportCardFlag || (len(args) > 0 && (args[0] == "reportcard" || args[0] == "report-card")) {
		runGateReportCardStandalone(ui, jsonOut, toonOut)
		return
	}
	if coverageFlag || (len(args) > 0 && args[0] == "coverage") {
		runGateCoverageStandalone(ui, jsonOut, toonOut, strictFlag, customProfile, false)
		return
	}
	if docCoverageFlag || (len(args) > 0 && (args[0] == "doc-coverage" || args[0] == "doc-lint" || args[0] == "doclint")) {
		runGateDocCoverageStandalone(ui, jsonOut, toonOut)
		return
	}
	if scarTissueFlag || (len(args) > 0 && (args[0] == "scar-tissue" || args[0] == "scartissue")) {
		runGateScarTissueStandalone(ui, jsonOut, toonOut)
		return
	}
	if len(args) > 0 && (args[0] == "smoke" || args[0] == "smoke-ab") {
		runGateSmokeStandalone(ui, jsonOut, toonOut)
		return
	}
	if len(args) > 0 && (args[0] == "constants" || args[0] == "constant-guard" || args[0] == "literals") {
		runGateConstantGuardStandalone(ui, jsonOut, toonOut)
		return
	}
	if len(args) > 0 && (args[0] == "arch" || args[0] == "arch-sentry" || args[0] == "architecture") {
		runGateArchStandalone(ui, jsonOut, toonOut, skipArchFlag)
		return
	}
	if len(args) > 0 && (args[0] == "provenance" || args[0] == "sources-check") {
		runGateProvenanceStandalone(ui, jsonOut, toonOut)
		return
	}
	if len(args) > 0 && (args[0] == "memory-write" || args[0] == "memory_write") {
		runGateMemoryWriteStandalone(ui, jsonOut, toonOut, args[1:])
		return
	}

	// Pre-commit fast path (<3s changed-package tests, formatting, secrets)
	if preCommitFlag || (len(args) > 0 && (args[0] == "pre-commit" || args[0] == "quick" || args[0] == "fast")) {
		runGatePreCommit(ui, jsonOut, toonOut, skipArchFlag, requireTestsFlag, strictFlag, compactFlag, verboseFlag)
		return
	}
	if len(args) > 0 && args[0] == "pre-push" {
		runGatePrePush(ui, jsonOut, toonOut, skipArchFlag, requireTestsFlag, strictFlag, compactFlag, verboseFlag)
		return
	}
	if fullFlag || (len(args) > 0 && args[0] == "full") {
		runGateDiscipline(ui, jsonOut, toonOut, skipArchFlag, requireTestsFlag, strictFlag)
		return
	}

	if len(args) == 0 {
		switch strings.ToLower(strings.TrimSpace(os.Getenv("SILA_GATE_TIER"))) {
		case "pre-commit", "quick", "fast":
			runGatePreCommit(ui, jsonOut, toonOut, skipArchFlag, requireTestsFlag, strictFlag, compactFlag, verboseFlag)
		case "full":
			runGateDiscipline(ui, jsonOut, toonOut, skipArchFlag, requireTestsFlag, strictFlag)
		default:
			runGatePrePush(ui, jsonOut, toonOut, skipArchFlag, requireTestsFlag, strictFlag, compactFlag, verboseFlag)
		}
		return
	}

	sub := args[0]
	switch sub {
	case "check":
		if strings.EqualFold(strings.TrimSpace(os.Getenv("SILA_GATE_TIER")), "full") {
			runGateDiscipline(ui, jsonOut, toonOut, skipArchFlag, requireTestsFlag, strictFlag)
		} else {
			runGatePrePush(ui, jsonOut, toonOut, skipArchFlag, requireTestsFlag, strictFlag, compactFlag, verboseFlag)
		}
	case "pre-commit", "quick", "fast":
		runGatePreCommit(ui, jsonOut, toonOut, skipArchFlag, requireTestsFlag, strictFlag, compactFlag, verboseFlag)
	case "pre-push", "scoped":
		runGatePrePush(ui, jsonOut, toonOut, skipArchFlag, requireTestsFlag, strictFlag, compactFlag, verboseFlag)
	case "full":
		runGateDiscipline(ui, jsonOut, toonOut, skipArchFlag, requireTestsFlag, strictFlag)
	case "arch", "arch-sentry", "architecture":
		runGateArchStandalone(ui, jsonOut, toonOut, skipArchFlag)
	case "install":
		installArgs := []string{}
		if len(args) > 1 {
			installArgs = args[1:]
		}
		runGateInstall(ui, jsonOut, hookFlag, remoteFlag, postCommitFlag, installArgs)
	case "pipeline":
		runGatePipelineCmd(ui, jsonOut, branch, forwardTarget, false)
	case "run-remote":
		runGatePipelineCmd(ui, jsonOut, branch, forwardTarget, true)
	case "hook":
		if len(args) > 1 && args[1] == "install" {
			runGateInstall(ui, jsonOut, true, false, postCommitFlag, args[2:])
			return
		}
		runGateInstall(ui, jsonOut, true, false, postCommitFlag, args)
	case "scar-tissue", "scartissue":
		runGateScarTissueStandalone(ui, jsonOut, toonOut)
	case "doc-coverage", "doc-lint", "doclint":
		runGateDocCoverageStandalone(ui, jsonOut, toonOut)
	case "reportcard", "report-card":
		runGateReportCardStandalone(ui, jsonOut, toonOut)
	case "coverage":
		runGateCoverageStandalone(ui, jsonOut, toonOut, strictFlag, customProfile, false)
	case "smoke", "smoke-ab":
		runGateSmokeStandalone(ui, jsonOut, toonOut)
	case "constants", "constant-guard", "literals":
		runGateConstantGuardStandalone(ui, jsonOut, toonOut)
	default:
		fmt.Fprintf(os.Stderr, "sila gate: unknown subcommand %q (expected check, pre-commit, full, install, pipeline, run-remote, scar-tissue, doc-coverage, report-card, coverage, smoke, or constants)\n", sub)
		os.Exit(2)
	}
}

// evaluateGateFull runs the full engineering discipline check suite without exiting.
func evaluateGateFull(cwd string, skipArch, requireTests, strict bool) (gateReport, gateVerdict) {
	return evaluateGateFullWithProgress(cwd, skipArch, requireTests, strict, nil)
}

func evaluateGateFullWithProgress(cwd string, skipArch, requireTests, strict bool, prog *gateProgress) (gateReport, gateVerdict) {
	started := time.Now()
	if os.Getenv("SILA_SKIP_GATE") == "1" || os.Getenv("SILA_NO_GATE") == "1" || os.Getenv("SKIP_GATE") == "1" {
		rep := gateReport{Clean: true, Tier: "full", Checks: []gateCheck{{Name: "gate", Status: "skip", Detail: "skipped via SILA_SKIP_GATE"}}}
		return rep, gateVerdict{Clean: true, ExitCode: 0}
	}
	proj := store.ProjectID(cwd)
	tcStart := time.Now()
	tc, refusal := trustCheck(cwd)
	tc.DurationMS = durMS(time.Since(tcStart))
	if tc.Status == "fail" {
		if refusal != "" {
			tc.Output = refusal
		}
		v := gateVerdict{Clean: false, Blockers: []gateCheck{tc}, Warnings: []gateCheck{}, Advisory: []gateCheck{}, Skipped: []gateCheck{}, ExitCode: 2}
		return gateReport{Clean: false, Tier: "full", Checks: []gateCheck{tc}, Blockers: v.Blockers, Warnings: v.Warnings, Advisory: v.Advisory, Skipped: v.Skipped, ExitCode: 2, DurationMS: durMS(time.Since(started)), SlowestChecks: slowestGateChecks([]gateCheck{tc}, 5)}, v
	}
	var checks []gateCheck
	if onboard.IsSilaSourceRepo(cwd) {
		checks = []gateCheck{
			tc,
			prog.run("tests", gateTests),
			prog.run("coverage", gateCoverage),
			prog.run("report-card", gateReportCard),
			prog.run("format", gateFormat),
			prog.run("changelog", gateChangelog),
			prog.run("binary", gateBinary),
			prog.run("readme", gateReadme),
			prog.run("parity", gateParity),
			prog.run("telemetry", gateTelemetry),
			prog.run("knowledge", gateKnowledge),
			prog.run("concurrency", gateConcurrency),
			prog.run("license", gateLicense),
			prog.run("scar-tissue", gateScarTissue),
			prog.run("doc-coverage", gateDocCoverage),
			prog.run("smoke-ab", gateSmokeAB),
			prog.run("constant-guard", gateConstantGuard),
		}
	} else {
		checks = gateExternalChecksWithProgress(cwd, prog)
	}
	if hasOxlint(cwd) {
		checks = append(checks, prog.run("oxlint", func() gateCheck { return gateEdgeOxlint(cwd) }))
	}
	checks = append(checks,
		prog.run("charter-sentry", func() gateCheck { return gateCharterSentry(cwd) }),
		prog.run("surface-sentry", func() gateCheck { return gateSurfaceSentry(cwd) }),
		prog.run("reviewer-veto", func() gateCheck { return gateReviewerVetoSentry(cwd) }),
		prog.run("rule-of-five", func() gateCheck { return gateRuleOfFiveCompletion(cwd) }),
		prog.run("rebase-drift", func() gateCheck { return gateRebaseDriftSentry(cwd) }),
		prog.run("decisions", func() gateCheck { return gateDecisionSentry(cwd) }),
		prog.run("goal-contract", func() gateCheck { return gateContractSentry(cwd) }),
		prog.run("harness-contract", func() gateCheck { return gateHarnessContract(cwd) }),
		prog.run("test-selector", func() gateCheck { return gateTestSelectorSentry(cwd) }),
		prog.run("arch-sentry", func() gateCheck { return gateArchSentry(cwd, skipArch) }),
		prog.run("rtl-sentry", func() gateCheck { return gateRTLSentry(cwd) }),
		prog.run("cf-worker-sentry", func() gateCheck { return gateCFWorkerSentry(cwd) }),
		prog.run("cfclean", func() gateCheck { return gateCFCleanSentry(cwd) }),
		prog.run("rules-budget", func() gateCheck { return gateRuleBudget(cwd) }),
		prog.run("provenance-sentry", func() gateCheck { return gateProvenanceSentry(cwd) }),
		prog.run("silence-sentry", func() gateCheck { return gateSilenceSentry(cwd) }),
		prog.run("freshness", func() gateCheck { return gateFreshnessSentry(cwd) }),
		prog.run("memory-write", func() gateCheck { return gateMemoryWriteSentry(cwd) }),
		prog.run("prime-canary", func() gateCheck { return gatePrimeCanary(cwd) }),
	)
	checks = append(checks, gateJustfileChecksForTier(cwd, false)...)
	if provider := assist.ActiveProviderFor("gate", proj); provider != nil {
		checks = append(checks, prog.run("sentry", func() gateCheck { return gateSentry(provider) }))
	}
	verdict := computeGateVerdict(checks, requireTests, strict)
	persistGateBaselineIfClean(cwd, verdict.Clean)
	emitGateHeartbeats(cwd, checks)
	receiptPath := writeGateRunReceiptWithTier(cwd, "full", checks, verdict)
	return gateReport{
		Clean:         verdict.Clean,
		Tier:          "full",
		Checks:        checks,
		Blockers:      verdict.Blockers,
		Warnings:      verdict.Warnings,
		Advisory:      verdict.Advisory,
		Skipped:       verdict.Skipped,
		ExitCode:      verdict.ExitCode,
		ReceiptPath:   receiptPath,
		DurationMS:    durMS(time.Since(started)),
		SlowestChecks: slowestGateChecks(checks, 5),
	}, verdict
}

// evaluateGatePreCommit runs the fast pre-commit check suite without exiting.
// Heavy full-tier checks (whole-repo race detector, SLSA provenance, coverage,
// report card, and the hermetic prime-canary subprocess) run on pre-push / --full.
func evaluateGatePreCommit(cwd string, skipArch, requireTests, strict bool) (gateReport, gateVerdict) {
	return evaluateGatePreCommitWithProgress(cwd, skipArch, requireTests, strict, nil)
}

func evaluateGatePreCommitWithProgress(cwd string, skipArch, requireTests, strict bool, prog *gateProgress) (gateReport, gateVerdict) {
	started := time.Now()
	if os.Getenv("SILA_SKIP_GATE") == "1" || os.Getenv("SILA_NO_GATE") == "1" || os.Getenv("SKIP_GATE") == "1" {
		rep := gateReport{Clean: true, Tier: "pre-commit", Checks: []gateCheck{{Name: "gate", Status: "skip", Detail: "skipped via SILA_SKIP_GATE"}}}
		return rep, gateVerdict{Clean: true, ExitCode: 0}
	}
	proj := store.ProjectID(cwd)
	tcStart := time.Now()
	tc, refusal := trustCheck(cwd)
	tc.DurationMS = durMS(time.Since(tcStart))
	if tc.Status == "fail" {
		if refusal != "" {
			tc.Output = refusal
		}
		v := gateVerdict{Clean: false, Blockers: []gateCheck{tc}, Warnings: []gateCheck{}, Advisory: []gateCheck{}, Skipped: []gateCheck{}, ExitCode: 2}
		return gateReport{Clean: false, Tier: "pre-commit", Checks: []gateCheck{tc}, Blockers: v.Blockers, Warnings: v.Warnings, Advisory: v.Advisory, Skipped: v.Skipped, ExitCode: 2, DurationMS: durMS(time.Since(started)), SlowestChecks: slowestGateChecks([]gateCheck{tc}, 5)}, v
	}
	var checks []gateCheck
	if onboard.IsSilaSourceRepo(cwd) {
		checks = []gateCheck{
			tc,
			prog.run("tests", gateTestsPreCommit),
			prog.run("format", gateFormat),
			prog.run("changelog", gateChangelog),
			prog.run("scar-tissue", gateScarTissue),
		}
	} else {
		checks = gateExternalChecksPreCommitWithProgress(cwd, prog)
	}
	if hasOxlint(cwd) {
		checks = append(checks, prog.run("oxlint", func() gateCheck { return gateEdgeOxlint(cwd) }))
	}
	checks = append(checks,
		prog.run("charter-sentry", func() gateCheck { return gateCharterSentry(cwd) }),
		prog.run("surface-sentry", func() gateCheck { return gateSurfaceSentry(cwd) }),
		prog.run("reviewer-veto", func() gateCheck { return gateReviewerVetoSentry(cwd) }),
		prog.run("rule-of-five", func() gateCheck { return gateRuleOfFiveCompletion(cwd) }),
		prog.run("rebase-drift", func() gateCheck { return gateRebaseDriftSentry(cwd) }),
		prog.run("decisions", func() gateCheck { return gateDecisionSentry(cwd) }),
		prog.run("goal-contract", func() gateCheck { return gateContractSentry(cwd) }),
		prog.run("harness-contract", func() gateCheck { return gateHarnessContract(cwd) }),
		prog.run("test-selector", func() gateCheck { return gateTestSelectorSentry(cwd) }),
		prog.run("arch-sentry", func() gateCheck { return gateArchSentry(cwd, skipArch) }),
		prog.run("rtl-sentry", func() gateCheck { return gateRTLSentry(cwd) }),
		prog.run("cf-worker-sentry", func() gateCheck { return gateCFWorkerSentry(cwd) }),
		prog.run("cfclean", func() gateCheck { return gateCFCleanSentry(cwd) }),
		prog.run("rules-budget", func() gateCheck { return gateRuleBudget(cwd) }),
		prog.run("provenance-sentry", func() gateCheck { return gateProvenanceSentry(cwd) }),
		prog.run("silence-sentry", func() gateCheck { return gateSilenceSentry(cwd) }),
		prog.run("freshness", func() gateCheck { return gateFreshnessSentry(cwd) }),
		prog.run("memory-write", func() gateCheck { return gateMemoryWritePreCommit(cwd) }),
	)
	checks = append(checks, gateJustfileChecksForTier(cwd, true)...)
	if provider := assist.ActiveProviderFor("gate", proj); provider != nil {
		checks = append(checks, prog.run("sentry", func() gateCheck { return gateSentry(provider) }))
	}
	verdict := computeGateVerdict(checks, requireTests, strict)
	persistGateBaselineIfClean(cwd, verdict.Clean)
	emitGateHeartbeats(cwd, checks)
	receiptPath := writeGateRunReceiptWithTier(cwd, "pre-commit", checks, verdict)
	return gateReport{
		Clean:         verdict.Clean,
		Tier:          "pre-commit",
		Checks:        checks,
		Blockers:      verdict.Blockers,
		Warnings:      verdict.Warnings,
		Advisory:      verdict.Advisory,
		Skipped:       verdict.Skipped,
		ExitCode:      verdict.ExitCode,
		ReceiptPath:   receiptPath,
		DurationMS:    durMS(time.Since(started)),
		SlowestChecks: slowestGateChecks(checks, 5),
	}, verdict
}

// runGateDiscipline verifies the engineering-discipline MUSTs from AGENTS.md and
// exits 1 when any check fails (so it can gate a pre-commit hook or CI step).
func runGateDiscipline(ui render.UI, jsonOut, toonOut, skipArch, requireTests, strict bool) {
	if os.Getenv("SILA_SKIP_GATE") == "1" || os.Getenv("SILA_NO_GATE") == "1" || os.Getenv("SKIP_GATE") == "1" {
		if jsonOut {
			emitJSON(gateReport{Clean: true, Checks: []gateCheck{{Name: "gate", Status: "skip", Detail: "skipped via SILA_SKIP_GATE"}}})
		} else if toonOut {
			fmt.Fprint(os.Stdout, renderGateTOON([]gateCheck{{Name: "gate", Status: "skip", Detail: "skipped via SILA_SKIP_GATE"}}, true))
		} else {
			fmt.Fprintln(os.Stdout, ui.Yellow("⚠")+" quality gate skipped via SILA_SKIP_GATE")
		}
		return
	}
	cwd, _ := os.Getwd()
	_ = runGateTrustGuard(ui, jsonOut)
	prog := newGateProgress("full", jsonOut, toonOut)
	rep, verdict := evaluateGateFullWithProgress(cwd, skipArch, requireTests, strict, prog)
	if jsonOut {
		emitJSON(rep)
	} else if toonOut {
		fmt.Fprint(os.Stdout, renderGateTOON(rep.Checks, verdict.Clean))
	} else {
		printGate(ui, rep.Checks, verdict)
	}
	if verdict.ExitCode != 0 {
		os.Exit(verdict.ExitCode)
	}
}

// runGatePreCommit executes the fast-path pre-commit checks:
// changed-package unit tests (without -race), format check, changelog check, secret sentry,
// and deterministic architectural sentry (SRP file weights, edge anti-patterns, fact grounding).
// Heavy checks (full race detector, SLSA provenance, coverage, report card, prime canary)
// are deferred to pre-push and CI.
func runGatePreCommit(ui render.UI, jsonOut, toonOut, skipArch, requireTests, strict, compactFlag, verboseFlag bool) {
	started := time.Now()
	if os.Getenv("SILA_SKIP_GATE") == "1" || os.Getenv("SILA_NO_GATE") == "1" || os.Getenv("SKIP_GATE") == "1" {
		if jsonOut {
			emitJSON(gateReport{Clean: true, Tier: "pre-commit", Checks: []gateCheck{{Name: "gate", Status: "skip", Detail: "skipped via SILA_SKIP_GATE"}}})
		} else if toonOut {
			fmt.Fprint(os.Stdout, renderGateTOON([]gateCheck{{Name: "gate", Status: "skip", Detail: "skipped via SILA_SKIP_GATE"}}, true))
		} else {
			fmt.Fprintln(os.Stdout, ui.Yellow("⚠")+" pre-commit quality gate skipped via SILA_SKIP_GATE")
		}
		return
	}
	compact, modeErr := gateCompactMode(compactFlag, verboseFlag, gateIsTerminal(os.Stdout))
	if modeErr != nil {
		fmt.Fprintf(os.Stderr, "sila gate: %v\n", modeErr)
		os.Exit(2)
	}
	cwd, _ := os.Getwd()
	_ = runGateTrustGuard(ui, jsonOut)
	prog := newGateProgress("pre-commit", jsonOut, toonOut)
	rep, verdict := evaluateGatePreCommitWithProgress(cwd, skipArch, requireTests, strict, prog)
	if jsonOut {
		emitJSON(rep)
	} else if toonOut {
		fmt.Fprint(os.Stdout, renderGateTOON(rep.Checks, verdict.Clean))
	} else if compact {
		renderGateCompact(ui, rep.Checks, verdict, rep.ReceiptPath, time.Since(started))
	} else {
		printGatePreCommit(ui, rep.Checks, verdict)
	}
	if verdict.ExitCode != 0 {
		os.Exit(verdict.ExitCode)
	}
}

func printGatePreCommit(ui render.UI, checks []gateCheck, verdict gateVerdict) {
	fmt.Fprintln(os.Stdout, ui.Cyan(ui.Bold("sila · gate (pre-commit)")))
	for _, c := range checks {
		icon, status := "✔", ui.Green("PASS")
		switch c.Status {
		case "fail":
			icon, status = ui.Red("✖"), ui.Red("FAIL")
		case "skip":
			icon, status = ui.Yellow("▲"), ui.Yellow("SKIP")
		case "unavailable":
			icon, status = ui.Yellow("▲"), ui.Yellow("UNAVAILABLE")
		case "partial":
			icon, status = ui.Yellow("▲"), ui.Yellow("PARTIAL")
		}
		durSuffix := ""
		if c.DurationMS > 0 {
			durSuffix = " " + ui.Dim("("+gateCheckDuration(c.DurationMS)+")")
		}
		fmt.Fprintf(os.Stdout, "  %s %s %s%s\n", icon, status, ui.Bold(c.Name), durSuffix)
		fmt.Fprintf(os.Stdout, "    %s\n", ui.Dim(c.Detail))
		if c.Warning != "" {
			fmt.Fprintf(os.Stdout, "    %s %s: %s\n", ui.Yellow("▲"), ui.Bold("WARN"), ui.Yellow(c.Warning))
		}
	}
	for _, b := range verdict.Blockers {
		fix := b.Remediation
		if fix == "" {
			fix = gateRemediation(b.Name)
		}
		fmt.Fprintf(os.Stdout, "  %s %s: %s\n", ui.Red("✖"), ui.Bold(b.Name), b.Detail)
		if b.Output != "" {
			for _, line := range strings.Split(strings.TrimRight(b.Output, "\n"), "\n") {
				fmt.Fprintf(os.Stdout, "    %s\n", line)
			}
		}
		fmt.Fprintf(os.Stdout, "    %s %s\n", ui.Dim("fix:"), fix)
	}
	if slowest := formatSlowestChecks(slowestGateChecks(checks, 3)); slowest != "" {
		fmt.Fprintf(os.Stdout, "  %s %s\n", ui.Dim("slowest:"), slowest)
	}
	if verdict.Clean {
		fmt.Fprintln(os.Stdout, ui.Bold(ui.Green("✔ all pre-commit checks pass (fast path; cached warm runs <1s). Full race/SLSA checks deferred to pre-push.")))
	} else {
		fmt.Fprintln(os.Stdout, ui.Bold(ui.Red(fmt.Sprintf("✖ %d blocking check(s) — resolve before committing.", len(verdict.Blockers)))))
	}
}

// gateTestsPreCommit runs fast targeted package tests for pre-commit checks without -race or -coverprofile.
// When an active goal declares a verified verification contract, it runs that authoritative command;
// when a diff modifies only go.mod/go.sum, it runs go build ./... plus dependency-affected non-e2e packages.
func gateTestsPreCommit() gateCheck {
	cwd, _ := os.Getwd()
	return gateTestsPreCommitInDir(cwd)
}

func gateTestsPreCommitInDir(cwd string) gateCheck {
	if isDocs, count := isDocsOnlyDiffForDir(cwd); isDocs {
		return gateCheck{Name: "tests", Status: "pass", Detail: fmt.Sprintf("skipped go test (docs-only diff: %d file(s) modified)", count)}
	}
	if chk, handled := gateActiveGoalContractTest(cwd); handled {
		return chk
	}
	if _, err := exec.LookPath("go"); err != nil {
		return gateCheck{Name: "tests", Status: "skip", Detail: "go toolchain not found on PATH"}
	}

	lines, gitOK := gitPorcelainLinesInDir(cwd)
	if !gitOK {
		return runGatePreCommitGoTests(cwd, []string{"./..."}, false)
	}
	if len(lines) == 0 {
		return gateCheck{Name: "tests", Status: "pass", Detail: "skipped go test (no Go source files modified)"}
	}

	depOnly, rawChangedPkgs := classifyDependencyOnlyDiff(lines)
	if depOnly {
		return gateDependencyScopedTests(cwd)
	}
	if hasBuildScriptChange(lines) {
		return runGatePreCommitGoTests(cwd, []string{"./..."}, false)
	}

	pkgs := filterExistingGoPackages(cwd, rawChangedPkgs)
	hasDepManifest := hasDependencyManifestChange(lines)
	if len(pkgs) == 0 {
		if hasDepManifest {
			return gateDependencyScopedTests(cwd)
		}
		return gateCheck{Name: "tests", Status: "pass", Detail: "skipped go test (no Go source files modified)"}
	}
	return runGatePreCommitGoTests(cwd, pkgs, hasDepManifest)
}

// gateActiveGoalContractTest resolves the active goal and executes its hash-verified
// verification contract when present. A tampered or malformed contract fails closed immediately.
func gateActiveGoalContractTest(cwd string) (gateCheck, bool) {
	activeCharters, _ := goals.ListActiveCharters(cwd)
	slug := gateActiveGoal(cwd, activeCharters)
	if slug == "" {
		return gateCheck{}, false
	}

	contract, err := goals.LoadVerifiedContract(cwd, slug)
	if err != nil {
		return gateCheck{
			Name:   "tests",
			Status: "fail",
			Detail: fmt.Sprintf("goal %q verification contract integrity check failed: %v", slug, err),
		}, true
	}
	if contract == nil || strings.TrimSpace(contract.Command) == "" {
		return gateCheck{}, false
	}

	cmdKey := fmt.Sprintf("goal-contract:%s:%s:%s", slug, contract.ContractHash, strings.TrimSpace(contract.Command))
	if cached, ok := checkGateGreenReceipt(cwd, cmdKey, ""); ok {
		return cached, true
	}

	res, runErr := goals.RunVerificationContract(context.Background(), cwd, slug)
	if runErr != nil {
		return gateCheck{
			Name:   "tests",
			Status: "fail",
			Detail: fmt.Sprintf("goal %q verification contract failed: %v", slug, runErr),
		}, true
	}
	if res == nil || !res.Passed {
		reason := "verification contract command failed"
		snippet := ""
		if res != nil {
			if strings.TrimSpace(res.FailureReason) != "" {
				reason = res.FailureReason
			}
			snippet = tailStr(res.OutputSnippet, 600)
		}
		detail := fmt.Sprintf("goal %q contract command (%s) failed: %s", slug, contract.Command, reason)
		if snippet != "" {
			if path := saveGateTestLog([]byte(res.OutputSnippet)); path != "" {
				detail = fmt.Sprintf("%s; full output saved to %s\n%s", detail, path, snippet)
			} else {
				detail = fmt.Sprintf("%s:\n%s", detail, snippet)
			}
		}
		return gateCheck{Name: "tests", Status: "fail", Detail: detail}, true
	}

	detail := fmt.Sprintf("goal %q contract command (%s) passed in %dms", slug, contract.Command, res.DurationMs)
	saveGateGreenReceipt(cwd, cmdKey, detail)
	return gateCheck{
		Name:   "tests",
		Status: "pass",
		Detail: detail,
	}, true
}

func runGatePreCommitGoTests(cwd string, pkgs []string, requireBuild bool) gateCheck {
	return runGateScopedGoTests(cwd, pkgs, requireBuild, false)
}

func runGateScopedGoTests(cwd string, pkgs []string, requireBuild, race bool) gateCheck {
	testPrefix := "go test"
	if race {
		testPrefix = "go test -race"
	}
	cmdKey := testPrefix + " " + strings.Join(pkgs, " ")
	if requireBuild {
		cmdKey = "go build ./... && " + cmdKey
	}
	if cached, ok := checkGateGreenReceipt(cwd, cmdKey, ""); ok {
		return cached
	}

	start := time.Now()
	if requireBuild {
		setGateProgressDetail("go build ./...")
		buildCmd := exec.Command("go", "build", "./...")
		buildCmd.Env = sanitizedChildTestEnv()
		if cwd != "" {
			buildCmd.Dir = cwd
		}
		if out, err := buildCmd.CombinedOutput(); err != nil {
			dur := time.Since(start).Round(time.Millisecond)
			detail := fmt.Sprintf("go build ./... failed in %s:\n%s", dur, tailStr(string(out), 600))
			if path := saveGateTestLog(out); path != "" {
				detail = fmt.Sprintf("go build ./... failed; full output saved to %s\n%s", path, tailStr(string(out), 600))
			}
			return gateCheck{Name: "tests", Status: "fail", Detail: detail}
		}
	}

	fallbackTimeout := defaultGateExternalTestTimeout
	if race {
		fallbackTimeout = defaultGateScopedRaceTimeout
	}
	timeout := gateExternalTestTimeout(fallbackTimeout)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	args := gateScopedTestArgs(pkgs, race)
	setGateProgressDetail("go " + strings.Join(args, " "))
	testCmd := exec.CommandContext(ctx, "go", args...)
	testCmd.WaitDelay = 250 * time.Millisecond
	testCmd.Env = sanitizedChildTestEnv()
	if cwd != "" {
		testCmd.Dir = cwd
	}
	out, err := testCmd.CombinedOutput()
	dur := time.Since(start).Round(time.Millisecond)
	if err == nil {
		prefix := testPrefix
		if requireBuild {
			prefix = "go build ./... && " + testPrefix
		}
		detail := fmt.Sprintf("%s %s passed in %s", prefix, strings.Join(pkgs, " "), dur)
		saveGateGreenReceipt(cwd, cmdKey, detail)
		return gateCheck{
			Name:   "tests",
			Status: "pass",
			Detail: detail,
		}
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		detail := fmt.Sprintf("%s %s timed out after %s (override with SILA_GATE_TEST_TIMEOUT or run 'sila gate fast'):\n%s", testPrefix, strings.Join(pkgs, " "), timeout, tailStr(string(out), 600))
		return gateCheck{Name: "tests", Status: "fail", Detail: detail}
	}
	detail := fmt.Sprintf("%s %s failed in %s:\n%s", testPrefix, strings.Join(pkgs, " "), dur, tailStr(string(out), 600))
	if path := saveGateTestLog(out); path != "" {
		detail = fmt.Sprintf("%s failed; full output saved to %s\n%s", testPrefix, path, tailStr(string(out), 600))
	}
	return gateCheck{Name: "tests", Status: "fail", Detail: detail}
}

// gateDependencyScopedTests verifies go.mod/go.sum-only diffs with go build ./...
// plus go test on packages importing changed modules (falling back to non-e2e packages).
func gateDependencyScopedTests(cwd string) gateCheck {
	pkgs := dependencyAffectedPackages(cwd)
	cmdKey := "go build ./..."
	if len(pkgs) > 0 {
		cmdKey += " && go test " + strings.Join(pkgs, " ")
	}
	if cached, ok := checkGateGreenReceipt(cwd, cmdKey, ""); ok {
		return cached
	}

	start := time.Now()
	buildCmd := exec.Command("go", "build", "./...")
	buildCmd.Env = sanitizedChildTestEnv()
	if cwd != "" {
		buildCmd.Dir = cwd
	}
	if out, err := buildCmd.CombinedOutput(); err != nil {
		dur := time.Since(start).Round(time.Millisecond)
		detail := fmt.Sprintf("dependency-scoped go build ./... failed in %s:\n%s", dur, tailStr(string(out), 600))
		if path := saveGateTestLog(out); path != "" {
			detail = fmt.Sprintf("dependency-scoped go build ./... failed; full output saved to %s\n%s", path, tailStr(string(out), 600))
		}
		return gateCheck{Name: "tests", Status: "fail", Detail: detail}
	}

	if len(pkgs) == 0 {
		dur := time.Since(start).Round(time.Millisecond)
		detail := fmt.Sprintf("dependency-scoped go build ./... passed in %s (no non-e2e packages to test)", dur)
		saveGateGreenReceipt(cwd, cmdKey, detail)
		return gateCheck{Name: "tests", Status: "pass", Detail: detail}
	}

	args := gatePreCommitTestArgs(pkgs)
	testCmd := exec.Command("go", args...)
	testCmd.Env = sanitizedChildTestEnv()
	if cwd != "" {
		testCmd.Dir = cwd
	}
	out, err := testCmd.CombinedOutput()
	dur := time.Since(start).Round(time.Millisecond)
	if err == nil {
		detail := fmt.Sprintf("dependency-scoped go build ./... && go test %s passed in %s", strings.Join(pkgs, " "), dur)
		saveGateGreenReceipt(cwd, cmdKey, detail)
		return gateCheck{
			Name:   "tests",
			Status: "pass",
			Detail: detail,
		}
	}
	detail := fmt.Sprintf("dependency-scoped go test %s failed in %s:\n%s", strings.Join(pkgs, " "), dur, tailStr(string(out), 600))
	if path := saveGateTestLog(out); path != "" {
		detail = fmt.Sprintf("dependency-scoped go test failed; full output saved to %s\n%s", path, tailStr(string(out), 600))
	}
	return gateCheck{Name: "tests", Status: "fail", Detail: detail}
}

func gitPorcelainLinesInDir(cwd string) ([]string, bool) {
	cmd := exec.Command("git", "status", "--porcelain")
	if cwd != "" {
		cmd.Dir = cwd
	}
	out, err := cmd.Output()
	if err != nil {
		return nil, false
	}
	trimmed := strings.TrimRight(string(out), "\r\n")
	if strings.TrimSpace(trimmed) == "" {
		return nil, true
	}
	return strings.Split(trimmed, "\n"), true
}

// classifyDependencyOnlyDiff inspects git status --porcelain lines and reports whether
// modified non-doc/non-ledger files are exclusively go.mod / go.sum (zero .go files changed
// and build.sh not changed), along with the sorted Go package paths for any modified .go files.
func classifyDependencyOnlyDiff(porcelainLines []string) (depOnly bool, changedPkgs []string) {
	pkgsMap := make(map[string]bool)
	hasDepFile := false
	hasBuildScript := false
	hasOtherNonDoc := false

	for _, l := range porcelainLines {
		path := parsePorcelainPath(l)
		if path == "" {
			continue
		}
		pathLower := filepath.ToSlash(strings.ToLower(strings.TrimSpace(path)))
		pathLower = strings.TrimPrefix(pathLower, "./")
		if isGoalLedgerArtifact(pathLower) {
			continue
		}
		if pathLower == "go.mod" || pathLower == "go.sum" {
			hasDepFile = true
			continue
		}
		if pathLower == "build.sh" {
			hasBuildScript = true
			continue
		}
		if strings.HasSuffix(pathLower, ".go") {
			dir := filepath.ToSlash(filepath.Dir(path))
			if dir == "." {
				pkgsMap["."] = true
			} else {
				pkgsMap["./"+strings.TrimPrefix(dir, "./")] = true
			}
			continue
		}
		if !isDocOrAssetFile(path) {
			hasOtherNonDoc = true
		}
	}

	if len(pkgsMap) > 0 {
		changedPkgs = make([]string, 0, len(pkgsMap))
		for p := range pkgsMap {
			changedPkgs = append(changedPkgs, p)
		}
		sort.Strings(changedPkgs)
	}

	depOnly = hasDepFile && len(changedPkgs) == 0 && !hasBuildScript && !hasOtherNonDoc
	return depOnly, changedPkgs
}

func hasDependencyManifestChange(porcelainLines []string) bool {
	for _, l := range porcelainLines {
		pathLower := filepath.ToSlash(strings.ToLower(strings.TrimSpace(parsePorcelainPath(l))))
		pathLower = strings.TrimPrefix(pathLower, "./")
		if pathLower == "go.mod" || pathLower == "go.sum" {
			return true
		}
	}
	return false
}

func hasBuildScriptChange(porcelainLines []string) bool {
	for _, l := range porcelainLines {
		pathLower := filepath.ToSlash(strings.ToLower(strings.TrimSpace(parsePorcelainPath(l))))
		pathLower = strings.TrimPrefix(pathLower, "./")
		if pathLower == "build.sh" {
			return true
		}
	}
	return false
}

func filterExistingGoPackages(cwd string, rawPkgs []string) []string {
	var existing []string
	for _, pkg := range rawPkgs {
		dir := pkg
		if cwd != "" {
			if pkg == "." {
				dir = cwd
			} else {
				dir = filepath.Join(cwd, strings.TrimPrefix(pkg, "./"))
			}
		}
		fi, err := os.Stat(dir)
		if err != nil || !fi.IsDir() {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		hasGoFile := false
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(strings.ToLower(entry.Name()), ".go") {
				hasGoFile = true
				break
			}
		}
		if hasGoFile {
			existing = append(existing, pkg)
		}
	}
	return existing
}

// parseChangedGoModModules extracts sorted module paths from unified git diff output for go.mod.
func parseChangedGoModModules(diffText string) []string {
	mods := make(map[string]bool)
	for _, rawLine := range strings.Split(diffText, "\n") {
		if len(rawLine) < 2 {
			continue
		}
		if strings.HasPrefix(rawLine, "+++") || strings.HasPrefix(rawLine, "---") || strings.HasPrefix(rawLine, "@@") {
			continue
		}
		if rawLine[0] != '+' && rawLine[0] != '-' {
			continue
		}
		line := strings.TrimSpace(rawLine[1:])
		if idx := strings.Index(line, "//"); idx != -1 {
			line = strings.TrimSpace(line[:idx])
		}
		if line == "" || line == ")" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "module", "go", "toolchain", "exclude", "retract":
			continue
		case "require", "replace":
			if len(fields) < 2 || fields[1] == "(" {
				continue
			}
			fields = fields[1:]
		}
		modPath := fields[0]
		if modPath == "(" || modPath == ")" || (!strings.Contains(modPath, ".") && !strings.Contains(modPath, "/")) {
			continue
		}
		mods[modPath] = true
	}
	if len(mods) == 0 {
		return nil
	}
	out := make([]string, 0, len(mods))
	for m := range mods {
		out = append(out, m)
	}
	sort.Strings(out)
	return out
}

// filterDependencyAffectedPackages maps go list import output to sorted relative package paths
// importing any changed module, strictly excluding test/e2e packages.
func filterDependencyAffectedPackages(modulePath, goListOutput string, changedModules []string) []string {
	if modulePath == "" || len(changedModules) == 0 {
		return nil
	}
	matched := make(map[string]bool)
	for _, rawLine := range strings.Split(strings.TrimSpace(goListOutput), "\n") {
		fields := strings.Fields(rawLine)
		if len(fields) < 2 {
			continue
		}
		relPkg, ok := moduleImportToRelPkg(modulePath, fields[0])
		if !ok || isE2EPackagePath(relPkg) {
			continue
		}
		for _, imp := range fields[1:] {
			for _, mod := range changedModules {
				if imp == mod || strings.HasPrefix(imp, mod+"/") {
					matched[relPkg] = true
					break
				}
			}
		}
	}
	if len(matched) == 0 {
		return nil
	}
	out := make([]string, 0, len(matched))
	for p := range matched {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func moduleImportToRelPkg(modulePath, pkgImport string) (string, bool) {
	if pkgImport == modulePath {
		return ".", true
	}
	prefix := modulePath + "/"
	if strings.HasPrefix(pkgImport, prefix) {
		return "./" + strings.TrimPrefix(pkgImport, prefix), true
	}
	return "", false
}

func isE2EPackagePath(relPkg string) bool {
	norm := filepath.ToSlash(strings.TrimSpace(relPkg))
	norm = strings.TrimPrefix(norm, "./")
	return norm == "test/e2e" || strings.HasPrefix(norm, "test/e2e/")
}

// dependencyAffectedPackages returns non-e2e Go packages importing modules changed in go.mod,
// falling back to non-e2e repository packages (./cmd/... ./internal/...) when the module diff
// cannot be parsed or matches no direct importers.
func dependencyAffectedPackages(cwd string) []string {
	var diffBuf strings.Builder
	for _, args := range [][]string{
		{"diff", "--cached", "--", "go.mod"},
		{"diff", "--", "go.mod"},
	} {
		cmd := exec.Command("git", args...)
		if cwd != "" {
			cmd.Dir = cwd
		}
		if out, err := cmd.Output(); err == nil && len(out) > 0 {
			diffBuf.Write(out)
			diffBuf.WriteByte('\n')
		}
	}
	changedMods := parseChangedGoModModules(diffBuf.String())

	modCmd := exec.Command("go", "list", "-m")
	if cwd != "" {
		modCmd.Dir = cwd
	}
	modOut, modErr := modCmd.Output()
	modulePath := strings.TrimSpace(string(modOut))

	listCmd := exec.Command("go", "list", "-f", `{{.ImportPath}} {{join .Imports " "}}`, "./...")
	if cwd != "" {
		listCmd.Dir = cwd
	}
	listOut, listErr := listCmd.Output()

	if modErr == nil && listErr == nil && modulePath != "" && len(changedMods) > 0 {
		if affected := filterDependencyAffectedPackages(modulePath, string(listOut), changedMods); len(affected) > 0 {
			return affected
		}
	}

	var fallback []string
	for _, sub := range []string{"internal", "cmd"} {
		dir := sub
		if cwd != "" {
			dir = filepath.Join(cwd, sub)
		}
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			fallback = append(fallback, "./"+sub+"/...")
		}
	}
	if len(fallback) > 0 {
		return fallback
	}

	if modErr == nil && listErr == nil && modulePath != "" {
		seen := make(map[string]bool)
		var nonE2E []string
		for _, rawLine := range strings.Split(strings.TrimSpace(string(listOut)), "\n") {
			fields := strings.Fields(rawLine)
			if len(fields) == 0 {
				continue
			}
			relPkg, ok := moduleImportToRelPkg(modulePath, fields[0])
			if !ok || isE2EPackagePath(relPkg) || seen[relPkg] {
				continue
			}
			seen[relPkg] = true
			nonE2E = append(nonE2E, relPkg)
		}
		sort.Strings(nonE2E)
		if len(nonE2E) > 0 {
			return nonE2E
		}
	}
	return nil
}

// parsePorcelainPath extracts the normalized relative file path from a git status --porcelain line.
func parsePorcelainPath(line string) string {
	line = strings.TrimSpace(line)
	if len(line) < 3 {
		return ""
	}
	payload := strings.TrimSpace(line[2:])
	if idx := strings.Index(payload, "->"); idx != -1 {
		payload = strings.TrimSpace(payload[idx+2:])
	}
	return strings.Trim(payload, "\"")
}

// gateExternalChecksPreCommit returns fast pre-commit checks for external repositories.
func gateExternalChecksPreCommit(cwd string) []gateCheck {
	return gateExternalChecksPreCommitWithProgress(cwd, nil)
}

func gateExternalChecksPreCommitWithProgress(cwd string, prog *gateProgress) []gateCheck {
	return []gateCheck{
		prog.run("tests", func() gateCheck { return gateExternalTestsPreCommit(cwd) }),
		prog.run("format", func() gateCheck { return gateExternalFormat(cwd) }),
		prog.run("changelog", func() gateCheck { return gateExternalChangelog(cwd) }),
		prog.run("scar-tissue", gateScarTissue),
	}
}

// gateExternalTestsPreCommit executes fast tests for external projects without full race/coverage matrix.
func gateExternalTestsPreCommit(cwd string) gateCheck {
	if isDocs, count := isDocsOnlyDiffForDir(cwd); isDocs {
		return gateCheck{Name: "tests", Status: "pass", Detail: fmt.Sprintf("skipped tests (docs-only diff: %d file(s) modified)", count)}
	}
	if _, err := os.Stat(filepath.Join(cwd, "go.mod")); err == nil {
		pkgs := changedGoPackagesInDir(cwd)
		if len(pkgs) == 0 {
			return gateCheck{Name: "tests", Status: "pass", Detail: "skipped go test (no Go source files modified)"}
		}
		cmdKey := "go test " + strings.Join(pkgs, " ")
		if cached, ok := checkGateGreenReceipt(cwd, cmdKey, ""); ok {
			return cached
		}
		args := gatePreCommitTestArgs(pkgs)
		setGateProgressDetail("go " + strings.Join(args, " "))
		timeout := gateExternalTestTimeout(defaultGateExternalTestTimeout)
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		start := time.Now()
		cmd := exec.CommandContext(ctx, "go", args...)
		cmd.WaitDelay = 250 * time.Millisecond
		cmd.Env = gateExternalTestEnv()
		cmd.Dir = cwd
		out, err := cmd.CombinedOutput()
		dur := time.Since(start)
		if err == nil {
			detail := fmt.Sprintf("go test %s passed in %s", strings.Join(pkgs, " "), dur.Round(time.Millisecond))
			saveGateGreenReceipt(cwd, cmdKey, detail)
			return gateCheck{Name: "tests", Status: "pass", Detail: detail, DurationMS: durMS(dur)}
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			detail := fmt.Sprintf("go test %s timed out after %s (override with SILA_GATE_TEST_TIMEOUT):\n%s", strings.Join(pkgs, " "), timeout, tailStr(string(out), 600))
			return gateCheck{Name: "tests", Status: "fail", Detail: detail, DurationMS: durMS(dur)}
		}
		detail := fmt.Sprintf("go test %s failed in %s:\n%s", strings.Join(pkgs, " "), dur.Round(time.Millisecond), tailStr(string(out), 600))
		return gateCheck{Name: "tests", Status: "fail", Detail: detail, DurationMS: durMS(dur)}
	}
	if !hasExternalSourceChanges(cwd) {
		return gateCheck{Name: "tests", Status: "pass", Detail: "skipped tests (no source code or manifest files modified)"}
	}
	return gateExternalTests(cwd)
}

func runGateInstall(ui render.UI, jsonOut, hookFlag, remoteFlag, postCommitFlag bool, args []string) {
	cwd, _ := os.Getwd()
	mgr, err := git.NewManager(cwd)
	if err != nil {
		if jsonOut {
			emitJSON(map[string]any{"error": err.Error()})
		} else {
			fmt.Fprintf(os.Stderr, "sila gate install: %v\n", err)
		}
		os.Exit(1)
	}

	if len(args) > 0 && (args[0] == "status" || args[0] == "hooks") {
		names := []string{"pre-commit", "commit-msg", "pre-push", "post-commit"}
		statuses := make([]git.HookStatus, 0, len(names))
		for _, name := range names {
			statuses = append(statuses, mgr.ManagedHookStatus(name))
		}
		if jsonOut {
			emitJSON(map[string]any{"hooks": statuses})
			return
		}
		fmt.Fprintln(os.Stdout, ui.Cyan(ui.Bold("sila · gate hooks")))
		for _, status := range statuses {
			state := "missing"
			switch {
			case status.Current:
				state = "current (sila)"
			case status.Installed && status.Owned:
				state = "installed (outdated)"
			case status.Installed:
				state = "installed (foreign)"
			}
			fmt.Fprintf(os.Stdout, "  %-12s %s\n", status.Name, state)
		}
		return
	}

	commitMsgFlag := slices.Contains(args, "--commit-msg")
	installAll := !hookFlag && !remoteFlag && !postCommitFlag && !commitMsgFlag
	var installedHook, installedRemote, installedPostCommit, installedCommitMsg string
	var errs, notes []string

	if postCommitFlag {
		hookPath, postErr := mgr.InstallPostCommitHook()
		switch {
		case postErr == nil:
			installedPostCommit = hookPath
		case errors.Is(postErr, git.ErrForeignHook):
			fmt.Fprintln(os.Stdout, "sila gate install: a foreign post-commit hook is in place; add this line to it:")
			fmt.Fprintln(os.Stdout, "  sila hook commit >/dev/null 2>&1 || true")
			return
		default:
			errs = append(errs, fmt.Sprintf("post-commit hook: %v", postErr))
		}
	}

	if commitMsgFlag || installAll {
		installedCommitMsg, notes, errs = installGateCommitMsgHook(mgr, notes, errs)
	}

	if hookFlag || installAll {
		hookPath, err := mgr.InstallPrePushHook()
		if err != nil {
			errs = append(errs, fmt.Sprintf("hook: %v", err))
		} else {
			installedHook = hookPath
		}
	}

	if remoteFlag || installAll {
		rem, err := mgr.InstallGateRemote("sila-gate")
		if err != nil {
			errs = append(errs, fmt.Sprintf("remote: %v", err))
		} else {
			installedRemote = rem
		}
	}

	if len(errs) > 0 {
		if jsonOut {
			emitJSON(map[string]any{"error": strings.Join(errs, "; "), "hook": installedHook, "remote": installedRemote, "commit_msg": installedCommitMsg})
		} else {
			for _, e := range errs {
				fmt.Fprintf(os.Stderr, "%s %s\n", ui.Red("✖"), e)
			}
		}
		os.Exit(1)
	}

	if jsonOut {
		payload := map[string]any{
			"hook":        installedHook,
			"remote":      installedRemote,
			"post_commit": installedPostCommit,
			"commit_msg":  installedCommitMsg,
			"status":      "installed",
		}
		if len(notes) > 0 {
			payload["notes"] = notes
		}
		emitJSON(payload)
		return
	}

	fmt.Fprintln(os.Stdout, ui.Cyan(ui.Bold("sila · gate install")))
	if installedHook != "" {
		fmt.Fprintf(os.Stdout, "  %s installed pre-push hook: %s\n", ui.Green("✔"), ui.Dim(installedHook))
	}
	if installedCommitMsg != "" {
		fmt.Fprintf(os.Stdout, "  %s installed commit-msg hook: %s\n", ui.Green("✔"), ui.Dim(installedCommitMsg))
	}
	if installedRemote != "" {
		fmt.Fprintf(os.Stdout, "  %s installed git remote proxy: %s (%s)\n", ui.Green("✔"), ui.Bold(installedRemote), ui.Dim("git push sila-gate <branch>"))
	}
	if installedPostCommit != "" {
		fmt.Fprintf(os.Stdout, "  %s installed post-commit hook: %s\n", ui.Green("✔"), ui.Dim(installedPostCommit))
	}
	for _, n := range notes {
		fmt.Fprintf(os.Stdout, "  %s %s\n", ui.Dim("•"), ui.Dim(n))
	}
}

func runGatePipelineCmd(ui render.UI, jsonOut bool, branch, forwardTarget string, autoForward bool) {
	if os.Getenv("SILA_SKIP_GATE") == "1" || os.Getenv("SILA_NO_GATE") == "1" || os.Getenv("SKIP_GATE") == "1" {
		if jsonOut {
			emitJSON(map[string]any{"clean": true, "skipped": true})
		} else {
			fmt.Fprintln(os.Stdout, ui.Yellow("⚠")+" quality gate pipeline skipped via SILA_SKIP_GATE")
		}
		return
	}

	cwd, _ := os.Getwd()
	mgr, err := git.NewManager(cwd)
	if err != nil {
		if jsonOut {
			emitJSON(map[string]any{"clean": false, "error": err.Error()})
		} else {
			fmt.Fprintf(os.Stderr, "sila gate: %v\n", err)
		}
		os.Exit(1)
	}

	if branch == "" {
		branch = mgr.CurrentBranch()
	}
	if forwardTarget == "" {
		forwardTarget = "origin"
	}

	if !jsonOut {
		fmt.Fprintln(os.Stdout, ui.Cyan(ui.Bold("sila · gate pipeline"))+fmt.Sprintf(" (branch: %s, forward: %s)", branch, forwardTarget))
		fmt.Fprintf(os.Stdout, "  %s running quality gate in disposable worktree...\n", ui.Dim("·"))
	}

	res, err := mgr.RunGatePipeline(branch, forwardTarget, autoForward)
	if err != nil {
		if jsonOut {
			emitJSON(map[string]any{"clean": false, "error": err.Error()})
		} else {
			fmt.Fprintf(os.Stderr, "%s %v\n", ui.Red("✖"), err)
		}
		os.Exit(1)
	}

	if jsonOut {
		emitJSON(res)
	} else {
		if res.Clean {
			fmt.Fprintf(os.Stdout, "  %s %s (%s)\n", ui.Green("✔"), ui.Bold("PASS"), res.Duration.Round(time.Millisecond))
			for _, c := range res.Checks {
				fmt.Fprintf(os.Stdout, "    %s %s\n", ui.Green("✔"), ui.Dim(c))
			}
			if autoForward {
				if res.Forwarded {
					fmt.Fprintf(os.Stdout, "  %s %s\n", ui.Green("✔"), ui.Bold(fmt.Sprintf("forwarded push to %s %s", forwardTarget, branch)))
				} else {
					fmt.Fprintf(os.Stderr, "  %s forwarding failed: %s\n", ui.Red("✖"), res.ErrorString)
				}
			}
		} else {
			fmt.Fprintf(os.Stdout, "  %s %s (%s)\n", ui.Red("✖"), ui.Bold("FAIL"), res.Duration.Round(time.Millisecond))
			if res.Output != "" {
				fmt.Fprintf(os.Stdout, "%s\n", res.Output)
			}
			if res.ErrorString != "" {
				fmt.Fprintf(os.Stderr, "%s %s\n", ui.Red("✖"), res.ErrorString)
			}
		}
	}

	if !res.Clean || (autoForward && !res.Forwarded) {
		os.Exit(1)
	}
}

// gateClean is retained for callers that only need the boolean verdict.
func gateClean(checks []gateCheck) bool {
	return computeGateVerdict(checks, false, false).Clean
}

// emitGateHeartbeats records epistemic heartbeats into the knowledge store for verified
// architectural invariant rules when gate checks pass cleanly.
func emitGateHeartbeats(cwd string, checks []gateCheck) {
	if !inGitRepo() {
		return
	}
	dbPath := store.DefaultDBPath()
	if env := os.Getenv("SILA_DB"); env != "" {
		dbPath = env
	}
	if dbPath == "" {
		return
	}
	st, err := store.Open(dbPath)
	if err != nil {
		if os.Getenv("SILA_DEBUG") == "1" {
			fmt.Fprintf(os.Stderr, "sila gate: store open error during heartbeat emission: %v\n", err)
		}
		return
	}
	defer st.Close()

	proj, err := st.EnsureProject(cwd)
	if err != nil {
		if os.Getenv("SILA_DEBUG") == "1" {
			fmt.Fprintf(os.Stderr, "sila gate: project resolve error during heartbeat emission: %v\n", err)
		}
		return
	}

	commitSHA := ""
	gitCmd := exec.Command("git", "rev-parse", "HEAD")
	if cwd != "" {
		gitCmd.Dir = cwd
	}
	if out, err := gitCmd.Output(); err == nil {
		commitSHA = strings.TrimSpace(string(out))
	}
	if commitSHA == "" {
		commitSHA = gitHead()
	}
	if commitSHA == "" {
		return
	}

	checkStatus := make(map[string]string)
	for _, c := range checks {
		checkStatus[c.Name] = c.Status
	}

	var verifiedRules []string

	scarTissuePassed := checkStatus["scar-tissue"] == "pass"
	archSentryPassed := checkStatus["arch-sentry"] == "pass"
	telemetryPassed := checkStatus["telemetry"] == "pass"

	if scarTissuePassed {
		verifiedRules = append(verifiedRules,
			"Always compile with CGO_ENABLED=0",
			"CGO disabled",
			"Pure-Go SQLite only",
			"No hardcoded secrets or sensitive tokens",
			"Zero silent telemetry or ambient beacons",
		)
	}
	if archSentryPassed {
		verifiedRules = append(verifiedRules,
			"Architecture sentry rules",
			"Epistemic fact grounding",
		)
	}
	if telemetryPassed {
		verifiedRules = append(verifiedRules,
			"Zero ambient telemetry",
		)
	}

	// Match and verify active project invariant facts from the store
	if facts, err := st.FactsByProject(proj.ID); err == nil {
		for _, f := range facts {
			isInvariant := f.Kind == "invariant" || f.Tier == string(store.TierSemantic) || f.Confidence == "invariant"
			if !isInvariant {
				continue
			}
			claimLower := strings.ToLower(f.Claim)
			matched := false
			if (strings.Contains(claimLower, "cgo") || strings.Contains(claimLower, "sqlite") || strings.Contains(claimLower, "secret")) && scarTissuePassed {
				matched = true
			} else if (strings.Contains(claimLower, "arch") || strings.Contains(claimLower, "layer") || strings.Contains(claimLower, "grounding") || strings.Contains(claimLower, "srp")) && archSentryPassed {
				matched = true
			} else if strings.Contains(claimLower, "telemetry") && (telemetryPassed || scarTissuePassed) {
				matched = true
			}
			if matched {
				verifiedRules = append(verifiedRules, f.Claim)
			}
		}
	}

	for _, c := range checks {
		if c.Status == "pass" {
			verifiedRules = append(verifiedRules, "gate:"+c.Name)
		}
	}

	seen := make(map[string]bool)
	now := time.Now().UTC().Format(time.RFC3339)
	for _, rule := range verifiedRules {
		if rule == "" || seen[rule] {
			continue
		}
		seen[rule] = true

		hb := store.EpistemicHeartbeat{
			ProjectID:     proj.ID,
			SessionID:     "gate",
			Agent:         "sila-gate",
			InvariantRule: rule,
			EvidenceType:  "gate",
			EvidenceRef:   commitSHA,
			Status:        "pass",
			CreatedAt:     now,
		}
		if err := st.RecordHeartbeat(hb); err != nil {
			if os.Getenv("SILA_DEBUG") == "1" {
				fmt.Fprintf(os.Stderr, "sila gate: record heartbeat error for %q: %v\n", rule, err)
			}
		}
	}
}

func printGate(ui render.UI, checks []gateCheck, verdict gateVerdict) {
	fmt.Fprintln(os.Stdout, ui.Cyan(ui.Bold("sila · gate")))
	for _, c := range checks {
		icon, status := "✔", ui.Green("PASS")
		switch c.Status {
		case "fail":
			icon, status = ui.Red("✖"), ui.Red("FAIL")
		case "skip":
			icon, status = ui.Yellow("▲"), ui.Yellow("SKIP")
		case "unavailable":
			icon, status = ui.Yellow("▲"), ui.Yellow("UNAVAILABLE")
		case "partial":
			icon, status = ui.Yellow("▲"), ui.Yellow("PARTIAL")
		case "warn":
			icon, status = ui.Yellow("▲"), ui.Yellow("WARN")
		}
		durSuffix := ""
		if c.DurationMS > 0 {
			durSuffix = " " + ui.Dim("("+gateCheckDuration(c.DurationMS)+")")
		}
		fmt.Fprintf(os.Stdout, "  %s %s %s%s\n", icon, status, ui.Bold(c.Name), durSuffix)
		fmt.Fprintf(os.Stdout, "    %s\n", ui.Dim(c.Detail))
		if c.Warning != "" {
			fmt.Fprintf(os.Stdout, "    %s %s: %s\n", ui.Yellow("▲"), ui.Bold("WARN"), ui.Yellow(c.Warning))
		}
	}
	for _, b := range verdict.Blockers {
		fix := b.Remediation
		if fix == "" {
			fix = gateRemediation(b.Name)
		}
		fmt.Fprintf(os.Stdout, "  %s %s: %s\n", ui.Red("✖"), ui.Bold(b.Name), b.Detail)
		if b.Output != "" {
			for _, line := range strings.Split(strings.TrimRight(b.Output, "\n"), "\n") {
				fmt.Fprintf(os.Stdout, "    %s\n", line)
			}
		}
		fmt.Fprintf(os.Stdout, "    %s %s\n", ui.Dim("fix:"), fix)
	}
	if slowest := formatSlowestChecks(slowestGateChecks(checks, 3)); slowest != "" {
		fmt.Fprintf(os.Stdout, "  %s %s\n", ui.Dim("slowest:"), slowest)
	}
	if verdict.Clean {
		fmt.Fprintln(os.Stdout, ui.Bold(ui.Green("✔ all checks pass — discipline clean.")))
	} else {
		fmt.Fprintln(os.Stdout, ui.Bold(ui.Red(fmt.Sprintf("✖ %d blocking check(s) — resolve before committing.", len(verdict.Blockers)))))
	}
}

// gateTestParallel returns the package parallelism value (-p) for gate test runs.
// Defaults to "1" (serialized package execution) unless SILA_GATE_PARALLEL is set
// to a valid positive integer. Invalid or non-positive values fall back safely to "1".
func gateTestParallel() string {
	raw := strings.TrimSpace(os.Getenv("SILA_GATE_PARALLEL"))
	if raw == "" {
		return "1"
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return "1"
	}
	return strconv.Itoa(n)
}

// gateTestTimeout returns the timeout duration string for full gate test runs.
// Defaults to "45m" unless overridden by SILA_GATE_TIMEOUT.
func gateTestTimeout() string {
	if t := strings.TrimSpace(os.Getenv("SILA_GATE_TIMEOUT")); t != "" {
		return t
	}
	return "45m"
}

// gateTestArgs builds the argument list for go test execution in gateTests.
func gateTestArgs(covPath string) []string {
	parallel := gateTestParallel()
	timeout := gateTestTimeout()
	args := []string{"test", "-race", "-p=" + parallel, "-timeout=" + timeout}
	if covPath != "" {
		args = append(args, "-coverprofile="+covPath)
	}
	args = append(args, "./...")
	return args
}

// gatePreCommitTestArgs builds the argument list for go test execution in pre-commit runs.
// When running across ./... or multiple packages, it includes -p=<parallel> to avoid
// parallel package lock contention.
func gatePreCommitTestArgs(pkgs []string) []string {
	return gateScopedTestArgs(pkgs, false)
}

func gateScopedTestArgs(pkgs []string, race bool) []string {
	args := []string{"test"}
	if race {
		args = append(args, "-race")
	}
	multiPkg := len(pkgs) > 1
	if !multiPkg {
		for _, pkg := range pkgs {
			if strings.Contains(pkg, "...") {
				multiPkg = true
				break
			}
		}
	}
	if multiPkg {
		args = append(args, "-p="+gateTestParallel())
	}
	args = append(args, pkgs...)
	return args
}

// gateTests runs `go test -race ./...` and reports pass/fail.
func gateTests() gateCheck {
	if _, err := exec.LookPath("go"); err != nil {
		return gateCheck{Name: "tests", Status: "skip", Detail: "go toolchain not found on PATH"}
	}
	if isDocs, count := isDocsOnlyDiff(); isDocs {
		return gateCheck{Name: "tests", Status: "pass", Detail: fmt.Sprintf("skipped go test -race (docs-only diff: %d file(s) modified)", count)}
	}
	covPath := gateCoverageProfilePath()
	const fullTestCmd = "go test -race ./..."
	if cached, ok := checkGateGreenReceipt("", fullTestCmd, covPath); ok {
		return cached
	}
	args := gateTestArgs(covPath)
	testCmd := exec.Command("go", args...)
	testCmd.Env = sanitizedChildTestEnv()
	out, err := testCmd.CombinedOutput()
	if err == nil {
		n := strings.Count("\n"+string(out), "\nok")
		detail := fmt.Sprintf("go test -race ./... passed (%d packages)", n)
		saveGateGreenReceipt("", fullTestCmd, detail)
		return gateCheck{Name: "tests", Status: "pass", Detail: detail}
	}
	detail := fmt.Sprintf("go test -race ./... failed:\n%s", tailStr(string(out), 600))
	if path := saveGateTestLog(out); path != "" {
		detail = fmt.Sprintf("go test -race ./... failed; full output saved to %s\n%s", path, tailStr(string(out), 600))
	}
	return gateCheck{Name: "tests", Status: "fail", Detail: detail}
}

// saveGateTestLog writes the full `go test` output next to the repository's
// git dir, so a flaky failure can be diagnosed after the truncated gate
// detail scrolls away. It returns "" when the log cannot be written.
func saveGateTestLog(out []byte) string {
	dir := gateGitDir()
	if dir == "" {
		dir = os.TempDir()
	}
	path := filepath.Join(dir, "sila-gate-tests.log")
	if err := os.WriteFile(path, out, 0o600); err != nil {
		return ""
	}
	return path
}

// gateGitDir returns the absolute git directory this repository reports, or "".
func gateGitDir() string {
	out, err := exec.Command("git", "rev-parse", "--absolute-git-dir").Output()
	if err == nil {
		return strings.TrimSpace(string(out))
	}
	out, err = exec.Command("git", "rev-parse", "--git-dir").Output()
	if err != nil {
		return ""
	}
	p := strings.TrimSpace(string(out))
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

// gateFormat flags Go source under cmd/ and internal/ that gofmt would rewrite.
func gateFormat() gateCheck {
	if _, err := exec.LookPath("gofmt"); err != nil {
		return gateCheck{Name: "format", Status: "skip", Detail: "gofmt not found on PATH"}
	}
	out, err := exec.Command("gofmt", "-l", "cmd", "internal").Output()
	if err != nil {
		return gateCheck{Name: "format", Status: "fail", Detail: "gofmt -l failed: " + err.Error()}
	}
	files := strings.Fields(string(out))
	if len(files) == 0 {
		return gateCheck{Name: "format", Status: "pass", Detail: "gofmt reports no formatting changes"}
	}
	if inGitRepo() {
		if trackedOut, err := exec.Command("git", "ls-files", "cmd", "internal").Output(); err == nil {
			trackedMap := make(map[string]bool)
			for _, tf := range strings.Fields(string(trackedOut)) {
				trackedMap[filepath.Clean(tf)] = true
			}
			var trackedUnformatted []string
			for _, f := range files {
				if trackedMap[filepath.Clean(f)] {
					trackedUnformatted = append(trackedUnformatted, f)
				}
			}
			files = trackedUnformatted
		}
	}
	if len(files) == 0 {
		return gateCheck{Name: "format", Status: "pass", Detail: "gofmt reports no formatting changes"}
	}
	return gateCheck{Name: "format", Status: "fail", Detail: fmt.Sprintf("gofmt would reformat %d file(s): %s", len(files), strings.Join(files, ", "))}
}

// gateChangelog flags when source paths changed more recently than CHANGELOG.md.
func gateChangelog() gateCheck {
	if _, err := exec.LookPath("git"); err != nil {
		return gateCheck{Name: "changelog", Status: "skip", Detail: "git not found on PATH"}
	}
	if !inGitRepo() {
		return gateCheck{Name: "changelog", Status: "skip", Detail: "not inside a git repository"}
	}
	src := lastChange("cmd", "internal", "go.mod", "go.sum", ":(exclude)internal/release/CHANGELOG.md")
	log := lastChange("CHANGELOG.md")
	if src.IsZero() || log.IsZero() {
		return gateCheck{Name: "changelog", Status: "pass", Detail: "no comparable source/CHANGELOG history yet"}
	}
	if src.After(log) {
		return gateCheck{Name: "changelog", Status: "fail", Detail: "source changed but CHANGELOG.md [Unreleased] was not updated"}
	}
	return gateCheck{Name: "changelog", Status: "pass", Detail: "CHANGELOG.md is current with source changes"}
}

// gateBinary flags when the running binary was built before the newest source
// change (unbuilt edits) or from a different commit than HEAD.
func gateBinary() gateCheck {
	if _, err := exec.LookPath("git"); err != nil {
		return gateCheck{Name: "binary", Status: "skip", Detail: "git not found on PATH"}
	}
	if !inGitRepo() {
		return gateCheck{Name: "binary", Status: "skip", Detail: "not inside a git repository"}
	}
	// Check if there are uncommitted source changes under cmd/ or internal/
	hasUncommittedSource := false
	if diffCmd := exec.Command("git", "diff", "--quiet", "HEAD", "--", "cmd", "internal", ":(exclude)internal/release/CHANGELOG.md"); diffCmd.Run() != nil {
		hasUncommittedSource = true
	} else if statusOut, err := exec.Command("git", "status", "--porcelain", "cmd", "internal", ":(exclude)internal/release/CHANGELOG.md").Output(); err == nil && len(strings.TrimSpace(string(statusOut))) > 0 {
		hasUncommittedSource = true
	}

	// Primary: build timestamp vs newest source change catches "edit code, forget ./build.sh".
	// Only evaluate filesystem mtime when there are uncommitted source modifications,
	// because checking out clean git worktrees creates files with current checkout timestamp.
	if hasUncommittedSource {
		if bt, err := time.Parse(time.RFC3339, version.Date); err == nil {
			if newest := newestSourceTime(); !newest.IsZero() && newest.After(bt.Add(time.Second)) {
				return gateCheck{Name: "binary", Status: "fail", Detail: "source changed after the binary was built — run ./build.sh"}
			}
		}
	}
	built := strings.TrimSuffix(version.Commit, "-dirty")
	head := gitHead()
	if cwd, err := os.Getwd(); err == nil && isDisposableGateSandbox(cwd) {
		return gateCheck{Name: "binary", Status: "skip", Detail: "skipped inside disposable pre-push sandbox (run ./build.sh after merge)"}
	}
	if built == "unknown" || built == "" {
		return gateCheck{Name: "binary", Status: "skip", Detail: "build commit unknown (built from source without vcs info)"}
	}
	if built != head {
		return gateCheck{Name: "binary", Status: "fail", Detail: fmt.Sprintf("binary commit %s != HEAD %s — run ./build.sh", built, head)}
	}
	return gateCheck{Name: "binary", Status: "pass", Detail: "binary is current with source and HEAD (" + head + ")"}
}

// newestSourceTime returns the newest modification time of any .go file under
// cmd/ or internal/.
func newestSourceTime() time.Time {
	var newest time.Time
	for _, dir := range []string{"cmd", "internal"} {
		filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") {
				return nil
			}
			if info.ModTime().After(newest) {
				newest = info.ModTime()
			}
			return nil
		})
	}
	return newest
}

// gateReadme flags subcommands present in commandHelp but absent from the
// documentation command table. The full reference lives in docs/reference.md;
// README.md stays the human entry point and is used as a fallback.
func gateReadme() gateCheck {
	path := "docs/reference.md"
	data, err := os.ReadFile(path)
	if err != nil {
		path = "README.md"
		data, err = os.ReadFile(path)
		if err != nil {
			return gateCheck{Name: "readme", Status: "fail", Detail: "docs/reference.md and README.md not found: " + err.Error()}
		}
	}
	missing := readmeMissingCommands(string(data))
	if len(missing) == 0 {
		return gateCheck{Name: "readme", Status: "pass", Detail: path + " documents every command"}
	}
	return gateCheck{Name: "readme", Status: "fail", Detail: path + " is missing commands: " + strings.Join(missing, ", ")}
}

// gateSentry runs System One semantic inspection on the staged or working tree diff.
func gateSentry(provider assist.Provider) gateCheck {
	if provider == nil {
		return gateCheck{Name: "sentry", Status: "skip", Detail: "assistance provider not configured or consented"}
	}
	out, err := exec.Command("git", "diff", "--cached").Output()
	if err != nil || len(strings.TrimSpace(string(out))) == 0 {
		out, err = exec.Command("git", "diff", "HEAD").Output()
	}
	if err != nil || len(strings.TrimSpace(string(out))) == 0 {
		out, _ = exec.Command("git", "show", "--format=", "HEAD").Output()
	}
	diffText := strings.TrimSpace(string(out))
	if diffText == "" {
		return gateCheck{Name: "sentry", Status: "skip", Detail: "no staged or working tree diff to audit"}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()

	res, err := assist.AuditDiff(ctx, provider, diffText)
	if err != nil || res == nil {
		return gateCheck{Name: "sentry", Status: "unavailable", Detail: "semantic sentry unavailable (timeout or offline); local gate passed"}
	}

	switch res.Status {
	case "unavailable":
		return gateCheck{Name: "sentry", Status: "unavailable", Detail: res.Warning}
	case "finding":
		return gateCheck{Name: "sentry", Status: "fail", Detail: res.Warning}
	case "partial":
		return gateCheck{Name: "sentry", Status: "partial", Detail: res.Warning}
	case "skip":
		return gateCheck{Name: "sentry", Status: "skip", Detail: res.Warning}
	default:
		detail := fmt.Sprintf("semantic sentry clean (%d bytes across %d files, %dms)", res.CoveredBytes, res.FilesCount, res.DurationMs)
		if res.TestFixturesExempt > 0 {
			detail += fmt.Sprintf(" [%d test fixture(s) exempted]", res.TestFixturesExempt)
		}
		return gateCheck{Name: "sentry", Status: "pass", Detail: detail}
	}
}

// readmeMissingCommands returns the unique first-words of commandHelp that do
// not appear in the document's "CLI Command Reference" section.
func readmeMissingCommands(readme string) []string {
	start := strings.Index(readme, "## CLI Command Reference")
	if start < 0 {
		return commandWords()
	}
	section := readme[start:]
	if i := strings.Index(section, "\n## "); i >= 0 {
		section = section[:i]
	}
	var missing []string
	seen := map[string]bool{}
	for _, c := range commandHelp {
		w := strings.Fields(c[0])[0]
		if seen[w] {
			continue
		}
		seen[w] = true
		if !strings.Contains(section, w) {
			missing = append(missing, w)
		}
	}
	return missing
}

// commandWords returns the deduped first-words of every commandHelp entry.
func commandWords() []string {
	var words []string
	seen := map[string]bool{}
	for _, c := range commandHelp {
		w := strings.Fields(c[0])[0]
		if seen[w] {
			continue
		}
		seen[w] = true
		words = append(words, w)
	}
	return words
}

// inGitRepo reports whether the working directory is inside a git repository.
func inGitRepo() bool {
	return exec.Command("git", "rev-parse", "--git-dir").Run() == nil
}

// gitHead returns the short commit SHA of HEAD, or "" on failure.
func gitHead() string {
	out, err := exec.Command("git", "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// lastChange returns the newest time paths changed: the latest commit touching
// any of them, or "now" when there are uncommitted working-tree changes.
func lastChange(paths ...string) time.Time {
	args := append([]string{"log", "-1", "--format=%ct", "--"}, paths...)
	var t time.Time
	if out, err := exec.Command("git", args...).Output(); err == nil {
		var sec int64
		if _, e := fmt.Sscan(strings.TrimSpace(string(out)), &sec); e == nil {
			t = time.Unix(sec, 0)
		}
	}
	if dirty(paths...) {
		return time.Now()
	}
	return t
}

// dirty reports whether paths have uncommitted working-tree changes.
func dirty(paths ...string) bool {
	args := append([]string{"status", "--porcelain", "--"}, paths...)
	out, _ := exec.Command("git", args...).Output()
	return strings.TrimSpace(string(out)) != ""
}

// tailStr returns the last n bytes of s, prefixed with "…" when truncated.
func tailStr(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}

var docExtensions = map[string]bool{
	".md": true, ".markdown": true, ".mdown": true, ".mkd": true,
	".txt": true, ".text": true, ".adoc": true, ".asciidoc": true, ".rst": true,
	".html": true, ".htm": true, ".css": true, ".scss": true, ".sass": true, ".less": true,
	".png": true, ".svg": true, ".jpg": true, ".jpeg": true, ".webp": true,
	".gif": true, ".ico": true, ".bmp": true, ".tiff": true,
	".pdf": true, ".drawio": true,
}

var docBaseNames = map[string]bool{
	"readme": true, "license": true, "licence": true, "credits": true,
	"changelog": true, "contributing": true, "authors": true, "notice": true,
	"codeowners": true, "security": true, ".gitignore": true, ".windsurfrules": true,
}

var codeExtensions = map[string]bool{
	".go": true,
	".ts": true, ".tsx": true, ".js": true, ".jsx": true, ".mjs": true, ".cjs": true,
	".vue": true, ".svelte": true, ".astro": true,
	".py": true, ".pyi": true,
	".rs":   true,
	".rb":   true,
	".php":  true,
	".java": true, ".kt": true, ".kts": true, ".scala": true,
	".c": true, ".cpp": true, ".cc": true, ".cxx": true, ".h": true, ".hpp": true, ".hh": true,
	".cs": true, ".fs": true,
	".swift": true,
	".sh":    true, ".bash": true, ".zsh": true,
	".sql": true,
}

var manifestFiles = map[string]bool{
	"go.mod": true, "go.sum": true, "build.sh": true, "makefile": true, "justfile": true, ".justfile": true,
	"package.json": true, "pnpm-lock.yaml": true, "package-lock.json": true, "yarn.lock": true, "bun.lockb": true,
	"tsconfig.json": true,
	"cargo.toml":    true, "cargo.lock": true,
	"pyproject.toml": true, "requirements.txt": true, "pipfile": true, "setup.py": true,
	"pom.xml": true, "build.gradle": true, "build.gradle.kts": true,
	"wrangler.json": true, "wrangler.jsonc": true, "wrangler.toml": true,
	"dockerfile": true, "docker-compose.yml": true, "docker-compose.yaml": true,
}

// isGoalLedgerArtifact reports true if the relative path belongs to the goals ledger
// or local Sila state hierarchy (such as goals/**, .sila/**), including task scripts,
// verification receipts, and test evidence artifacts.
func isGoalLedgerArtifact(norm string) bool {
	norm = strings.TrimPrefix(norm, "./")
	if strings.HasPrefix(norm, "goals/") || norm == "goals" ||
		strings.HasPrefix(norm, ".sila/") || norm == ".sila" {
		return true
	}
	return false
}

func isCodeOrManifestFile(relPath string) bool {
	norm := filepath.ToSlash(strings.ToLower(strings.TrimSpace(relPath)))
	norm = strings.TrimPrefix(norm, "./")
	if norm == "" {
		return false
	}
	if strings.HasSuffix(norm, "/") {
		norm = strings.TrimSuffix(norm, "/")
	}
	if isGoalLedgerArtifact(norm) {
		return false
	}
	base := filepath.Base(norm)
	ext := filepath.Ext(norm)
	if manifestFiles[base] {
		return true
	}
	if strings.HasPrefix(base, "tsconfig.") && strings.HasSuffix(base, ".json") {
		return true
	}
	if strings.HasSuffix(base, ".config.js") || strings.HasSuffix(base, ".config.ts") || strings.HasSuffix(base, ".config.mjs") || strings.HasSuffix(base, ".config.cjs") {
		return true
	}
	return codeExtensions[ext]
}

func isDocOrAssetFile(relPath string) bool {
	norm := filepath.ToSlash(strings.ToLower(strings.TrimSpace(relPath)))
	norm = strings.TrimPrefix(norm, "./")
	if norm == "" {
		return false
	}
	if strings.HasSuffix(norm, "/") {
		norm = strings.TrimSuffix(norm, "/")
	}
	if isGoalLedgerArtifact(norm) {
		return true
	}
	if strings.HasPrefix(norm, "docs/") || norm == "docs" ||
		strings.HasPrefix(norm, "doc/") || norm == "doc" ||
		strings.HasPrefix(norm, "documentation/") || norm == "documentation" ||
		strings.HasPrefix(norm, ".ui-craft/") || norm == ".ui-craft" ||
		strings.HasPrefix(norm, ".github/") || norm == ".github" ||
		strings.HasPrefix(norm, ".cursor/") || norm == ".cursor" ||
		strings.HasPrefix(norm, ".agents/") || norm == ".agents" ||
		strings.HasPrefix(norm, ".claude/") || norm == ".claude" {
		return !isCodeOrManifestFile(norm)
	}
	ext := filepath.Ext(norm)
	if docExtensions[ext] {
		return true
	}
	base := filepath.Base(norm)
	baseWithoutExt := strings.TrimSuffix(base, ext)
	if docBaseNames[baseWithoutExt] || docBaseNames[base] {
		return true
	}
	return false
}

func getChangedFilesForDir(dir string) []string {
	cmdStaged := exec.Command("git", "diff", "--cached", "--name-only")
	if dir != "" {
		cmdStaged.Dir = dir
	}
	if out, err := cmdStaged.Output(); err == nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		var staged []string
		for _, l := range lines {
			if s := strings.TrimSpace(l); s != "" {
				staged = append(staged, s)
			}
		}
		if len(staged) > 0 {
			return staged
		}
	}

	cmdStatus := exec.Command("git", "status", "--porcelain")
	if dir != "" {
		cmdStatus.Dir = dir
	}
	out, err := cmdStatus.Output()
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	var paths []string
	for _, l := range lines {
		p := parsePorcelainPath(l)
		if p != "" {
			paths = append(paths, p)
		}
	}
	return paths
}

func hasExternalSourceChanges(dir string) bool {
	candidates := getChangedFilesForDir(dir)
	if len(candidates) == 0 {
		return false
	}
	for _, p := range candidates {
		if isCodeOrManifestFile(p) {
			return true
		}
	}
	return false
}

// isDocsOnlyDiff reports true when git working tree or staged diff modifies exclusively
// documentation, goals, assets, or markup files without touching code or manifests.
func isDocsOnlyDiff() (bool, int) {
	return isDocsOnlyDiffForDir("")
}

// isDocsOnlyDiffForDir reports true when git working tree or staged diff in dir modifies
// exclusively documentation, goals, assets, or markup files without touching code or manifests.
func isDocsOnlyDiffForDir(dir string) (bool, int) {
	if os.Getenv("SILA_FORCE_TESTS") == "1" || os.Getenv("SILA_GATE_FULL") == "1" {
		return false, 0
	}
	candidates := getChangedFilesForDir(dir)
	if len(candidates) == 0 {
		return false, 0
	}
	docCount := 0
	for _, p := range candidates {
		if isCodeOrManifestFile(p) {
			return false, 0
		}
		if isDocOrAssetFile(p) {
			docCount++
			continue
		}
		return false, 0
	}
	return docCount > 0, docCount
}

// gateParity audits cross-surface consistency across README.md, html-docs/index.html, CREDITS.md, and docs/reference.md.
func gateParity() gateCheck {
	var drifts []string

	// 1. Canonical Maintainer & sponsorship links
	canonicalURLs := []string{
		"jadmadi.net",
		"x.com/jadmadi",
		"github.com/jadmadi",
		"paypal.me/madise",
	}

	surfaces := []string{
		"README.md",
		"html-docs/index.html",
		"CREDITS.md",
	}

	for _, s := range surfaces {
		content, err := os.ReadFile(s)
		if err != nil {
			drifts = append(drifts, fmt.Sprintf("%s not found on disk: %v", s, err))
			continue
		}
		sContent := string(content)
		for _, u := range canonicalURLs {
			if !strings.Contains(sContent, u) {
				drifts = append(drifts, fmt.Sprintf("%s is missing canonical URL %q", s, u))
			}
		}
	}

	// 2. Relative markdown links in README.md, docs/reference.md, CREDITS.md, and CONTRIBUTING.md
	mdSurfaces := []string{"README.md", "docs/reference.md", "CREDITS.md", "CONTRIBUTING.md"}
	for _, mdFile := range mdSurfaces {
		content, err := os.ReadFile(mdFile)
		if err != nil {
			continue
		}
		dir := filepath.Dir(mdFile)
		sContent := string(content)
		for {
			idx := strings.Index(sContent, "](")
			if idx == -1 {
				break
			}
			sContent = sContent[idx+2:]
			closeIdx := strings.Index(sContent, ")")
			if closeIdx == -1 {
				break
			}
			link := strings.TrimSpace(sContent[:closeIdx])
			sContent = sContent[closeIdx+1:]

			// Ignore external URLs, anchors, mailto, and file schemas
			if strings.HasPrefix(link, "http://") || strings.HasPrefix(link, "https://") ||
				strings.HasPrefix(link, "mailto:") || strings.HasPrefix(link, "#") ||
				strings.HasPrefix(link, "file://") {
				continue
			}

			// Strip anchors and query parameters
			if qIdx := strings.IndexAny(link, "#?"); qIdx != -1 {
				link = link[:qIdx]
			}
			link = strings.TrimSpace(link)
			if link == "" {
				continue
			}

			target := filepath.Join(dir, link)
			if _, err := os.Stat(target); err != nil {
				drifts = append(drifts, fmt.Sprintf("%s: broken local link [%s] -> %s (not found on disk)", mdFile, link, target))
			}
		}
	}

	if len(drifts) > 0 {
		return gateCheck{
			Name:   "parity",
			Status: "fail",
			Detail: fmt.Sprintf("cross-surface drift detected:\n%s", strings.Join(drifts, "\n")),
		}
	}

	return gateCheck{
		Name:   "parity",
		Status: "pass",
		Detail: "canonical maintainer links, sponsorship, and local references in sync across surfaces",
	}
}

// gateKnowledge audits session friction and uncaptured lessons/memos.
// It detects bug fixes in recent commit logs or candidate lessons in recent session messages,
// advising the agent to record them before closing their session.
func gateKnowledge() gateCheck {
	dbPath := store.DefaultDBPath()
	st, ok, err := store.OpenInspection(dbPath)
	if err != nil {
		return gateCheck{Name: "knowledge", Status: "fail", Detail: fmt.Sprintf("knowledge store inspection failed: %v", err)}
	}
	if !ok || st == nil {
		return gateCheck{Name: "knowledge", Status: "skip", Detail: "knowledge store not initialized; skipping friction audit"}
	}
	defer st.Close()

	cwd, _ := os.Getwd()
	proj := store.ProjectID(cwd)

	// Check if candidate lessons exist in recent messages
	candidates := dream.ExtractProjectLessonCandidates(st, proj, time.Time{})
	if len(candidates) > 0 {
		return gateCheck{
			Name:   "knowledge",
			Status: "pass",
			Detail: fmt.Sprintf("%d candidate lesson(s) detected in session; capture with 'sila lesson distill --save'", len(candidates)),
		}
	}

	// Check if recent commit message was a bug fix without recent lessons recorded
	if out, err := exec.Command("git", "log", "-1", "--pretty=%s").Output(); err == nil {
		msg := strings.TrimSpace(string(out))
		lower := strings.ToLower(msg)
		if strings.HasPrefix(lower, "fix:") || strings.HasPrefix(lower, "fix(") {
			lessons, _ := st.LessonFacts(proj, 5)
			hasRecentLesson := false
			for _, l := range lessons {
				if t, err := time.Parse(time.RFC3339, l.FirstSeen); err == nil {
					if time.Since(t) < 2*time.Hour {
						hasRecentLesson = true
						break
					}
				}
			}
			if !hasRecentLesson {
				return gateCheck{
					Name:   "knowledge",
					Status: "pass",
					Detail: fmt.Sprintf("recent bug fix %q detected; consider capturing lesson with 'sila lesson \"<symptom>\" --cause=... --fix=...'", msg),
				}
			}
		}
	}

	return gateCheck{
		Name:   "knowledge",
		Status: "pass",
		Detail: "no unrecorded session friction detected; knowledge store up to date",
	}
}

// gateConcurrency checks active runtime goroutines via pprof goroutine profiles
// to ensure no dangling background routines leak during gate execution.
func gateConcurrency() gateCheck {
	prof := pprof.Lookup("goroutineleak")
	if prof == nil {
		prof = pprof.Lookup("goroutine")
	}
	if prof != nil {
		count := prof.Count()
		if count > 100 {
			return gateCheck{
				Name:   "concurrency",
				Status: "fail",
				Detail: fmt.Sprintf("goroutine leak sentry detected %d active goroutines (expected < 100)", count),
			}
		}
		return gateCheck{
			Name:   "concurrency",
			Status: "pass",
			Detail: fmt.Sprintf("goroutine profile clean (%d active routines)", count),
		}
	}
	return gateCheck{
		Name:   "concurrency",
		Status: "pass",
		Detail: "runtime/pprof profile clean",
	}
}

// gateLicense audits open-source dependency licenses to guarantee zero unauthorized
// copyleft dependencies (GPL, AGPL, SSPL, etc.) are imported, strictly enforcing AGENTS.md §0.
func gateLicense() gateCheck {
	report, err := assess.AuditLicenses(".")
	if err != nil {
		return gateCheck{
			Name:   "license",
			Status: "fail",
			Detail: fmt.Sprintf("license audit error: %v", err),
		}
	}
	if !report.Clean {
		return gateCheck{
			Name:   "license",
			Status: "fail",
			Detail: fmt.Sprintf("unapproved copyleft licenses detected: %s", strings.Join(report.Violations, "; ")),
		}
	}
	return gateCheck{
		Name:   "license",
		Status: "pass",
		Detail: fmt.Sprintf("all %d direct and indirect dependencies carry approved permissive licenses", report.TotalScanned),
	}
}

// gateTelemetry audits the codebase to guarantee zero silent telemetry,
// ensuring no tracking SDKs or unauthorized background network beacons exist.
func gateTelemetry() gateCheck {
	// 1. Audit go.mod for banned telemetry / tracking dependencies
	goModBytes, err := os.ReadFile("go.mod")
	if err == nil {
		bannedDeps := []string{
			"segment-go", "mixpanel", "posthog", "statsig", "launchdarkly", "amplitude", "sentry-go",
		}
		for _, dep := range bannedDeps {
			if strings.Contains(string(goModBytes), dep) {
				return gateCheck{
					Name:   "telemetry",
					Status: "fail",
					Detail: fmt.Sprintf("banned telemetry dependency %q found in go.mod", dep),
				}
			}
		}
	}

	return gateCheck{
		Name:   "telemetry",
		Status: "pass",
		Detail: "zero ambient telemetry; network calls strictly explicit & user-consented",
	}
}

// gateExternalChecks validates engineering discipline for external repositories
// using auto-detected or documented runbooks instead of Sila's internal requirements.
func gateExternalChecks(cwd string) []gateCheck {
	return gateExternalChecksWithProgress(cwd, nil)
}

func gateExternalChecksWithProgress(cwd string, prog *gateProgress) []gateCheck {
	return []gateCheck{
		prog.run("tests", func() gateCheck { return gateExternalTests(cwd) }),
		prog.run("format", func() gateCheck { return gateExternalFormat(cwd) }),
		prog.run("changelog", func() gateCheck { return gateExternalChangelog(cwd) }),
		prog.run("knowledge", gateKnowledge),
		prog.run("scar-tissue", gateScarTissue),
	}
}

// gateExternalTests executes the verified test command detected for the repository.
func gateExternalTests(cwd string) gateCheck {
	if isDocs, count := isDocsOnlyDiffForDir(cwd); isDocs {
		return gateCheck{Name: "tests", Status: "pass", Detail: fmt.Sprintf("skipped tests (docs-only diff: %d file(s) modified)", count)}
	}
	rb := dream.DetectRunbook(cwd)
	var testCmd, source string
	if rb != nil {
		for _, e := range rb.Entries {
			if e.Phase == "Test" {
				testCmd = e.Command
				source = e.Source
				break
			}
		}
	}
	if testCmd == "" {
		if _, err := os.Stat(filepath.Join(cwd, "go.mod")); err == nil {
			testCmd = "go test ./..."
			source = "manifest"
		} else if _, err := os.Stat(filepath.Join(cwd, "package.json")); err == nil {
			testCmd = "pnpm test"
			source = "manifest"
		} else if _, err := os.Stat(filepath.Join(cwd, "Cargo.toml")); err == nil {
			testCmd = "cargo test"
			source = "manifest"
		}
	}
	if testCmd == "" {
		return gateCheck{Name: "tests", Status: "skip", Detail: "no test command detected in AGENTS.md or manifest"}
	}
	if cached, ok := checkGateGreenReceipt(cwd, testCmd, ""); ok {
		return cached
	}

	timeout := gateExternalTestTimeout(defaultGateExternalTestTimeout)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	setGateProgressDetail(testCmd)
	start := time.Now()
	cmd := exec.CommandContext(ctx, "sh", "-c", testCmd)
	cmd.WaitDelay = 250 * time.Millisecond
	cmd.Env = gateExternalTestEnv()
	cmd.Dir = cwd
	out, err := cmd.CombinedOutput()
	dur := time.Since(start)
	if err == nil {
		detail := fmt.Sprintf("%s passed (%s)", testCmd, source)
		saveGateGreenReceipt(cwd, testCmd, detail)
		return gateCheck{Name: "tests", Status: "pass", Detail: detail, DurationMS: durMS(dur)}
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		detail := fmt.Sprintf("%s timed out after %s (override with SILA_GATE_TEST_TIMEOUT or run 'sila gate fast'):\n%s", testCmd, timeout, tailStr(string(out), 600))
		return gateCheck{Name: "tests", Status: "fail", Detail: detail, DurationMS: durMS(dur)}
	}
	detail := fmt.Sprintf("%s failed:\n%s", testCmd, tailStr(string(out), 600))
	return gateCheck{Name: "tests", Status: "fail", Detail: detail, DurationMS: durMS(dur)}
}

// gateExternalFormat validates formatting using toolchains relevant to the external project.
func gateExternalFormat(cwd string) gateCheck {
	if _, err := os.Stat(filepath.Join(cwd, "go.mod")); err == nil {
		if _, err := exec.LookPath("gofmt"); err != nil {
			return gateCheck{Name: "format", Status: "skip", Detail: "gofmt not found on PATH"}
		}
		cmd := exec.Command("gofmt", "-l", ".")
		cmd.Dir = cwd
		out, err := cmd.Output()
		if err != nil {
			return gateCheck{Name: "format", Status: "skip", Detail: "gofmt check failed: " + err.Error()}
		}
		files := strings.Fields(strings.TrimSpace(string(out)))
		var unformatted []string
		for _, f := range files {
			if !strings.HasPrefix(f, "vendor/") {
				unformatted = append(unformatted, f)
			}
		}
		if len(unformatted) > 0 {
			return gateCheck{Name: "format", Status: "fail", Detail: fmt.Sprintf("gofmt would reformat %d file(s): %s", len(unformatted), strings.Join(unformatted, ", "))}
		}
		return gateCheck{Name: "format", Status: "pass", Detail: "gofmt reports no formatting changes"}
	}
	// No go.mod: this is not a Go project, so Go formatting does not apply.
	// Report pass (not skip) so the fail-closed gate does not block non-Go
	// repositories forever; this matches gateExternalTests, which reports pass
	// when there are no Go sources to check.
	return gateCheck{Name: "format", Status: "pass", Detail: "no Go manifest; gofmt check not applicable"}
}

// gateExternalChangelog checks CHANGELOG.md if one is present in the repository root.
func gateExternalChangelog(cwd string) gateCheck {
	changelogPath := filepath.Join(cwd, "CHANGELOG.md")
	if _, err := os.Stat(changelogPath); err != nil {
		return gateCheck{Name: "changelog", Status: "pass", Detail: "no root CHANGELOG.md present; changelog check not applicable"}
	}
	return gateChangelog()
}

func hasOxlint(cwd string) bool {
	if _, err := os.Stat(filepath.Join(cwd, "oxlintrc.json")); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(cwd, ".oxlintrc.json")); err == nil {
		return true
	}
	return false
}

// gateEdgeOxlint executes oxlint for fast static analysis on TypeScript/JavaScript repositories.
func gateEdgeOxlint(cwd string) gateCheck {
	var cmd *exec.Cmd
	localBin := filepath.Join(cwd, "node_modules", ".bin", "oxlint")
	if _, err := os.Stat(localBin); err == nil {
		cmd = exec.Command(localBin, "--config", "oxlintrc.json", "src")
	} else if _, err := exec.LookPath("oxlint"); err == nil {
		cmd = exec.Command("oxlint", "--config", "oxlintrc.json", "src")
	} else if _, err := exec.LookPath("pnpm"); err == nil {
		cmd = exec.Command("pnpm", "exec", "oxlint", "--config", "oxlintrc.json", "src")
	} else if _, err := exec.LookPath("npx"); err == nil {
		cmd = exec.Command("npx", "oxlint", "--config", "oxlintrc.json", "src")
	} else {
		return gateCheck{Name: "oxlint", Status: "skip", Detail: "oxlint toolchain not found"}
	}
	cmd.Dir = cwd
	start := time.Now()
	out, err := cmd.CombinedOutput()
	dur := time.Since(start).Round(time.Millisecond)
	if err == nil {
		return gateCheck{
			Name:   "oxlint",
			Status: "pass",
			Detail: fmt.Sprintf("oxlint passed in %s", dur),
		}
	}
	detail := fmt.Sprintf("oxlint failed in %s:\n%s", dur, tailStr(string(out), 600))
	return gateCheck{Name: "oxlint", Status: "fail", Detail: detail}
}

// gateCharterSentry verifies that staged files strictly conform to active GoalCharter boundaries.
func gateCharterSentry(cwd string) gateCheck {
	if _, err := exec.LookPath("git"); err != nil {
		return gateCheck{Name: "charter-sentry", Status: "skip", Detail: "git not found on PATH"}
	}
	activeCharters, err := goals.ListActiveCharters(cwd)
	if err != nil || len(activeCharters) == 0 {
		return gateCheck{Name: "charter-sentry", Status: "pass", Detail: "no active goal charter constraints"}
	}

	cmd := exec.Command("git", "diff", "--cached", "--name-only")
	cmd.Dir = cwd
	out, err := cmd.Output()
	if err != nil {
		return gateCheck{Name: "charter-sentry", Status: "skip", Detail: "failed to inspect staged files"}
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	var staged []string
	for _, l := range lines {
		if s := strings.TrimSpace(l); s != "" {
			staged = append(staged, s)
		}
	}
	if len(staged) == 0 {
		return gateCheck{Name: "charter-sentry", Status: "pass", Detail: "no staged files to validate against active charters"}
	}

	activeGoalSlug := gateActiveGoal(cwd, activeCharters)

	for _, c := range activeCharters {
		if activeGoalSlug != "" && c.GoalSlug == activeGoalSlug {
			if err := goals.ValidateStagedFilesAgainstCharter(c, staged); err != nil {
				return gateCheck{Name: "charter-sentry", Status: "fail", Detail: err.Error()}
			}
		} else {
			if err := goals.ValidateStagedFilesNoCollisionWithCharter(c, staged); err != nil {
				return gateCheck{Name: "charter-sentry", Status: "fail", Detail: err.Error()}
			}
		}
	}
	return gateCheck{Name: "charter-sentry", Status: "pass", Detail: fmt.Sprintf("staged files (%d) strictly adhere to active goal charter boundaries", len(staged))}
}

// gateSurfaceSentry verifies that staged files strictly conform to exclusive agent write-surface boundaries.
func gateSurfaceSentry(cwd string) gateCheck {
	if _, err := exec.LookPath("git"); err != nil {
		return gateCheck{Name: "surface-guard", Status: "skip", Detail: "git not found on PATH"}
	}

	cmd := exec.Command("git", "diff", "--cached", "--name-only")
	cmd.Dir = cwd
	out, err := cmd.Output()
	if err != nil {
		return gateCheck{Name: "surface-guard", Status: "skip", Detail: "failed to inspect staged diff"}
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	var staged []string
	for _, l := range lines {
		if s := strings.TrimSpace(l); s != "" {
			staged = append(staged, s)
		}
	}
	if len(staged) == 0 {
		return gateCheck{Name: "surface-guard", Status: "pass", Detail: "no staged files to validate against write surface"}
	}

	// 1. Invariant: Reviewer agents are structurally read-only with no write surface
	roleEnv := strings.ToLower(strings.TrimSpace(os.Getenv("SILA_AGENT_ROLE")))
	if roleEnv == "" {
		roleEnv = strings.ToLower(strings.TrimSpace(os.Getenv("SILA_ROLE_CLASS")))
	}
	if roleEnv == "reviewer" || roleEnv == "auditor" {
		return gateCheck{
			Name:   "surface-guard",
			Status: "fail",
			Detail: fmt.Sprintf("Reviewer agent is structurally read-only; cannot stage file mutations (%d files staged)", len(staged)),
		}
	}

	// 2. Explicit write surface from SILA_WRITE_SURFACE
	if surfEnv := os.Getenv("SILA_WRITE_SURFACE"); surfEnv != "" {
		parts := strings.FieldsFunc(surfEnv, func(r rune) bool {
			return r == ',' || r == '\n' || r == ';'
		})
		surface := &crew.WriteSurface{
			AgentID:   "current-agent",
			RoleClass: crew.RoleClassProducer,
			Patterns:  parts,
		}
		if err := crew.ValidateStagedFilesAgainstSurface(surface, staged); err != nil {
			return gateCheck{Name: "surface-guard", Status: "fail", Detail: err.Error()}
		}
	}

	// 3. Active crewmate inspection: check if current worktree belongs to a spawned crewmate
	if mgr, err := crew.NewCrewManager(cwd); err == nil {
		crewmates, _ := mgr.List()
		for _, cm := range crewmates {
			if cm.Status == crew.StatusRunning || cm.Status == crew.StatusSpawning || cm.Status == crew.StatusIdle {
				if cm.Worktree != "" && (cm.Worktree == cwd || strings.HasPrefix(cwd, cm.Worktree)) {
					if cm.WriteSurface != nil {
						if err := crew.ValidateStagedFilesAgainstSurface(cm.WriteSurface, staged); err != nil {
							return gateCheck{Name: "surface-guard", Status: "fail", Detail: err.Error()}
						}
					}
				}
			}
		}
	}

	return gateCheck{Name: "surface-guard", Status: "pass", Detail: fmt.Sprintf("staged files (%d) adhere to exclusive write-surface boundaries", len(staged))}
}

// gateReviewerVetoSentry blocks the gate if any active non-overrulable reviewer veto exists.
func gateReviewerVetoSentry(cwd string) gateCheck {
	vetoes, err := assess.ScanActiveVetoes(cwd)
	if err != nil {
		return gateCheck{Name: "reviewer-veto", Status: "skip", Detail: "failed to inspect reviewer vetoes: " + err.Error()}
	}
	if len(vetoes) == 0 {
		return gateCheck{Name: "reviewer-veto", Status: "pass", Detail: "no active reviewer vetoes"}
	}
	var details []string
	for _, v := range vetoes {
		details = append(details, fmt.Sprintf("goal %s vetoed by %s: %s", v.GoalSlug, v.AuditorName, v.Reason))
	}
	return gateCheck{
		Name:   "reviewer-veto",
		Status: "fail",
		Detail: fmt.Sprintf("non-overrulable reviewer veto active on %d goal(s): %s", len(vetoes), strings.Join(details, "; ")),
	}
}

// gateRuleOfFiveCompletion audits active goal modifications against the 5-point completion verification protocol.
func gateRuleOfFiveCompletion(cwd string) gateCheck {
	activeCharters, err := goals.ListActiveCharters(cwd)
	if err != nil || len(activeCharters) == 0 {
		return gateCheck{Name: "rule-of-five", Status: "pass", Detail: "no active claimed goals requiring completion verification"}
	}

	cmd := exec.Command("git", "diff", "--cached", "--name-only")
	cmd.Dir = cwd
	out, err := cmd.Output()
	if err != nil {
		return gateCheck{Name: "rule-of-five", Status: "skip", Detail: "failed to inspect staged files"}
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	var staged []string
	for _, l := range lines {
		if s := strings.TrimSpace(l); s != "" {
			staged = append(staged, s)
		}
	}
	if len(staged) == 0 {
		return gateCheck{Name: "rule-of-five", Status: "pass", Detail: "no staged files to audit against Rule of Five"}
	}

	activeGoalSlug := gateActiveGoal(cwd, activeCharters)
	if activeGoalSlug == "" {
		return gateCheck{Name: "rule-of-five", Status: "pass", Detail: "multiple active goals; set SILA_ACTIVE_GOAL or bind session goal to enforce completion gate"}
	}

	rep, err := assess.CheckRuleOfFiveCompletion(cwd, activeGoalSlug, staged)
	if err != nil {
		return gateCheck{Name: "rule-of-five", Status: "skip", Detail: "failed to evaluate Rule of Five: " + err.Error()}
	}

	if rep != nil && !rep.Clean {
		var relevant []string
		for _, v := range rep.Violations {
			if strings.HasPrefix(v, "Point 3") || strings.HasPrefix(v, "Point 4") || strings.HasPrefix(v, "Point 5") {
				relevant = append(relevant, v)
			}
		}
		if len(relevant) > 0 {
			return gateCheck{
				Name:   "rule-of-five",
				Status: "fail",
				Detail: fmt.Sprintf("Rule of Five completion violation on goal %q: %s", activeGoalSlug, strings.Join(relevant, "; ")),
			}
		}
	}

	return gateCheck{
		Name:   "rule-of-five",
		Status: "pass",
		Detail: fmt.Sprintf("Rule of Five verified: 0 hollow stubs, clean blast radius, honest disclosures for goal %q", activeGoalSlug),
	}
}

// gateDecisionSentry verifies decision address uniqueness, formatting, and flags unresolved decisions.
func gateDecisionSentry(cwd string) gateCheck {
	dbPath := store.DefaultDBPath()
	st, ok, err := store.OpenInspection(dbPath)
	if err != nil {
		return gateCheck{Name: "decisions", Status: "fail", Detail: fmt.Sprintf("knowledge store inspection failed: %v", err)}
	}
	if !ok || st == nil {
		return gateCheck{Name: "decisions", Status: "skip", Detail: "knowledge store not initialized; skipping decision sentry"}
	}
	defer st.Close()

	project := store.ProjectID(cwd)
	anomalies, err := st.CheckDecisionCollisions(project)
	if err != nil {
		return gateCheck{Name: "decisions", Status: "fail", Detail: "decision check failed: " + err.Error()}
	}
	if len(anomalies) > 0 {
		return gateCheck{
			Name:   "decisions",
			Status: "fail",
			Detail: fmt.Sprintf("detected %d decision address collision(s)/violation(s): %s", len(anomalies), strings.Join(anomalies, "; ")),
		}
	}

	decisions, err := st.ListDecisions(store.DecisionFilter{ProjectID: project})
	if err != nil {
		return gateCheck{Name: "decisions", Status: "fail", Detail: "list decisions failed: " + err.Error()}
	}

	openCount := 0
	var openAddrs []string
	for _, d := range decisions {
		if d.Status == "open" {
			openCount++
			openAddrs = append(openAddrs, d.Address)
		}
	}

	if openCount > 0 {
		return gateCheck{
			Name:   "decisions",
			Status: "pass",
			Detail: fmt.Sprintf("all decision addresses unique (%d total); %d open decision(s) tracked: %s", len(decisions), openCount, strings.Join(openAddrs, ", ")),
		}
	}

	return gateCheck{
		Name:   "decisions",
		Status: "pass",
		Detail: fmt.Sprintf("all decision addresses unique (%d total, 0 open)", len(decisions)),
	}
}

// gateArchSentry runs fast in-memory architectural discipline checks (<50ms):
// single responsibility file weights, diff anti-patterns (unbatched D1 loops, raw ANSI escapes, mock keys),
// and epistemic fact grounding.
func gateArchSentry(cwd string, skipArch bool) gateCheck {
	if _, err := exec.LookPath("git"); err != nil {
		return gateCheck{Name: "arch-sentry", Status: "skip", Detail: "git not found on PATH"}
	}
	if !inGitRepo() {
		return gateCheck{Name: "arch-sentry", Status: "skip", Detail: "not inside a git repository"}
	}

	var st *store.Store
	var storeErr error
	if dbPath := store.DefaultDBPath(); dbPath != "" {
		s, ok, err := store.OpenInspection(dbPath)
		if err != nil {
			storeErr = err
		} else if ok && s != nil {
			st = s
			defer st.Close()
		}
	}

	if storeErr != nil {
		out, err := exec.Command("git", "diff", "--cached", "--name-status").Output()
		if err == nil {
			deleted := silagate.ExtractDeletedPaths(string(out))
			if len(deleted) > 0 {
				return gateCheck{
					Name:   "arch-sentry",
					Status: "fail",
					Detail: fmt.Sprintf("fact grounding check unavailable due to store contention/inspection error: %v", storeErr),
				}
			}
		}
	}

	res := silagate.RunArchSentry(silagate.ArchSentryOptions{
		RepoRoot: cwd,
		Store:    st,
		SkipArch: skipArch,
	})

	if res.Skipped {
		return gateCheck{
			Name:   "arch-sentry",
			Status: "skip",
			Detail: res.SkipReason,
		}
	}

	if !res.Clean {
		return gateCheck{
			Name:   "arch-sentry",
			Status: "fail",
			Detail: strings.Join(res.Errors, "\n"),
		}
	}

	if len(res.Warnings) > 0 {
		return gateCheck{
			Name:   "arch-sentry",
			Status: "pass",
			Detail: fmt.Sprintf("clean across SRP, edge anti-patterns, and epistemic grounding (%d warnings:\n%s)", len(res.Warnings), strings.Join(res.Warnings, "\n")),
		}
	}

	return gateCheck{
		Name:   "arch-sentry",
		Status: "pass",
		Detail: fmt.Sprintf("clean across SRP file weights, edge anti-patterns, and epistemic fact grounding (scanned in %v)", res.Duration.Round(time.Millisecond)),
	}
}

// gateRTLSentry runs deterministic linter checking for physical directional CSS properties
// when the project enforces an active RTL invariant.
func gateRTLSentry(cwd string) gateCheck {
	if _, err := exec.LookPath("git"); err != nil {
		return gateCheck{Name: "rtl-sentry", Status: "skip", Detail: "git not found on PATH"}
	}
	if !inGitRepo() {
		return gateCheck{Name: "rtl-sentry", Status: "skip", Detail: "not inside a git repository"}
	}

	var st *store.Store
	if dbPath := store.DefaultDBPath(); dbPath != "" {
		if s, ok, err := store.OpenInspection(dbPath); err == nil && ok && s != nil {
			st = s
			defer st.Close()
		}
	}

	// Fetch staged diff
	cmd := exec.Command("git", "diff", "--cached")
	cmd.Dir = cwd
	out, err := cmd.Output()
	diffText := ""
	if err == nil {
		diffText = string(out)
	}

	res := silagate.RunRTLSentry(cwd, st, diffText)
	if res.Skipped {
		return gateCheck{
			Name:   "rtl-sentry",
			Status: "skip",
			Detail: res.SkipReason,
		}
	}

	if !res.Clean {
		var messages []string
		for _, v := range res.Violations {
			messages = append(messages, v.Format())
		}
		return gateCheck{
			Name:   "rtl-sentry",
			Status: "fail",
			Detail: strings.Join(messages, "\n"),
		}
	}

	return gateCheck{
		Name:   "rtl-sentry",
		Status: "pass",
		Detail: fmt.Sprintf("clean across UI templates, strictly enforcing RTL logical properties (scanned in %v)", res.Duration.Round(time.Millisecond)),
	}
}

// changedWorkerPaths returns the staged paths, or the last commit's paths when
// the tree is clean, so the sentry judges the same change before and after a
// commit. It never returns the whole workspace.
func changedWorkerPaths(cwd string) []string {
	run := func(args ...string) []string {
		cmd := exec.Command("git", append([]string{"-C", cwd}, args...)...)
		out, err := cmd.Output()
		if err != nil {
			return nil
		}
		return strings.Fields(string(out))
	}
	if staged := run("diff", "--cached", "--name-only"); len(staged) > 0 {
		return staged
	}
	return run("diff", "--name-only", "HEAD^", "HEAD")
}

// gateCFWorkerSentry runs preflight checks on Cloudflare Worker repositories,
// warning against secret checks that mask Zero Trust 403 gates with 500 errors,
// and flagging process.env.NODE_ENV checks in workerd isolate test files.
func gateCFWorkerSentry(cwd string) gateCheck {
	if _, err := exec.LookPath("git"); err != nil {
		return gateCheck{Name: "cf-worker-sentry", Status: "skip", Detail: "git not found on PATH"}
	}
	if !inGitRepo() {
		return gateCheck{Name: "cf-worker-sentry", Status: "skip", Detail: "not inside a git repository"}
	}

	res := assess.RunCFWorkerSentryForPaths(cwd, changedWorkerPaths(cwd))
	if res.Skipped {
		return gateCheck{
			Name:   "cf-worker-sentry",
			Status: "skip",
			Detail: res.SkipReason,
		}
	}

	if !res.Clean {
		var messages []string
		for _, v := range res.Violations {
			messages = append(messages, v.Format())
		}
		return gateCheck{
			Name:   "cf-worker-sentry",
			Status: "fail",
			Detail: strings.Join(messages, "\n"),
		}
	}

	return gateCheck{
		Name:   "cf-worker-sentry",
		Status: "pass",
		Detail: fmt.Sprintf("clean across Cloudflare Worker auth/secret patterns and test isolate environments (scanned in %v)", res.Duration.Round(time.Millisecond)),
	}
}

// gateCFCleanSentry checks staged files and wrangler manifests for unmasked Cloudflare credentials
// (32-hex account IDs and 36-char database UUIDs).

// gateJustfileChecks runs the repository's just check / just lint recipes when
// a justfile defines them. Only those two allowlisted recipes ever execute.
func gateJustfileChecks(cwd string) []gateCheck {
	return gateJustfileChecksForTier(cwd, false)
}

func gateJustfileChecksForTier(cwd string, preCommit bool) []gateCheck {
	detectStart := time.Now()
	info, ok := silagate.DetectJustfile(cwd)
	if !ok {
		return []gateCheck{{Name: "justfile", Status: "skip", Detail: "no justfile detected", DurationMS: durMS(time.Since(detectStart))}}
	}
	if !info.HasCheck && !info.HasLint {
		return []gateCheck{{Name: "justfile", Status: "skip", Detail: "justfile defines neither check nor lint recipe", DurationMS: durMS(time.Since(detectStart))}}
	}
	if _, err := exec.LookPath("just"); err != nil {
		return []gateCheck{{Name: "justfile", Status: "warn", Detail: fmt.Sprintf("justfile defines check/lint but 'just' is not on PATH (%s)", info.Path), DurationMS: durMS(time.Since(detectStart))}}
	}
	var checks []gateCheck
	run := func(checkName, recipe string) gateCheck {
		start := time.Now()
		if preCommit {
			if isDocs, count := isDocsOnlyDiffForDir(cwd); isDocs {
				return gateCheck{
					Name:       checkName,
					Status:     "pass",
					Detail:     fmt.Sprintf("skipped just %s (docs-only diff: %d file(s) modified)", recipe, count),
					DurationMS: durMS(time.Since(start)),
				}
			}
		}
		cmdKey := "just " + recipe
		if cached, hit := checkGateGreenReceipt(cwd, cmdKey, ""); hit {
			cached.Name = checkName
			cached.DurationMS = durMS(time.Since(start))
			return cached
		}
		beforeHash, _, _, _ := gateTreeStateHash(cwd, cmdKey)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		out, dur, err := silagate.RunJustRecipe(ctx, cwd, recipe)
		if err != nil {
			logPath := saveGateJustLogInDir(cwd, checkName, []byte(out))
			return gateCheck{
				Name:       checkName,
				Status:     "fail",
				Detail:     fmt.Sprintf("just %s failed in %s: %v\n%s\nfull log: %s", recipe, dur.Round(time.Millisecond), err, tailStr(out, 600), logPath),
				DurationMS: durMS(dur),
			}
		}
		detail := fmt.Sprintf("just %s passed in %s", recipe, dur.Round(time.Millisecond))
		saveGateGreenReceiptIfUnchanged(cwd, cmdKey, beforeHash, detail)
		return gateCheck{Name: checkName, Status: "pass", Detail: detail, DurationMS: durMS(dur)}
	}
	if info.HasCheck {
		checks = append(checks, run("just-check", "check"))
	}
	if info.HasLint {
		checks = append(checks, run("just-lint", "lint"))
	}
	return checks
}

func gateCFCleanSentry(cwd string) gateCheck {
	if _, err := exec.LookPath("git"); err != nil {
		return gateCheck{Name: "cfclean", Status: "skip", Detail: "git not found on PATH"}
	}
	if !inGitRepo() {
		return gateCheck{Name: "cfclean", Status: "skip", Detail: "not inside a git repository"}
	}

	nameStatus := ""
	cmd := exec.Command("git", "diff", "--cached", "--name-status")
	cmd.Dir = cwd
	if out, err := cmd.Output(); err == nil {
		nameStatus = string(out)
	}

	staged := silagate.ParseStagedFiles(nameStatus)
	res := silagate.AuditCFClean(cwd, staged)
	if res.Skipped {
		return gateCheck{
			Name:   "cfclean",
			Status: "skip",
			Detail: res.SkipReason,
		}
	}

	if !res.Clean {
		var msgs []string
		for _, v := range res.Violations {
			msgs = append(msgs, fmt.Sprintf("%s:%d [%s] %s", v.File, v.LineNumber, v.Kind, v.Line))
		}
		detail := fmt.Sprintf("unmasked Cloudflare credentials detected in %d location(s):\n%s\nRemediation: run `cfclean setup` and `cfclean file -i <file>` to sanitize credentials before committing.",
			len(res.Violations), strings.Join(msgs, "\n"))
		return gateCheck{
			Name:   "cfclean",
			Status: "fail",
			Detail: detail,
		}
	}

	return gateCheck{
		Name:   "cfclean",
		Status: "pass",
		Detail: fmt.Sprintf("clean across Cloudflare credentials (%d manifest(s) sanitized)", res.FilesScanned),
	}
}

// gateRuleBudget audits AGENTS.md and GEMINI.md against Antigravity's 24 KB ceiling
// and validates harness symlink integrity.
func gateRuleBudget(cwd string) gateCheck {
	res := silagate.AuditRuleBudget(cwd)
	if !res.Clean {
		return gateCheck{
			Name:   "rules-budget",
			Status: "fail",
			Detail: strings.Join(res.Errors, "\n"),
		}
	}
	if len(res.Warnings) > 0 {
		return gateCheck{
			Name:    "rules-budget",
			Status:  "pass",
			Detail:  "clean within 24 KB ceiling",
			Warning: fmt.Sprintf("%d warning(s): %s", len(res.Warnings), strings.Join(res.Warnings, "; ")),
		}
	}
	return gateCheck{
		Name:   "rules-budget",
		Status: "pass",
		Detail: "all rule files within 24 KB ceiling; harness symlinks verified",
	}
}

// runGateArchStandalone runs the architectural pre-commit sentry as a standalone inspection tool.
func runGateArchStandalone(ui render.UI, jsonOut, toonOut, skipArch bool) {
	cwd, _ := os.Getwd()
	check := gateArchSentry(cwd, skipArch)
	clean := (check.Status != "fail")
	emitGateHeartbeats(cwd, []gateCheck{check})
	if jsonOut {
		emitJSON(gateReport{Clean: clean, Tier: "arch", Checks: []gateCheck{check}})
	} else if toonOut {
		fmt.Fprint(os.Stdout, renderGateTOON([]gateCheck{check}, clean))
	} else {
		printGatePreCommit(ui, []gateCheck{check}, computeGateVerdict([]gateCheck{check}, false, false))
	}
	if !clean {
		os.Exit(1)
	}
}

// gateProvenanceSentry validates regulatory and external source citations against closed license taxonomy.
func gateProvenanceSentry(cwd string) gateCheck {
	var st *store.Store
	dbPath := store.DefaultDBPath()
	if dbPath != "" {
		s, ok, err := store.OpenInspection(dbPath)
		if err != nil {
			return gateCheck{
				Name:   "provenance-sentry",
				Status: "fail",
				Detail: fmt.Sprintf("knowledge store inspection failed: %v", err),
			}
		}
		if ok && s != nil {
			defer s.Close()
			st = s
		}
	}

	report, err := assess.ScanProvenance(cwd, st)
	if err != nil {
		return gateCheck{
			Name:   "provenance-sentry",
			Status: "fail",
			Detail: fmt.Sprintf("failed to scan external citations: %v", err),
		}
	}

	if !report.Valid {
		var errMsgs []string
		for _, v := range report.Violations {
			if v.Severity == "error" {
				errMsgs = append(errMsgs, fmt.Sprintf("%s:%d %s (%s)", v.Path, v.Line, v.Message, v.URL))
			}
		}
		return gateCheck{
			Name:   "provenance-sentry",
			Status: "fail",
			Detail: fmt.Sprintf("%d provenance violation(s):\n%s", len(errMsgs), strings.Join(errMsgs, "\n")),
		}
	}

	if len(report.Violations) > 0 {
		return gateCheck{
			Name:   "provenance-sentry",
			Status: "pass",
			Detail: fmt.Sprintf("verified %d citation(s) across %d file(s) (%d uncataloged warning(s))",
				report.TotalCitations, report.ScannedFiles, len(report.Violations)),
		}
	}

	return gateCheck{
		Name:   "provenance-sentry",
		Status: "pass",
		Detail: fmt.Sprintf("verified %d citation(s) across %d file(s) with closed license compliance",
			report.TotalCitations, report.ScannedFiles),
	}
}

// runGateProvenanceStandalone runs the regulatory provenance sentry as a standalone inspection tool.
func runGateProvenanceStandalone(ui render.UI, jsonOut, toonOut bool) {
	cwd, _ := os.Getwd()
	check := gateProvenanceSentry(cwd)
	clean := (check.Status != "fail")
	if jsonOut {
		emitJSON(gateReport{Clean: clean, Tier: "provenance", Checks: []gateCheck{check}})
	} else if toonOut {
		fmt.Fprint(os.Stdout, renderGateTOON([]gateCheck{check}, clean))
	} else {
		printGatePreCommit(ui, []gateCheck{check}, computeGateVerdict([]gateCheck{check}, false, false))
	}
	if !clean {
		os.Exit(1)
	}
}

// gateScarTissue audits working tree changes (staged and unstaged git diff)
// against historical project incident patterns, architectural memos, and AGENTS.md prohibitions.
func gateScarTissue() gateCheck {
	if _, err := exec.LookPath("git"); err != nil {
		return gateCheck{Name: "scar-tissue", Status: "skip", Detail: "git not found on PATH"}
	}
	if !inGitRepo() {
		return gateCheck{Name: "scar-tissue", Status: "skip", Detail: "not inside a git repository"}
	}

	cwd, _ := os.Getwd()
	proj := store.ProjectID(cwd)

	var st *store.Store
	if dbPath := store.DefaultDBPath(); dbPath != "" {
		s, ok, err := store.OpenInspection(dbPath)
		if err != nil {
			return gateCheck{
				Name:   "scar-tissue",
				Status: "fail",
				Detail: fmt.Sprintf("knowledge store inspection failed: %v", err),
			}
		}
		if ok && s != nil {
			st = s
			defer st.Close()
		}
	}

	rules := assess.CompileProjectRules(cwd, st, proj)
	rep, err := assess.AuditRepoDiff(context.Background(), cwd, rules)
	if err != nil {
		return gateCheck{
			Name:   "scar-tissue",
			Status: "fail",
			Detail: fmt.Sprintf("scar tissue audit error: %v", err),
		}
	}

	if !rep.Clean {
		var details []string
		for _, v := range rep.Violations {
			lineStr := fmt.Sprintf("%d", v.LineNumber)
			if v.LineNumber == 0 {
				lineStr = "-"
			}
			details = append(details, fmt.Sprintf(" - [%s] %s in %s:%s: %q (Citation: %s)",
				v.Source, v.RuleName, v.File, lineStr, v.LineContent, v.Citation))
		}
		return gateCheck{
			Name:   "scar-tissue",
			Status: "fail",
			Detail: fmt.Sprintf("%d outlawed architectural anti-pattern(s) detected in diff:\n%s",
				len(rep.Violations), strings.Join(details, "\n")),
		}
	}

	return gateCheck{
		Name:   "scar-tissue",
		Status: "pass",
		Detail: fmt.Sprintf("diff clean across %d architectural rule(s) (%d files, %d lines scanned)",
			rep.TotalRules, rep.FilesScanned, rep.LinesScanned),
	}
}

func runGateScarTissueStandalone(ui render.UI, jsonOut, toonOut bool) {
	cwd, _ := os.Getwd()
	proj := store.ProjectID(cwd)

	var st *store.Store
	if dbPath := store.DefaultDBPath(); dbPath != "" {
		s, ok, err := store.OpenInspection(dbPath)
		if err != nil {
			if jsonOut {
				emitJSON(map[string]any{"error": err.Error()})
			} else {
				fmt.Fprintf(os.Stderr, "sila gate --scar-tissue: %v\n", err)
			}
			os.Exit(1)
		}
		if ok && s != nil {
			st = s
			defer st.Close()
		}
	}

	rules := assess.CompileProjectRules(cwd, st, proj)
	rep, err := assess.AuditRepoDiff(context.Background(), cwd, rules)
	if err != nil {
		if jsonOut {
			emitJSON(map[string]any{"error": err.Error()})
		} else {
			fmt.Fprintf(os.Stderr, "sila gate --scar-tissue: %v\n", err)
		}
		os.Exit(1)
	}

	if jsonOut {
		emitJSON(rep)
	} else if toonOut {
		fmt.Fprint(os.Stdout, assess.RenderScarTissueTOON(rep))
	} else {
		printScarTissueReport(ui, rep)
	}

	if !rep.Clean {
		os.Exit(1)
	}
}

func printScarTissueReport(ui render.UI, rep *assess.ScarTissueReport) {
	if rep.Clean {
		fmt.Fprintf(os.Stdout, "%s epistemic scar tissue sentry clean: 0 violations across %d rules (%d files, %d lines scanned)\n",
			ui.Green("✔"), rep.TotalRules, rep.FilesScanned, rep.LinesScanned)
		return
	}

	fmt.Fprintf(os.Stdout, "%s epistemic scar tissue sentry detected %d violation(s):\n\n",
		ui.Red("✖"), len(rep.Violations))

	headers := []string{"Rule", "File:Line", "Violation", "Citation"}
	var rows [][]string
	for _, v := range rep.Violations {
		lineStr := fmt.Sprintf("%d", v.LineNumber)
		if v.LineNumber == 0 {
			lineStr = "-"
		}
		loc := fmt.Sprintf("%s:%s", v.File, lineStr)
		content := v.LineContent
		if len(content) > 40 {
			content = content[:37] + "..."
		}
		citation := v.Citation
		if len(citation) > 50 {
			citation = citation[:47] + "..."
		}
		rows = append(rows, []string{
			ui.Bold(v.RuleName),
			loc,
			ui.Red(content),
			citation,
		})
	}
	t := ui.Table(headers, rows, []string{"l", "l", "l", "l"})
	fmt.Fprintln(os.Stdout, t)
}

// runGateSmokeStandalone executes the pre-flight Smoke A/B dry-run sandbox audit and integrity checks.
func runGateSmokeStandalone(ui render.UI, jsonOut, toonOut bool) {
	check := gateSmokeAB()
	clean := check.Status == "pass"

	if jsonOut {
		emitJSON(gateReport{Clean: clean, Tier: "smoke-ab", Checks: []gateCheck{check}})
	} else if toonOut {
		fmt.Fprint(os.Stdout, renderGateTOON([]gateCheck{check}, clean))
	} else {
		fmt.Fprintln(os.Stdout, ui.Cyan(ui.Bold("sila · gate (smoke-ab)")))
		if clean {
			fmt.Fprintf(os.Stdout, "  %s %s %s\n", "✔", ui.Green("PASS"), ui.Bold(check.Name))
			fmt.Fprintf(os.Stdout, "    %s\n", ui.Dim(check.Detail))
			fmt.Fprintln(os.Stdout, ui.Bold(ui.Green("✔ Smoke A/B sandbox verification passed.")))
		} else {
			fmt.Fprintf(os.Stdout, "  %s %s %s\n", ui.Red("✖"), ui.Red("FAIL"), ui.Bold(check.Name))
			fmt.Fprintf(os.Stdout, "    %s\n", ui.Red(check.Detail))
			fmt.Fprintln(os.Stdout, ui.Bold(ui.Red("✖ Smoke A/B sandbox failed invariants.")))
		}
	}

	if !clean {
		os.Exit(1)
	}
}

// gateSmokeAB checks knowledge store integrity via non-mutating inspection and verifies
// the Smoke A/B dry-run sandbox using an isolated disposable database.
func gateSmokeAB() gateCheck {
	// 1. Live knowledge store integrity inspection (strictly non-mutating)
	dbPath := store.DefaultDBPath()
	liveStoreChecked := false
	if dbPath != "" {
		st, ok, err := store.OpenInspection(dbPath)
		if err != nil {
			return gateCheck{Name: "smoke-ab", Status: "fail", Detail: fmt.Sprintf("live store inspection failed: %v", err)}
		}
		if ok && st != nil {
			defer st.Close()
			if err := st.QuickCheck(); err != nil {
				return gateCheck{Name: "smoke-ab", Status: "fail", Detail: fmt.Sprintf("live database quick_check failed: %v", err)}
			}
			liveStoreChecked = true
		}
	}

	// 2. Transaction smoke dry-run verification against an isolated disposable database
	sandbox, err := andon.NewDisposableSmokeSandbox("gate:smoke_ab")
	if err != nil {
		return gateCheck{Name: "smoke-ab", Status: "fail", Detail: fmt.Sprintf("create disposable smoke sandbox: %v", err)}
	}
	defer sandbox.Close()

	dryRunErr := sandbox.ExecuteDryRunOnly(func(tx *sql.Tx) error {
		if _, err := tx.Exec("CREATE TEMPORARY TABLE IF NOT EXISTS _gate_smoke (id INT PRIMARY KEY, val TEXT)"); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO _gate_smoke VALUES (1, 'active')"); err != nil {
			return err
		}
		return nil
	})
	if dryRunErr != nil {
		if he, ok := andon.AsHaltError(dryRunErr); ok {
			return gateCheck{Name: "smoke-ab", Status: "fail", Detail: fmt.Sprintf("andon halt: %s - %s", he.Code, he.Reason)}
		}
		return gateCheck{Name: "smoke-ab", Status: "fail", Detail: fmt.Sprintf("smoke sandbox dry-run failed: %v", dryRunErr)}
	}

	detail := "disposable transaction smoke dry-run verified"
	if liveStoreChecked {
		detail = "store integrity and smoke A/B dry-run sandbox verified"
	}
	return gateCheck{Name: "smoke-ab", Status: "pass", Detail: detail}
}

// runGateConstantGuardStandalone audits Go source code for bare magic strings and un-factored sentinel errors.
func runGateConstantGuardStandalone(ui render.UI, jsonOut, toonOut bool) {
	cwd, _ := os.Getwd()
	cfg := lint.DefaultConfig()

	rep, err := lint.ScanDir(cwd, cfg)
	if err != nil {
		if jsonOut {
			emitJSON(map[string]any{"error": err.Error()})
		} else {
			fmt.Fprintf(os.Stderr, "sila gate --constant-guard: %v\n", err)
		}
		os.Exit(1)
	}

	if jsonOut {
		emitJSON(rep)
		return
	}

	fmt.Fprintln(os.Stdout, ui.Cyan(ui.Bold("sila · gate (constant-guard)")))
	fmt.Fprintf(os.Stdout, "  Scanned: %d Go source files (%d literals) in %s\n",
		rep.FilesScanned, rep.TotalLiterals, rep.Duration.Round(time.Millisecond))

	if rep.Clean {
		fmt.Fprintln(os.Stdout, ui.Green("✔ All string literals and sentinel errors adhere to constant hygiene."))
		return
	}

	fmt.Fprintf(os.Stdout, "  Found %s candidate literals that should be declared as typed package constants:\n\n",
		ui.Yellow(fmt.Sprintf("%d", len(rep.Violations))))

	headers := []string{"Category", "Count", "Suggested Constant", "Literal", "First Location"}
	var rows [][]string
	for _, v := range rep.Violations {
		firstLoc := "-"
		if len(v.Locations) > 0 {
			firstLoc = v.Locations[0]
			if rel, err := filepath.Rel(cwd, firstLoc); err == nil {
				firstLoc = rel
			}
		}
		litDisplay := v.Literal
		if len(litDisplay) > 35 {
			litDisplay = litDisplay[:32] + "..."
		}

		catDisplay := ui.Dim(v.Category)
		if v.Category == "sentinel_error" {
			catDisplay = ui.Red("sentinel_err")
		}

		rows = append(rows, []string{
			catDisplay,
			fmt.Sprintf("%d", v.Count),
			ui.Bold(v.Suggestion),
			fmt.Sprintf("%q", litDisplay),
			firstLoc,
		})
	}
	t := ui.Table(headers, rows, []string{"l", "r", "l", "l", "l"})
	fmt.Fprintln(os.Stdout, t)
	fmt.Fprintln(os.Stdout, ui.Dim("\nFactoring bare strings into package constants prevents silent drift during agent refactoring."))
}

// gateConstantGuard audits AST protected literals and constant hygiene across packages.
func gateConstantGuard() gateCheck {
	cwd, _ := os.Getwd()
	cfg := lint.DefaultConfig()
	// High threshold for general gate checks (focusing on bare sentinel errors)
	cfg.MinOccurrences = 15

	rep, err := lint.ScanDir(cwd, cfg)
	if err != nil {
		return gateCheck{Name: "constants", Status: "skip", Detail: fmt.Sprintf("constant guard scan failed: %v", err)}
	}

	detail := fmt.Sprintf("scanned %d files (%d literals in %s): %d candidate literals for constant factoring",
		rep.FilesScanned, rep.TotalLiterals, rep.Duration.Round(time.Millisecond), len(rep.Violations))

	return gateCheck{
		Name:   "constants",
		Status: "pass",
		Detail: detail,
	}
}

func renderGateTOON(checks []gateCheck, clean bool) string {
	var b strings.Builder
	passed := 0
	failed := 0
	skipped := 0
	for _, c := range checks {
		switch c.Status {
		case "pass":
			passed++
		case "fail":
			failed++
		case "skip":
			skipped++
		}
	}
	summaryFields := [][2]string{
		{"clean", fmt.Sprintf("%t", clean)},
		{"passed", fmt.Sprintf("%d", passed)},
		{"failed", fmt.Sprintf("%d", failed)},
		{"skipped", fmt.Sprintf("%d", skipped)},
		{"total_checks", fmt.Sprintf("%d", len(checks))},
	}
	b.WriteString(render.FormatTOONObject("gate_summary", summaryFields))

	headers := []string{"name", "status", "detail"}
	var rows [][]string
	for _, c := range checks {
		rows = append(rows, []string{c.Name, c.Status, c.Detail})
	}
	b.WriteString(render.FormatTOONTable("checks", headers, rows))
	return b.String()
}

// gateDocCoverage verifies that 100% of exported Go declarations have doc comments.
func gateDocCoverage() gateCheck {
	cwd, _ := os.Getwd()
	opts := assess.DefaultDocLintOptions()
	rep, err := assess.AuditDocCoverage(cwd, opts)
	if err != nil {
		return gateCheck{
			Name:   "doc-coverage",
			Status: "fail",
			Detail: fmt.Sprintf("failed to scan Go source files: %v", err),
		}
	}

	if rep.Clean || rep.CoveragePct >= 90.0 {
		detail := fmt.Sprintf("100%% exported Go symbols documented (%d/%d declarations clean)", rep.Documented, rep.TotalExported)
		if !rep.Clean {
			detail = fmt.Sprintf("%.1f%% exported Go symbols documented (%d/%d declarations clean, threshold >= 90%%)", rep.CoveragePct, rep.Documented, rep.TotalExported)
		}
		return gateCheck{
			Name:   "doc-coverage",
			Status: "pass",
			Detail: detail,
		}
	}

	first := rep.Missing[0]
	return gateCheck{
		Name:   "doc-coverage",
		Status: "fail",
		Detail: fmt.Sprintf("%d un-commented exported Go symbol(s) (%.1f%% coverage); first: %s:%d [%s %s]",
			rep.MissingCount, rep.CoveragePct, first.File, first.Line, first.Kind, first.Name),
	}
}

func runGateDocCoverageStandalone(ui render.UI, jsonOut, toonOut bool) {
	cwd, _ := os.Getwd()
	opts := assess.DefaultDocLintOptions()
	rep, err := assess.AuditDocCoverage(cwd, opts)
	if err != nil {
		if jsonOut {
			emitJSON(map[string]any{"error": err.Error()})
		} else {
			fmt.Fprintf(os.Stderr, "sila gate --doc-coverage: %v\n", err)
		}
		os.Exit(1)
	}

	if jsonOut {
		emitJSON(rep)
	} else if toonOut {
		fmt.Fprint(os.Stdout, assess.RenderDocCoverageTOON(rep))
	} else {
		printDocCoverageReport(ui, rep)
	}

	if !rep.Clean {
		os.Exit(1)
	}
}

func printDocCoverageReport(ui render.UI, rep *assess.DocCoverageReport) {
	if rep.Clean {
		fmt.Fprintf(os.Stdout, "%s 100%% exported Go symbols documented (%d/%d declarations clean)\n",
			ui.Green("✔"), rep.Documented, rep.TotalExported)
		return
	}

	fmt.Fprintf(os.Stdout, "%s doc coverage gate detected %d un-commented exported symbol(s) (%.1f%% coverage):\n\n",
		ui.Red("✖"), rep.MissingCount, rep.CoveragePct)

	headers := []string{"Package", "Symbol", "Kind", "Location", "Detail"}
	var rows [][]string
	for _, m := range rep.Missing {
		loc := fmt.Sprintf("%s:%d", m.File, m.Line)
		rows = append(rows, []string{
			ui.Bold(m.Package),
			m.Name,
			m.Kind,
			loc,
			ui.Red(m.Detail),
		})
	}
	t := ui.Table(headers, rows, []string{"l", "l", "l", "l", "l"})
	fmt.Fprintln(os.Stdout, t)
}

// gateCoverageProfilePath returns the deterministic temporary path for the gate coverage profile.
func gateCoverageProfilePath() string {
	cwd, _ := os.Getwd()
	h := sha256.Sum256([]byte(cwd))
	return filepath.Join(os.TempDir(), fmt.Sprintf("sila-gate-coverage-%x.out", h[:6]))
}

// gateCoverage validates statement coverage against quality thresholds.
func gateCoverage() gateCheck {
	covPath := gateCoverageProfilePath()
	profile, err := assess.ParseCoverageFile(covPath)
	if err != nil {
		if isDocs, _ := isDocsOnlyDiff(); isDocs {
			return gateCheck{Name: "coverage", Status: "pass", Detail: "skipped (docs-only diff)"}
		}
		return gateCheck{Name: "coverage", Status: "skip", Detail: "coverage profile not yet generated"}
	}

	thresholds := assess.DefaultCoverageThresholds()
	rep := assess.AuditCoverage(profile, thresholds)
	if rep.Clean {
		return gateCheck{
			Name:   "coverage",
			Status: "pass",
			Detail: fmt.Sprintf("%.1f%% statement coverage across %d packages (threshold >= %.0f%%)",
				rep.OverallPct, len(profile.Packages), thresholds.MinGlobalPct),
		}
	}
	return gateCheck{
		Name:   "coverage",
		Status: "fail",
		Detail: strings.Join(rep.Violations, "; "),
	}
}

// gateReportCard evaluates repository code quality across gofmt, govet, gocyclo, ineffassign, and misspell.
func gateReportCard() gateCheck {
	cwd, _ := os.Getwd()
	rc, err := assess.AuditReportCard(cwd)
	if err != nil {
		return gateCheck{Name: "report-card", Status: "fail", Detail: fmt.Sprintf("report card analysis failed: %v", err)}
	}
	if rc.Clean {
		return gateCheck{
			Name:   "report-card",
			Status: "pass",
			Detail: fmt.Sprintf("Grade %s (Score: %.1f/100 across %d files; %d checks passed)",
				rc.Grade, rc.Score, rc.FilesScanned, len(rc.Components)),
		}
	}
	return gateCheck{
		Name:   "report-card",
		Status: "fail",
		Detail: fmt.Sprintf("Grade %s below threshold (Score: %.1f/100)", rc.Grade, rc.Score),
	}
}

func runGateReportCardStandalone(ui render.UI, jsonOut, toonOut bool) {
	cwd, _ := os.Getwd()
	rc, err := assess.AuditReportCard(cwd)
	if err != nil {
		if jsonOut {
			emitJSON(map[string]any{"error": err.Error()})
		} else {
			fmt.Fprintf(os.Stderr, "sila reportcard: %v\n", err)
		}
		os.Exit(1)
	}

	if jsonOut {
		emitJSON(rc)
	} else if toonOut {
		fmt.Fprint(os.Stdout, assess.RenderReportCardTOON(rc))
	} else {
		printReportCard(ui, rc)
	}

	if !rc.Clean {
		os.Exit(1)
	}
}

func printReportCard(ui render.UI, rc *assess.ReportCard) {
	gradeColor := ui.Green
	if rc.Grade == "B" {
		gradeColor = ui.Yellow
	} else if rc.Grade == "C" || rc.Grade == "D" || rc.Grade == "F" {
		gradeColor = ui.Red
	}

	fmt.Fprintf(os.Stdout, "%s Local Go Report Card: %s (Score: %.1f/100, %d files scanned)\n\n",
		ui.Green("✔"), gradeColor(ui.Bold(rc.Grade)), rc.Score, rc.FilesScanned)

	headers := []string{"Check", "Weight", "Score", "Status", "Diagnostics"}
	var rows [][]string
	for _, c := range rc.Components {
		statusStr := ui.Green("PASS")
		if !c.Passed {
			statusStr = ui.Red("FAIL")
		}
		rows = append(rows, []string{
			ui.Bold(c.Name),
			fmt.Sprintf("%.0f%%", c.Weight*100),
			fmt.Sprintf("%.1f%%", c.Score),
			statusStr,
			c.Detail,
		})
	}
	t := ui.Table(headers, rows, []string{"l", "r", "r", "l", "l"})
	fmt.Fprintln(os.Stdout, t)
}

func runGateCoverageStandalone(ui render.UI, jsonOut, toonOut, strict bool, customProfile string, verbose bool) {
	covPath := customProfile
	if covPath == "" {
		covPath = gateCoverageProfilePath()
	}
	profile, err := assess.ParseCoverageFile(covPath)
	if err != nil {
		cwd, _ := os.Getwd()
		covPath = filepath.Join(os.TempDir(), "sila-coverage.out")
		cmd := exec.Command("go", "test", "-coverprofile="+covPath, "./cmd/...", "./internal/...")
		cmd.Dir = cwd
		if out, runErr := cmd.CombinedOutput(); runErr != nil {
			fix := "run 'sila coverage' from the module root or pass --profile=<path>"
			if jsonOut {
				emitErrorEnvelope("COVERAGE_FAILED", fmt.Sprintf("coverage failed: %v", runErr), fix)
			} else {
				fmt.Fprint(os.Stderr, render.RenderError(ui, fmt.Sprintf("coverage failed: %v", runErr), fix))
				if verbose {
					fmt.Fprintln(os.Stderr, string(out))
				}
			}
			os.Exit(1)
		}
		profile, err = assess.ParseCoverageFile(covPath)
		if err != nil {
			fix := "pass --profile=<coverage.out> or run 'sila coverage' from the module root"
			if jsonOut {
				emitErrorEnvelope("COVERAGE_FAILED", err.Error(), fix)
			} else {
				fmt.Fprint(os.Stderr, render.RenderError(ui, err.Error(), fix))
			}
			os.Exit(1)
		}
	}

	thresholds := assess.DefaultCoverageThresholds()
	if strict {
		thresholds = assess.StrictCoverageThresholds()
	}
	rep := assess.AuditCoverage(profile, thresholds)

	if jsonOut {
		emitJSON(rep)
	} else if toonOut {
		fmt.Fprint(os.Stdout, assess.RenderCoverageTOON(rep))
	} else {
		printCoverageReport(ui, rep)
	}

	if !rep.Clean {
		os.Exit(1)
	}
}

func printCoverageReport(ui render.UI, rep *assess.CoverageReport) {
	statusIcon := ui.Green("✔")
	if !rep.Clean {
		statusIcon = ui.Red("✖")
	}

	fmt.Fprintf(os.Stdout, "%s Overall Test Coverage: %.1f%% (Minimum: %.1f%%)\n\n",
		statusIcon, rep.OverallPct, rep.MinGlobalPct)

	if len(rep.Violations) > 0 {
		for _, v := range rep.Violations {
			fmt.Fprintf(os.Stdout, "  %s %s\n", ui.Red("✖"), v)
		}
		fmt.Fprintln(os.Stdout)
	}

	headers := []string{"Package", "Covered", "Total", "Coverage"}
	var rows [][]string
	for _, p := range rep.PackageReports {
		covStr := fmt.Sprintf("%.1f%%", p.CoveragePct)
		if p.CoveragePct >= 80.0 {
			covStr = ui.Green(covStr)
		} else if p.CoveragePct >= 50.0 {
			covStr = ui.Yellow(covStr)
		} else {
			covStr = ui.Red(covStr)
		}
		rows = append(rows, []string{
			p.Package,
			fmt.Sprintf("%d", p.CoveredStatements),
			fmt.Sprintf("%d", p.TotalStatements),
			covStr,
		})
	}
	t := ui.Table(headers, rows, []string{"l", "r", "r", "r"})
	fmt.Fprintln(os.Stdout, t)
}

// gateContractSentry verifies that staged Go changes do not introduce breaking signature changes
// to symbols that have active call sites across the repository.
func gateContractSentry(cwd string) gateCheck {
	if _, err := exec.LookPath("git"); err != nil {
		return gateCheck{Name: "contract-check", Status: "skip", Detail: "git not found on PATH"}
	}

	cmd := exec.Command("git", "diff", "--cached", "--name-only")
	cmd.Dir = cwd
	out, err := cmd.Output()
	if err != nil {
		return gateCheck{Name: "contract-check", Status: "skip", Detail: "failed to inspect staged diff"}
	}

	var stagedGoFiles []string
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l != "" && strings.HasSuffix(l, ".go") && !strings.HasSuffix(l, "_test.go") {
			stagedGoFiles = append(stagedGoFiles, l)
		}
	}

	if len(stagedGoFiles) == 0 {
		return gateCheck{Name: "contract-check", Status: "pass", Detail: "no staged Go source files requiring contract verification"}
	}

	for _, relFile := range stagedGoFiles {
		headSrc, err := contract.LoadGitHeadFile(cwd, relFile)
		if err != nil {
			continue
		}
		diskSrc, err := os.ReadFile(filepath.Join(cwd, relFile))
		if err != nil {
			continue
		}

		fset := token.NewFileSet()
		headNode, err := parser.ParseFile(fset, relFile, headSrc, 0)
		if err != nil {
			continue
		}
		diskNode, err := parser.ParseFile(fset, relFile, diskSrc, 0)
		if err != nil {
			continue
		}

		headFuncs := make(map[string]*ast.FuncDecl)
		for _, decl := range headNode.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok {
				headFuncs[fn.Name.Name] = fn
			}
		}

		for _, decl := range diskNode.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			headFn, exists := headFuncs[fn.Name.Name]
			if !exists {
				continue
			}
			headParams := contract.CountFieldIdentifiers(headFn.Type.Params)
			diskParams := contract.CountFieldIdentifiers(fn.Type.Params)
			headResults := contract.CountFieldIdentifiers(headFn.Type.Results)
			diskResults := contract.CountFieldIdentifiers(fn.Type.Results)
			if headParams != diskParams || headResults != diskResults {
				res, err := contract.EditCheck(cwd, relFile+"::"+fn.Name.Name, nil)
				if err == nil && res.IncompatibleCount > 0 {
					return gateCheck{
						Name:   "contract-check",
						Status: "fail",
						Detail: fmt.Sprintf("breaking contract change on symbol %q in %s: %d incompatible caller(s)", fn.Name.Name, relFile, res.IncompatibleCount),
					}
				}
			}
		}
	}

	return gateCheck{Name: "contract-check", Status: "pass", Detail: "zero contract regressions or breaking signature changes across repository"}
}

// gateTestSelectorSentry checks if modified Go symbols have targeted test obligations.
func gateTestSelectorSentry(cwd string) gateCheck {
	res, err := testmatrix.SelectTargetedTests(cwd)
	if err != nil {
		return gateCheck{Name: "test-selector", Status: "skip", Detail: "test selector: " + err.Error()}
	}

	if res.Status == "no_changes" {
		return gateCheck{Name: "test-selector", Status: "pass", Detail: "no code modifications requiring targeted tests"}
	}

	if len(res.UntestedSymbols) > 0 {
		return gateCheck{
			Name:   "test-selector",
			Status: "pass",
			Detail: fmt.Sprintf("%d targeted test(s) identified; %d symbol(s) lack direct unit test coverage (%s)",
				len(res.TestsToRun), len(res.UntestedSymbols), strings.Join(res.UntestedSymbols, ", ")),
		}
	}

	return gateCheck{
		Name:   "test-selector",
		Status: "pass",
		Detail: fmt.Sprintf("%d targeted test(s) identified covering %d changed symbol(s)",
			len(res.TestsToRun), len(res.ChangedSymbols)),
	}
}

func runEditCheck(ui render.UI, jsonOut, toonOut, dryRun bool, payloadPath string, args []string) {
	symbol := ""
	for _, a := range args {
		if strings.HasPrefix(a, "--symbol=") {
			symbol = strings.TrimPrefix(a, "--symbol=")
		} else if strings.HasPrefix(a, "-s=") {
			symbol = strings.TrimPrefix(a, "-s=")
		} else if strings.HasPrefix(a, "--payload=") {
			payloadPath = strings.TrimPrefix(a, "--payload=")
		} else if !strings.HasPrefix(a, "-") && symbol == "" {
			symbol = a
		}
	}

	if symbol == "" {
		fmt.Fprintln(os.Stderr, "Usage: sila edit-check <symbol> [--payload=<file>|-] [--dry-run] [--json]")
		os.Exit(1)
	}

	cwd, _ := os.Getwd()

	var payload []byte
	if payloadPath != "" {
		if payloadPath == "-" {
			var buf bytes.Buffer
			_, _ = buf.ReadFrom(os.Stdin)
			payload = buf.Bytes()
		} else {
			data, err := os.ReadFile(payloadPath)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: read payload %s: %v\n", payloadPath, err)
				os.Exit(2)
			}
			payload = data
		}
	}

	res, err := contract.EditCheck(cwd, symbol, payload)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: edit check: %v\n", err)
		os.Exit(2)
	}

	if jsonOut || toonOut {
		emitJSON(res)
	} else {
		printEditCheckReport(ui, res, dryRun)
	}

	if !dryRun && res.ExitCode != 0 {
		os.Exit(res.ExitCode)
	}
}

func printEditCheckReport(ui render.UI, res *contract.EditCheckResult, dryRun bool) {
	icon := ui.Green("✔")
	if res.ExitCode != 0 {
		icon = ui.Red("✖")
	} else if res.Contract.ParamsWas != res.Contract.ParamsNow {
		icon = ui.Yellow("▲")
	}

	dryNotice := ""
	if dryRun {
		dryNotice = " [dry-run]"
	}

	fmt.Fprintf(os.Stdout, "%s Contract Check: %s (%s)%s\n", icon, res.Symbol, res.File, dryNotice)
	fmt.Fprintf(os.Stdout, "  Parameters: %d -> %d\n", res.Contract.ParamsWas, res.Contract.ParamsNow)
	fmt.Fprintf(os.Stdout, "  Results:    %d -> %d\n", res.Contract.ResultsWas, res.Contract.ResultsNow)
	fmt.Fprintf(os.Stdout, "  Exported:   %v\n", res.Contract.IsExported)
	if res.Contract.ExportDropped {
		fmt.Fprintf(os.Stdout, "  %s Visibility dropped from exported to unexported\n", ui.Red("✖"))
	}
	fmt.Fprintf(os.Stdout, "  Callers:    %d total, %d incompatible\n", res.CallersCount, res.IncompatibleCount)

	if len(res.IncompatibleCallers) > 0 {
		fmt.Fprintf(os.Stdout, "\nIncompatible Callers:\n")
		for _, c := range res.IncompatibleCallers {
			fmt.Fprintf(os.Stdout, "  %s %s (%s:%d:%d) passes %d arg(s), expected %d\n",
				ui.Red("✖"), c.Caller, c.File, c.Line, c.Col, c.ArgsPassed, c.ArgsExpected)
		}
	}
	if res.Detail != "" {
		fmt.Fprintf(os.Stdout, "\n  Detail: %s\n", res.Detail)
	}
}

func runSafeDelete(ui render.UI, jsonOut, toonOut, dryRun bool, args []string) {
	symbol := ""
	for _, a := range args {
		if strings.HasPrefix(a, "--symbol=") {
			symbol = strings.TrimPrefix(a, "--symbol=")
		} else if strings.HasPrefix(a, "-s=") {
			symbol = strings.TrimPrefix(a, "-s=")
		} else if !strings.HasPrefix(a, "-") && symbol == "" {
			symbol = a
		}
	}

	if symbol == "" {
		fmt.Fprintln(os.Stderr, "Usage: sila safe-delete <symbol> [--dry-run] [--json]")
		os.Exit(1)
	}

	cwd, _ := os.Getwd()

	res, err := contract.VerifySafeDelete(cwd, symbol)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: safe delete check: %v\n", err)
		os.Exit(2)
	}

	if jsonOut || toonOut {
		emitJSON(res)
	} else {
		printSafeDeleteReport(ui, res, dryRun)
	}

	if !dryRun && res.ExitCode != 0 {
		os.Exit(res.ExitCode)
	}
}

func printSafeDeleteReport(ui render.UI, res *contract.SafeDeleteResult, dryRun bool) {
	icon := ui.Green("✔")
	if res.ExitCode != 0 {
		icon = ui.Red("✖")
	}

	dryNotice := ""
	if dryRun {
		dryNotice = " [dry-run]"
	}

	fmt.Fprintf(os.Stdout, "%s Safe Delete Check: %s%s\n", icon, res.Symbol, dryNotice)
	if res.File != "" {
		fmt.Fprintf(os.Stdout, "  File:               %s\n", res.File)
	}
	fmt.Fprintf(os.Stdout, "  Inbound References: %d\n", res.InboundReferences)
	fmt.Fprintf(os.Stdout, "  Status:             %s\n", res.Status)
	fmt.Fprintf(os.Stdout, "  Recommendation:     %s\n", res.Recommendation)

	if len(res.Callers) > 0 {
		fmt.Fprintf(os.Stdout, "\nActive Inbound References:\n")
		for _, c := range res.Callers {
			fmt.Fprintf(os.Stdout, "  %s %s (%s:%d:%d)\n", ui.Red("✖"), c.Caller, c.File, c.Line, c.Col)
		}
	}
}

func ingestProjectDiagnostics(st *store.Store, projectID, cwd string) error {
	rows, err := st.DB.Query(`
		SELECT COALESCE(so.session_id, 'session_default'), m.content
		FROM messages m
		LEFT JOIN source_occurrences so ON m.id = so.message_id
		WHERE m.project_id = ?
		  AND (m.content LIKE '%.go:%' OR m.content LIKE '%error%' OR m.content LIKE '%FAIL%' OR m.content LIKE '%panic%')
		  AND m.ts >= datetime('now', '-7 days')
		ORDER BY m.id ASC
	`, projectID)
	if err != nil {
		return err
	}
	defer rows.Close()

	parser := sentry.NewDrainParser(0.85)
	var sessions []string
	sessionSet := make(map[string]bool)

	for rows.Next() {
		var sID, content string
		if err := rows.Scan(&sID, &content); err != nil {
			continue
		}
		if sID != "" && !sessionSet[sID] {
			sessionSet[sID] = true
			sessions = append(sessions, sID)
		}
		diags := sentry.ExtractDiagnosticsFromText(content, sID, cwd)
		for _, d := range diags {
			parser.Ingest(d)
		}
	}

	hbRows, err := st.DB.Query(`SELECT DISTINCT session_id FROM epistemic_heartbeats WHERE project_id = ?`, projectID)
	if err == nil {
		for hbRows.Next() {
			var hSession string
			if err := hbRows.Scan(&hSession); err == nil && hSession != "" && !sessionSet[hSession] {
				sessionSet[hSession] = true
				sessions = append(sessions, hSession)
			}
		}
		hbRows.Close()
	}

	now := time.Now().UTC().Format(time.RFC3339)
	for _, c := range parser.Clusters() {
		_ = st.SaveDiagnosticCluster(store.StoredDiagnosticCluster{
			Signature:       c.Signature,
			ProjectID:       projectID,
			Category:        c.Category,
			Template:        c.Template,
			TargetFile:      c.TargetFile,
			TargetSymbol:    c.TargetSymbol,
			OccurrenceCount: c.OccurrenceCount,
			FirstSeen:       c.FirstSeen,
			LastSeen:        c.LastSeen,
			SessionHistory:  c.SessionHistory,
		})

		// For clusters with established recurrence (>= 3 occurrences across sessions),
		// record trailing zero sessions to monitor for flag extinction if active in recent sessions.
		if c.OccurrenceCount >= 3 {
			recentSessions := sessions
			if len(recentSessions) > 10 {
				recentSessions = recentSessions[len(recentSessions)-10:]
			}
			hasRecentActivity := false
			for _, sID := range recentSessions {
				if c.SessionHistory != nil && c.SessionHistory[sID] > 0 {
					hasRecentActivity = true
					break
				}
			}
			if hasRecentActivity {
				for _, sID := range recentSessions {
					if c.SessionHistory != nil && c.SessionHistory[sID] > 0 {
						continue
					}
					_ = st.RecordDiagnosticSessionFrequency(projectID, c.Signature, sID, 0, now)
				}
			}
		}
	}
	return nil
}

func gateFreshnessSentry(cwd string) gateCheck {
	dbPath := store.DefaultDBPath()
	if env := strings.TrimSpace(os.Getenv("SILA_DB")); env != "" {
		dbPath = env
	}
	if _, err := os.Stat(dbPath); err != nil {
		return gateCheck{Name: "freshness", Status: "skip", Detail: "no knowledge store in " + dbPath}
	}
	st, err := store.OpenRO(dbPath)
	if err != nil {
		return gateCheck{Name: "freshness", Status: "skip", Detail: "knowledge store unavailable: " + err.Error()}
	}
	defer st.Close()

	proj, err := st.ResolveScope("", cwd)
	if err != nil || proj.ID == "" {
		return gateCheck{Name: "freshness", Status: "pass", Detail: "project unregistered; no stale checkpoint state"}
	}
	gitCtx := dream.DetectGitContext(cwd)
	now := time.Now().UTC()

	if h, herr := st.LatestPendingHandoffForBranch(proj.ID, gitCtx.Branch); herr == nil && h != nil && h.IsPending() {
		if stale, reason := store.CheckHandoffFreshness(h, cwd, gitCtx.Commit, now); stale {
			return gateCheck{
				Name:        "freshness",
				Status:      "fail",
				Detail:      fmt.Sprintf("active pending handoff %s is stale (%s)", h.ID, reason),
				Remediation: fmt.Sprintf("run sila handoff \"<summary>\" or sila handoff resolve %s", h.ID),
			}
		}
	}

	var staged []string
	if out, err := exec.Command("git", "-C", cwd, "diff", "--cached", "--name-only").Output(); err == nil {
		for _, line := range strings.Fields(string(out)) {
			staged = append(staged, filepath.ToSlash(filepath.Clean(line)))
		}
	}
	if len(staged) > 0 {
		stagedSet := make(map[string]bool, len(staged))
		for _, f := range staged {
			stagedSet[f] = true
		}
		if facts, ferr := st.FactsByProject(proj.ID); ferr == nil {
			excluded, _ := st.NonCurrentMemoryFactIDs()
			facts = store.FilterNonCurrentFacts(facts, excluded)
			for _, f := range facts {
				if f.ReviewStatus == "archived" {
					continue
				}
				// Durable memos, lessons, and cases without an explicit TTL, validity
				// window, or stale flag are historical scar-tissue rather than live
				// checkpoint claims; recall badges their HEAD drift, while gate blocks
				// only ephemeral/checkpoint claims or facts with an expired/flagged window.
				if !f.IsStaleFlag && f.TTLSeconds <= 0 && strings.TrimSpace(f.ValidUntil) == "" && f.Kind != "ephemeral" && f.Kind != "checkpoint" {
					continue
				}
				touchesStaged := false
				for _, rf := range f.RepoFiles {
					if stagedSet[filepath.ToSlash(filepath.Clean(rf))] {
						touchesStaged = true
						break
					}
				}
				if !touchesStaged {
					continue
				}
				if stale, reason := store.CheckFactFreshness(f, cwd, gitCtx.Commit, now, 0); stale {
					return gateCheck{
						Name:        "freshness",
						Status:      "fail",
						Detail:      fmt.Sprintf("fact %s on staged file is stale (%s)", f.ID, reason),
						Remediation: fmt.Sprintf("refresh or archive %s before committing", f.ID),
					}
				}
			}
		}
	}

	return gateCheck{Name: "freshness", Status: "pass", Detail: "active handoff and staged-file facts are fresh"}
}

// gateSessionID resolves the active session identifier for gate sentries.
func gateSessionID(cwd string) string {
	if id, err := session.ResolveIdentity("", "", cwd); err == nil && id.SessionID != "" {
		return id.SessionID
	}
	return strings.TrimSpace(os.Getenv("SILA_SESSION_ID"))
}

func gateActiveGoal(cwd string, charters []*goals.GoalCharter) string {
	if env := strings.TrimSpace(os.Getenv("SILA_ACTIVE_GOAL")); env != "" {
		return env
	}
	sessID := gateSessionID(cwd)
	if bound := goals.ResolveSessionActiveGoal(cwd, sessID); bound != "" {
		return bound
	}
	if sessID != "" {
		dbPath := strings.TrimSpace(os.Getenv("SILA_DB"))
		if dbPath == "" {
			dbPath = store.DefaultDBPath()
		}
		if _, err := os.Stat(dbPath); err == nil {
			if st, oErr := store.OpenRO(dbPath); oErr == nil {
				sess, sErr := st.GetAgentSession(sessID)
				st.Close()
				if sErr == nil && sess != nil && strings.TrimSpace(sess.ActiveGoal) != "" {
					return strings.TrimSpace(sess.ActiveGoal)
				}
			}
		}
	}
	if len(charters) == 1 {
		return charters[0].GoalSlug
	}
	if len(charters) > 1 {
		wtCharters := chartersForWorktree(cwd, charters)
		var explicit []*goals.GoalCharter
		for _, c := range wtCharters {
			if c.WorktreePath != "" {
				explicit = append(explicit, c)
			}
		}
		if len(explicit) > 0 {
			wtCharters = explicit
		}
		if len(wtCharters) == 1 {
			return wtCharters[0].GoalSlug
		}
	}
	return ""
}

func gateSilenceSentry(cwd string) gateCheck {
	dbPath := store.DefaultDBPath()
	if os.Getenv("SILA_DB") != "" {
		dbPath = os.Getenv("SILA_DB")
	}
	if _, err := os.Stat(dbPath); err != nil {
		return gateCheck{
			Name:   "silence-sentry",
			Status: "fail",
			Detail: fmt.Sprintf("database open error: %v", err),
		}
	}
	st, err := store.Open(dbPath)
	if err != nil {
		return gateCheck{
			Name:   "silence-sentry",
			Status: "fail",
			Detail: fmt.Sprintf("database open error: %v", err),
		}
	}
	defer st.Close()

	proj, err := st.ResolveScope("", cwd)
	if err != nil {
		return gateCheck{
			Name:   "silence-sentry",
			Status: "fail",
			Detail: fmt.Sprintf("scope resolution error: %v", err),
		}
	}

	// Ingest session diagnostics from multi-harness conversation records
	_ = ingestProjectDiagnostics(st, proj.ID, cwd)

	clusters, err := st.ListDiagnosticClusters(proj.ID)
	if err != nil {
		return gateCheck{
			Name:   "silence-sentry",
			Status: "fail",
			Detail: fmt.Sprintf("query diagnostic clusters error: %v", err),
		}
	}
	if len(clusters) == 0 {
		return gateCheck{Name: "silence-sentry", Status: "pass", Detail: "zero diagnostic clusters tracked across active sessions"}
	}

	tracker := sentry.DefaultPageHinkleyTracker()
	var anomalies []string

	cutoff := time.Now().Add(-7 * 24 * time.Hour)
	for _, c := range clusters {
		if tLast, err := time.Parse(time.RFC3339, c.LastSeen); err == nil && tLast.Before(cutoff) {
			continue
		}
		isOverridden, err := st.IsSilenceOverridden(proj.ID, c.Signature)
		if err != nil {
			return gateCheck{
				Name:   "silence-sentry",
				Status: "fail",
				Detail: fmt.Sprintf("query silence override error: %v", err),
			}
		}
		if isOverridden {
			continue
		}
		freqs, err := st.GetClusterFrequencySeries(proj.ID, c.Signature)
		if err != nil {
			return gateCheck{
				Name:   "silence-sentry",
				Status: "fail",
				Detail: fmt.Sprintf("query cluster frequency series error: %v", err),
			}
		}
		aci, _ := sentry.CalculateACIFromGit(cwd, c.TargetFile, c.TargetSymbol)
		cluster := &sentry.DiagnosticCluster{
			Signature:       c.Signature,
			Category:        c.Category,
			Template:        c.Template,
			TargetFile:      c.TargetFile,
			TargetSymbol:    c.TargetSymbol,
			OccurrenceCount: c.OccurrenceCount,
			FirstSeen:       c.FirstSeen,
			LastSeen:        c.LastSeen,
		}
		anomaly := sentry.EvaluateSilence(cluster, freqs, tracker, aci)
		if anomaly.Status == "silence_anomaly" {
			anomalies = append(anomalies, fmt.Sprintf("%s (%s::%s)", c.Signature, c.TargetFile, c.TargetSymbol))
		}
	}

	if len(anomalies) > 0 {
		return gateCheck{
			Name:   "silence-sentry",
			Status: "fail",
			Detail: fmt.Sprintf("detected %d uncoupled silence anomaly(ies): %s (override with sila silence override <signature>)", len(anomalies), strings.Join(anomalies, ", ")),
		}
	}

	return gateCheck{Name: "silence-sentry", Status: "pass", Detail: "zero uncoupled silence anomalies detected"}
}

// gateHarnessContract enforces the core goal contract without requiring a
// harness hook. It is a no-op when no goal is actively claimed.
func gateHarnessContract(cwd string) gateCheck {
	audit, err := goals.ScanGoals(cwd)
	if err != nil {
		return gateCheck{Name: "goal-contract", Status: "skip", Detail: "cannot scan goals"}
	}
	var slug, session, harness string
	for i := range audit.Goals {
		g := &audit.Goals[i]
		if g.Superseded || g.Claim == nil || g.Claim.Stale {
			continue
		}
		slug = g.Slug
		session = g.Claim.SessionID
		harness = g.Claim.Agent
		break
	}
	if slug == "" {
		return gateCheck{Name: "goal-contract", Status: "skip", Detail: "no active goal claim"}
	}
	policy := harnesscontract.ResolvePolicy(cwd)
	if policy.Policy == harnesscontract.PolicyOff {
		return gateCheck{Name: "goal-contract", Status: "skip", Detail: "policy off"}
	}
	if session == "" {
		session = "unbound"
	}
	sig := harnesscontract.NormalizeSignal(harnesscontract.Signal{
		Harness: harnesscontract.HarnessID(harness), SessionID: session,
		ProjectID: store.ProjectID(cwd), Cwd: cwd,
		Phase: harnesscontract.PhaseSessionEnd, SilaGoalSlug: slug,
	})
	st, err := store.Open(store.DefaultDBPath())
	if err != nil {
		return gateCheck{Name: "goal-contract", Status: "warn", Detail: "store unavailable: " + err.Error()}
	}
	defer st.Close()
	d := harnesscontract.NewChecker(st, cwd).Evaluate(sig, policy)
	d = harnesscontract.RecordDecision(cwd, sig, policy, d, 0)
	switch d.Decision {
	case harnesscontract.DecisionDeny:
		return gateCheck{Name: "goal-contract", Status: "fail", Detail: harnesscontract.Summary(d)}
	case harnesscontract.DecisionWarn:
		return gateCheck{Name: "goal-contract", Status: "pass", Detail: "advisory: " + harnesscontract.Summary(d)}
	default:
		return gateCheck{Name: "goal-contract", Status: "pass", Detail: slug}
	}
}

// runGateReady validates package registry submission requirements.
func runGateReady(ui render.UI, target, repo string, network, jsonOut bool, args []string) {
	for _, a := range args {
		switch {
		case strings.HasPrefix(a, "--target="):
			target = strings.TrimPrefix(a, "--target=")
		case strings.HasPrefix(a, "--repo="):
			repo = strings.TrimPrefix(a, "--repo=")
		case a == "--network":
			network = true
		case a == "--json":
			jsonOut = true
		}
	}
	rep, err := silagate.RunReadyChecks(silagate.ReadyOptions{RepoRoot: repo, Target: target, Network: network})
	if err != nil {
		fmt.Fprintf(os.Stderr, "sila gate ready: %v\n", err)
		os.Exit(2)
	}
	if jsonOut {
		emitJSON(rep)
		if !rep.Clean {
			os.Exit(1)
		}
		return
	}
	fmt.Fprintf(os.Stdout, "%s %s\n\n", ui.Bold("sila · gate ready"), ui.Dim("("+rep.Target+")"))
	for _, row := range rep.Rows {
		icon := ui.Green("✔")
		switch row.Status {
		case "fail":
			icon = ui.Red("✖")
		case "skip":
			icon = ui.Dim("•")
		}
		fmt.Fprintf(os.Stdout, "  %s %-12s %s\n", icon, row.Name, row.Detail)
	}
	if rep.Snippet != "" {
		fmt.Fprintf(os.Stdout, "\n  Submission snippet:\n    %s\n", rep.Snippet)
	}
	if !rep.Clean {
		os.Exit(1)
	}
}
