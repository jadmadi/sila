package dream

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/store"
)

func TestRecallProjectOnlyAndGlobal(t *testing.T) {
	tmp := t.TempDir()
	projA := filepath.Join(tmp, "proj-a")
	projB := filepath.Join(tmp, "proj-b")
	st, err := store.Open(filepath.Join(tmp, "recall_scope.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	pA, err := st.EnsureProject(projA)
	if err != nil {
		t.Fatal(err)
	}
	pB, err := st.EnsureProject(projB)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertLesson(pA.ID, store.FormatLesson("observability logs missing", "disabled in config", "enable workers.observability", ""), "agent", projA, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertLesson(pB.ID, store.FormatLesson("observability logs pipeline", "legacy otel setup", "configure etba3 drain", ""), "agent", projB, nil); err != nil {
		t.Fatal(err)
	}

	scoped, err := RecallSolutions(st, "observability logs", RecallOptions{
		Project:     pA.ID,
		ProjectDir:  projA,
		ProjectOnly: true,
		Limit:       10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(scoped.Hits) != 1 || scoped.Hits[0].ProjectID != pA.ID {
		t.Fatalf("ProjectOnly hits = %+v, want only %s", scoped.Hits, pA.ID)
	}

	globalRes, err := RecallSolutions(st, "observability logs", RecallOptions{
		Project:    pA.ID,
		ProjectDir: projA,
		Global:     true,
		Limit:      10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(globalRes.Hits) < 2 {
		t.Fatalf("Global hits = %d, want >= 2 cross-project hits", len(globalRes.Hits))
	}
	if globalRes.Hits[0].ProjectID != pA.ID {
		t.Fatalf("Global first hit = %s, want active project %s ranked first", globalRes.Hits[0].ProjectID, pA.ID)
	}
}

func TestRecallRecencyVerificationAndMatchReasons(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "recall_rank.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	p, err := st.EnsureProject(tmp)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	recentTS := now.Add(-2 * time.Hour).Format(time.RFC3339)
	oldTS := now.Add(-60 * 24 * time.Hour).Format(time.RFC3339)

	// Unverified older memo mentioning the query.
	if err := st.UpsertFact(store.Fact{
		ID:        "fact_old_unverified",
		ProjectID: p.ID,
		Claim:     "wrangler deployment routing failure",
		Kind:      "memo",
		FirstSeen: oldTS,
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "wrangler.jsonc"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Recent verified memo backed by a live file matching context path.
	idNew := "fact_recent_verified"
	if err := st.UpsertFact(store.Fact{
		ID:            idNew,
		ProjectID:     p.ID,
		Claim:         "wrangler deployment routing config fix",
		Kind:          "memo",
		RepoFiles:     []string{"wrangler.jsonc"},
		FileRefsExist: true,
		Verified:      true,
		FirstSeen:     recentTS,
	}); err != nil {
		t.Fatal(err)
	}

	res, err := RecallSolutions(st, "wrangler deployment", RecallOptions{
		Project:     p.ID,
		ProjectDir:  tmp,
		ProjectOnly: true,
		Limit:       10,
		Now:         now,
		Context:     &RecallContext{Paths: []string{"wrangler.jsonc"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Hits) < 2 {
		t.Fatalf("expected >= 2 hits, got %d", len(res.Hits))
	}
	if res.Hits[0].ID != idNew {
		t.Fatalf("first hit = %s, want recent verified %s first", res.Hits[0].ID, idNew)
	}
	reasons := res.Hits[0].MatchReasons
	for _, want := range []string{"project:" + p.ID, "file_overlap", "verified", "recent"} {
		if !slices.Contains(reasons, want) {
			t.Fatalf("MatchReasons %v missing %q", reasons, want)
		}
	}
	if res.Pack == nil || len(res.Pack.Items) == 0 || !slices.Contains(res.Pack.Items[0].MatchReasons, "verified") {
		t.Fatalf("RecallPackItem did not propagate MatchReasons: %+v", res.Pack)
	}
}
