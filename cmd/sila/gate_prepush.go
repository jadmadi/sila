package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/jadmadi/sila/internal/assist"
	"github.com/jadmadi/sila/internal/onboard"
	"github.com/jadmadi/sila/internal/render"
	"github.com/jadmadi/sila/internal/store"
)

// sanitizedChildTestEnv returns a copy of os.Environ() with Git hook/index
// override variables and SILA_GATE_SANDBOX removed so child `go test` / `go build`
// subprocesses that run `git add`/`git commit` in temporary test repos cannot
// corrupt the outer repository's `.git/index` or mis-trigger sandbox checks.
func sanitizedChildTestEnv() []string {
	env := os.Environ()
	out := make([]string, 0, len(env))
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "GIT_INDEX_FILE", "GIT_DIR", "GIT_WORK_TREE", "GIT_PREFIX",
			"GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
			"SILA_GATE_SANDBOX":
			continue
		}
		out = append(out, entry)
	}
	return out
}

// isDisposableGateSandbox reports whether cwd is a temporary worktree created
// by `sila gate pipeline` or explicitly marked with SILA_GATE_SANDBOX=1.
func isDisposableGateSandbox(cwd string) bool {
	if os.Getenv("SILA_GATE_SANDBOX") == "1" {
		return true
	}
	norm := filepath.ToSlash(filepath.Clean(cwd))
	base := filepath.Base(norm)
	return strings.HasPrefix(base, "gate-") &&
		(strings.Contains(norm, "/.git/worktrees/") || strings.Contains(norm, "/.git/sila-worktrees/"))
}

// prePushChangedPaths returns the deduplicated repo-relative paths modified
// between the base branch (origin/main, main, or HEAD~1) and HEAD, plus any
// uncommitted working-tree paths.
func prePushChangedPaths(cwd string) ([]string, bool) {
	seen := make(map[string]bool)
	var paths []string
	addPath := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		paths = append(paths, p)
	}

	diffOK := false
	for _, spec := range []string{"origin/main...HEAD", "main...HEAD", "HEAD~1..HEAD"} {
		cmd := exec.Command("git", "diff", "--name-only", spec)
		if cwd != "" {
			cmd.Dir = cwd
		}
		out, err := cmd.Output()
		if err != nil {
			continue
		}
		diffOK = true
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			addPath(line)
		}
		break
	}

	if porcelain, ok := gitPorcelainLinesInDir(cwd); ok {
		diffOK = true
		for _, line := range porcelain {
			addPath(parsePorcelainPath(line))
		}
	}
	return paths, diffOK
}

// gateTestsPrePushInDir runs diff-scoped Go tests for default/pre-push validation.
// When an active goal declares a verified verification contract, it runs that
// authoritative command first; docs-only changes skip go test; dependency-only
// changes run go build ./... plus affected non-e2e packages; code changes verify
// cross-package compilation (`go build ./...`) plus `-race` on directly changed
// packages (falling back to non-race if CGO_ENABLED=0 is set in the environment).
func gateTestsPrePushInDir(cwd string) gateCheck {
	if chk, handled := gateActiveGoalContractTest(cwd); handled {
		return chk
	}
	if _, err := exec.LookPath("go"); err != nil {
		return gateCheck{Name: "tests", Status: "skip", Detail: "go toolchain not found on PATH"}
	}

	paths, gitOK := prePushChangedPaths(cwd)
	if !gitOK {
		return runGateScopedGoTests(cwd, []string{"./..."}, false, os.Getenv("CGO_ENABLED") != "0")
	}
	if len(paths) == 0 {
		return gateCheck{Name: "tests", Status: "pass", Detail: "skipped go test (no branch diff vs base)"}
	}

	porcelain := make([]string, 0, len(paths))
	allDocs := true
	for _, p := range paths {
		porcelain = append(porcelain, " M "+p)
		if !isDocOrGoalLedgerPath(p) {
			allDocs = false
		}
	}
	if allDocs {
		return gateCheck{
			Name:   "tests",
			Status: "pass",
			Detail: fmt.Sprintf("skipped go test (docs-only push: %d file(s) changed)", len(paths)),
		}
	}

	useRace := os.Getenv("CGO_ENABLED") != "0"
	depOnly, rawChangedPkgs := classifyDependencyOnlyDiff(porcelain)
	if depOnly {
		return gateDependencyScopedTests(cwd)
	}
	if hasBuildScriptChange(porcelain) {
		return runGateScopedGoTests(cwd, []string{"./..."}, false, useRace)
	}

	pkgs := filterExistingGoPackages(cwd, rawChangedPkgs)
	hasDepManifest := hasDependencyManifestChange(porcelain)
	if len(pkgs) == 0 {
		if hasDepManifest {
			return gateDependencyScopedTests(cwd)
		}
		return gateCheck{
			Name:   "tests",
			Status: "pass",
			Detail: fmt.Sprintf("skipped go test (no Go source files modified across %d changed file(s))", len(paths)),
		}
	}
	return runGateScopedGoTests(cwd, pkgs, true, useRace)
}

