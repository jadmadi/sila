package assess

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func initGateTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()

	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\nOutput: %s", args, err, string(out))
		}
	}

	run("init", "-b", "main")
	run("config", "user.name", "Test User")
	run("config", "user.email", "test@example.com")

	// Initial commit on main
	file1 := filepath.Join(dir, "README.md")
	if err := os.WriteFile(file1, []byte("# Main Repo\n"), 0644); err != nil {
		t.Fatal(err)
	}
	run("add", "README.md")
	run("commit", "-m", "chore: initial commit")

	// Branch out
	run("checkout", "-b", "feat/my-goal")
	return dir
}

func TestBaselinePatchPersistence(t *testing.T) {
	tmp := t.TempDir()
	slug := "test-goal"

	// 1. Initial load should return nil
	rec, err := LoadBaselinePatch(tmp, slug)
	if err != nil {
		t.Fatalf("unexpected error loading non-existent baseline: %v", err)
	}
	if rec != nil {
		t.Fatalf("expected nil baseline record, got %+v", rec)
	}

	// 2. Store baseline
	stored, err := StoreBaselinePatch(tmp, slug, "patch-hash-12345", "main", "@antigravity")
	if err != nil {
		t.Fatalf("StoreBaselinePatch failed: %v", err)
	}
	if stored.PatchID != "patch-hash-12345" || stored.GoalSlug != slug {
		t.Fatalf("stored record mismatch: %+v", stored)
	}

	// 3. Load baseline back
	loaded, err := LoadBaselinePatch(tmp, slug)
	if err != nil {
		t.Fatalf("LoadBaselinePatch failed: %v", err)
	}
	if loaded == nil || loaded.PatchID != "patch-hash-12345" {
		t.Fatalf("loaded record mismatch: %+v", loaded)
	}

	// 4. Store baseline with MergeBase and verify round-trip
	storedMB, err := StoreBaselinePatchWithMergeBase(tmp, slug, "patch-hash-67890", "main", "abc123def456", "@antigravity")
	if err != nil {
		t.Fatalf("StoreBaselinePatchWithMergeBase failed: %v", err)
	}
	if storedMB.MergeBase != "abc123def456" {
		t.Fatalf("expected MergeBase abc123def456, got %q", storedMB.MergeBase)
	}
	loadedMB, err := LoadBaselinePatch(tmp, slug)
	if err != nil {
		t.Fatalf("LoadBaselinePatch after MergeBase store failed: %v", err)
	}
	if loadedMB == nil || loadedMB.PatchID != "patch-hash-67890" || loadedMB.MergeBase != "abc123def456" {
		t.Fatalf("loaded MergeBase record mismatch: %+v", loadedMB)
	}
}

