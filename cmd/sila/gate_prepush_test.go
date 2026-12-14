package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jadmadi/sila/internal/goals"
)

func initPrePushTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGit := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", "main")
	runGit("config", "user.name", "Test")
	runGit("config", "user.email", "test@example.com")

	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/prepushtest\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pkgDir := filepath.Join(dir, "pkg")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "pkg.go"), []byte("package pkg\n\nfunc Value() int { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "pkg_test.go"), []byte("package pkg\n\nimport \"testing\"\n\nfunc TestValue(t *testing.T) {\n\tif Value() != 1 {\n\t\tt.Fatalf(\"got %d, want 1\", Value())\n\t}\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "-A")
	runGit("commit", "-m", "chore: init")
	runGit("checkout", "-b", "feat/test")
	return dir
}

func TestGateTestsPrePush_DocsOnlySkipsGoTest(t *testing.T) {
	dir := initPrePushTestRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Docs only\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "README.md"}, {"commit", "-m", "docs: add readme"}} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}

	chk := gateTestsPrePushInDir(dir)
	if chk.Status != "pass" {
		t.Fatalf("expected pass for docs-only push, got %+v", chk)
	}
	if !strings.Contains(chk.Detail, "docs-only push") {
		t.Fatalf("expected docs-only skip detail, got %q", chk.Detail)
	}
}

func TestGateTestsPrePush_ChangedGoPackageRunsAndFailsClosed(t *testing.T) {
	dir := initPrePushTestRepo(t)
	pkgFile := filepath.Join(dir, "pkg", "pkg.go")
	if err := os.WriteFile(pkgFile, []byte("package pkg\n\nfunc Value() int { return 2 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "pkg/pkg.go"}, {"commit", "-m", "fix(pkg): break value"}} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}

	chk := gateTestsPrePushInDir(dir)
	if chk.Status != "fail" {
		t.Fatalf("expected failing changed package to block pre-push, got %+v", chk)
	}

	// Fix the regression with a real diff vs main and verify pre-push passes on the scoped package.
	if err := os.WriteFile(pkgFile, []byte("package pkg\n\n// Value returns the expected constant.\nfunc Value() int { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "pkg/pkg.go"}, {"commit", "-m", "fix(pkg): restore value"}} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}

	chkPass := gateTestsPrePushInDir(dir)
	if chkPass.Status != "pass" {
		t.Fatalf("expected fixed changed package to pass pre-push, got %+v", chkPass)
	}
	if !strings.Contains(chkPass.Detail, "./pkg") {
		t.Fatalf("expected scoped ./pkg test receipt, got %q", chkPass.Detail)
	}
}

func TestGateBinary_SkipsInDisposableSandbox(t *testing.T) {
	t.Setenv("SILA_GATE_SANDBOX", "1")
	chk := gateBinary()
	if chk.Status != "skip" {
		t.Fatalf("expected skip in sandbox, got %+v", chk)
	}
	if !strings.Contains(chk.Detail, "disposable pre-push sandbox") {
		t.Fatalf("unexpected detail: %q", chk.Detail)
	}
	if !isDisposableGateSandbox("/repo/.git/worktrees/gate-12345") {
		t.Fatalf("expected gate-* worktree path to be recognized as disposable sandbox")
	}
}

func TestDemotePreExistingDebtForPrePush(t *testing.T) {
	docFail := gateCheck{Name: "doc-coverage", Status: "fail", Detail: "476 un-commented symbols"}
	gotWarn := demotePreExistingDebtForPrePush(docFail, false)
	if gotWarn.Status != "warn" {
		t.Fatalf("expected non-strict pre-push doc-coverage to warn, got %+v", gotWarn)
	}
	gotStrict := demotePreExistingDebtForPrePush(docFail, true)
	if gotStrict.Status != "fail" {
		t.Fatalf("expected strict pre-push doc-coverage to fail, got %+v", gotStrict)
	}

	testFail := gateCheck{Name: "tests", Status: "fail", Detail: "test failed"}
	if got := demotePreExistingDebtForPrePush(testFail, false); got.Status != "fail" {
		t.Fatalf("expected tests failure to remain blocking, got %+v", got)
	}
}

func TestSanitizedChildTestEnvStripsGitVars(t *testing.T) {
	t.Setenv("GIT_INDEX_FILE", "/outer/.git/index")
	t.Setenv("GIT_DIR", "/outer/.git")
	t.Setenv("GIT_WORK_TREE", "/outer")
	t.Setenv("SILA_GATE_SANDBOX", "1")
	t.Setenv("GOTMPDIR", "/workspace/tmp/gotmp")

	env := sanitizedChildTestEnv()
	got := make(map[string]string, len(env))
	for _, entry := range env {
		k, v, _ := strings.Cut(entry, "=")
		got[k] = v
	}
	for _, forbidden := range []string{"GIT_INDEX_FILE", "GIT_DIR", "GIT_WORK_TREE", "SILA_GATE_SANDBOX"} {
		if _, exists := got[forbidden]; exists {
			t.Fatalf("expected %s to be stripped from child test env", forbidden)
		}
	}
	if got["GOTMPDIR"] != "/workspace/tmp/gotmp" {
		t.Fatalf("expected GOTMPDIR preserved, got %q", got["GOTMPDIR"])
	}
}

func TestGateTestsPrePush_HonorsActiveGoalContract(t *testing.T) {
	dir := initPrePushTestRepo(t)
	slug := "scoped-goal"
	t.Setenv("SILA_ACTIVE_GOAL", slug)
	t.Setenv("SILA_NO_GATE_CACHE", "1")

	goalDir := filepath.Join(dir, "goals", slug)
	if err := os.MkdirAll(goalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, ".prepush_contract_ran")
	c, err := goals.CreateVerificationContract(dir, "echo ran > .prepush_contract_ran && go test ./pkg", 60, 3, 0, nil)
	if err != nil {
		t.Fatalf("CreateVerificationContract: %v", err)
	}
	if err := goals.SaveContract(dir, slug, c); err != nil {
		t.Fatalf("SaveContract: %v", err)
	}

	chk := gateTestsPrePushInDir(dir)
	if chk.Status != "pass" {
		t.Fatalf("gateTestsPrePushInDir with active contract = %+v, want pass", chk)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("expected active goal contract to execute: %v", err)
	}
}

func TestGateScopedTestArgs(t *testing.T) {
	fast := gateScopedTestArgs([]string{"./pkg"}, false)
	if !reflect.DeepEqual(fast, []string{"test", "./pkg"}) {
		t.Fatalf("gateScopedTestArgs(false) = %v, want [test ./pkg]", fast)
	}
	raced := gateScopedTestArgs([]string{"./pkg"}, true)
	if !reflect.DeepEqual(raced, []string{"test", "-race", "./pkg"}) {
		t.Fatalf("gateScopedTestArgs(true) = %v, want [test -race ./pkg]", raced)
	}
}
