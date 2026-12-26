package graph

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/store"
)

func TestBuildTypeScriptRepository(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("src/greet.ts", "export function greet(name: string) { return `hi ${name}`; }\n")
	write("src/app.ts", "import { greet } from \"./greet\";\n\nexport function run() { return greet(\"world\"); }\n")

	g, err := Build(context.Background(), root, nil, BuildOptions{CodeOnly: true})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(g.Nodes) == 0 || len(g.Edges) == 0 {
		t.Fatalf("expected non-empty graph for TypeScript repo, got %d nodes, %d edges", len(g.Nodes), len(g.Edges))
	}

	for _, id := range []string{"package:src", "file:src/greet.ts", "src/greet.ts::greet", "file:src/app.ts", "src/app.ts::run"} {
		if !hasNode(g, id) {
			t.Fatalf("missing node %q; nodes=%v", id, nodeIDs(g))
		}
	}

	graphPath := filepath.Join(root, GraphPath)
	if err := SaveGraph(graphPath, g, BuildOptions{CodeOnly: true}); err != nil {
		t.Fatalf("SaveGraph: %v", err)
	}

	stats := ComputeStats(g, root, graphPath)
	if stats.Files != 2 || stats.RepoFiles != 2 {
		t.Fatalf("stats files=%d/%d, want 2/2 (%+v)", stats.Files, stats.RepoFiles, stats)
	}
	if stats.Orphans != 0 {
		t.Fatalf("stats orphans=%d, want 0", stats.Orphans)
	}
	if stats.Stale {
		t.Fatalf("fresh TypeScript graph reported stale: %+v", stats)
	}

	doctor := GraphDoctor(g, root, graphPath)
	if doctor.Status != "ok" {
		t.Fatalf("doctor status = %q, want ok (%+v)", doctor.Status, doctor)
	}
	foundCoverage := false
	for _, check := range doctor.Checks {
		if check.Name == "coverage" {
			foundCoverage = true
			if !strings.Contains(check.Detail, "2 of 2 source files represented") {
				t.Fatalf("coverage detail = %q, want '2 of 2 source files represented'", check.Detail)
			}
		}
	}
	if !foundCoverage {
		t.Fatalf("missing coverage check in doctor report: %+v", doctor.Checks)
	}

	// Verify query, path --code-only, and affected all work on TypeScript nodes.
	qres, err := QuerySubgraph(g, "greet", QueryOptions{MaxDepth: 2, TokenBudget: 2000})
	if err != nil || !hasNode(&Graph{Nodes: qres.Nodes}, "src/greet.ts::greet") {
		t.Fatalf("QuerySubgraph(greet) = %+v, err=%v", qres, err)
	}
	pathRes, err := WeakestShortestPathWithOptions(g, "file:src/app.ts", "src/greet.ts::greet", PathOptions{MaxHops: 4, CodeOnly: true})
	if err != nil || len(pathRes.Nodes) < 2 {
		t.Fatalf("WeakestShortestPathWithOptions failed: res=%+v err=%v", pathRes, err)
	}
	blast, err := AffectedByWithOptions(g, "src/greet.ts::greet", AffectedOptions{MaxDepth: 2, CodeOnly: true})
	if err != nil {
		t.Fatalf("AffectedByWithOptions: %v", err)
	}
	foundImporter := false
	for _, imp := range blast.Impacted {
		if imp.ID == "file:src/app.ts" {
			foundImporter = true
		}
	}
	if !foundImporter {
		t.Fatalf("AffectedBy(greet) did not include importing file src/app.ts: %+v", blast.Impacted)
	}

	// Digest and freshness react to TypeScript edits.
	d1, err := BuildDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(15 * time.Millisecond)
	write("src/greet.ts", "export function greet(name: string) { return `hello ${name}`; }\n")
	d2, err := BuildDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	if d1 == d2 {
		t.Fatal("TypeScript source edit did not change BuildDigest")
	}
	if fresh := CheckFreshness(g, root); !fresh.Stale {
		t.Fatalf("CheckFreshness did not detect TypeScript edit as stale: %+v", fresh)
	}
}

