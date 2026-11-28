package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func initTestReceiptRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", "main")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatalf("write main.go: %v", err)
	}
	runGit("add", "main.go")
	runGit("commit", "-m", "initial")
	return dir
}

func TestGateGreenReceipt_LifecycleAndInvalidation(t *testing.T) {
	dir := initTestReceiptRepo(t)
	const cmdKey = "go test -race ./..."

	if _, ok := checkGateGreenReceipt(dir, cmdKey, ""); ok {
		t.Fatal("expected initial cache miss before saving receipt")
	}

	covFile := filepath.Join(t.TempDir(), "cov.out")
	if err := os.WriteFile(covFile, []byte("mode: set\n"), 0o600); err != nil {
		t.Fatalf("write cov.out: %v", err)
	}

	saveGateGreenReceipt(dir, cmdKey, "go test -race ./... passed (12 packages)")

	chk, ok := checkGateGreenReceipt(dir, cmdKey, covFile)
	if !ok {
		t.Fatal("expected cache hit on unchanged tree with valid coverage artifact")
	}
	if chk.Status != "pass" || !strings.HasPrefix(chk.Detail, "GATE_SKIPPED: go test -race ./... passed (12 packages)") {
		t.Fatalf("unexpected cached check: %+v", chk)
	}

	// Verify receipt file permissions are 0600
	treeHash, _, gitDir, err := gateTreeStateHash(dir, cmdKey)
	if err != nil {
		t.Fatalf("gateTreeStateHash: %v", err)
	}
	recPath := filepath.Join(gitDir, "sila-gate-receipts", treeHash[:16]+".json")
	fi, err := os.Stat(recPath)
	if err != nil {
		t.Fatalf("stat receipt: %v", err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected receipt mode 0600, got %04o", perm)
	}

	cases := []struct {
		name    string
		mutate  func(t *testing.T)
		cmd     string
		covPath string
		wantHit bool
	}{
		{
			name:    "different_command_misses",
			mutate:  func(t *testing.T) {},
			cmd:     "go test ./...",
			covPath: covFile,
			wantHit: false,
		},
		{
			name:    "missing_required_artifact_misses",
			mutate:  func(t *testing.T) {},
			cmd:     cmdKey,
			covPath: filepath.Join(t.TempDir(), "missing.out"),
			wantHit: false,
		},
		{
			name: "untracked_file_invalidates_receipt",
			mutate: func(t *testing.T) {
				if err := os.WriteFile(filepath.Join(dir, "extra.go"), []byte("package main\n"), 0o644); err != nil {
					t.Fatalf("write extra.go: %v", err)
				}
			},
			cmd:     cmdKey,
			covPath: covFile,
			wantHit: false,
		},
		{
			name: "removing_untracked_file_restores_receipt",
			mutate: func(t *testing.T) {
				_ = os.Remove(filepath.Join(dir, "extra.go"))
			},
			cmd:     cmdKey,
			covPath: covFile,
			wantHit: true,
		},
		{
			name: "modified_tracked_file_invalidates_receipt",
			mutate: func(t *testing.T) {
				if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() { println(1) }\n"), 0o644); err != nil {
					t.Fatalf("modify main.go: %v", err)
				}
			},
			cmd:     cmdKey,
			covPath: covFile,
			wantHit: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.mutate(t)
			_, hit := checkGateGreenReceipt(dir, tc.cmd, tc.covPath)
			if hit != tc.wantHit {
				t.Fatalf("checkGateGreenReceipt hit = %v, want %v", hit, tc.wantHit)
			}
		})
	}
}

func TestGateGreenReceipt_EnvBypass(t *testing.T) {
	dir := initTestReceiptRepo(t)
	const cmdKey = "go test ./..."
	saveGateGreenReceipt(dir, cmdKey, "go test ./... passed")

	t.Setenv("SILA_NO_GATE_CACHE", "1")
	if _, ok := checkGateGreenReceipt(dir, cmdKey, ""); ok {
		t.Fatal("expected SILA_NO_GATE_CACHE=1 to bypass green receipt cache")
	}
}