func TestCheckRebaseDrift_Lifecycle(t *testing.T) {
	dir := initGateTestRepo(t)
	ctx := context.Background()
	slug := "test-goal"

	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\nOutput: %s", args, err, string(out))
		}
	}

	// Add a change on branch
	f := filepath.Join(dir, "feature.go")
	if err := os.WriteFile(f, []byte("package main\n\nfunc Foo() int { return 1 }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	run("add", "feature.go")
	run("commit", "-m", "feat: initial goal work")

	// 1. Initial baseline calculation
	rep1, err := CheckRebaseDrift(ctx, dir, slug, "main", nil)
	if err != nil {
		t.Fatalf("CheckRebaseDrift initial failed: %v", err)
	}
	if rep1.DriftDetected {
		t.Errorf("expected DriftDetected: false on initial recording")
	}
	if rep1.BaselinePatch == "" || rep1.BaselineMergeBase == "" {
		t.Errorf("expected non-empty BaselinePatch and BaselineMergeBase, got %+v", rep1)
	}
	initialPatch := rep1.BaselinePatch
	initialMergeBase := rep1.BaselineMergeBase

	// 2. Unchanged state: matches baseline
	rep2, err := CheckRebaseDrift(ctx, dir, slug, "main", nil)
	if err != nil {
		t.Fatalf("CheckRebaseDrift second run failed: %v", err)
	}
	if rep2.DriftDetected {
		t.Errorf("expected DriftDetected: false on identical tree")
	}
	if rep2.BaselinePatch != initialPatch || rep2.CurrentPatch != initialPatch {
		t.Errorf("patch mismatch: baseline=%s current=%s", rep2.BaselinePatch, rep2.CurrentPatch)
	}

	// 3. True trunk rebase (advance main, rebase feat/my-goal) + semantic code change with passing test runner
	run("checkout", "main")
	if err := os.WriteFile(filepath.Join(dir, "trunk1.txt"), []byte("trunk update 1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	run("add", "trunk1.txt")
	run("commit", "-m", "chore: advance trunk 1")
	run("checkout", "feat/my-goal")
	run("rebase", "main")

	if err := os.WriteFile(f, []byte("package main\n\nfunc Foo() int { return 2 }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	run("add", "feature.go")
	run("commit", "-m", "feat: modified logic after rebase 1")

	mockRunnerCalled := false
	mockPassRunner := func(ctx context.Context, rootDir string) (bool, string, error) {
		mockRunnerCalled = true
		return true, "ok", nil
	}

	rep3, err := CheckRebaseDrift(ctx, dir, slug, "main", mockPassRunner)
	if err != nil {
		t.Fatalf("CheckRebaseDrift drift run failed: %v", err)
	}
	if !mockRunnerCalled {
		t.Errorf("expected testRunner to be invoked upon trunk rebase drift")
	}
	if !rep3.DriftDetected {
		t.Errorf("expected DriftDetected: true on trunk rebase + code change")
	}
	if !rep3.ReTestPassed {
		t.Errorf("expected ReTestPassed: true")
	}
	if rep3.CurrentPatch == initialPatch {
		t.Errorf("expected CurrentPatch to differ from initialPatch")
	}
	if rep3.CurrentMergeBase == initialMergeBase {
		t.Errorf("expected CurrentMergeBase to differ from initialMergeBase after rebase")
	}

	// Baseline should now be updated to rep3.CurrentPatch and rep3.CurrentMergeBase
	loaded, _ := LoadBaselinePatch(dir, slug)
	if loaded == nil || loaded.PatchID != rep3.CurrentPatch || loaded.MergeBase != rep3.CurrentMergeBase {
		t.Errorf("expected baseline to be updated to patch=%s mb=%s, got %+v", rep3.CurrentPatch, rep3.CurrentMergeBase, loaded)
	}

	// 4. Second trunk rebase + breaking change with failing test runner
	run("checkout", "main")
	if err := os.WriteFile(filepath.Join(dir, "trunk2.txt"), []byte("trunk update 2\n"), 0644); err != nil {
		t.Fatal(err)
	}
	run("add", "trunk2.txt")
	run("commit", "-m", "chore: advance trunk 2")
	run("checkout", "feat/my-goal")
	run("rebase", "main")

	if err := os.WriteFile(f, []byte("package main\n\nfunc Foo() int { return 3 }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	run("add", "feature.go")
	run("commit", "-m", "feat: breaking change after rebase 2")

	mockFailRunner := func(ctx context.Context, rootDir string) (bool, string, error) {
		return false, "tests failed", errors.New("assertion failed")
	}

	rep4, err := CheckRebaseDrift(ctx, dir, slug, "main", mockFailRunner)
	if err != nil {
		t.Fatalf("CheckRebaseDrift failing test run returned err: %v", err)
	}
	if !rep4.DriftDetected {
		t.Errorf("expected DriftDetected: true")
	}
	if rep4.ReTestPassed {
		t.Errorf("expected ReTestPassed: false for failing test runner")
	}
}

func TestCheckRebaseDrift_SameMergeBaseLocalEditSkipsRetest(t *testing.T) {
	dir := initGateTestRepo(t)
	ctx := context.Background()
	slug := "local-iter-goal"

	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\nOutput: %s", args, err, string(out))
		}
	}

	f := filepath.Join(dir, "feature.go")
	if err := os.WriteFile(f, []byte("package main\n\nfunc Local() int { return 1 }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	run("add", "feature.go")
	run("commit", "-m", "feat: initial")

	repInit, err := CheckRebaseDrift(ctx, dir, slug, "main", nil)
	if err != nil {
		t.Fatalf("initial CheckRebaseDrift failed: %v", err)
	}
	if repInit.BaselineMergeBase == "" {
		t.Fatalf("expected initial BaselineMergeBase to be recorded")
	}
	baselinePath := BaselinePatchPath(dir, slug)
	initialBytes, err := os.ReadFile(baselinePath)
	if err != nil {
		t.Fatalf("read initial baseline: %v", err)
	}

	// Modify feature.go locally WITHOUT advancing main (unchanged MergeBase)
	if err := os.WriteFile(f, []byte("package main\n\nfunc Local() int { return 2 }\n"), 0644); err != nil {
		t.Fatal(err)
	}

	forbiddenRunner := func(ctx context.Context, rootDir string) (bool, string, error) {
		t.Fatal("testRunner must NOT be invoked for local edits on an unchanged merge-base")
		return false, "", nil
	}

	// ReadOnly mode: must NOT call testRunner and must NOT modify baseline.json
	repRO, err := CheckRebaseDriftWithOptions(ctx, dir, slug, "main", forbiddenRunner, RebaseDriftOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("CheckRebaseDriftWithOptions(ReadOnly) failed: %v", err)
	}
	if repRO.DriftDetected || repRO.ReTestRequired {
		t.Fatalf("expected no drift/retest on same MergeBase, got %+v", repRO)
	}
	if repRO.BaselineMergeBase != repRO.CurrentMergeBase {
		t.Fatalf("expected identical merge-base, got %s vs %s", repRO.BaselineMergeBase, repRO.CurrentMergeBase)
	}
	bytesAfterRO, err := os.ReadFile(baselinePath)
	if err != nil {
		t.Fatalf("read baseline after ReadOnly: %v", err)
	}
	if string(bytesAfterRO) != string(initialBytes) {
		t.Fatalf("ReadOnly check must not mutate baseline.json")
	}

	// Read-write mode: must still skip testRunner and refresh baseline.json to the new local patch
	repRW, err := CheckRebaseDrift(ctx, dir, slug, "main", forbiddenRunner)
	if err != nil {
		t.Fatalf("CheckRebaseDrift same merge-base failed: %v", err)
	}
	if repRW.DriftDetected || repRW.ReTestRequired {
		t.Fatalf("expected no drift/retest on same MergeBase, got %+v", repRW)
	}
	loaded, err := LoadBaselinePatch(dir, slug)
	if err != nil {
		t.Fatalf("LoadBaselinePatch failed: %v", err)
	}
	if loaded == nil || loaded.PatchID != repRW.CurrentPatch || loaded.MergeBase != repInit.BaselineMergeBase {
		t.Fatalf("expected updated local-iteration baseline with preserved MergeBase, got %+v", loaded)
	}

	// Legacy baseline without MergeBase still conservatively triggers testRunner when PatchID differs
	if _, err := StoreBaselinePatch(dir, slug, "legacy-old-patch", "main", "legacy"); err != nil {
		t.Fatalf("store legacy baseline: %v", err)
	}
	legacyCalled := false
	repLegacy, err := CheckRebaseDrift(ctx, dir, slug, "main", func(ctx context.Context, rootDir string) (bool, string, error) {
		legacyCalled = true
		return true, "ok", nil
	})
	if err != nil {
		t.Fatalf("legacy CheckRebaseDrift failed: %v", err)
	}
	if !legacyCalled || !repLegacy.DriftDetected || !repLegacy.ReTestPassed {
		t.Fatalf("expected legacy empty-MergeBase baseline to trigger retest, got called=%v rep=%+v", legacyCalled, repLegacy)
	}
}

func TestRebaseDriftFailurePreservesBaseline(t *testing.T) {
	dir := initGateTestRepo(t)
	ctx := context.Background()
	slug := "test-goal"

	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\nOutput: %s", args, err, string(out))
		}
	}

	// 1. Initial change on branch to establish baseline
	f := filepath.Join(dir, "feature.go")
	if err := os.WriteFile(f, []byte("package main\n\nfunc Value() int { return 10 }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	run("add", "feature.go")
	run("commit", "-m", "feat: initial feature commit")

	repInit, err := CheckRebaseDrift(ctx, dir, slug, "main", nil)
	if err != nil {
		t.Fatalf("initial CheckRebaseDrift failed: %v", err)
	}
	if repInit.BaselinePatch == "" {
		t.Fatalf("expected non-empty baseline patch")
	}
	initialPatch := repInit.BaselinePatch

	// Read initial baseline bytes to verify they stay byte-for-byte identical on failed/cancelled retests
	baselinePath := BaselinePatchPath(dir, slug)
	initialBytes, err := os.ReadFile(baselinePath)
	if err != nil {
		t.Fatalf("read baseline file: %v", err)
	}

	// 2. Advance main and rebase feat/my-goal, then introduce semantic code change causing true rebase drift
	run("checkout", "main")
	if err := os.WriteFile(filepath.Join(dir, "trunk.txt"), []byte("trunk advance\n"), 0644); err != nil {
		t.Fatal(err)
	}
	run("add", "trunk.txt")
	run("commit", "-m", "chore: advance trunk")
	run("checkout", "feat/my-goal")
	run("rebase", "main")

	if err := os.WriteFile(f, []byte("package main\n\nfunc Value() int { return 20 }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	run("add", "feature.go")
	run("commit", "-m", "feat: drift change 1")

	// Test Case A: Test runner fails
	mockFailRunner := func(ctx context.Context, rootDir string) (bool, string, error) {
		return false, "tests failed", errors.New("unit test failure")
	}
	repFail, err := CheckRebaseDrift(ctx, dir, slug, "main", mockFailRunner)
	if err != nil {
		t.Fatalf("CheckRebaseDrift with failing test runner failed: %v", err)
	}
	if !repFail.DriftDetected || repFail.ReTestPassed {
		t.Fatalf("expected DriftDetected=true and ReTestPassed=false, got drift=%v passed=%v", repFail.DriftDetected, repFail.ReTestPassed)
	}
	// Verify baseline was NOT modified
	bytesAfterFail, err := os.ReadFile(baselinePath)
	if err != nil {
		t.Fatalf("read baseline file: %v", err)
	}
	if string(bytesAfterFail) != string(initialBytes) {
		t.Errorf("baseline file bytes modified on failing retest; expected:\n%s\ngot:\n%s", string(initialBytes), string(bytesAfterFail))
	}

	// Test Case B: Cancelled / timed-out context during re-test
	cancelCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mockCancelledRunner := func(ctx context.Context, rootDir string) (bool, string, error) {
		cancel() // cancel during test execution
		return false, "context cancelled", cancelCtx.Err()
	}
	repCancel, err := CheckRebaseDrift(cancelCtx, dir, slug, "main", mockCancelledRunner)
	if err != nil {
		t.Fatalf("CheckRebaseDrift with cancelled context failed: %v", err)
	}
	if repCancel.ReTestPassed {
		t.Fatalf("expected ReTestPassed=false on cancelled context")
	}
	bytesAfterCancel, err := os.ReadFile(baselinePath)
	if err != nil {
		t.Fatalf("read baseline file: %v", err)
	}
	if string(bytesAfterCancel) != string(initialBytes) {
		t.Errorf("baseline file bytes modified on cancelled retest")
	}

	// Test Case C: Inconsistent test runner (passed=true but testErr != nil)
	mockInconsistentRunner := func(ctx context.Context, rootDir string) (bool, string, error) {
		return true, "inconsistent", errors.New("spurious error with passed=true")
	}
	repInconsistent, err := CheckRebaseDrift(ctx, dir, slug, "main", mockInconsistentRunner)
	if err != nil {
		t.Fatalf("CheckRebaseDrift with inconsistent runner failed: %v", err)
	}
	if repInconsistent.ReTestPassed {
		t.Fatalf("expected ReTestPassed=false on inconsistent test runner output")
	}
	bytesAfterInconsistent, err := os.ReadFile(baselinePath)
	if err != nil {
		t.Fatalf("read baseline file: %v", err)
	}
	if string(bytesAfterInconsistent) != string(initialBytes) {
		t.Errorf("baseline file bytes modified on inconsistent retest")
	}

	// Test Case D: Passing test runner, but baseline target is unwritable
	if err := os.Chmod(baselinePath, 0400); err != nil {
		t.Fatalf("chmod baseline file: %v", err)
	}
	mockPassRunner := func(ctx context.Context, rootDir string) (bool, string, error) {
		return true, "tests passed", nil
	}
	_, errWriteFail := CheckRebaseDrift(ctx, dir, slug, "main", mockPassRunner)
	if errWriteFail == nil {
		t.Fatalf("expected CheckRebaseDrift to fail when baseline target is unwritable, got nil error")
	}
	// Restore write permissions
	_ = os.Chmod(baselinePath, 0644)

	// Test Case E: Passing test runner successfully updates baseline
	repPass, err := CheckRebaseDrift(ctx, dir, slug, "main", mockPassRunner)
	if err != nil {
		t.Fatalf("CheckRebaseDrift passing retest failed: %v", err)
	}
	if !repPass.DriftDetected || !repPass.ReTestPassed {
		t.Fatalf("expected DriftDetected=true and ReTestPassed=true, got drift=%v passed=%v", repPass.DriftDetected, repPass.ReTestPassed)
	}
	loadedPass, err := LoadBaselinePatch(dir, slug)
	if err != nil {
		t.Fatalf("load baseline after passing retest: %v", err)
	}
	if loadedPass.PatchID == initialPatch {
		t.Errorf("expected baseline patch to be updated to %s, still got initial %s", repPass.CurrentPatch, initialPatch)
	}
	if loadedPass.PatchID != repPass.CurrentPatch {
		t.Errorf("loaded baseline %s does not match current patch %s", loadedPass.PatchID, repPass.CurrentPatch)
	}
}
