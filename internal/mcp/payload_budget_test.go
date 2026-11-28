package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jadmadi/sila/internal/store"
)

func TestPayloadBudgetClamp(t *testing.T) {
	cases := map[int]int{-5: 4096, 0: 4096, 100: 100, 4096: 4096, 65536: 65536, 70000: 65536}
	for input, want := range cases {
		if got := clampOmniMaxBytes(input); got != want {
			t.Errorf("clampOmniMaxBytes(%d) = %d, want %d", input, got, want)
		}
	}
}

func TestTruncateCommitFileList(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("Git Commit abc123:\nsubject\n\nModified Files:\n")
	for i := 0; i < 12; i++ {
		sb.WriteString(fmt.Sprintf("- internal/file%d.go\n", i))
	}
	sb.WriteString("\ntrailing text\n")
	out := truncateCommitFileList(sb.String())
	if !strings.Contains(out, "- internal/file7.go") {
		t.Fatalf("kept files missing:\n%s", out)
	}
	if strings.Contains(out, "- internal/file8.go") {
		t.Fatalf("ninth file leaked:\n%s", out)
	}
	if !strings.Contains(out, "- ... (+4 more files)") {
		t.Fatalf("missing truncation summary:\n%s", out)
	}
	if !strings.Contains(out, "trailing text") {
		t.Fatalf("following content dropped:\n%s", out)
	}
	short := "Modified Files:\n- a\n- b\n"
	if got := truncateCommitFileList(short); got != short {
		t.Fatalf("short list changed: %q", got)
	}
}

func TestBoundTextBytesUTF8Safe(t *testing.T) {
	text := strings.Repeat("صلة ", 100)
	for _, max := range []int{1, 16, 64, 256, 1024} {
		out := boundTextBytes(text, max)
		if len(out) > max {
			t.Fatalf("max %d: output %d bytes", max, len(out))
		}
		for _, r := range out {
			if r == '\uFFFD' {
				t.Fatalf("max %d: invalid rune in output", max)
			}
		}
	}
	if got := boundTextBytes("short", 4096); got != "short" {
		t.Fatalf("short text changed: %q", got)
	}
	long := strings.Repeat("a", 100)
	out := boundTextBytes(long, 80)
	if len(out) > 80 || !strings.Contains(out, "truncated to 80 bytes") {
		t.Fatalf("bounded output = %q (%d bytes)", out, len(out))
	}
}

func TestPayloadBudgetOmniSearchDefault(t *testing.T) {
	t.Setenv("SILA_OOD_GUARD", "0")
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "budget.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	proj, err := st.EnsureProject(tmp)
	if err != nil {
		t.Fatal(err)
	}
	var content strings.Builder
	content.WriteString("Git Commit deadbeef: budgetfixture commit\n\nModified Files:\n")
	for i := 0; i < 40; i++ {
		content.WriteString(fmt.Sprintf("- internal/very/long/path/file%d.go\n", i))
	}
	if _, err := st.DB.Exec(`INSERT INTO messages (project_id, content_hash, ts, role, content, source_tools, first_seen)
		VALUES (?, ?, '2026-11-27T00:00:00Z', 'commit', ?, '["git"]', '2026-11-27T00:00:00Z')`,
		proj.ID, "hash-budget-fixture", content.String()); err != nil {
		t.Fatal(err)
	}

	call := func(args string) string {
		t.Helper()
		var out bytes.Buffer
		req := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"omni_search","arguments":%s}}`, args)
		if err := NewServer(st, strings.NewReader(req+"\n"), &out).Run(); err != nil {
			t.Fatal(err)
		}
		var resp JSONRPCResponse
		if err := json.Unmarshal([]byte(strings.TrimSpace(out.String())), &resp); err != nil {
			t.Fatal(err)
		}
		result, _ := resp.Result.(map[string]any)
		items, _ := result["content"].([]any)
		if len(items) == 0 {
			t.Fatalf("empty response: %+v", resp)
		}
		return items[0].(map[string]any)["text"].(string)
	}

	text := call(fmt.Sprintf(`{"query":"budgetfixture","project":%q}`, proj.ID))
	if len(text) > 4096 {
		t.Fatalf("default omni_search text = %d bytes, want <= 4096", len(text))
	}
	if !strings.Contains(text, "(+32 more files)") {
		t.Fatalf("expected commit file truncation:\n%s", text)
	}
	small := call(fmt.Sprintf(`{"query":"budgetfixture","project":%q,"max_bytes":512}`, proj.ID))
	if len(small) > 512 {
		t.Fatalf("max_bytes 512 produced %d bytes", len(small))
	}
}

func TestPayloadBudgetPrimeHeader(t *testing.T) {
	for _, profile := range []string{ProfileContinuity, ProfileGraph} {
		header := formatProfileScopedPrimeContract(profile, "demo")
		if len(header) >= 600 {
			t.Fatalf("%s header = %d bytes, want < 600", profile, len(header))
		}
		if !strings.Contains(header, "Working Contract (9-Verb Memory Loop)") {
			t.Fatalf("%s header missing contract marker: %s", profile, header)
		}
	}
	if got := formatProfileScopedPrimeContract(ProfileFull, "demo"); got != "" {
		t.Fatalf("full profile must keep the long contract: %q", got)
	}
	if got := formatProfileScopedPrimeContract("", "demo"); got != "" {
		t.Fatalf("empty profile must keep the long contract: %q", got)
	}

	full := "### 🧠 Project Memory (sila · project: demo)\n\n**Working Contract (9-Verb Memory Loop)**:\n1. long\n_Note: If `sila` CLI is not in `$PATH` (subshell exit 127), invoke via `~/.local/bin/sila` or call Sila MCP tools directly._\n\ntail\n"
	got := applyProfileScopedPrimeContract(full, ProfileContinuity, "demo")
	if strings.Contains(got, "1. long") {
		t.Fatalf("long contract not replaced:\n%s", got)
	}
	if !strings.Contains(got, "tail") {
		t.Fatalf("tail dropped:\n%s", got)
	}
}
