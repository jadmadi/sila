package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

type quickstartEnv struct {
	binPath string
	homeDir string
	xdgData string
	xdgCfg  string
	xdgCash string
	repoDir string
	env     []string
}

func setupQuickstartSandbox(t *testing.T, binPath string) *quickstartEnv {
	t.Helper()
	base := t.TempDir()
	homeDir := filepath.Join(base, "home")
	xdgData := filepath.Join(base, "xdg-data")
	xdgCfg := filepath.Join(base, "xdg-config")
	xdgCash := filepath.Join(base, "xdg-cache")
	repoDir := filepath.Join(base, "clean-repo")
	for _, d := range []string{homeDir, xdgData, xdgCfg, xdgCash, repoDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + homeDir,
		"XDG_DATA_HOME=" + xdgData,
		"XDG_CONFIG_HOME=" + xdgCfg,
		"XDG_CACHE_HOME=" + xdgCash,
		"SILA_NO_DAEMON=1",
		"SILA_GOALS_ROOT=",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + filepath.Join(homeDir, ".gitconfig"),
		"GIT_AUTHOR_NAME=Quickstart Tester",
		"GIT_AUTHOR_EMAIL=quickstart@sila.local",
		"GIT_COMMITTER_NAME=Quickstart Tester",
		"GIT_COMMITTER_EMAIL=quickstart@sila.local",
		"GIT_AUTHOR_DATE=2026-06-01T12:00:00Z",
		"GIT_COMMITTER_DATE=2026-06-01T12:00:00Z",
	}

	// Disposable repo with no goals, no hooks, no skills, no cloud account, no worker.
	srcPath := filepath.Join(repoDir, "adapter.go")
	if err := os.WriteFile(srcPath, []byte("package adapter\n\nfunc Name() string { return \"local\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"add", "adapter.go"},
		{"commit", "-m", "feat: initial adapter"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repoDir
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}

	return &quickstartEnv{
		binPath: binPath,
		homeDir: homeDir,
		xdgData: xdgData,
		xdgCfg:  xdgCfg,
		xdgCash: xdgCash,
		repoDir: repoDir,
		env:     env,
	}
}

func (q *quickstartEnv) run(args ...string) (stdout, stderr string, exitCode int) {
	cmd := exec.Command(q.binPath, args...)
	cmd.Dir = q.repoDir
	cmd.Env = q.env
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}
	return outBuf.String(), errBuf.String(), exitCode
}

func snapshotDirHashes(t *testing.T, root string, skipSubdir string) map[string]string {
	t.Helper()
	out := make(map[string]string)
	if _, err := os.Stat(root); os.IsNotExist(err) {
		return out
	}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if skipSubdir != "" && (rel == skipSubdir || strings.HasPrefix(rel, skipSubdir+string(filepath.Separator))) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		out[filepath.ToSlash(rel)] = hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot %s: %v", root, err)
	}
	return out
}

