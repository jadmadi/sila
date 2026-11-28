package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/jadmadi/sila/internal/store"
)

func TestProfileAwareToolReferences(t *testing.T) {
	text := "Use (MCP `claim_goal`) then (MCP `save_handoff`)."
	if got := FilterProfileToolReferences(text, ProfileContinuity); strings.Contains(got, "claim_goal") || !strings.Contains(got, "save_handoff") {
		t.Fatalf("continuity filter = %q", got)
	}
	if got := FilterProfileToolReferences(text, ProfileGraph); strings.Contains(got, "claim_goal") {
		t.Fatalf("graph filter = %q", got)
	}
	if got := FilterProfileToolReferences(text, ProfileFull); got != text {
		t.Fatalf("full profile changed text: %q", got)
	}
	if got := FilterProfileToolReferences(text, ""); got != text {
		t.Fatalf("empty profile changed text: %q", got)
	}
}

func TestProfileAwareRecallCitation(t *testing.T) {
	if got := RecallFeedbackCitation(ProfileContinuity); strings.Contains(got, "memory_feedback") {
		t.Fatalf("continuity citation = %q", got)
	}
	if got := RecallFeedbackCitation(ProfileGraph); strings.Contains(got, "memory_feedback") {
		t.Fatalf("graph citation = %q", got)
	}
	if got := RecallFeedbackCitation(ProfileFull); !strings.Contains(got, "memory_feedback") {
		t.Fatalf("full citation = %q", got)
	}
	if got := RecallFeedbackCitation(""); !strings.Contains(got, "memory_feedback") {
		t.Fatalf("empty citation = %q", got)
	}
	t.Setenv("SILA_MCP_EXTRA_TOOLS", "memory_feedback")
	if got := RecallFeedbackCitation(ProfileContinuity); !strings.Contains(got, "memory_feedback") {
		t.Fatalf("extra-tools citation = %q", got)
	}
}

func TestProfileAwarePrimeContext(t *testing.T) {
	refRE := regexp.MustCompile("MCP `([a-z_]+)`")
	for _, profile := range []string{ProfileContinuity, ProfileGraph} {
		st, err := store.Open(t.TempDir() + "/prime.db")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		srv := NewServer(st, strings.NewReader(strings.Join([]string{
			`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
			`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"prime_context","arguments":{}}}`,
		}, "\n")+"\n"), &out)
		srv.SetProfile(profile)
		if err := srv.Run(); err != nil {
			st.Close()
			t.Fatal(err)
		}
		st.Close()
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		var resp JSONRPCResponse
		if err := json.Unmarshal([]byte(lines[len(lines)-1]), &resp); err != nil {
			t.Fatalf("decode: %v", err)
		}
		result, _ := resp.Result.(map[string]any)
		content, _ := result["content"].([]any)
		if len(content) == 0 {
			t.Fatalf("empty prime content")
		}
		text := content[0].(map[string]any)["text"].(string)
		for _, match := range refRE.FindAllStringSubmatch(text, -1) {
			if !ProfileExposesTool(profile, match[1]) {
				t.Fatalf("%s prime mentions unexposed MCP tool %q", profile, match[1])
			}
		}
	}
}

func TestProfileAwarePrimeContextFullKeepsCitation(t *testing.T) {
	if got := RecallFeedbackCitation(ProfileFull); !strings.Contains(got, fmt.Sprintf("%s", "memory_feedback")) {
		t.Fatalf("full citation = %q", got)
	}
}
