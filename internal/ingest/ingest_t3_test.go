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
