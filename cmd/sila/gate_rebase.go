package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jadmadi/sila/internal/assess"
	silagit "github.com/jadmadi/sila/internal/git"
	"github.com/jadmadi/sila/internal/goals"
)

const gateBaselinePersistTimeout = 5 * time.Second

// rebaseRetestTimeout bounds the semantic rebase-drift re-test. The default
// keeps small repositories fast; large repositories can raise it through
// SILA_REBASE_RETEST_TIMEOUT when their authoritative runbook command needs
// longer than the default.
func rebaseRetestTimeout() time.Duration {
	if v := strings.TrimSpace(os.Getenv("SILA_REBASE_RETEST_TIMEOUT")); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return 60 * time.Second
}

// gateRebaseDriftSentry checks active claimed goals against their recorded patch-id baseline.
// It runs in ReadOnly mode so baseline.json is never created or mutated while blocking gate
// checks are still running or failing; clean gates persist baselines via persistGateBaselineIfClean.
func gateRebaseDriftSentry(cwd string) gateCheck {
	activeCharters, err := goals.ListActiveCharters(cwd)
	if err != nil {
		return gateCheck{
			Name:   "rebase-drift",
			Status: "fail",
			Detail: fmt.Sprintf("failed to list active charters: %v", err),
		}
	}
	activeCharters = chartersForWorktree(cwd, activeCharters)
	if len(activeCharters) == 0 {
		return gateCheck{Name: "rebase-drift", Status: "pass", Detail: "no active claimed goals requiring rebase drift sentry"}
	}

	ctx, cancel := context.WithTimeout(context.Background(), rebaseRetestTimeout())
	defer cancel()

	for _, charter := range activeCharters {
		report, err := assess.CheckRebaseDriftWithOptions(ctx, cwd, charter.GoalSlug, "", nil, assess.RebaseDriftOptions{ReadOnly: true})
		if err != nil {
			return gateCheck{
				Name:   "rebase-drift",
				Status: "fail",
				Detail: fmt.Sprintf("rebase drift check failed on goal %q: %v", charter.GoalSlug, err),
			}
		}
		if report.DriftDetected && !report.ReTestPassed {
			if strings.Contains(report.Detail, "RETEST_COMMAND_UNRESOLVED: no ") && !hasExternalSourceChanges(cwd) {
				continue
			}
			return gateCheck{
				Name:   "rebase-drift",
				Status: "fail",
				Detail: fmt.Sprintf("semantic rebase drift on goal %q failed automated re-test: %s", charter.GoalSlug, report.Detail),
			}
		}
	}

	return gateCheck{Name: "rebase-drift", Status: "pass", Detail: "patch-id verified against merge-base (zero semantic drift)"}
}

// persistGateBaselineIfClean writes goals/<slug>/baseline.json with MergeBase
// for every active charter only after all blocking gate checks pass cleanly.
func persistGateBaselineIfClean(cwd string, clean bool) {
	if !clean {
		return
	}
	activeCharters, err := goals.ListActiveCharters(cwd)
	if err != nil || len(activeCharters) == 0 {
		return
	}
	activeCharters = chartersForWorktree(cwd, activeCharters)
	if len(activeCharters) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), gateBaselinePersistTimeout)
	defer cancel()

	for _, charter := range activeCharters {
		patchRes, err := silagit.ComputeTreePatchID(ctx, cwd, "", true)
		if err == nil && patchRes != nil && patchRes.HasDiff {
			if existing, lErr := assess.LoadBaselinePatch(cwd, charter.GoalSlug); lErr == nil && existing != nil &&
				existing.PatchID == patchRes.PatchID &&
				existing.BaseRef == patchRes.BaseRef &&
				existing.MergeBase == patchRes.MergeBase {
				continue
			}
			_, _ = assess.StoreBaselinePatchWithMergeBase(cwd, charter.GoalSlug, patchRes.PatchID, patchRes.BaseRef, patchRes.MergeBase, "gate-clean")
		}
	}
}

// changedGoPackagesInDir returns unique package paths for modified Go files in cwd.
func changedGoPackagesInDir(cwd string) []string {
	lines, ok := gitPorcelainLinesInDir(cwd)
	if !ok {
		return []string{"./..."}
	}
	if len(lines) == 0 {
		return nil
	}
	if hasBuildScriptChange(lines) {
		return []string{"./..."}
	}
	depOnly, rawPkgs := classifyDependencyOnlyDiff(lines)
	if depOnly {
		return dependencyAffectedPackages(cwd)
	}
	pkgs := filterExistingGoPackages(cwd, rawPkgs)
	if len(pkgs) > 0 {
		return pkgs
	}
	if hasDependencyManifestChange(lines) {
		return dependencyAffectedPackages(cwd)
	}
	return nil
}

// changedGoPackages returns unique package paths for modified Go files in the working tree.
func changedGoPackages() []string {
	return changedGoPackagesInDir("")
}