func TestBuildMixedGoAndMultiLanguageRepoWithMemory(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("go.mod", "module mixedrepo\n\ngo 1.26\n")
	write("api/server.go", "package api\n\nfunc Serve() {}\n")
	write("web/client.tsx", "export function ClientView() { return null; }\n")
	write("worker/job.py", "def run_job():\n    return True\n")
	write("goals/ui-sync/goal.md", "# Goal: Sync UI\n\nUpdate web/client.tsx and ClientView.\n")

	st, err := store.Open(filepath.Join(t.TempDir(), "mixed.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	projectID := store.ProjectID(root)
	if err := st.UpsertFact(store.Fact{
		ID:            "fact_ts",
		ProjectID:     projectID,
		Claim:         "ClientView in web/client.tsx renders the panel",
		RepoFiles:     []string{"web/client.tsx"},
		Verified:      true,
		FileRefsExist: true,
	}); err != nil {
		t.Fatal(err)
	}

	g, err := Build(context.Background(), root, st, BuildOptions{})
	if err != nil {
		t.Fatalf("Build mixed repo: %v", err)
	}
	for _, id := range []string{
		"file:api/server.go",
		"mixedrepo/api::Serve",
		"file:web/client.tsx",
		"web/client.tsx::ClientView",
		"file:worker/job.py",
		"worker/job.py::run_job",
		"goal:ui-sync",
		"fact:fact_ts",
	} {
		if !hasNode(g, id) {
			t.Fatalf("missing node %q in mixed graph; nodes=%v", id, nodeIDs(g))
		}
	}

	linkedGoalToTS := false
	linkedFactToTS := false
	for _, edge := range g.Edges {
		if edge.Source == "goal:ui-sync" && edge.Target == "file:web/client.tsx" && edge.Relation == "governs" {
			linkedGoalToTS = true
		}
		if edge.Source == "fact:fact_ts" && edge.Target == "file:web/client.tsx" && edge.Relation == "cites" {
			linkedFactToTS = true
		}
	}
	if !linkedGoalToTS {
		t.Fatalf("goal node was not linked to TypeScript file web/client.tsx")
	}
	if !linkedFactToTS {
		t.Fatalf("fact node was not linked to TypeScript file web/client.tsx")
	}
}

func TestLegacyGraphStaleOnTypeScriptAndBinaryExcluded(t *testing.T) {
	root := t.TempDir()
	tsPath := filepath.Join(root, "src", "greet.ts")
	binPath := filepath.Join(root, "src", "blob.js")
	if err := os.MkdirAll(filepath.Dir(tsPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tsPath, []byte("export function greet() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binPath, []byte("export function nope() {}\x00raw"), 0o644); err != nil {
		t.Fatal(err)
	}

	// A pre-multilang graph (IndexVersion 0) whose BuiltAt is newer than greet.ts must still report stale.
	legacy := &Graph{
		Version:     1,
		BuiltAt:     time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano),
		SourceMtime: time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano),
	}
	if fresh := CheckFreshness(legacy, root); !fresh.Stale {
		t.Fatalf("legacy pre-multilang graph should be stale on TS repo: %+v", fresh)
	}

	// Build produces IndexVersion == CurrentIndexVersion and excludes NUL binary from RepoFiles denominator.
	g, err := Build(context.Background(), root, nil, BuildOptions{CodeOnly: true})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if g.IndexVersion != CurrentIndexVersion {
		t.Fatalf("IndexVersion = %d, want %d", g.IndexVersion, CurrentIndexVersion)
	}
	graphPath := filepath.Join(root, GraphPath)
	if err := SaveGraph(graphPath, g, BuildOptions{CodeOnly: true}); err != nil {
		t.Fatal(err)
	}
	stats := ComputeStats(g, root, graphPath)
	if stats.Files != 1 || stats.RepoFiles != 1 {
		t.Fatalf("stats files=%d/%d, want 1/1 (binary.js excluded)", stats.Files, stats.RepoFiles)
	}

	// Touching mtime without content change makes graph stale until RefreshFreshnessMetadata reconciles it.
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(tsPath, future, future); err != nil {
		t.Fatal(err)
	}
	if fresh := CheckFreshness(g, root); !fresh.Stale {
		t.Fatalf("expected stale after mtime touch")
	}
	if !RefreshFreshnessMetadata(g, root) {
		t.Fatalf("expected RefreshFreshnessMetadata to report change")
	}
	if fresh := CheckFreshness(g, root); fresh.Stale {
		t.Fatalf("expected fresh after RefreshFreshnessMetadata: %+v", fresh)
	}
}
