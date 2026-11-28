package git

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallPrePushHook(t *testing.T) {
	dir := setupRepo(t)
	mgr, err := NewManager(dir)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	hookPath, err := mgr.InstallPrePushHook()
	if err != nil {
		t.Fatalf("InstallPrePushHook: %v", err)
	}

	data, err := os.ReadFile(hookPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !strings.Contains(string(data), "sila gate") {
		t.Fatalf("expected hook to contain 'sila gate', got: %s", string(data))
	}
}

// A project pre-push hook that sila did not write must survive an install.
func TestInstallPrePushHookLeavesForeignHookAlone(t *testing.T) {
	dir := setupRepo(t)
	hooksDir := filepath.Join(dir, ".git", "hooks")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	hookPath := filepath.Join(hooksDir, "pre-push")
	if err := os.WriteFile(hookPath, []byte("#!/bin/sh\necho project-push\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	mgr, err := NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.InstallPrePushHook(); !errors.Is(err, ErrForeignHook) {
		t.Fatalf("InstallPrePushHook = %v, want ErrForeignHook", err)
	}
	data, err := os.ReadFile(hookPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "project-push") {
		t.Fatalf("foreign pre-push hook was overwritten: %s", string(data))
	}
}

func TestInstallPreCommitHook(t *testing.T) {
	dir := setupRepo(t)
	mgr, err := NewManager(dir)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	hookPath, err := mgr.InstallPreCommitHook()
	if err != nil {
		t.Fatalf("InstallPreCommitHook: %v", err)
	}

	data, err := os.ReadFile(hookPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !strings.Contains(string(data), "sila gate") {
		t.Fatalf("expected hook to contain 'sila gate', got: %s", string(data))
	}
	if !strings.Contains(string(data), "git rev-parse --show-toplevel") {
		t.Fatalf("expected hook to resolve repo root via 'git rev-parse --show-toplevel', got: %s", string(data))
	}
	if !strings.Contains(string(data), `cd "$REPO_ROOT"`) {
		t.Fatalf("expected hook to switch directory via 'cd \"$REPO_ROOT\"', got: %s", string(data))
	}
}

// A project hook that sila did not write must survive an install attempt.
func TestInstallPreCommitHookLeavesForeignHookAlone(t *testing.T) {
	dir := setupRepo(t)
	hooksDir := filepath.Join(dir, ".git", "hooks")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	hookPath := filepath.Join(hooksDir, "pre-commit")
	if err := os.WriteFile(hookPath, []byte("#!/bin/sh\necho project-hook\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	mgr, err := NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.InstallPreCommitHook(); !errors.Is(err, ErrForeignHook) {
		t.Fatalf("InstallPreCommitHook = %v, want ErrForeignHook", err)
	}
	data, err := os.ReadFile(hookPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "project-hook") {
		t.Fatalf("foreign hook was overwritten: %s", string(data))
	}
}

func TestInstallGateRemote(t *testing.T) {
	dir := setupRepo(t)
	mgr, err := NewManager(dir)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	remote, err := mgr.InstallGateRemote("test-gate")
	if err != nil {
		t.Fatalf("InstallGateRemote: %v", err)
	}
	if remote != "test-gate" {
		t.Fatalf("expected remote name 'test-gate', got %s", remote)
	}

	// Idempotent call
	remote2, err := mgr.InstallGateRemote("test-gate")
	if err != nil {
		t.Fatalf("second InstallGateRemote: %v", err)
	}
	if remote2 != "test-gate" {
		t.Fatalf("expected remote name 'test-gate', got %s", remote2)
	}
}

func TestRunGatePipelineSandbox(t *testing.T) {
	if _, err := exec.LookPath("sila"); err == nil {
		t.Skip("a sila binary is on PATH; the empty-repo fail-closed case requires no installed binary")
	}
	dir := setupRepo(t)
	mgr, err := NewManager(dir)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	// In this mock repo without sila command or code, gate will fail closed
	res, err := mgr.RunGatePipeline("HEAD", "origin", false)
	if err != nil {
		t.Fatalf("RunGatePipeline crashed: %v", err)
	}

	if res.Clean {
		t.Fatalf("expected gate checks to fail in an uninitialized empty repo")
	}

	// Verify worktree was cleaned up
	if _, err := os.Stat(filepath.Join(mgr.WorktreeDir(), res.Worktree)); err == nil {
		t.Fatalf("expected gate worktree to be cleaned up")
	}
}

func TestRunGatePipelinePassesPrePushAndSandboxEnv(t *testing.T) {
	dir := setupRepo(t)
	mgr, err := NewManager(dir)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	probeFile := filepath.Join(t.TempDir(), "pipeline-probe.txt")
	fakeBin := filepath.Join(t.TempDir(), "sila-stub")
	script := "#!/bin/sh\n" +
		"printf 'ARGS=%s\\nSANDBOX=%s\\nGOTMPDIR=%s\\nCWD=%s\\n' \"$*\" \"${SILA_GATE_SANDBOX:-}\" \"${GOTMPDIR:-}\" \"$(pwd)\" > \"" + probeFile + "\"\n" +
		"exit 0\n"
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("SILA_BIN", fakeBin)
	t.Setenv("GOTMPDIR", "/tmp/custom-gotmp-probe")

	res, err := mgr.RunGatePipeline("HEAD", "origin", false)
	if err != nil {
		t.Fatalf("RunGatePipeline: %v", err)
	}
	if !res.Clean {
		t.Fatalf("expected Clean=true, got %+v", res)
	}
	if _, err := os.Stat(res.Worktree); !os.IsNotExist(err) {
		t.Fatalf("expected disposable worktree %q to be removed, err=%v", res.Worktree, err)
	}

	data, err := os.ReadFile(probeFile)
	if err != nil {
		t.Fatalf("ReadFile probe: %v", err)
	}
	got := string(data)
	for _, want := range []string{"ARGS=gate pre-push", "SANDBOX=1", "GOTMPDIR=/tmp/custom-gotmp-probe"} {
		if !strings.Contains(got, want) {
			t.Fatalf("probe missing %q:\n%s", want, got)
		}
	}
}

func setupRepoWithLinkedWorktree(t *testing.T) (mainRepo, wtDir string) {
	t.Helper()
	mainRepo = setupRepo(t)
	if err := os.WriteFile(filepath.Join(mainRepo, "b1.go"), []byte("package main\n// b1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mainRepo, "b2.go"), []byte("package main\n// b2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(mainRepo, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mainRepo, "sub", "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"add", "-A"},
		{"commit", "-m", "chore: add sample files"},
	} {
		cmd := exec.Command("git", append([]string{"-C", mainRepo}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}

	wtDir = filepath.Join(t.TempDir(), "linked-wt")
	cmd := exec.Command("git", "-C", mainRepo, "worktree", "add", "--detach", wtDir, "HEAD")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git worktree add: %v\n%s", err, string(out))
	}
	fi, err := os.Stat(filepath.Join(wtDir, ".git"))
	if err != nil || fi.IsDir() {
		t.Fatalf("expected linked worktree .git to be a regular file, err=%v", err)
	}
	return mainRepo, wtDir
}

func TestLinkedWorktreeHooksUseCommonDirAndPreserveGitIndexFile(t *testing.T) {
	mainRepo, wtDir := setupRepoWithLinkedWorktree(t)

	mgr, err := NewManager(wtDir)
	if err != nil {
		t.Fatalf("NewManager(wtDir): %v", err)
	}

	commonHooks := filepath.Join(mainRepo, ".git", "hooks")

	preCommitPath, err := mgr.InstallPreCommitHook()
	if err != nil {
		t.Fatalf("InstallPreCommitHook in linked worktree failed: %v", err)
	}
	prePushPath, err := mgr.InstallPrePushHook()
	if err != nil {
		t.Fatalf("InstallPrePushHook in linked worktree failed: %v", err)
	}
	postCommitPath, err := mgr.InstallPostCommitHook()
	if err != nil {
		t.Fatalf("InstallPostCommitHook in linked worktree failed: %v", err)
	}

	for name, gotPath := range map[string]string{
		"pre-commit":  preCommitPath,
		"pre-push":    prePushPath,
		"post-commit": postCommitPath,
	} {
		wantPath := filepath.Join(commonHooks, name)
		gotReal, _ := filepath.EvalSymlinks(gotPath)
		wantReal, _ := filepath.EvalSymlinks(wantPath)
		if gotReal != wantReal {
			t.Fatalf("%s installed at %q, want %q", name, gotPath, wantPath)
		}
		st := mgr.ManagedHookStatus(name)
		if !st.Installed || !st.Owned || !st.Current {
			t.Fatalf("ManagedHookStatus(%s) = %+v, want installed/owned/current", name, st)
		}
	}

	// Verify both pre-commit and post-commit preserve GIT_INDEX_FILE before cd "$REPO_ROOT".
	for _, hookPath := range []string{preCommitPath, postCommitPath} {
		data, err := os.ReadFile(hookPath)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		origIdx := strings.Index(text, `ORIG_PWD="$(pwd)"`)
		cdIdx := strings.Index(text, `cd "$REPO_ROOT"`)
		if origIdx < 0 || cdIdx < 0 || origIdx > cdIdx {
			t.Fatalf("%s must capture ORIG_PWD and absolutize GIT_INDEX_FILE before cd: %s", hookPath, text)
		}
		if strings.Contains(text, "unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE") {
			t.Fatalf("%s must not unset GIT_INDEX_FILE: %s", hookPath, text)
		}
	}

	// End-to-end verification: `git commit --only b1.go` from a subdirectory inside
	// the linked worktree must preserve GIT_INDEX_FILE so the hook sees ONLY b1.go.
	probeFile := filepath.Join(t.TempDir(), "hook-probe.txt")
	fakeHome := t.TempDir()
	fakeBinDir := filepath.Join(fakeHome, ".local", "bin")
	if err := os.MkdirAll(fakeBinDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeSila := filepath.Join(fakeBinDir, "sila")
	stubScript := "#!/bin/sh\n" +
		"if [ \"$1\" = \"gate\" ]; then\n" +
		"  printf 'INDEX=%s\\n' \"${GIT_INDEX_FILE:-}\" > \"" + probeFile + "\"\n" +
		"  printf 'STAGED=%s\\n' \"$(git diff --cached --name-only | tr '\\n' ',')\" >> \"" + probeFile + "\"\n" +
		"fi\n" +
		"exit 0\n"
	if err := os.WriteFile(fakeSila, []byte(stubScript), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(wtDir, "b1.go"), []byte("package main\n// b1 modified\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtDir, "b2.go"), []byte("package main\n// b2 modified\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Stage b2.go in the default index, then run `git commit --only ../b1.go` from wtDir/sub.
	addCmd := exec.Command("git", "-C", wtDir, "add", "b2.go")
	if out, err := addCmd.CombinedOutput(); err != nil {
		t.Fatalf("git add b2.go: %v\n%s", err, string(out))
	}

	commitCmd := exec.Command("git", "commit", "--only", "../b1.go", "-m", "feat: commit only b1")
	commitCmd.Dir = filepath.Join(wtDir, "sub")
	commitCmd.Env = append(os.Environ(),
		"HOME="+fakeHome,
		"PATH="+fakeBinDir+":"+os.Getenv("PATH"),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	if out, err := commitCmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit --only in linked worktree failed: %v\n%s", err, string(out))
	}

	probeData, err := os.ReadFile(probeFile)
	if err != nil {
		t.Fatalf("pre-commit hook did not run fake sila: %v", err)
	}
	probeText := string(probeData)
	if !strings.Contains(probeText, "INDEX=/") {
		t.Fatalf("expected absolute GIT_INDEX_FILE in hook probe, got:\n%s", probeText)
	}
	if !strings.Contains(probeText, "STAGED=b1.go,") || strings.Contains(probeText, "b2.go") {
		t.Fatalf("expected hook git diff --cached to see ONLY b1.go, got:\n%s", probeText)
	}
}

func TestLinkedWorktreeForeignHookRejected(t *testing.T) {
	mainRepo, wtDir := setupRepoWithLinkedWorktree(t)
	hooksDir := filepath.Join(mainRepo, ".git", "hooks")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		t.Fatal(err)
	}

	foreignContent := map[string]string{
		"pre-commit":  "#!/bin/sh\necho foreign-pre-commit\n",
		"pre-push":    "#!/bin/sh\necho foreign-pre-push\n",
		"post-commit": "#!/bin/sh\necho foreign-post-commit\n",
	}
	for name, body := range foreignContent {
		if err := os.WriteFile(filepath.Join(hooksDir, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	mgr, err := NewManager(wtDir)
	if err != nil {
		t.Fatalf("NewManager(wtDir): %v", err)
	}

	if _, err := mgr.InstallPreCommitHook(); !errors.Is(err, ErrForeignHook) {
		t.Fatalf("InstallPreCommitHook = %v, want ErrForeignHook", err)
	}
	if _, err := mgr.InstallPrePushHook(); !errors.Is(err, ErrForeignHook) {
		t.Fatalf("InstallPrePushHook = %v, want ErrForeignHook", err)
	}
	if _, err := mgr.InstallPostCommitHook(); !errors.Is(err, ErrForeignHook) {
		t.Fatalf("InstallPostCommitHook = %v, want ErrForeignHook", err)
	}

	for name, wantBody := range foreignContent {
		got, err := os.ReadFile(filepath.Join(hooksDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != wantBody {
			t.Fatalf("foreign %s hook was modified: got %q, want %q", name, string(got), wantBody)
		}
	}
}

func TestInstallCommitMsgHook_LinkedWorktreeAndSubdirMsgFile(t *testing.T) {
	mainRepo, wtDir := setupRepoWithLinkedWorktree(t)

	mgr, err := NewManager(wtDir)
	if err != nil {
		t.Fatalf("NewManager(wtDir): %v", err)
	}

	hookPath, err := mgr.InstallCommitMsgHook()
	if err != nil {
		t.Fatalf("InstallCommitMsgHook in linked worktree failed: %v", err)
	}

	wantPath := filepath.Join(mainRepo, ".git", "hooks", "commit-msg")
	gotReal, _ := filepath.EvalSymlinks(hookPath)
	wantReal, _ := filepath.EvalSymlinks(wantPath)
	if gotReal != wantReal {
		t.Fatalf("commit-msg installed at %q, want %q", hookPath, wantPath)
	}

	st := mgr.ManagedHookStatus("commit-msg")
	if !st.Installed || !st.Owned || !st.Current {
		t.Fatalf("ManagedHookStatus(commit-msg) = %+v, want installed/owned/current", st)
	}

	data, err := os.ReadFile(hookPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	origIdx := strings.Index(text, `ORIG_PWD="$(pwd)"`)
	msgIdx := strings.Index(text, `MSG_FILE="$ORIG_PWD/$MSG_FILE"`)
	cdIdx := strings.Index(text, `cd "$REPO_ROOT"`)
	if origIdx < 0 || msgIdx < 0 || cdIdx < 0 || origIdx > msgIdx || msgIdx > cdIdx {
		t.Fatalf("commit-msg hook must absolutize MSG_FILE before cd:\n%s", text)
	}
	if strings.Contains(text, "unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE") {
		t.Fatalf("commit-msg hook must not unset GIT_INDEX_FILE:\n%s", text)
	}

	// End-to-end linked-worktree commit from a subdirectory using a stub `sila`
	// binary that validates $2 (the absolutized commit-msg file path) and staged files.
	probeFile := filepath.Join(t.TempDir(), "commit-msg-probe.txt")
	fakeHome := t.TempDir()
	fakeBinDir := filepath.Join(fakeHome, ".local", "bin")
	if err := os.MkdirAll(fakeBinDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeSila := filepath.Join(fakeBinDir, "sila")
	stubScript := "#!/bin/sh\n" +
		"if [ \"$1\" = \"hook\" ] && [ \"$2\" = \"commit-msg\" ]; then\n" +
		"  MSG_PATH=\"$3\"\n" +
		"  BODY=\"$(cat \"$MSG_PATH\")\"\n" +
		"  printf 'MSG_PATH=%s\\n' \"$MSG_PATH\" > \"" + probeFile + "\"\n" +
		"  printf 'BODY=%s\\n' \"$BODY\" >> \"" + probeFile + "\"\n" +
		"  printf 'STAGED=%s\\n' \"$(git diff --cached --name-only | tr '\\n' ',')\" >> \"" + probeFile + "\"\n" +
		"  case \"$BODY\" in\n" +
		"    *BLOCK_ME*) exit 1 ;;\n" +
		"  esac\n" +
		"fi\n" +
		"exit 0\n"
	if err := os.WriteFile(fakeSila, []byte(stubScript), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(wtDir, "b1.go"), []byte("package main\n// b1 v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtDir, "b2.go"), []byte("package main\n// b2 v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", wtDir, "add", "b2.go").CombinedOutput(); err != nil {
		t.Fatalf("git add b2.go: %v\n%s", err, string(out))
	}

	headBefore, err := exec.Command("git", "-C", wtDir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}

	runCommit := func(msg string) ([]byte, error) {
		cmd := exec.Command("git", "commit", "--only", "../b1.go", "-m", msg)
		cmd.Dir = filepath.Join(wtDir, "sub")
		cmd.Env = append(os.Environ(),
			"HOME="+fakeHome,
			"PATH="+fakeBinDir+":"+os.Getenv("PATH"),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		return cmd.CombinedOutput()
	}

	// Negative case: commit-msg hook rejects BLOCK_ME and leaves HEAD unchanged.
	if out, err := runCommit("feat: BLOCK_ME"); err == nil {
		t.Fatalf("expected commit-msg hook to block commit, succeeded:\n%s", string(out))
	}
	headAfterBlock, err := exec.Command("git", "-C", wtDir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(headAfterBlock)) != strings.TrimSpace(string(headBefore)) {
		t.Fatalf("blocked commit mutated HEAD: before=%s after=%s", headBefore, headAfterBlock)
	}
	probeData, err := os.ReadFile(probeFile)
	if err != nil {
		t.Fatalf("read probe file: %v", err)
	}
	probeText := string(probeData)
	if !strings.Contains(probeText, "MSG_PATH=/") || !strings.Contains(probeText, "COMMIT_EDITMSG") {
		t.Fatalf("expected absolute worktree COMMIT_EDITMSG path, got:\n%s", probeText)
	}
	if !strings.Contains(probeText, "STAGED=b1.go,") || strings.Contains(probeText, "b2.go") {
		t.Fatalf("expected commit-msg hook to see only b1.go via GIT_INDEX_FILE, got:\n%s", probeText)
	}

	// Positive case: commit-msg hook allows commit and advances HEAD.
	if out, err := runCommit("feat: ALLOW_ME"); err != nil {
		t.Fatalf("expected allowed commit to succeed: %v\n%s", err, string(out))
	}
	headAfterAllow, err := exec.Command("git", "-C", wtDir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(headAfterAllow)) == strings.TrimSpace(string(headBefore)) {
		t.Fatalf("allowed commit did not advance HEAD: %s", headAfterAllow)
	}
}

func TestInstallCommitMsgHook_PreservesForeignHook(t *testing.T) {
	mainRepo, wtDir := setupRepoWithLinkedWorktree(t)
	hooksDir := filepath.Join(mainRepo, ".git", "hooks")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	const foreignBody = "#!/bin/sh\necho custom-commit-msg\n"
	hookPath := filepath.Join(hooksDir, "commit-msg")
	if err := os.WriteFile(hookPath, []byte(foreignBody), 0o755); err != nil {
		t.Fatal(err)
	}

	for _, dir := range []string{mainRepo, wtDir} {
		mgr, err := NewManager(dir)
		if err != nil {
			t.Fatalf("NewManager(%s): %v", dir, err)
		}
		if _, err := mgr.InstallCommitMsgHook(); !errors.Is(err, ErrForeignHook) {
			t.Fatalf("InstallCommitMsgHook(%s) = %v, want ErrForeignHook", dir, err)
		}
		got, err := os.ReadFile(hookPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != foreignBody {
			t.Fatalf("foreign commit-msg hook modified: got %q, want %q", string(got), foreignBody)
		}
		st := mgr.ManagedHookStatus("commit-msg")
		if !st.Installed || st.Owned || st.Current {
			t.Fatalf("ManagedHookStatus(commit-msg) for foreign hook = %+v, want installed=true owned=false current=false", st)
		}
	}
}
