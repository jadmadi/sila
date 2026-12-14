package ingest

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/loaders"
	"github.com/jadmadi/sila/internal/store"
)

// staticLoader returns a fixed set of messages so the test proves the ingest
// dedup contract without depending on a real harness store.
type staticLoader struct {
	name string
	msgs []loaders.Message
}

func (s staticLoader) Name() string { return s.name }
func (s staticLoader) Load(string, *string) ([]loaders.Message, string, error) {
	return s.msgs, "", nil
}
func (s staticLoader) Count(*string) (int64, error) { return int64(len(s.msgs)), nil }

// TestT3AndHarnessExactTextMergeProvenance pins the duplication answer: when
// T3 and a harness project the same role and text, Sila keeps one message row
// and appends both tools to source_tools instead of inserting a duplicate.
func TestT3AndHarnessExactTextMergeProvenance(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "k.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	repo := filepath.Join(dir, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	ts := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	base := loaders.Message{
		SessionID:      "thread-1",
		ProjectDir:     repo,
		TS:             ts,
		Role:           "user",
		Content:        "same text from both sources",
		SourceLocation: "fixture",
	}
	withTool := func(tool string) loaders.Message {
		m := base
		m.Tool = tool
		return m
	}
	sources := map[string]*loaders.Source{
		"t3": {
			Name: "t3", DBPath: dir,
			New: func(string) loaders.Loader {
				return staticLoader{name: "t3", msgs: []loaders.Message{withTool("t3")}}
			},
		},
		"opencode": {
			Name: "opencode", DBPath: dir,
			New: func(string) loaders.Loader {
				return staticLoader{name: "opencode", msgs: []loaders.Message{withTool("opencode")}}
			},
		},
	}
	results, err := runWithSources(st, sources, Options{
		Tools: []string{"t3", "opencode"},
		Out:   io.Discard,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("results = %+v", results)
	}
	if results[0].NewRecords != 1 || results[0].Merged != 0 {
		t.Fatalf("first source = %+v, want one new record", results[0])
	}
	if results[1].NewRecords != 0 || results[1].Merged != 1 {
		t.Fatalf("second source = %+v, want one merged record", results[1])
	}

	var count int
	if err := st.DB.QueryRow(`SELECT COUNT(*) FROM messages`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("messages = %d, want 1 merged row", count)
	}
	var tools string
	if err := st.DB.QueryRow(`SELECT source_tools FROM messages LIMIT 1`).Scan(&tools); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tools, "t3") || !strings.Contains(tools, "opencode") {
		t.Fatalf("source_tools = %s, want both t3 and opencode", tools)
	}
}

