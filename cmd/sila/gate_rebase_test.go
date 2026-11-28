package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/assess"
	"github.com/jadmadi/sila/internal/goals"
)

func initExternalPreCommitRepo(t *testing.T, slug string) (string, func(args ...string)) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("SILA_NO_GATE_CACHE", "")
	t.Setenv("SILA_GATE_NO_CACHE", "")

	dir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	runGit("init", "-b", "main")
	runGit("config", "user.name", "Test")
	runGit("config", "user.email", "test@example.com")

	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".sila/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/extgate\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "feature.go"), []byte("package extgate\n\nfunc Value() int { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "feature_test.go"), []byte("package extgate\n\nimport \"testing\"\n\nfunc TestValue(t *testing.T) {\n\tif Value() <= 0 {\n\t\tt.Fatal(\"bad value\")\n\t}\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("# AGENTS\n\n## Commands\n- Test: `go test ./...`\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	goalDir := filepath.Join(dir, "goals", slug)
	if err := os.MkdirAll(goalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	goalMD := "# Goal: Demo\n\n## Files to Touch\n- feature.go\n\n## Strict Acceptance Criteria\n1. Value returns positive integer.\n"
	if err := os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte(goalMD), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goalDir, "facts.md"), []byte("# Facts\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	runGit("add", ".")
	runGit("commit", "-m", "chore: initial")
	runGit("checkout", "-b", "feat/"+slug)

	charter := &goals.GoalCharter{
		GoalSlug:    slug,
		Agent:       "test-agent",
		SessionID:   "sess-1",
		AllowPaths:  []string{"feature.go", "goals/" + slug + "/*"},
		DenyPaths:   goals.DefaultInviolableDenyPaths,
		CreatedAt:   time.Now().UTC(),
		MaxDuration: 30 * time.Minute,
	}
	if err := goals.SaveCharter(dir, charter); err != nil {
		t.Fatalf("SaveCharter: %v", err)
	}

	return dir, runGit
}

func TestGatePreCommit_FailedGateDoesNotWriteBaseline(t *testing.T) {
	const slug = "demo"
	dir, runGit := initExternalPreCommitRepo(t, slug)

	// Stage an unauthorized file outside the goal charter to force gate failure.
	unauthDir := filepath.Join(dir, "internal")
	if err := os.MkdirAll(unauthDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unauthDir, "unauthorized.go"), []byte("package internal\n\nfunc Bad() int { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "internal/unauthorized.go")

	rep, verdict := evaluateGatePreCommit(dir, true, false, false)
	if rep.Clean || verdict.Clean {
		t.Fatalf("expected failing pre-commit gate for unauthorized staged file, got clean=true checks=%+v", rep.Checks)
	}

	baselinePath := assess.BaselinePatchPath(dir, slug)
	if _, err := os.Stat(baselinePath); !os.IsNotExist(err) {
		t.Fatalf("expected failed pre-commit gate NOT to create %s, stat err=%v", baselinePath, err)
	}
}

func TestGatePreCommit_CleanGatePersistsBaselineWithoutInvalidatingReceipt(t *testing.T) {
	const slug = "demo"
	dir, runGit := initExternalPreCommitRepo(t, slug)

	// Modify allowed file (unstaged first, simulating pre-add `sila gate --pre-commit`).
	if err := os.WriteFile(filepath.Join(dir, "feature.go"), []byte("package extgate\n\nfunc Value() int { return 2 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	rep, verdict := evaluateGatePreCommit(dir, true, false, false)
	if !rep.Clean || !verdict.Clean {
		t.Fatalf("expected clean pre-commit gate, got clean=%v blockers=%+v checks=%+v", rep.Clean, verdict.Blockers, rep.Checks)
	}

	// Clean gate must persist goals/<slug>/baseline.json with non-empty PatchID and MergeBase.
	baseline, err := assess.LoadBaselinePatch(dir, slug)
	if err != nil {
		t.Fatalf("LoadBaselinePatch: %v", err)
	}
	if baseline == nil || baseline.PatchID == "" || baseline.MergeBase == "" {
		t.Fatalf("expected persisted baseline with PatchID and MergeBase, got %+v", baseline)
	}

	// Subsequent checkGateGreenReceipt MUST hit GATE_SKIPPED even after baseline.json was written
	// and even after running `git add feature.go`.
	const cmdKey = "go test ."
	if chk, ok := checkGateGreenReceipt(dir, cmdKey, ""); !ok || !strings.HasPrefix(chk.Detail, "GATE_SKIPPED:") {
		t.Fatalf("expected cached green receipt hit after baseline.json write, got ok=%v chk=%+v", ok, chk)
	}

	runGit("add", "feature.go")
	if chk, ok := checkGateGreenReceipt(dir, cmdKey, ""); !ok || !strings.HasPrefix(chk.Detail, "GATE_SKIPPED:") {
		t.Fatalf("expected cached green receipt hit after git add feature.go, got ok=%v chk=%+v", ok, chk)
	}
}

func TestChangedGoPackagesInDir_HonorsExplicitCwd(t *testing.T) {
	extDir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", extDir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	runGit("init", "-b", "main")
	runGit("config", "user.name", "Test")
	runGit("config", "user.email", "test@example.com")

	if err := os.WriteFile(filepath.Join(extDir, "go.mod"), []byte("module example.com/extpkg\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	alphaDir := filepath.Join(extDir, "pkg", "alpha")
	betaDir := filepath.Join(extDir, "pkg", "beta")
	if err := os.MkdirAll(alphaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(betaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(alphaDir, "alpha.go"), []byte("package alpha\n\nfunc A() int { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(betaDir, "beta.go"), []byte("package beta\n\nfunc B() int { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", ".")
	runGit("commit", "-m", "initial")

	// Modify only pkg/alpha/alpha.go in extDir while process os.Getwd() stays elsewhere.
	if err := os.WriteFile(filepath.Join(alphaDir, "alpha.go"), []byte("package alpha\n\nfunc A() int { return 2 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := changedGoPackagesInDir(extDir)
	want := []string{"./pkg/alpha"}
	if !slices.Equal(got, want) {
		t.Fatalf("changedGoPackagesInDir(%q) = %v, want %v", extDir, got, want)
	}
}
