package ingest

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/loaders"
	"github.com/jadmadi/sila/internal/store"
)

type stubScopedLoader struct {
	name string
	msgs []loaders.Message
}

func (l *stubScopedLoader) Name() string { return l.name }
func (l *stubScopedLoader) Load(_ string, _ *string) ([]loaders.Message, string, error) {
	return l.msgs, "wm-1", nil
}
func (l *stubScopedLoader) Count(_ *string) (int64, error) { return int64(len(l.msgs)), nil }

func TestDirMatchesStrictPathAndSubdir(t *testing.T) {
	cases := []struct {
		dir, sel string
		want     bool
	}{
		{"/work/alpha", "/work/alpha", true},
		{"/work/alpha/cmd/sila", "/work/alpha", true},
		{"/work/alpha-extra", "/work/alpha", false},
		{"/work/b/cli", "/work/a/cli", false},
		{"/work/a/cli/sub", "/work/a/cli", true},
		{"/home/u/sila", "sila", true},
		{"/home/u/sila-old", "sila", false},
		{"", "/work/alpha", false},
	}
	for _, tc := range cases {
		if got := dirMatches(tc.dir, tc.sel); got != tc.want {
			t.Errorf("dirMatches(%q, %q) = %v, want %v", tc.dir, tc.sel, got, tc.want)
		}
	}
}