func isDocOrGoalLedgerPath(path string) bool {
	norm := filepath.ToSlash(strings.ToLower(strings.TrimSpace(path)))
	norm = strings.TrimPrefix(norm, "./")
	if isGoalLedgerArtifact(norm) {
		return true
	}
	if strings.HasSuffix(norm, ".md") || strings.HasSuffix(norm, ".txt") || strings.HasSuffix(norm, ".rst") {
		return true
	}
	if strings.HasPrefix(norm, "docs/") || strings.HasPrefix(norm, "html-docs/") {
		return true
	}
	return false
}

// demotePreExistingDebtForPrePush converts repo-wide legacy debt checks
// (readme, doc-coverage) from fail to non-blocking warn on pre-push unless
// strict mode is requested. `sila gate --full` keeps them strictly blocking.
func demotePreExistingDebtForPrePush(c gateCheck, strict bool) gateCheck {
	if strict || c.Status != "fail" {
		return c
	}
	if c.Name != "readme" && c.Name != "doc-coverage" {
		return c
	}
	c.Status = "warn"
	c.Warning = c.Detail + " (pre-existing debt; enforced by sila gate --full)"
	return c
}

// evaluateGatePrePush runs diff-scoped pre-push checks suitable for disposable
// worktree pipelines without false failures on unbuilt binaries or legacy debt.
func evaluateGatePrePush(cwd string, skipArch, requireTests, strict bool) (gateReport, gateVerdict) {
	return evaluateGatePrePushWithProgress(cwd, skipArch, requireTests, strict, nil)
}