func TestGateExternalTests_UsesGreenReceiptOnUnchangedTree(t *testing.T) {
	dir := initTestReceiptRepo(t)

	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".test_runs\n"), 0o644); err != nil {
		t.Fatalf("write .gitignore: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/testreceipt\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	testSrc := "package main\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestPing(t *testing.T) {\n\tf, err := os.OpenFile(\".test_runs\", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)\n\tif err != nil {\n\t\tt.Fatal(err)\n\t}\n\t_, _ = f.WriteString(\"x\")\n\t_ = f.Close()\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "main_test.go"), []byte(testSrc), 0o644); err != nil {
		t.Fatalf("write main_test.go: %v", err)
	}
	agentsMD := "# AGENTS.md\n\n## Commands\n\n- Test: `go test -count=1 ./...`\n"
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(agentsMD), 0o644); err != nil {
		t.Fatalf("write AGENTS.md: %v", err)
	}

	chk1 := gateExternalTests(dir)
	if chk1.Status != "pass" || strings.HasPrefix(chk1.Detail, "GATE_SKIPPED:") {
		t.Fatalf("expected first gateExternalTests run to execute and pass, got %+v", chk1)
	}
	runs1, _ := os.ReadFile(filepath.Join(dir, ".test_runs"))
	if strings.Count(string(runs1), "x") != 1 {
		t.Fatalf("expected 1 test execution, got %d", strings.Count(string(runs1), "x"))
	}

	chk2 := gateExternalTests(dir)
	if chk2.Status != "pass" || !strings.HasPrefix(chk2.Detail, "GATE_SKIPPED:") {
		t.Fatalf("expected second gateExternalTests on unchanged tree to return GATE_SKIPPED, got %+v", chk2)
	}
	runs2, _ := os.ReadFile(filepath.Join(dir, ".test_runs"))
	if strings.Count(string(runs2), "x") != 1 {
		t.Fatalf("expected cached run not to re-execute test command, got %d executions", strings.Count(string(runs2), "x"))
	}

	// Mutate main.go and verify cache invalidates and re-runs
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() { println(99) }\n"), 0o644); err != nil {
		t.Fatalf("write main.go: %v", err)
	}
	chk3 := gateExternalTests(dir)
	if chk3.Status != "pass" || strings.HasPrefix(chk3.Detail, "GATE_SKIPPED:") {
		t.Fatalf("expected third gateExternalTests after edit to re-run, got %+v", chk3)
	}
	runs3, _ := os.ReadFile(filepath.Join(dir, ".test_runs"))
	if strings.Count(string(runs3), "x") != 2 {
		t.Fatalf("expected 2 total test executions after tree edit, got %d", strings.Count(string(runs3), "x"))
	}
}

func unsetEnvForTest(t *testing.T, key string) {
	t.Helper()
	orig, existed := os.LookupEnv(key)
	_ = os.Unsetenv(key)
	t.Cleanup(func() {
		if existed {
			_ = os.Setenv(key, orig)
		} else {
			_ = os.Unsetenv(key)
		}
	})
}