func TestT3ProviderProvenancePreservesUmbrellaTotalAndFilters(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "k.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	repo := filepath.Join(dir, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	ts := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	t3Msgs := []loaders.Message{
		{
			Tool:           "t3/opencode",
			SessionID:      "thread-oc",
			ProjectDir:     repo,
			TS:             ts,
			Role:           "user",
			Content:        "unique opencode architectural question",
			SourceLocation: "statev2.sqlite",
			SourceOrder:    1,
		},
		{
			Tool:           "t3/opencode",
			SessionID:      "thread-oc",
			ProjectDir:     repo,
			TS:             ts.Add(time.Second),
			Role:           "assistant",
			Content:        "unique opencode architectural answer",
			SourceLocation: "statev2.sqlite",
			SourceOrder:    2,
		},
		{
			Tool:           "t3/codex",
			SessionID:      "thread-cx",
			ProjectDir:     repo,
			TS:             ts.Add(2 * time.Second),
			Role:           "user",
			Content:        "unique codex migration check",
			SourceLocation: "statev2.sqlite",
			SourceOrder:    3,
		},
	}

	sources := map[string]*loaders.Source{
		"t3": {
			Name:   "t3",
			DBPath: dir,
			New: func(string) loaders.Loader {
				return staticLoader{name: "t3", msgs: t3Msgs}
			},
		},
	}
	results, err := runWithSources(st, sources, Options{
		Tools: []string{"t3"},
		Out:   io.Discard,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].NewRecords != 3 || results[0].Merged != 0 {
		t.Fatalf("unexpected ingest results: %+v", results)
	}

	counts, err := st.ToolMessageCounts()
	if err != nil {
		t.Fatal(err)
	}
	if counts["t3"] != 3 {
		t.Fatalf("umbrella t3 total changed: got %d, want 3 (counts=%v)", counts["t3"], counts)
	}
	if counts["t3/opencode"] != 2 || counts["t3/codex"] != 1 {
		t.Fatalf("provider grouping counts wrong: got %v, want t3/opencode=2 t3/codex=1", counts)
	}

	// Verify existing --tool=t3 filter and specific --tool=t3/opencode filter both work.
	allT3Hits, err := st.SearchMessagesFTS("unique", store.SearchMessagesOptions{Tool: "t3", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(allT3Hits) != 3 {
		t.Fatalf("search --tool=t3 returned %d hits, want 3", len(allT3Hits))
	}

	ocHits, err := st.SearchMessagesFTS("unique", store.SearchMessagesOptions{Tool: "t3/opencode", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(ocHits) != 2 {
		t.Fatalf("search --tool=t3/opencode returned %d hits, want 2", len(ocHits))
	}

	proj, ok, err := st.ProjectForDir(repo)
	if err != nil || !ok {
		t.Fatalf("ProjectForDir(%q) = (%+v, %v, %v)", repo, proj, ok, err)
	}
	actAll, err := st.RecentActivity(store.ActivityQueryOpts{
		ProjectID: proj.ID,
		Tool:      "t3",
		SinceTime: ts.Add(-time.Hour),
		Top:       10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(actAll.Sessions) != 2 {
		t.Fatalf("activity --tool=t3 returned %d sessions, want 2", len(actAll.Sessions))
	}
}

func TestT3ReplayUpgradesLegacyOccurrenceWithoutDuplicates(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "k.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	repo := filepath.Join(dir, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	ts := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	legacyMsg := loaders.Message{
		Tool:           "t3",
		SessionID:      "thread-replay",
		ProjectDir:     repo,
		TS:             ts,
		Role:           "user",
		Content:        "boundary watermark replay message",
		SourceLocation: "statev2.sqlite",
		SourceOrder:    7,
	}
	upgradedMsg := legacyMsg
	upgradedMsg.Tool = "t3/codex"

	// 1. Initial pre-upgrade ingest wrote bare "t3" occurrence.
	if _, err := runWithSources(st, map[string]*loaders.Source{
		"t3": {Name: "t3", DBPath: dir, New: func(string) loaders.Loader { return staticLoader{name: "t3", msgs: []loaders.Message{legacyMsg}} }},
	}, Options{Tools: []string{"t3"}, Out: io.Discard}); err != nil {
		t.Fatal(err)
	}

	// 2. Watermark boundary replay or --full re-ingests with "t3/codex".
	res, err := runWithSources(st, map[string]*loaders.Source{
		"t3": {Name: "t3", DBPath: dir, New: func(string) loaders.Loader { return staticLoader{name: "t3", msgs: []loaders.Message{upgradedMsg}} }},
	}, Options{Tools: []string{"t3"}, Full: true, Out: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || res[0].NewRecords != 0 || res[0].Merged != 0 {
		t.Fatalf("expected in-place provider enrichment without new/merged bump, got %+v", res)
	}

	var occCount int
	var occTool string
	if err := st.DB.QueryRow(`SELECT COUNT(*), MIN(tool) FROM source_occurrences`).Scan(&occCount, &occTool); err != nil {
		t.Fatal(err)
	}
	if occCount != 1 || occTool != "t3/codex" {
		t.Fatalf("source_occurrences = (%d, %q), want (1, \"t3/codex\")", occCount, occTool)
	}
}