func assertSnapshotsEqual(t *testing.T, label string, before, after map[string]string) {
	t.Helper()
	if len(before) != len(after) {
		t.Fatalf("%s file count changed: before=%v after=%v", label, sortedKeys(before), sortedKeys(after))
	}
	for k, bv := range before {
		if av, ok := after[k]; !ok || av != bv {
			t.Fatalf("%s file %q changed: before=%s after=%s (present=%v)", label, k, bv, av, ok)
		}
	}
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func queryCandidateDefaultMCPToolCount(t *testing.T, q *quickstartEnv) int {
	t.Helper()
	initReq := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"quickstart-test","version":"1.0"}}}`
	listReq := `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`

	cmd := exec.Command(q.binPath, "mcp")
	cmd.Dir = q.repoDir
	cmd.Env = q.env
	cmd.Stdin = strings.NewReader(initReq + "\n" + listReq + "\n")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("sila mcp tools/list failed: %v\nstderr=%s", err, stderr.String())
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) < 2 {
		t.Fatalf("expected >=2 JSON-RPC responses from sila mcp, got %d:\n%s", len(lines), stdout.String())
	}
	var resp struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &resp); err != nil {
		t.Fatalf("decode tools/list response: %v\nraw=%s", err, lines[len(lines)-1])
	}
	if len(resp.Result.Tools) == 0 {
		t.Fatalf("candidate binary returned 0 default MCP tools")
	}
	return len(resp.Result.Tools)
}

func TestResumeQuickstart(t *testing.T) {
	// AC-001: Clean machine, no installed harness and no indexed history.
	// Exercise candidate binary under disposable HOME/XDG, verify progressive
	// discovery, unchanged Git config/hooks/source files, and dynamic MCP count.
	start := time.Now()

	binPath := filepath.Join(t.TempDir(), "sila-quickstart")
	buildCmd := exec.Command("go", "build", "-o", binPath, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build candidate binary: %v\n%s", err, string(out))
	}

	q := setupQuickstartSandbox(t, binPath)

	srcBefore := snapshotDirHashes(t, q.repoDir, ".git")
	hooksBefore := snapshotDirHashes(t, filepath.Join(q.repoDir, ".git", "hooks"), "")
	gitCfgBefore, err := os.ReadFile(filepath.Join(q.repoDir, ".git", "config"))
	if err != nil {
		t.Fatalf("read .git/config before: %v", err)
	}

	// 1. sila sources: read-only probe, exit 0, writes no store or repo files.
	out, errOut, code := q.run("sources", "--no-color")
	if code != 0 {
		t.Fatalf("sila sources exit=%d, want 0\nstdout=%s\nstderr=%s", code, out, errOut)
	}
	if !strings.Contains(out, "0 indexed by sila") {
		t.Fatalf("expected clean-machine sources output to show '0 indexed by sila', got:\n%s", out)
	}
	storePath := filepath.Join(q.xdgData, "sila", "sila.db")
	if _, statErr := os.Stat(storePath); !os.IsNotExist(statErr) {
		t.Fatalf("sila sources must not create local store %s", storePath)
	}

	// 2. sila demo: built-in simulated fixture, exit 0, shows decision/source/next action, writes nothing to home store or repo.
	out, errOut, code = q.run("demo", "--no-color")
	if code != 0 {
		t.Fatalf("sila demo exit=%d, want 0\nstdout=%s\nstderr=%s", code, out, errOut)
	}
	for _, want := range []string{"atlas-web", "idempotency", "src/payments/checkout.go", "Handoff from @devin"} {
		if !strings.Contains(strings.ToLower(out), strings.ToLower(want)) {
			t.Fatalf("sila demo output missing %q:\n%s", want, out)
		}
	}
	if _, statErr := os.Stat(storePath); !os.IsNotExist(statErr) {
		t.Fatalf("sila demo must not create or mutate user home store %s", storePath)
	}
	// Demo and sources must leave the entire repository (including .sila/, hooks, and config) untouched.
	assertSnapshotsEqual(t, "repo after sources+demo", srcBefore, snapshotDirHashes(t, q.repoDir, ".git"))

	// 3. sila connect demo BEFORE any handoff: must exit 3 with explicit handoff guidance.
	out, errOut, code = q.run("connect", "demo")
	if code != 3 {
		t.Fatalf("sila connect demo before handoff exit=%d, want 3\nstdout=%s\nstderr=%s", code, out, errOut)
	}
	if !strings.Contains(errOut, "no handoff yet") {
		t.Fatalf("expected 'no handoff yet' guidance on stderr, got: %q", errOut)
	}

	// 4. Record one real handoff and preview via sila connect demo: both exit 0 with the saved item.
	out, errOut, code = q.run("handoff", "Use the local adapter", "--open=Run adapter tests")
	if code != 0 {
		t.Fatalf("sila handoff exit=%d, want 0\nstdout=%s\nstderr=%s", code, out, errOut)
	}
	out, errOut, code = q.run("connect", "demo")
	if code != 0 {
		t.Fatalf("sila connect demo after handoff exit=%d, want 0\nstdout=%s\nstderr=%s", code, out, errOut)
	}
	for _, want := range []string{"Use the local adapter", "Run adapter tests"} {
		if !strings.Contains(out, want) {
			t.Fatalf("sila connect demo output missing saved item %q:\n%s", want, out)
		}
	}

	// 5. Verify source files (excluding ephemeral .sila/ state), Git config, and hooks remain unchanged.
	afterFiles := snapshotDirHashes(t, q.repoDir, ".git")
	for k := range afterFiles {
		if strings.HasPrefix(k, ".sila/") {
			delete(afterFiles, k)
		}
	}
	assertSnapshotsEqual(t, "source files", srcBefore, afterFiles)
	assertSnapshotsEqual(t, ".git/hooks", hooksBefore, snapshotDirHashes(t, filepath.Join(q.repoDir, ".git", "hooks"), ""))
	gitCfgAfter, err := os.ReadFile(filepath.Join(q.repoDir, ".git", "config"))
	if err != nil {
		t.Fatalf("read .git/config after: %v", err)
	}
	if !bytes.Equal(gitCfgBefore, gitCfgAfter) {
		t.Fatalf(".git/config mutated during quickstart:\nbefore:\n%s\nafter:\n%s", gitCfgBefore, gitCfgAfter)
	}

	// 6. Verify README.md progressive-discovery contract and dynamic default MCP tool count.
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	readmeBytes, err := os.ReadFile(filepath.Join(repoRoot, "README.md"))
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}
	readme := string(readmeBytes)

	if !strings.Contains(readme, "Switch coding agents without losing your place.") {
		t.Fatalf("README.md must open with 'Switch coding agents without losing your place.'")
	}
	idxQuickstart := strings.Index(readme, "## Quickstart")
	if idxQuickstart < 0 {
		t.Fatalf("README.md missing '## Quickstart' section")
	}
	qs := readme[idxQuickstart:]
	idxSources := strings.Index(qs, "sila sources")
	idxDemo := strings.Index(qs, "sila demo")
	idxConnectDemo := strings.Index(qs, "sila connect demo")
	idxSync := strings.Index(qs, "sila sync")
	idxInventory := strings.Index(qs, "## Command groups")
	idxOptional := strings.Index(qs, "## Optional next steps")
	if idxSources < 0 || idxDemo < 0 || idxConnectDemo < 0 || idxSync < 0 || idxInventory < 0 || idxOptional < 0 {
		t.Fatalf("README.md missing required sections/commands after Quickstart: sources=%d demo=%d connectDemo=%d sync=%d inventory=%d optional=%d",
			idxSources, idxDemo, idxConnectDemo, idxSync, idxInventory, idxOptional)
	}
	if !(idxSources < idxDemo && idxDemo < idxConnectDemo && idxConnectDemo < idxSync) {
		t.Fatalf("README.md Quickstart must route new users through sila sources -> sila demo -> separate sila connect demo before optional sila sync (sources=%d demo=%d connectDemo=%d sync=%d)",
			idxSources, idxDemo, idxConnectDemo, idxSync)
	}
	if idxInventory < idxConnectDemo || idxOptional < idxConnectDemo {
		t.Fatalf("README.md must place full command inventory and optional governance below first success")
	}
	if !strings.Contains(strings.ToLower(readme), "simulated fixture") {
		t.Fatalf("README.md must clearly label sila demo example as simulated fixture output")
	}

	// Verify default MCP tool count dynamically against the candidate binary.
	liveToolCount := queryCandidateDefaultMCPToolCount(t, q)
	wantToolPhrase := fmt.Sprintf("%d-tool", liveToolCount)
	if !strings.Contains(strings.ToLower(readme), wantToolPhrase) {
		t.Fatalf("README.md does not match candidate binary default MCP tool count (%d; expected %q)", liveToolCount, wantToolPhrase)
	}

	// Record elapsed time separately from deterministic CI assertions.
	t.Logf("TestResumeQuickstart completed in %v (live default MCP tools=%d)", time.Since(start), liveToolCount)
}

func TestResumeQuickstartReject(t *testing.T) {
	// AC-002: Empty source list, missing config, or fixture-only handshake ->
	// no implied import or live connection, supported next step shown, real config untouched.
	binPath := filepath.Join(t.TempDir(), "sila-quickstart-reject")
	buildCmd := exec.Command("go", "build", "-o", binPath, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build candidate binary: %v\n%s", err, string(out))
	}

	t.Run("empty_source_list_no_implied_import", func(t *testing.T) {
		q := setupQuickstartSandbox(t, binPath)
		homeBefore := snapshotDirHashes(t, q.homeDir, "")
		cfgBefore := snapshotDirHashes(t, q.xdgCfg, "")

		out, errOut, code := q.run("sources", "--no-color")
		if code != 0 {
			t.Fatalf("sila sources exit=%d, want 0\nstdout=%s\nstderr=%s", code, out, errOut)
		}
		if !strings.Contains(out, "0 indexed by sila") {
			t.Fatalf("expected '0 indexed by sila' with no implied import, got:\n%s", out)
		}
		if !strings.Contains(out, "sila sync") {
			t.Fatalf("expected supported next step ('sila sync') in sources output, got:\n%s", out)
		}
		assertSnapshotsEqual(t, "HOME", homeBefore, snapshotDirHashes(t, q.homeDir, ""))
		assertSnapshotsEqual(t, "XDG_CONFIG_HOME", cfgBefore, snapshotDirHashes(t, q.xdgCfg, ""))
	})

	t.Run("missing_harness_config_fails_closed_without_mutating_config", func(t *testing.T) {
		q := setupQuickstartSandbox(t, binPath)
		homeBefore := snapshotDirHashes(t, q.homeDir, "")
		cfgBefore := snapshotDirHashes(t, q.xdgCfg, "")

		listOut, listErr, listCode := q.run("connect", "list", "--no-color")
		if listCode != 0 {
			t.Fatalf("sila connect list exit=%d, want 0\nstdout=%s\nstderr=%s", listCode, listOut, listErr)
		}
		if !strings.Contains(listOut, "unavailable") || !strings.Contains(listOut, "sila connect add codex") {
			t.Fatalf("expected unavailable status and supported next step in connect list:\n%s", listOut)
		}

		verOut, verErr, verCode := q.run("connect", "verify", "codex", "--no-color")
		if verCode == 0 {
			t.Fatalf("sila connect verify codex must fail when config is missing, got exit 0:\n%s", verOut)
		}
		combined := verOut + "\n" + verErr
		if !strings.Contains(combined, "sila connect add codex") {
			t.Fatalf("expected supported next step 'sila connect add codex' on missing config, got:\n%s", combined)
		}
		assertSnapshotsEqual(t, "HOME", homeBefore, snapshotDirHashes(t, q.homeDir, ""))
		assertSnapshotsEqual(t, "XDG_CONFIG_HOME", cfgBefore, snapshotDirHashes(t, q.xdgCfg, ""))
	})

	t.Run("fixture_only_demo_does_not_fake_live_connection", func(t *testing.T) {
		q := setupQuickstartSandbox(t, binPath)
		homeBefore := snapshotDirHashes(t, q.homeDir, "")
		cfgBefore := snapshotDirHashes(t, q.xdgCfg, "")

		// Running sila demo must NEVER populate the user's real store or satisfy sila connect demo.
		_, demoErr, demoCode := q.run("demo", "--no-color")
		if demoCode != 0 {
			t.Fatalf("sila demo exit=%d, want 0: %s", demoCode, demoErr)
		}
		connOut, connErr, connCode := q.run("connect", "demo")
		if connCode != 3 {
			t.Fatalf("sila connect demo after fixture-only sila demo exit=%d, want 3\nstdout=%s\nstderr=%s", connCode, connOut, connErr)
		}
		if !strings.Contains(connErr, "no handoff yet") || !strings.Contains(connErr, "sila handoff") {
			t.Fatalf("expected explicit next step ('sila handoff') on stderr, got: %q", connErr)
		}
		assertSnapshotsEqual(t, "HOME", homeBefore, snapshotDirHashes(t, q.homeDir, ""))
		assertSnapshotsEqual(t, "XDG_CONFIG_HOME", cfgBefore, snapshotDirHashes(t, q.xdgCfg, ""))
	})
}
