package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	codeparseBuggySource = `package codeparse

import (
	"strconv"
	"strings"
)

// ParseCode normalizes an item code. Bug: strconv.Atoi strips leading zeros.
func ParseCode(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	n, err := strconv.Atoi(s)
	if err != nil {
		return "", err
	}
	return strconv.Itoa(n), nil
}
`
	codeparseFixedSource = `package codeparse

import (
	"fmt"
	"strings"
)

// ParseCode normalizes an item code while preserving leading zeros.
func ParseCode(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", fmt.Errorf("empty code")
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return "", fmt.Errorf("invalid digit %q", r)
		}
	}
	return s, nil
}
`
	codeparseTestSource = `package codeparse

import "testing"

func TestCode(t *testing.T) {
	got, err := ParseCode("0042")
	if err != nil {
		t.Fatalf("ParseCode(\"0042\"): %v", err)
	}
	if got != "0042" {
		t.Fatalf("ParseCode(\"0042\") = %q, want \"0042\" (leading zeros preserved)", got)
	}
}

func TestTrim(t *testing.T) {
	got, err := ParseCode(" 7 ")
	if err != nil {
		t.Fatalf("ParseCode(\" 7 \"): %v", err)
	}
	if got != "7" {
		t.Fatalf("ParseCode(\" 7 \") = %q, want \"7\"", got)
	}
}
`
)

type isolatedAgentProfile struct {
	name           string
	sessionID      string
	homeDir        string
	xdgConfig      string
	xdgData        string
	transcriptPath string
	transcriptHash string
}

type resumeSwitchHarness struct {
	t        *testing.T
	bin      string
	repoDir  string
	dbPath   string
	notesRel string
	notesVal string
	agents   map[string]*isolatedAgentProfile
}

func newResumeSwitchHarness(t *testing.T) *resumeSwitchHarness {
	t.Helper()
	bin := buildResumeSwitchCandidate(t)
	repoDir := initCodeparseRepo(t, "feat/preserve-leading-zeros")
	dbPath := filepath.Join(t.TempDir(), "sila.db")

	const notesRel = "notes.txt"
	const notesVal = "deliberate uncommitted scratch note\n"
	if err := os.WriteFile(filepath.Join(repoDir, notesRel), []byte(notesVal), 0o644); err != nil {
		t.Fatal(err)
	}

	h := &resumeSwitchHarness{
		t:        t,
		bin:      bin,
		repoDir:  repoDir,
		dbPath:   dbPath,
		notesRel: notesRel,
		notesVal: notesVal,
		agents:   make(map[string]*isolatedAgentProfile),
	}
	for _, spec := range []struct {
		name      string
		sessionID string
	}{
		{"claude-code", "sess-claude-1"},
		{"codex", "sess-codex-2"},
		{"opencode", "sess-opencode-3"},
	} {
		home := t.TempDir()
		cfg := filepath.Join(home, "xdg-config")
		data := filepath.Join(home, "xdg-data")
		if err := os.MkdirAll(cfg, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(data, 0o755); err != nil {
			t.Fatal(err)
		}
		transcript := filepath.Join(home, spec.name+"-transcript.jsonl")
		body := fmt.Sprintf("{\"agent\":%q,\"session\":%q,\"note\":\"read-only local log\"}\n", spec.name, spec.sessionID)
		if err := os.WriteFile(transcript, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		h.agents[spec.name] = &isolatedAgentProfile{
			name:           spec.name,
			sessionID:      spec.sessionID,
			homeDir:        home,
			xdgConfig:      cfg,
			xdgData:        data,
			transcriptPath: transcript,
			transcriptHash: sha256FileHex(t, transcript),
		}
	}
	return h
}

func buildResumeSwitchCandidate(t *testing.T) string {
	t.Helper()
	binPath := filepath.Join(t.TempDir(), "sila")
	cmd := exec.Command("go", "build", "-o", binPath, ".")
	cmd.Env = hostGoBuildEnv()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build candidate sila binary: %v\n%s", err, string(out))
	}
	return binPath
}

func hostGoBuildEnv() []string {
	env := os.Environ()
	if hostCache := strings.TrimSpace(os.Getenv("SILA_TEST_HOST_GOCACHE")); hostCache != "" {
		env = append(env, "GOCACHE="+hostCache)
	}
	return env
}

func initCodeparseRepo(t *testing.T, branch string) string {
	t.Helper()
	dir := t.TempDir()
	runRepoGit(t, dir, "init", "-b", branch)
	runRepoGit(t, dir, "config", "user.name", "Test")
	runRepoGit(t, dir, "config", "user.email", "test@example.com")
	runRepoGit(t, dir, "config", "commit.gpgsign", "false")

	files := map[string]string{
		"go.mod":         "module example.com/codeparse\n\ngo 1.22\n",
		"parser.go":      codeparseBuggySource,
		"parser_test.go": codeparseTestSource,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runRepoGit(t, dir, "add", "go.mod", "parser.go", "parser_test.go")
	runRepoGit(t, dir, "commit", "-m", "chore: seed codeparse parser fixture")
	return dir
}

func runRepoGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, string(out))
	}
	return string(out)
}

