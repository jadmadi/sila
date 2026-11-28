package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/assess"
	"github.com/jadmadi/sila/internal/goals"
)

func TestGateRuleOfFiveCompletion_NoActiveGoals(t *testing.T) {
	tempDir := t.TempDir()
	check := gateRuleOfFiveCompletion(tempDir)
	if check.Status != "pass" {
		t.Fatalf("expected pass when no active claimed goals exist, got %s: %s", check.Status, check.Detail)
	}
}

func TestGateRuleOfFiveCompletion_DetectsHollowStubsInStaged(t *testing.T) {
	tempDir := t.TempDir()
	goalSlug := "test-gate-rule-of-five"
	goalDir := filepath.Join(tempDir, "goals", goalSlug)
	_ = os.MkdirAll(goalDir, 0755)

	goalMd := `# Goal: Test Gate Rule of Five

## Files to Touch
- internal/assess/stub.go

## Strict Acceptance Criteria
1. Full implementation without stubs.
`
	_ = os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte(goalMd), 0644)
	_ = os.WriteFile(filepath.Join(goalDir, "facts.md"), []byte("# Facts\n"), 0644)

	// Create charter
	_, err := goals.CreateCharter(tempDir, goalSlug, "@test-agent", "session-123",
		[]string{"internal/assess/stub.go"}, nil, nil, 30*time.Minute)
	if err != nil {
		t.Fatalf("failed to create charter: %v", err)
	}
	charter := &goals.GoalCharter{
		GoalSlug:   goalSlug,
		Agent:      "test-agent",
		AllowPaths: []string{"internal/assess/stub.go"},
	}
	_ = goals.SaveCharter(tempDir, charter)

	// Write file with hollow stub
	stubDir := filepath.Join(tempDir, "internal", "assess")
	_ = os.MkdirAll(stubDir, 0755)
	stubPath := filepath.Join(stubDir, "stub.go")
	_ = os.WriteFile(stubPath, []byte("package assess\n\nfunc Stub() {\n\tpanic(\"TODO: implement\")\n}\n"), 0644)

	rep, err := assess.CheckRuleOfFiveCompletion(tempDir, goalSlug, []string{"internal/assess/stub.go"})
	if err != nil {
		t.Fatalf("CheckRuleOfFiveCompletion error: %v", err)
	}
	if rep == nil || rep.Clean {
		t.Fatalf("expected CheckRuleOfFiveCompletion to detect hollow stub, got clean")
	}

	foundStubViolation := false
	for _, v := range rep.Violations {
		if len(v) > 0 && (v[:7] == "Point 3" || v[:7] == "Point 5") {
			foundStubViolation = true
			break
		}
	}
	if !foundStubViolation {
		t.Errorf("expected Point 3 or Point 5 violation for hollow stub, got: %v", rep.Violations)
	}
}

func TestGateRuleOfFiveCompletion_DetectsBlastRadiusViolation(t *testing.T) {
	tempDir := t.TempDir()
	goalSlug := "test-blast-radius-gate"
	goalDir := filepath.Join(tempDir, "goals", goalSlug)
	_ = os.MkdirAll(goalDir, 0755)

	goalMd := `# Goal: Test Blast Radius Gate

## Files to Touch
- internal/core/handler.go
`
	_ = os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte(goalMd), 0644)

	// Staged file outside allowed charter boundary
	leakyFiles := []string{
		"internal/core/handler.go",
		"worker/unauthorized.ts",
	}

	rep, err := assess.CheckRuleOfFiveCompletion(tempDir, goalSlug, leakyFiles)
	if err != nil {
		t.Fatalf("CheckRuleOfFiveCompletion error: %v", err)
	}
	if rep == nil || rep.Clean {
		t.Fatalf("expected blast radius violation for unauthorized file")
	}
	if rep.BlastRadius.Passed {
		t.Errorf("expected BlastRadius.Passed = false")
	}
	if len(rep.BlastRadius.CollateralLeaks) != 1 || rep.BlastRadius.CollateralLeaks[0] != "worker/unauthorized.ts" {
		t.Errorf("expected collateral leak worker/unauthorized.ts, got: %v", rep.BlastRadius.CollateralLeaks)
	}
}