func TestGateTreeStateHash_IgnoresBaselineJSONAndStagingTransition(t *testing.T) {
	dir := initTestReceiptRepo(t)
	unsetEnvForTest(t, "SILA_NO_GATE_CACHE")
	unsetEnvForTest(t, "SILA_GATE_NO_CACHE")
	unsetEnvForTest(t, "GIT_INDEX_FILE")

	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	// Verify helper boundaries directly
	if !isExcludedGateReceiptPath("goals/demo/baseline.json") || !isExcludedGateReceiptPath("./goals/demo/baseline.json") {
		t.Fatalf("expected goals/demo/baseline.json to be excluded")
	}
	for _, kept := range []string{
		"goals/demo/contract.json",
		"goals/demo/goal.md",
		"goals/baseline.json",
		"goals/a/b/baseline.json",
		"main.go",
		"go.mod",
		"build.sh",
	} {
		if isExcludedGateReceiptPath(kept) {
			t.Fatalf("expected %q NOT to be excluded from gateTreeStateHash", kept)
		}
	}

	const cmdKey = "go test ."

	// 1. Unstaged edit to tracked main.go -> save receipt
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() { println(42) }\n"), 0o644); err != nil {
		t.Fatalf("write main.go: %v", err)
	}
	hBeforeAdd, _, _, err := gateTreeStateHash(dir, cmdKey)
	if err != nil {
		t.Fatalf("gateTreeStateHash before git add: %v", err)
	}
	saveGateGreenReceipt(dir, cmdKey, "go test . passed")

	// 2. Write untracked goals/demo/baseline.json -> hash must remain identical
	demoDir := filepath.Join(dir, "goals", "demo")
	if err := os.MkdirAll(demoDir, 0o755); err != nil {
		t.Fatalf("mkdir goals/demo: %v", err)
	}
	baselinePath := filepath.Join(demoDir, "baseline.json")
	if err := os.WriteFile(baselinePath, []byte(`{"goal_slug":"demo","patch_id":"abc"}`+"\n"), 0o644); err != nil {
		t.Fatalf("write baseline.json: %v", err)
	}
	hWithUntrackedBaseline, _, _, err := gateTreeStateHash(dir, cmdKey)
	if err != nil {
		t.Fatalf("gateTreeStateHash with untracked baseline.json: %v", err)
	}
	if hWithUntrackedBaseline != hBeforeAdd {
		t.Fatalf("untracked baseline.json changed tree hash: before=%s after=%s", hBeforeAdd, hWithUntrackedBaseline)
	}

	// 3. Stage main.go (`git add main.go`) -> hash must remain identical and receipt must hit
	runGit("add", "main.go")
	hAfterAdd, _, _, err := gateTreeStateHash(dir, cmdKey)
	if err != nil {
		t.Fatalf("gateTreeStateHash after git add: %v", err)
	}
	if hAfterAdd != hBeforeAdd {
		t.Fatalf("git add transition changed tree hash: before=%s after=%s", hBeforeAdd, hAfterAdd)
	}
	chk, ok := checkGateGreenReceipt(dir, cmdKey, "")
	if !ok || !strings.HasPrefix(chk.Detail, "GATE_SKIPPED:") {
		t.Fatalf("expected GATE_SKIPPED hit after git add + baseline.json write, got ok=%v chk=%+v", ok, chk)
	}

	// 4. Stage and update baseline.json -> hash must still remain identical
	runGit("add", "goals/demo/baseline.json")
	if err := os.WriteFile(baselinePath, []byte(`{"goal_slug":"demo","patch_id":"def"}`+"\n"), 0o644); err != nil {
		t.Fatalf("update baseline.json: %v", err)
	}
	hWithStagedBaseline, _, _, err := gateTreeStateHash(dir, cmdKey)
	if err != nil {
		t.Fatalf("gateTreeStateHash with staged baseline.json: %v", err)
	}
	if hWithStagedBaseline != hBeforeAdd {
		t.Fatalf("staged baseline.json changed tree hash: before=%s after=%s", hBeforeAdd, hWithStagedBaseline)
	}

	// 5. Creating goals/demo/contract.json MUST change hash (never excluded)
	if err := os.WriteFile(filepath.Join(demoDir, "contract.json"), []byte(`{"command":"go test ."}`+"\n"), 0o644); err != nil {
		t.Fatalf("write contract.json: %v", err)
	}
	hWithContract, _, _, err := gateTreeStateHash(dir, cmdKey)
	if err != nil {
		t.Fatalf("gateTreeStateHash with contract.json: %v", err)
	}
	if hWithContract == hBeforeAdd {
		t.Fatalf("goals/demo/contract.json must invalidate gateTreeStateHash")
	}
}