func TestProjectScopedPreviewAndIngestExcludesUnrelatedAndUnscoped(t *testing.T) {
	tmp := t.TempDir()
	repoA := filepath.Join(tmp, "org-a", "app")
	repoASub := filepath.Join(repoA, "pkg", "api")
	repoB := filepath.Join(tmp, "org-b", "app") // same basename as repoA
	for _, d := range []string{repoASub, repoB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	now := time.Now().UTC().Truncate(time.Second)
	stubMsgs := []loaders.Message{
		{SessionID: "sess-a1", Role: "user", Content: "implement auth in repo A", ProjectDir: repoA, TS: now},
		{SessionID: "sess-a1", Role: "assistant", Content: "added auth middleware", ProjectDir: repoA, TS: now.Add(time.Second)},
		{SessionID: "sess-a2", Role: "user", Content: "nested subdir session in repo A", ProjectDir: repoASub, TS: now.Add(2 * time.Second)},
		{SessionID: "sess-b1", Role: "user", Content: "unrelated repo B with same basename", ProjectDir: repoB, TS: now.Add(3 * time.Second)},
		{SessionID: "sess-none", Role: "user", Content: "unscoped message without project dir", ProjectDir: "", TS: now.Add(4 * time.Second)},
	}
	srcMap := map[string]*loaders.Source{
		"claude-code": {
			Name:    "claude-code",
			DataDir: tmp,
			New:     func(_ string) loaders.Loader { return &stubScopedLoader{name: "claude-code", msgs: stubMsgs} },
		},
	}

	// 1. Nil-store dry-run preview works before sila.db exists and reports only repoA.
	preview, err := runWithSources(nil, srcMap, Options{ProjectSel: repoA, DryRun: true})
	if err != nil {
		t.Fatalf("nil-store preview failed: %v", err)
	}
	if len(preview) != 1 || preview[0].Error != nil {
		t.Fatalf("unexpected preview results: %+v", preview)
	}
	if preview[0].Sessions != 2 {
		t.Fatalf("preview sessions = %d, want 2 (sess-a1 + sess-a2)", preview[0].Sessions)
	}
	if preview[0].NewRecords != 3 {
		t.Fatalf("preview new records = %d, want 3 (only repoA + repoASub)", preview[0].NewRecords)
	}

	// 2. Scoped live ingest imports strictly repoA and registers neither repoB nor no-project.
	st, err := store.Open(filepath.Join(tmp, "sila.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	results, err := runWithSources(st, srcMap, Options{ProjectSel: repoA})
	if err != nil {
		t.Fatalf("scoped ingest failed: %v", err)
	}
	if len(results) != 1 || results[0].Error != nil {
		t.Fatalf("unexpected ingest results: %+v", results)
	}
	if results[0].NewRecords != 3 || results[0].Sessions != 2 {
		t.Fatalf("scoped ingest got NewRecords=%d Sessions=%d, want 3 / 2", results[0].NewRecords, results[0].Sessions)
	}

	projects, err := st.Projects()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range projects {
		if dirMatches(p.Path, repoB) || filepath.Base(p.Path) == "no-project" {
			t.Fatalf("unrelated project leaked into scoped store: %+v", p)
		}
	}

	var totalMsgs int
	if err := st.DB.QueryRow(`SELECT COUNT(*) FROM messages`).Scan(&totalMsgs); err != nil {
		t.Fatal(err)
	}
	if totalMsgs != 3 {
		t.Fatalf("messages in store = %d, want 3", totalMsgs)
	}
}

func TestScopedIngestHomeSilaRepoDoesNotAbsorbNoProject(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	homeSilaRepo := filepath.Join(home, "sila")
	if err := os.MkdirAll(filepath.Join(homeSilaRepo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	noProjSel := filepath.Join(homeSilaRepo, "no-project")

	baseTS := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	stubMsgs := []loaders.Message{
		{Role: "user", Content: "scoped sila msg", ProjectDir: homeSilaRepo, SessionID: "s1", TS: baseTS},
		{Role: "user", Content: "unscoped empty project msg", ProjectDir: "", SessionID: "s2", TS: baseTS.Add(time.Minute)},
	}
	srcMap := map[string]*loaders.Source{
		"claude-code": {
			Name:    "claude-code",
			DataDir: home,
			New:     func(_ string) loaders.Loader { return &stubScopedLoader{name: "claude-code", msgs: stubMsgs} },
		},
	}

	// 1. Scoped ingest for $HOME/sila must include ONLY homeSilaRepo and exclude empty-ProjectDir messages.
	stRepo, err := store.Open(filepath.Join(t.TempDir(), "repo.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer stRepo.Close()
	repoRes, err := runWithSources(stRepo, srcMap, Options{ProjectSel: homeSilaRepo})
	if err != nil || len(repoRes) != 1 || repoRes[0].Error != nil {
		t.Fatalf("runWithSources(homeSilaRepo): res=%+v err=%v", repoRes, err)
	}
	if repoRes[0].NewRecords != 1 {
		t.Fatalf("homeSilaRepo NewRecords = %d, want 1", repoRes[0].NewRecords)
	}

	// 2. Explicit --project=$HOME/sila/no-project must survive resolveProjectFilter and select ONLY empty-ProjectDir messages.
	stNoProj, err := store.Open(filepath.Join(t.TempDir(), "noproj.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer stNoProj.Close()
	noProjRes, err := runWithSources(stNoProj, srcMap, Options{ProjectSel: noProjSel})
	if err != nil || len(noProjRes) != 1 || noProjRes[0].Error != nil {
		t.Fatalf("runWithSources(noProjSel): res=%+v err=%v", noProjRes, err)
	}
	if noProjRes[0].NewRecords != 1 {
		t.Fatalf("noProjSel NewRecords = %d, want 1", noProjRes[0].NewRecords)
	}
	var content, storedProjID string
	if err := stNoProj.DB.QueryRow(`SELECT content, project_id FROM messages LIMIT 1`).Scan(&content, &storedProjID); err != nil {
		t.Fatal(err)
	}
	if content != "unscoped empty project msg" {
		t.Fatalf("noProjSel stored content = %q, want %q", content, "unscoped empty project msg")
	}
	if storedProjID == store.ProjectID(store.CanonicalProjectPath(homeSilaRepo)) {
		t.Fatalf("no-project message was wrongly assigned to real repo ID %q", storedProjID)
	}
	storedProjs, err := stNoProj.Projects()
	if err != nil {
		t.Fatal(err)
	}
	if len(storedProjs) != 1 || filepath.Base(storedProjs[0].Path) != "no-project" {
		t.Fatalf("expected stored synthetic no-project entry, got %+v", storedProjs)
	}
}
