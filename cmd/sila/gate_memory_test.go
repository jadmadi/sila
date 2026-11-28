package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/git"
	"github.com/jadmadi/sila/internal/store"
)

func initGateMemoryRepo(t *testing.T, slug string) (repo, dbPath, projectID string) {
	t.Helper()
	repo = t.TempDir()
	for _, args := range [][]string{
		{"init"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test"},
	} {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	goalDir := filepath.Join(repo, "goals", slug)
	if err := os.MkdirAll(goalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	goal := "# Goal: " + slug + "\n\n- **Memory Protocol**: required\n\n## Files to Touch\n- demo.go\n"
	if err := os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte(goal), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goalDir, "facts.md"), []byte("# Facts\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goalDir, "plan.md"), []byte("# Plan\n\n- [x] done\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	dbPath = filepath.Join(t.TempDir(), "gate-memory.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.EnsureProject(repo)
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	projectID = p.ID
	st.Close()
	t.Setenv("SILA_DB", dbPath)
	return repo, dbPath, projectID
}

func buildTestSilaBin(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "sila")
	cmd := exec.Command("go", "build", "-o", bin, ".")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build sila: %v\n%s", err, string(out))
	}
	return bin
}

func TestGateMemoryWriteSentry(t *testing.T) {
	t.Setenv("SILA_COMMIT_MSG", "")
	repo, dbPath, projID := initGateMemoryRepo(t, "demo")

	// Stage demo.go and plant a stale COMMIT_EDITMSG. Neither gateMemoryWritePreCommit
	// nor gateMemoryWriteSentry may read `.git/COMMIT_EDITMSG`.
	if err := os.WriteFile(filepath.Join(repo, "demo.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", repo, "add", "demo.go").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, string(out))
	}
	if err := os.WriteFile(filepath.Join(repo, ".git", "COMMIT_EDITMSG"), []byte("feat: demo (goals/demo/goal.md)\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if got := gateMemoryWriteSentry(repo); got.Status != "skip" {
		t.Fatalf("gateMemoryWriteSentry must ignore stale .git/COMMIT_EDITMSG when files are staged, got: %+v", got)
	}

	// Explicit SILA_COMMIT_MSG fails when ungrounded and passes once grounded.
	t.Setenv("SILA_COMMIT_MSG", "feat: demo (goals/demo/goal.md)")
	if got := gateMemoryWriteSentry(repo); got.Status != "fail" {
		t.Fatalf("missing write with SILA_COMMIT_MSG should fail: %+v", got)
	}

	// gateMemoryWriteCommitMsg reading a candidate msgFile fails when ungrounded.
	msgFile := filepath.Join(t.TempDir(), "CANDIDATE_MSG")
	if err := os.WriteFile(msgFile, []byte("feat: demo (goals/demo/goal.md)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SILA_COMMIT_MSG", "")
	res, err := gateMemoryWriteCommitMsg(repo, msgFile)
	if err != nil {
		t.Fatalf("gateMemoryWriteCommitMsg: %v", err)
	}
	if res.Status != "fail" || res.Code != "MEMORY_WRITE_MISSING" {
		t.Fatalf("expected ungrounded commit-msg to fail with MEMORY_WRITE_MISSING, got: %+v", res)
	}

	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertMemo(projID, "gate memory sentry decision", "tester", repo, []string{"demo.go"}); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	res, err = gateMemoryWriteCommitMsg(repo, msgFile)
	if err != nil {
		t.Fatalf("gateMemoryWriteCommitMsg after memo: %v", err)
	}
	if res.Status != "pass" || res.Memo != 1 {
		t.Fatalf("grounded write should pass commit-msg check: %+v", res)
	}
	t.Setenv("SILA_COMMIT_MSG", "feat: demo (goals/demo/goal.md)")
	if got := gateMemoryWriteSentry(repo); got.Status != "pass" {
		t.Fatalf("grounded write should pass sentry: %+v", got)
	}
}

func TestGateMemoryWritePreCommit_IgnoresStaleCommitEditMsg(t *testing.T) {
	t.Setenv("SILA_COMMIT_MSG", "")
	repo, _, _ := initGateMemoryRepo(t, "demo")

	// Prior commit is a docs(goals) commit, leaving `.git/COMMIT_EDITMSG` with docs(goals).
	for _, args := range [][]string{
		{"add", "goals/demo"},
		{"commit", "-m", "docs(goals): register demo (goals/demo/goal.md)"},
	} {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}

	// Stage code file only: pre-commit defers subject enforcement to commit-msg.
	if err := os.WriteFile(filepath.Join(repo, "demo.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", repo, "add", "demo.go").CombinedOutput(); err != nil {
		t.Fatalf("git add demo.go: %v\n%s", err, string(out))
	}
	got := gateMemoryWritePreCommit(repo)
	if got.Status != "skip" || !strings.Contains(got.Detail, "deferred to commit-msg hook") {
		t.Fatalf("expected subjectless pre-commit to defer to commit-msg hook, got: %+v", got)
	}

	// Stage closure evidence.md while stale docs(goals) sits in .git/COMMIT_EDITMSG:
	// pre-commit MUST NOT let stale docs(goals) bypass staged closure enforcement.
	if err := os.WriteFile(filepath.Join(repo, "goals", "demo", "evidence.md"), []byte("Verdict: PASS\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", repo, "add", "goals/demo/evidence.md").CombinedOutput(); err != nil {
		t.Fatalf("git add evidence.md: %v\n%s", err, string(out))
	}
	gotClosure := gateMemoryWritePreCommit(repo)
	if gotClosure.Status != "fail" {
		t.Fatalf("expected ungrounded staged evidence.md to fail in pre-commit despite stale docs COMMIT_EDITMSG, got: %+v", gotClosure)
	}
}

func TestCommitMsgHook_BlocksUngroundedFeatAfterDocsCommit(t *testing.T) {
	t.Setenv("SILA_COMMIT_MSG", "")
	repo, dbPath, projID := initGateMemoryRepo(t, "demo")
	silaBin := buildTestSilaBin(t)

	mgr, err := git.NewManager(repo)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	if _, err := mgr.InstallCommitMsgHook(); err != nil {
		t.Fatalf("InstallCommitMsgHook: %v", err)
	}

	// Commit 1: docs(goals) commit leaves `.git/COMMIT_EDITMSG` with docs(goals).
	for _, args := range [][]string{
		{"add", "goals/demo"},
		{"commit", "-m", "docs(goals): register demo (goals/demo/goal.md)"},
	} {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(),
			"PATH="+filepath.Dir(silaBin)+":"+os.Getenv("PATH"),
			"SILA_DB="+dbPath,
			"SILA_COMMIT_MSG=",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	headBefore, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}

	// Stage demo.go with zero grounded memory writes and attempt feat: closure commit.
	if err := os.WriteFile(filepath.Join(repo, "demo.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", repo, "add", "demo.go").CombinedOutput(); err != nil {
		t.Fatalf("git add demo.go: %v\n%s", err, string(out))
	}

	blockedCmd := exec.Command("git", "-C", repo, "commit", "-m", "feat: demo (goals/demo/goal.md)")
	blockedCmd.Env = append(os.Environ(),
		"PATH="+filepath.Dir(silaBin)+":"+os.Getenv("PATH"),
		"SILA_DB="+dbPath,
		"SILA_COMMIT_MSG=",
	)
	if out, err := blockedCmd.CombinedOutput(); err == nil {
		t.Fatalf("expected commit-msg hook to block ungrounded feat commit after docs commit, but it succeeded:\n%s", string(out))
	}
	headAfterBlock, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(headAfterBlock)) != strings.TrimSpace(string(headBefore)) {
		t.Fatalf("blocked feat commit mutated HEAD: before=%s after=%s", headBefore, headAfterBlock)
	}

	// Insert grounded memo and retry: commit must now succeed.
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertMemo(projID, "grounded demo decision", "tester", repo, []string{"demo.go"}); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	passCmd := exec.Command("git", "-C", repo, "commit", "-m", "feat: demo (goals/demo/goal.md)")
	passCmd.Env = append(os.Environ(),
		"PATH="+filepath.Dir(silaBin)+":"+os.Getenv("PATH"),
		"SILA_DB="+dbPath,
		"SILA_COMMIT_MSG=",
	)
	if out, err := passCmd.CombinedOutput(); err != nil {
		t.Fatalf("expected grounded feat commit to succeed: %v\n%s", err, string(out))
	}
	headAfterPass, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(headAfterPass)) == strings.TrimSpace(string(headBefore)) {
		t.Fatalf("grounded feat commit did not advance HEAD")
	}
}

func TestCommitMsgAndPreCommit_AllowsDocsCommitDuringActiveClaim(t *testing.T) {
	t.Setenv("SILA_COMMIT_MSG", "")
	t.Setenv("SILA_SESSION_ID", "sess-active-docs")
	repo, _, _ := initGateMemoryRepo(t, "demo")

	nowRFC := time.Now().UTC().Format(time.RFC3339)
	claim := fmt.Sprintf(`{"goal_slug":"demo","agent":"tester","session_id":"sess-active-docs","claimed_at":%q,"updated_at":%q}`, nowRFC, nowRFC)
	if err := os.WriteFile(filepath.Join(repo, "goals", "demo", "claim.json"), []byte(claim), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "docs", "note.md"), []byte("# Note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", repo, "add", "docs/note.md").CombinedOutput(); err != nil {
		t.Fatalf("git add docs/note.md: %v\n%s", err, string(out))
	}

	pre := gateMemoryWritePreCommit(repo)
	if pre.Status == "fail" {
		t.Fatalf("docs commit during active claim must not fail in pre-commit: %+v", pre)
	}

	msgFile := filepath.Join(t.TempDir(), "DOCS_MSG")
	if err := os.WriteFile(msgFile, []byte("docs: update note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cm, err := gateMemoryWriteCommitMsg(repo, msgFile)
	if err != nil {
		t.Fatalf("gateMemoryWriteCommitMsg: %v", err)
	}
	if cm.Status != "skip" {
		t.Fatalf("docs commit during active claim must skip in commit-msg, got: %+v", cm)
	}
}

func TestGateMemoryWriteCLIAndHookInstall(t *testing.T) {
	silaBin := buildTestSilaBin(t)
	repo, dbPath, projID := initGateMemoryRepo(t, "demo")
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module github.com/jadmadi/sila\n\ngo 1.26\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "demo.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", repo, "add", "demo.go").CombinedOutput(); err != nil {
		t.Fatalf("git add demo.go: %v\n%s", err, string(out))
	}

	msgFile := filepath.Join(t.TempDir(), "COMMIT_MSG")
	if err := os.WriteFile(msgFile, []byte("feat: demo (goals/demo/goal.md)\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	runCLI := func(dir string, args ...string) (string, int) {
		cmd := exec.Command(silaBin, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"HOME="+t.TempDir(),
			"SILA_DB="+dbPath,
			"SILA_COMMIT_MSG=",
		)
		out, err := cmd.CombinedOutput()
		code := 0
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else {
				t.Fatalf("run %v: %v", args, err)
			}
		}
		return string(out), code
	}

	// 1. Ungrounded `sila gate memory-write --commit-msg-file=<path> --json` -> exit 1, fail, MEMORY_WRITE_MISSING.
	out, code := runCLI(repo, "gate", "memory-write", "--commit-msg-file="+msgFile, "--json")
	if code != 1 {
		t.Fatalf("ungrounded gate memory-write exit=%d, want 1; out=%s", code, out)
	}
	var parsed struct {
		Status string `json:"status"`
		Code   string `json:"code"`
	}
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("unmarshal gate memory-write json: %v\n%s", err, out)
	}
	if parsed.Status != "fail" || parsed.Code != "MEMORY_WRITE_MISSING" {
		t.Fatalf("got %+v, want status=fail code=MEMORY_WRITE_MISSING", parsed)
	}

	// 2. Ungrounded `sila hook commit-msg <path>` -> exit 1 with actionable stderr.
	out, code = runCLI(repo, "hook", "commit-msg", msgFile)
	if code != 1 || !strings.Contains(out, "memory-write check failed") {
		t.Fatalf("ungrounded hook commit-msg exit=%d out=%q", code, out)
	}

	// 3. Insert grounded memo -> both CLI entrypoints exit 0.
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertMemo(projID, "grounded cli check memo", "tester", repo, []string{"demo.go"}); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	out, code = runCLI(repo, "gate", "memory-write", "--commit-msg-file="+msgFile, "--json")
	if code != 0 {
		t.Fatalf("grounded gate memory-write exit=%d, want 0; out=%s", code, out)
	}
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("unmarshal grounded json: %v\n%s", err, out)
	}
	if parsed.Status != "pass" {
		t.Fatalf("expected status=pass, got %+v", parsed)
	}

	out, code = runCLI(repo, "hook", "commit-msg", msgFile)
	if code != 0 || strings.TrimSpace(out) != "" {
		t.Fatalf("grounded hook commit-msg should exit 0 silently, got exit=%d out=%q", code, out)
	}

	// 4. `sila hook install --json` installs both pre-commit and commit-msg.
	out, code = runCLI(repo, "hook", "install", "--json")
	if code != 0 {
		t.Fatalf("hook install exit=%d, want 0; out=%s", code, out)
	}
	for _, hookName := range []string{"pre-commit", "commit-msg"} {
		if _, err := os.Stat(filepath.Join(repo, ".git", "hooks", hookName)); err != nil {
			t.Fatalf("hook install did not create %s: %v\nout=%s", hookName, err, out)
		}
	}

	// 5. `sila gate install status --json` includes commit-msg as current.
	out, code = runCLI(repo, "gate", "install", "status", "--json")
	if code != 0 || !strings.Contains(out, `"name": "commit-msg"`) && !strings.Contains(out, `"name":"commit-msg"`) {
		t.Fatalf("gate install status missing commit-msg: exit=%d out=%s", code, out)
	}

	// 6. `sila install --no-mcp --json` in a fresh sila repo installs both pre-commit and commit-msg.
	freshRepo, _, _ := initGateMemoryRepo(t, "demo")
	if err := os.WriteFile(filepath.Join(freshRepo, "go.mod"), []byte("module github.com/jadmadi/sila\n\ngo 1.26\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, code = runCLI(freshRepo, "install", "--no-mcp", "--json")
	if code != 0 {
		t.Fatalf("sila install exit=%d, want 0; out=%s", code, out)
	}
	for _, hookName := range []string{"pre-commit", "commit-msg"} {
		if _, err := os.Stat(filepath.Join(freshRepo, ".git", "hooks", hookName)); err != nil {
			t.Fatalf("sila install did not create %s: %v\nout=%s", hookName, err, out)
		}
	}
}