func TestPruneExpiredGateReceipts(t *testing.T) {
	receiptDir := t.TempDir()
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)

	writeRec := func(name string, created time.Time) string {
		t.Helper()
		p := filepath.Join(receiptDir, name)
		rec := gateGreenReceipt{
			TreeHash:  strings.Repeat("a", 64),
			HeadSHA:   strings.Repeat("b", 40),
			Command:   "go test ./...",
			Detail:    "ok",
			CreatedAt: created.Format(time.RFC3339),
		}
		raw, err := json.Marshal(rec)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}

	expiredValid := writeRec("expired_valid.json", now.Add(-25*time.Hour))
	freshValid := writeRec("fresh_valid.json", now.Add(-1*time.Hour))

	expiredCorrupt := filepath.Join(receiptDir, "expired_corrupt.json")
	if err := os.WriteFile(expiredCorrupt, []byte("{bad-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldTime := now.Add(-26 * time.Hour)
	if err := os.Chtimes(expiredCorrupt, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	freshCorrupt := filepath.Join(receiptDir, "fresh_corrupt.json")
	if err := os.WriteFile(freshCorrupt, []byte("{bad-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	recentTime := now.Add(-30 * time.Minute)
	if err := os.Chtimes(freshCorrupt, recentTime, recentTime); err != nil {
		t.Fatal(err)
	}

	nonJSON := filepath.Join(receiptDir, "keep.txt")
	if err := os.WriteFile(nonJSON, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(nonJSON, oldTime, oldTime)

	subDir := filepath.Join(receiptDir, "nested.json")
	if err := os.MkdirAll(subDir, 0o700); err != nil {
		t.Fatal(err)
	}

	symlinkTarget := filepath.Join(t.TempDir(), "outside.json")
	if err := os.WriteFile(symlinkTarget, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	symlinkPath := filepath.Join(receiptDir, "link.json")
	if err := os.Symlink(symlinkTarget, symlinkPath); err != nil {
		t.Fatal(err)
	}

	pruned := pruneExpiredGateReceipts(receiptDir, now)
	if pruned != 2 {
		t.Fatalf("pruneExpiredGateReceipts pruned = %d, want 2", pruned)
	}

	for _, removed := range []string{expiredValid, expiredCorrupt} {
		if _, err := os.Lstat(removed); !os.IsNotExist(err) {
			t.Errorf("expected expired receipt %s to be deleted, stat err=%v", removed, err)
		}
	}
	for _, kept := range []string{freshValid, freshCorrupt, nonJSON, subDir, symlinkPath} {
		if _, err := os.Lstat(kept); err != nil {
			t.Errorf("expected %s to remain intact, stat err=%v", kept, err)
		}
	}
}

func TestGateTreeStateHash_PartialIndexAndUnstagedGoGuard(t *testing.T) {
	dir := initTestReceiptRepo(t)
	unsetEnvForTest(t, "SILA_NO_GATE_CACHE")
	unsetEnvForTest(t, "SILA_GATE_NO_CACHE")
	unsetEnvForTest(t, "GIT_INDEX_FILE")

	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	if err := os.WriteFile(filepath.Join(dir, "fileA.go"), []byte("package main\nfunc a() int { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "fileB.go"), []byte("package main\nfunc b() int { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "fileA.go", "fileB.go")
	runGit("commit", "-m", "add fileA and fileB")

	// Modify BOTH fileA.go and fileB.go on disk (unstaged) -> mode:worktree receipt
	if err := os.WriteFile(filepath.Join(dir, "fileA.go"), []byte("package main\nfunc a() int { return 2 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "fileB.go"), []byte("package main\nfunc b() int { return 2 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	const cmdKey = "go test ."
	hWorktree, _, gitDir, err := gateTreeStateHash(dir, cmdKey)
	if err != nil {
		t.Fatalf("gateTreeStateHash worktree: %v", err)
	}
	saveGateGreenReceipt(dir, cmdKey, "go test . passed")

	// Case 1: Stage ONLY fileA.go while fileB.go stays unstaged -> mode:partial -> MUST MISS
	runGit("add", "fileA.go")
	hPartialStaged, _, _, err := gateTreeStateHash(dir, cmdKey)
	if err != nil {
		t.Fatalf("gateTreeStateHash partial staged: %v", err)
	}
	if hPartialStaged == hWorktree {
		t.Fatalf("partial staging (fileA.go staged + fileB.go unstaged) must NOT match worktree receipt hash")
	}
	if _, ok := checkGateGreenReceipt(dir, cmdKey, ""); ok {
		t.Fatalf("expected cache MISS for partial staging with unstaged fileB.go")
	}

	// Stage fileB.go too -> both staged, zero unstaged .go -> returns to mode:worktree -> HIT
	runGit("add", "fileB.go")
	if _, ok := checkGateGreenReceipt(dir, cmdKey, ""); !ok {
		t.Fatalf("expected cache HIT once all .go changes are staged")
	}

	// Case 2: GIT_INDEX_FILE pointing to non-default index (simulating `git commit --only fileA.go`) -> MUST MISS
	defaultIdx := filepath.Join(gitDir, "index")
	customIdx := filepath.Join(gitDir, "next-index-999")
	idxBytes, err := os.ReadFile(defaultIdx)
	if err != nil {
		t.Fatalf("read default index: %v", err)
	}
	if err := os.WriteFile(customIdx, idxBytes, 0o600); err != nil {
		t.Fatalf("write custom index: %v", err)
	}
	t.Setenv("GIT_INDEX_FILE", customIdx)
	hCustomIdx, _, _, err := gateTreeStateHash(dir, cmdKey)
	if err != nil {
		t.Fatalf("gateTreeStateHash custom GIT_INDEX_FILE: %v", err)
	}
	if hCustomIdx == hWorktree {
		t.Fatalf("custom GIT_INDEX_FILE must switch to mode:partial and never match mode:worktree hash")
	}
	if _, ok := checkGateGreenReceipt(dir, cmdKey, ""); ok {
		t.Fatalf("expected cache MISS when GIT_INDEX_FILE points to non-default index")
	}

	// Default GIT_INDEX_FILE pointing to <gitDir>/index is NOT a custom index -> HIT
	t.Setenv("GIT_INDEX_FILE", defaultIdx)
	if isCustomGitIndexFile(gitDir) {
		t.Fatalf("expected default index path not to be classified as custom")
	}
	if _, ok := checkGateGreenReceipt(dir, cmdKey, ""); !ok {
		t.Fatalf("expected cache HIT when GIT_INDEX_FILE matches default index")
	}

	// Case 3: Modifying a single byte in fileA.go invalidates receipt -> MUST MISS
	_ = os.Unsetenv("GIT_INDEX_FILE")
	if err := os.WriteFile(filepath.Join(dir, "fileA.go"), []byte("package main\nfunc a() int { return 3 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := checkGateGreenReceipt(dir, cmdKey, ""); ok {
		t.Fatalf("expected cache MISS after mutating 1 byte in fileA.go")
	}
}