func TestRuleOfFive_GlobAndDirectoryPrefixReconciliation(t *testing.T) {
	tempDir := t.TempDir()
	goalSlug := "test-glob-dir-reconcile"
	goalDir := filepath.Join(tempDir, "goals", goalSlug)
	if err := os.MkdirAll(goalDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Create matching glob target and directory prefix target on disk.
	verFile := filepath.Join(tempDir, "goals", "sample-goal", "verification.json")
	if err := os.MkdirAll(filepath.Dir(verFile), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(verFile, []byte(`{"verified":true}`+"\n"), 0644); err != nil {
		t.Fatal(err)
	}

	charterFile := filepath.Join(tempDir, "internal", "goals", "charter.go")
	if err := os.MkdirAll(filepath.Dir(charterFile), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(charterFile, []byte("package goals\n\nfunc Ready() bool { return true }\n"), 0644); err != nil {
		t.Fatal(err)
	}

	goalMD := `# Goal: Glob and Directory Prefix

## Files to Touch
- goals/*/verification.json
- internal/goals/
`
	factsMD := "# Facts\n\n## Observed Defect\nProse with `handoff.deferred` and `isDeferredHandoff(mw.Handoff`.\n"
	if err := os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte(goalMD), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goalDir, "facts.md"), []byte(factsMD), 0644); err != nil {
		t.Fatal(err)
	}

	charter, err := goals.CreateCharter(tempDir, goalSlug, "@test-agent", "sess-1", nil, nil, nil, 30*time.Minute)
	if err != nil {
		t.Fatalf("CreateCharter failed: %v", err)
	}
	for _, p := range charter.AllowPaths {
		if p == "handoff.deferred" || p == "isDeferredHandoff(mw.Handoff" {
			t.Fatalf("charter.AllowPaths contains bogus prose token %q: %v", p, charter.AllowPaths)
		}
	}
	if err := goals.SaveCharter(tempDir, charter); err != nil {
		t.Fatalf("SaveCharter failed: %v", err)
	}

	stagedFiles := []string{
		"internal/goals/charter.go",
		"goals/sample-goal/verification.json",
	}
	rep := assess.VerifyRuleOfFive(tempDir, goalSlug, "ok  \tinternal/goals\t0.01s\n", "", stagedFiles, assess.RuleOfFiveOptions{})
	if !rep.Clean {
		t.Fatalf("expected clean Rule-of-Five report, got violations: %v", rep.Violations)
	}
	if !rep.Reconciliation.Passed || len(rep.Reconciliation.MissingTouchedFiles) != 0 {
		t.Errorf("expected Reconciliation.Passed=true with empty MissingTouchedFiles, got passed=%v missing=%v",
			rep.Reconciliation.Passed, rep.Reconciliation.MissingTouchedFiles)
	}
	if !rep.BlastRadius.Passed {
		t.Errorf("expected BlastRadius.Passed = true, got leaks: %v", rep.BlastRadius.CollateralLeaks)
	}

	gateRep, err := assess.CheckRuleOfFiveCompletion(tempDir, goalSlug, stagedFiles)
	if err != nil {
		t.Fatalf("CheckRuleOfFiveCompletion error: %v", err)
	}
	if !gateRep.Reconciliation.Passed || len(gateRep.Reconciliation.MissingTouchedFiles) != 0 {
		t.Errorf("expected CheckRuleOfFiveCompletion reconciliation pass, got passed=%v missing=%v",
			gateRep.Reconciliation.Passed, gateRep.Reconciliation.MissingTouchedFiles)
	}
	if !gateRep.BlastRadius.Passed {
		t.Errorf("expected CheckRuleOfFiveCompletion blast radius pass, got leaks: %v", gateRep.BlastRadius.CollateralLeaks)
	}
}

func TestRuleOfFive_RejectsUnmatchedGlobAndMissingFile(t *testing.T) {
	tempDir := t.TempDir()
	goalSlug := "test-unmatched-glob-neg"
	goalDir := filepath.Join(tempDir, "goals", goalSlug)
	if err := os.MkdirAll(goalDir, 0755); err != nil {
		t.Fatal(err)
	}

	goalMD := `# Goal: Negative Glob Check

## Files to Touch
- does-not-exist/*/file.json
- internal/missing.go
`
	if err := os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte(goalMD), 0644); err != nil {
		t.Fatal(err)
	}

	rep, err := assess.CheckRuleOfFiveCompletion(tempDir, goalSlug, nil)
	if err != nil {
		t.Fatalf("CheckRuleOfFiveCompletion error: %v", err)
	}
	if rep == nil || rep.Clean {
		t.Fatalf("expected Rule-of-Five to fail for unmatched glob and missing literal file")
	}
	if rep.Reconciliation.Passed {
		t.Fatalf("expected Reconciliation.Passed = false")
	}
	wantMissing := []string{"does-not-exist/*/file.json", "internal/missing.go"}
	if !slices.Equal(rep.Reconciliation.MissingTouchedFiles, wantMissing) {
		t.Errorf("MissingTouchedFiles = %v, want %v", rep.Reconciliation.MissingTouchedFiles, wantMissing)
	}
}