func evaluateGatePrePushWithProgress(cwd string, skipArch, requireTests, strict bool, prog *gateProgress) (gateReport, gateVerdict) {
	started := time.Now()
	if os.Getenv("SILA_SKIP_GATE") == "1" || os.Getenv("SILA_NO_GATE") == "1" || os.Getenv("SKIP_GATE") == "1" {
		rep := gateReport{Clean: true, Tier: "pre-push", Checks: []gateCheck{{Name: "gate", Status: "skip", Detail: "skipped via SILA_SKIP_GATE"}}}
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
		return gateReport{Clean: false, Tier: "pre-push", Checks: []gateCheck{tc}, Blockers: v.Blockers, Warnings: v.Warnings, Advisory: v.Advisory, Skipped: v.Skipped, ExitCode: 2, DurationMS: durMS(time.Since(started)), SlowestChecks: slowestGateChecks([]gateCheck{tc}, 5)}, v
	}

	var checks []gateCheck
	if onboard.IsSilaSourceRepo(cwd) {
		checks = []gateCheck{
			tc,
			prog.run("tests", func() gateCheck { return gateTestsPrePushInDir(cwd) }),
			prog.run("format", gateFormat),
			prog.run("changelog", gateChangelog),
			prog.run("binary", gateBinary),
			prog.run("readme", func() gateCheck { return demotePreExistingDebtForPrePush(gateReadme(), strict) }),
			prog.run("parity", gateParity),
			prog.run("telemetry", gateTelemetry),
			prog.run("license", gateLicense),
			prog.run("scar-tissue", gateScarTissue),
			prog.run("doc-coverage", func() gateCheck { return demotePreExistingDebtForPrePush(gateDocCoverage(), strict) }),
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
	)
	checks = append(checks, gateJustfileChecks(cwd)...)
	if provider := assist.ActiveProviderFor("gate", proj); provider != nil {
		checks = append(checks, prog.run("sentry", func() gateCheck { return gateSentry(provider) }))
	}
	verdict := computeGateVerdict(checks, requireTests, strict)
	persistGateBaselineIfClean(cwd, verdict.Clean)
	emitGateHeartbeats(cwd, checks)
	receiptPath := writeGateRunReceiptWithTier(cwd, "pre-push", checks, verdict)
	return gateReport{
		Clean:         verdict.Clean,
		Tier:          "pre-push",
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

func runGatePrePush(ui render.UI, jsonOut, toonOut, skipArch, requireTests, strict, compactFlag, verboseFlag bool) {
	started := time.Now()
	if os.Getenv("SILA_SKIP_GATE") == "1" || os.Getenv("SILA_NO_GATE") == "1" || os.Getenv("SKIP_GATE") == "1" {
		if jsonOut {
			emitJSON(gateReport{Clean: true, Tier: "pre-push", Checks: []gateCheck{{Name: "gate", Status: "skip", Detail: "skipped via SILA_SKIP_GATE"}}})
		} else if toonOut {
			fmt.Fprint(os.Stdout, renderGateTOON([]gateCheck{{Name: "gate", Status: "skip", Detail: "skipped via SILA_SKIP_GATE"}}, true))
		} else {
			fmt.Fprintln(os.Stdout, ui.Yellow("⚠")+" pre-push quality gate skipped via SILA_SKIP_GATE")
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
	prog := newGateProgress("pre-push", jsonOut, toonOut)
	rep, verdict := evaluateGatePrePushWithProgress(cwd, skipArch, requireTests, strict, prog)
	if jsonOut {
		emitJSON(rep)
	} else if toonOut {
		fmt.Fprint(os.Stdout, renderGateTOON(rep.Checks, verdict.Clean))
	} else if compact {
		renderGateCompact(ui, rep.Checks, verdict, rep.ReceiptPath, time.Since(started))
	} else {
		printGatePrePush(ui, rep.Checks, verdict)
	}
	if verdict.ExitCode != 0 {
		os.Exit(verdict.ExitCode)
	}
}

func printGatePrePush(ui render.UI, checks []gateCheck, verdict gateVerdict) {
	fmt.Fprintln(os.Stdout, ui.Cyan(ui.Bold("sila · gate (pre-push)")))
	for _, c := range checks {
		icon, status := "✔", ui.Green("PASS")
		switch c.Status {
		case "fail":
			icon, status = ui.Red("✖"), ui.Red("FAIL")
		case "warn":
			icon, status = ui.Yellow("▲"), ui.Yellow("WARN")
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
		if c.Warning != "" && c.Status != "warn" {
			fmt.Fprintf(os.Stdout, "    %s %s: %s\n", ui.Yellow("▲"), ui.Bold("WARN"), ui.Yellow(c.Warning))
		}
	}
	for _, b := range verdict.Blockers {
		fix := b.Remediation
		if fix == "" {
			fix = gateRemediation(b.Name)
		}
		fmt.Fprintf(os.Stdout, "  %s %s: %s\n", ui.Red("✖"), ui.Bold(b.Name), b.Detail)
		fmt.Fprintf(os.Stdout, "    %s %s\n", ui.Dim("fix:"), fix)
	}
	if slowest := formatSlowestChecks(slowestGateChecks(checks, 3)); slowest != "" {
		fmt.Fprintf(os.Stdout, "  %s %s\n", ui.Dim("slowest:"), slowest)
	}
	if verdict.Clean {
		fmt.Fprintln(os.Stdout, ui.Bold(ui.Green("✔ all pre-push checks pass.")))
	} else {
		fmt.Fprintln(os.Stdout, ui.Bold(ui.Red(fmt.Sprintf("✖ %d blocking check(s) — resolve before pushing.", len(verdict.Blockers)))))
	}
}