func (h *resumeSwitchHarness) envFor(agentName string) []string {
	prof, ok := h.agents[agentName]
	if !ok {
		h.t.Fatalf("unknown isolated agent profile %q", agentName)
	}
	base := filteredBaseEnv("HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "SILA_DB", "SILA_SESSION_ID", "SILA_ACTIVE_GOAL", "SILA_CHARTER")
	env := append(base,
		"HOME="+prof.homeDir,
		"XDG_CONFIG_HOME="+prof.xdgConfig,
		"XDG_DATA_HOME="+prof.xdgData,
		"SILA_DB="+h.dbPath,
		"SILA_SESSION_ID="+prof.sessionID,
		"NO_COLOR=1",
	)
	if hostCache := strings.TrimSpace(os.Getenv("SILA_TEST_HOST_GOCACHE")); hostCache != "" {
		env = append(env, "GOCACHE="+hostCache)
	}
	return env
}

func filteredBaseEnv(dropKeys ...string) []string {
	drop := make(map[string]bool, len(dropKeys))
	for _, k := range dropKeys {
		drop[k] = true
	}
	var out []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if !drop[k] {
			out = append(out, kv)
		}
	}
	return out
}

func (h *resumeSwitchHarness) runCLI(agentName string, dir string, args ...string) (string, string, int) {
	h.t.Helper()
	if dir == "" {
		dir = h.repoDir
	}
	cmd := exec.Command(h.bin, args...)
	cmd.Dir = dir
	cmd.Env = h.envFor(agentName)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			code = exitErr.ExitCode()
		} else {
			h.t.Fatalf("run %v: %v", args, err)
		}
	}
	return stdout.String(), stderr.String(), code
}

func (h *resumeSwitchHarness) mustCLI(agentName string, dir string, args ...string) string {
	h.t.Helper()
	stdout, stderr, code := h.runCLI(agentName, dir, args...)
	if code != 0 {
		h.t.Fatalf("sila %v exited %d\nstdout:\n%s\nstderr:\n%s", args, code, stdout, stderr)
	}
	return stdout
}

type mcpCallEnvelope struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Result  struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	} `json:"result"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (h *resumeSwitchHarness) callMCP(agentName, dir, toolName string, arguments map[string]any) string {
	h.t.Helper()
	if dir == "" {
		dir = h.repoDir
	}
	initReq := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"resume-switch-test","version":"1.0"}}}`
	callPayload, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      toolName,
			"arguments": arguments,
		},
	})
	if err != nil {
		h.t.Fatal(err)
	}
	stdin := initReq + "\n" + string(callPayload) + "\n"

	cmd := exec.Command(h.bin, "mcp", "--no-upstreams", "--db="+h.dbPath)
	cmd.Dir = dir
	cmd.Env = h.envFor(agentName)
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		h.t.Fatalf("sila mcp (%s) failed: %v\nstdout:\n%s\nstderr:\n%s", toolName, err, stdout.String(), stderr.String())
	}

	var resp mcpCallEnvelope
	found := false
	for _, line := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var env mcpCallEnvelope
		if json.Unmarshal([]byte(line), &env) == nil && env.ID == 2 {
			resp = env
			found = true
			break
		}
	}
	if !found {
		h.t.Fatalf("missing MCP tools/call response for %s\nstdout:\n%s\nstderr:\n%s", toolName, stdout.String(), stderr.String())
	}
	if resp.Error != nil {
		h.t.Fatalf("MCP %s error %d: %s", toolName, resp.Error.Code, resp.Error.Message)
	}
	if resp.Result.IsError {
		h.t.Fatalf("MCP %s returned tool error: %+v", toolName, resp.Result.Content)
	}
	var out strings.Builder
	for _, c := range resp.Result.Content {
		out.WriteString(c.Text)
	}
	return out.String()
}

func (h *resumeSwitchHarness) assertTranscriptsUnchanged() {
	h.t.Helper()
	for name, prof := range h.agents {
		got := sha256FileHex(h.t, prof.transcriptPath)
		if got != prof.transcriptHash {
			h.t.Fatalf("agent %s transcript mutated: before=%s after=%s", name, prof.transcriptHash, got)
		}
	}
}

func (h *resumeSwitchHarness) assertNotesPreserved() {
	h.t.Helper()
	data, err := os.ReadFile(filepath.Join(h.repoDir, h.notesRel))
	if err != nil {
		h.t.Fatalf("uncommitted %s missing: %v", h.notesRel, err)
	}
	if string(data) != h.notesVal {
		h.t.Fatalf("uncommitted %s altered: got %q want %q", h.notesRel, string(data), h.notesVal)
	}
}

func (h *resumeSwitchHarness) runGoTest(args ...string) (string, int) {
	h.t.Helper()
	cmd := exec.Command("go", append([]string{"test"}, args...)...)
	cmd.Dir = h.repoDir
	cmd.Env = hostGoBuildEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return string(out), exitErr.ExitCode()
		}
		h.t.Fatalf("go test %v: %v\n%s", args, err, string(out))
	}
	return string(out), 0
}

func sha256FileHex(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
