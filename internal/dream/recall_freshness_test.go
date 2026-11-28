package dream

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/store"
)

func TestRecallSolutionsBadgesStaleFactsAndExcludesWhenRequested(t *testing.T) {
	repo := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	git("init", "-b", "main")
	git("config", "user.name", "Tester")
	git("config", "user.email", "tester@example.com")
	if err := os.WriteFile(filepath.Join(repo, "wrangler.jsonc"), []byte(`{"observability":{"enabled":false}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "wrangler.jsonc")
	git("commit", "-m", "initial wrangler")

	st, err := store.Open(filepath.Join(t.TempDir(), "recall_freshness.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p, err := st.EnsureProject(repo)
	if err != nil {
		t.Fatal(err)
	}

	staleMemo, err := st.InsertMemoWithProvenanceAndVisibility(p.ID, "observability is off in wrangler.jsonc", "agent", repo, []string{"wrangler.jsonc"}, "", store.VisibilityProject, store.Provenance{})
	if err != nil {
		t.Fatal(err)
	}

	// Commit a change to wrangler.jsonc and add a fresh memo at the new HEAD.
	if err := os.WriteFile(filepath.Join(repo, "wrangler.jsonc"), []byte(`{"observability":{"enabled":true}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "wrangler.jsonc")
	git("commit", "-m", "enable observability")

	freshMemo, err := st.InsertMemoWithProvenanceAndVisibility(p.ID, "observability is enabled in wrangler.jsonc", "agent", repo, []string{"wrangler.jsonc"}, "", store.VisibilityProject, store.Provenance{})
	if err != nil {
		t.Fatal(err)
	}

	res, err := RecallSolutions(st, "observability wrangler", RecallOptions{
		Project:    p.ID,
		ProjectDir: repo,
		Limit:      10,
		Now:        time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Hits) < 2 {
		t.Fatalf("hits = %d, want at least 2", len(res.Hits))
	}
	if res.Hits[0].ID != freshMemo.ID || res.Hits[0].Stale {
		t.Fatalf("expected fresh memo first, got %+v", res.Hits[0])
	}
	var foundStale *RecallHit
	for i := range res.Hits {
		if res.Hits[i].ID == staleMemo.ID {
			foundStale = &res.Hits[i]
		}
	}
	if foundStale == nil || !foundStale.Stale || !strings.Contains(foundStale.StaleReason, "wrangler.jsonc") {
		t.Fatalf("expected stale badge on %s, got %+v", staleMemo.ID, foundStale)
	}

	excluded, err := RecallSolutions(st, "observability wrangler", RecallOptions{
		Project:      p.ID,
		ProjectDir:   repo,
		Limit:        10,
		ExcludeStale: true,
		Now:          time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range excluded.Hits {
		if h.ID == staleMemo.ID {
			t.Fatalf("ExcludeStale kept stale hit %s", staleMemo.ID)
		}
	}
}
