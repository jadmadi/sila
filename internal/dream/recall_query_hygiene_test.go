package dream

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/jadmadi/sila/internal/store"
)

func TestTokenizeQueryTerms(t *testing.T) {
	got := TokenizeQueryTerms(`"zoho mcp OR antigravity mcp_config,"`)
	want := []string{"zoho", "mcp", "antigravity", "mcp_config"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("TokenizeQueryTerms = %v, want %v", got, want)
	}

	if got := TokenizeQueryTerms("OR AND NOT"); len(got) != 0 {
		t.Fatalf("operator-only query = %v, want empty", got)
	}
	if got := TokenizeQueryTerms("or"); len(got) != 0 {
		t.Fatalf("standalone 'or' = %v, want empty", got)
	}
	if got := TokenizeQueryTerms("sqlite and sqlite;"); !reflect.DeepEqual(got, []string{"sqlite"}) {
		t.Fatalf("dedup/operator strip = %v, want [sqlite]", got)
	}
}

func TestMatchScoreWordBoundary(t *testing.T) {
	factA := store.Fact{Claim: "Four workers for portal store error handling"}
	factB := store.Fact{Claim: "Configure MCP server in antigravity mcp_config"}
	if got := MatchScore(factA, []string{"mcp", "or"}); got != 0 {
		t.Fatalf("factA MatchScore = %d, want 0", got)
	}
	if got := MatchScore(factB, []string{"mcp", "or"}); got != 1 {
		t.Fatalf("factB MatchScore = %d, want 1", got)
	}

	multi := store.Fact{Claim: "use for-loop or switch"}
	if got := MatchScore(multi, []string{"or"}); got != 1 {
		t.Fatalf("multi-occurrence MatchScore = %d, want 1", got)
	}
	noWord := store.Fact{Claim: "use for-loop worker store"}
	if got := MatchScore(noWord, []string{"or"}); got != 0 {
		t.Fatalf("noWord MatchScore = %d, want 0", got)
	}

	underscore := store.Fact{Claim: "worker mcp_key and mcp-server"}
	if got := MatchScore(underscore, []string{"mcp"}); got != 1 {
		t.Fatalf("underscore/hyphen MatchScore = %d, want 1", got)
	}
	onlyUnderscore := store.Fact{Claim: "nsh_mcp_key tomcat"}
	if got := MatchScore(onlyUnderscore, []string{"mcp"}); got != 0 {
		t.Fatalf("onlyUnderscore MatchScore = %d, want 0", got)
	}

	arabic := store.Fact{Claim: "إصلاح خطأ في الصفحة العربية"}
	if got := MatchScore(arabic, []string{"خطأ"}); got != 1 {
		t.Fatalf("non-ASCII MatchScore = %d, want 1", got)
	}
}

func TestRecallStripsBooleanOperators(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "hygiene.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	p, err := st.EnsureProject(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertLesson(p.ID, store.FormatLesson("Four workers for portal store error", "pool leak", "restart worker", ""), "agent", tmp, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertLesson(p.ID, store.FormatLesson("Configure zoho mcp_config", "missing key", "add antigravity mcp_config", ""), "agent", tmp, nil); err != nil {
		t.Fatal(err)
	}

	res, err := RecallSolutions(st, "zoho mcp OR antigravity mcp_config", RecallOptions{Project: p.ID, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Hits) != 1 {
		t.Fatalf("hits = %d, want 1 (noise lesson should not match OR)", len(res.Hits))
	}

	emptyRes, err := RecallSolutions(st, "OR AND NOT", RecallOptions{Project: p.ID, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(emptyRes.Hits) != 0 {
		t.Fatalf("operator-only hits = %d, want 0", len(emptyRes.Hits))
	}
}
