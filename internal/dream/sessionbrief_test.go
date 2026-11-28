package dream

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/hookconfig"
	"github.com/jadmadi/sila/internal/store"
)

func TestBuildSessionStartBriefBudgetAndContract(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	st, err := store.Open(filepath.Join(tmp, "brief.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p, err := st.EnsureProject(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.InsertHandoff(store.Handoff{
		ProjectID: p.ID,
		Agent:     "test",
		Summary:   "Implemented the previous slice",
		OpenItems: []string{"write the follow-up test", "- [x] already done"},
	}); err != nil {
		t.Fatal(err)
	}

	brief, err := BuildSessionStartBrief(st, p.ID, tmp, "sess-1", 1024)
	if err != nil {
		t.Fatal(err)
	}
	if brief.Schema != MemoryContractVersion || brief.MemoryContractVersion != MemoryContractVersion {
		t.Fatalf("wrong contract: %+v", brief)
	}
	if brief.Bytes > 1024 || len(brief.Markdown) > 1024 {
		t.Fatalf("brief exceeded budget: %d bytes\n%s", brief.Bytes, brief.Markdown)
	}
	capped, err := BuildSessionStartBrief(st, p.ID, tmp, "sess-1", 512)
	if err != nil {
		t.Fatal(err)
	}
	if capped.Bytes > 512 {
		t.Fatalf("512-byte cap exceeded: %d", capped.Bytes)
	}
	for _, want := range []string{"Memory required", "sila recall", "sila memo", "sila handoff", "sila/memory-contract/v1"} {
		if !strings.Contains(brief.Markdown, want) {
			t.Fatalf("brief missing %q:\n%s", want, brief.Markdown)
		}
	}
	if !strings.Contains(brief.Markdown, "Implemented the previous slice") {
		t.Fatalf("handoff summary missing:\n%s", brief.Markdown)
	}

	// A larger budget may include the optional next/open items.
	large, err := BuildSessionStartBrief(st, p.ID, tmp, "sess-1", 8192)
	if err != nil {
		t.Fatal(err)
	}
	if large.Bytes < brief.Bytes {
		t.Fatalf("larger budget produced a smaller brief: %d < %d", large.Bytes, brief.Bytes)
	}
	if !strings.Contains(large.Markdown, "Open items:") {
		t.Fatalf("large brief missing open items:\n%s", large.Markdown)
	}

	// Minimum clamp.
	small, err := BuildSessionStartBrief(st, p.ID, tmp, "sess-1", 1)
	if err != nil {
		t.Fatal(err)
	}
	if small.Bytes > MinSessionBriefBudget {
		t.Fatalf("minimum budget not clamped: %d", small.Bytes)
	}

	// JSON contract.
	data, err := json.Marshal(brief)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"memory_contract_version":"`+MemoryContractVersion+`"`) {
		t.Fatalf("JSON contract missing: %s", data)
	}
}

func TestBuildSessionStartBriefBadgesStaleHandoff(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "brief-stale.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p, err := st.EnsureProject(tmp)
	if err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().UTC().Add(-48 * time.Hour).Format(time.RFC3339)
	if err := st.InsertHandoff(store.Handoff{
		ProjectID: p.ID,
		Agent:     "test",
		Summary:   "No observability changes made",
		CreatedAt: oldTime,
	}); err != nil {
		t.Fatal(err)
	}
	brief, err := BuildSessionStartBrief(st, p.ID, tmp, "sess-stale", 4096)
	if err != nil {
		t.Fatal(err)
	}
	if !brief.HandoffStale || !strings.Contains(brief.HandoffStaleReason, "expired") {
		t.Fatalf("expected stale handoff in brief, got stale=%v reason=%q", brief.HandoffStale, brief.HandoffStaleReason)
	}
	if !strings.Contains(brief.Markdown, "[STALE:") {
		t.Fatalf("expected [STALE: badge in Markdown:\n%s", brief.Markdown)
	}
}

func TestBuildSessionStartBriefDegradesWithoutStore(t *testing.T) {
	tmp := t.TempDir()
	brief, err := BuildSessionStartBrief(nil, "", tmp, "", 512)
	if err != nil {
		t.Fatal(err)
	}
	if !brief.MemoryUnavailable {
		t.Fatal("expected memory_unavailable without a store")
	}
	if brief.Project == "" || brief.Markdown == "" {
		t.Fatalf("expected static brief: %+v", brief)
	}
}

func TestSessionStartBriefPrefersStoredContext(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "brief-context.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p, err := st.EnsureProject(tmp)
	if err != nil {
		t.Fatal(err)
	}
	head := strings.Repeat("a", 40)
	if err := st.UpsertAgentSession(store.AgentSession{
		SessionID: "sess-ctx", ProjectID: p.ID, Harness: "codex", Agent: "codex",
		Source: "flag", Branch: "main", Head: head,
	}); err != nil {
		t.Fatal(err)
	}
	brief, err := BuildSessionStartBrief(st, p.ID, tmp, "sess-ctx", 2048)
	if err != nil {
		t.Fatal(err)
	}
	if brief.Branch != "main" || brief.Head != head || brief.ContextSource != "session" {
		t.Fatalf("stored context not preferred: %+v", brief)
	}

	if err := st.UpsertAgentSession(store.AgentSession{
		SessionID: "sess-legacy", ProjectID: p.ID, Harness: "codex", Agent: "codex", Source: "flag",
	}); err != nil {
		t.Fatal(err)
	}
	legacy, err := BuildSessionStartBrief(st, p.ID, tmp, "sess-legacy", 2048)
	if err != nil {
		t.Fatal(err)
	}
	if legacy.ContextSource != "unknown" {
		t.Fatalf("legacy session should be marked unknown: %+v", legacy)
	}
}

func TestBuildSessionStartBriefConciseWhenHooksManaged(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	if _, err := hookconfig.Install("claude", tmp, false, false); err != nil {
		t.Fatalf("install claude hook fixture: %v", err)
	}
	st, err := store.Open(filepath.Join(tmp, "brief-hooks.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p, err := st.EnsureProject(tmp)
	if err != nil {
		t.Fatal(err)
	}

	brief, err := BuildSessionStartBrief(st, p.ID, tmp, "sess-hooks", 2048)
	if err != nil {
		t.Fatal(err)
	}
	if !brief.HooksManaged {
		t.Fatalf("expected HooksManaged=true when claude hooks are installed")
	}
	if len(brief.Memory) != 3 {
		t.Fatalf("expected concise 3-line memory contract, got %d: %v", len(brief.Memory), brief.Memory)
	}
	if strings.Contains(brief.Markdown, "1. Prime:") || strings.Contains(brief.Markdown, "6. Session end:") {
		t.Fatalf("expected manual 6-verb checklist to be condensed when hooks are managed:\n%s", brief.Markdown)
	}
	for _, want := range []string{"Hooks manage", "sila recall", "sila memo", "sila check", "sila/memory-contract/v1"} {
		if !strings.Contains(brief.Markdown, want) {
			t.Fatalf("hook-managed brief missing %q:\n%s", want, brief.Markdown)
		}
	}
}

func TestBuildSessionStartBriefUnregisteredWorkspaceKeepsMemoryAvailable(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	st, err := store.Open(filepath.Join(tmp, "brief-unregistered.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	workspace := t.TempDir()
	brief, err := BuildSessionStartBrief(st, "", workspace, "", 2048)
	if err != nil {
		t.Fatal(err)
	}
	if brief.MemoryUnavailable {
		t.Fatal("a healthy store must not report memory unavailable for an unregistered workspace")
	}
	if !brief.ProjectUnregistered {
		t.Fatal("expected project_unregistered for an unregistered workspace")
	}
	if strings.Contains(brief.Markdown, "memory: unavailable") {
		t.Fatalf("false memory warning:\n%s", brief.Markdown)
	}
	if !strings.Contains(brief.Markdown, "workspace: unregistered") {
		t.Fatalf("missing unregistered workspace note:\n%s", brief.Markdown)
	}
}

func TestBuildSessionStartBriefRegisteredWorkspaceHasNoWarnings(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	st, err := store.Open(filepath.Join(tmp, "brief-registered.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	workspace := filepath.Join(tmp, "repo")
	if _, err := st.EnsureProject(workspace); err != nil {
		t.Fatal(err)
	}
	brief, err := BuildSessionStartBrief(st, "", workspace, "", 2048)
	if err != nil {
		t.Fatal(err)
	}
	if brief.MemoryUnavailable || brief.ProjectUnregistered {
		t.Fatalf("registered workspace has warnings: %+v", brief)
	}
	if strings.Contains(brief.Markdown, "memory: unavailable") || strings.Contains(brief.Markdown, "workspace: unregistered") {
		t.Fatalf("registered warning leaked:\n%s", brief.Markdown)
	}
}
