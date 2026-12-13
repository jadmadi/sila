package main

import (
	"reflect"
	"testing"
)

func sampleGraph() ([]pkgNode, string) {
	const mod = "github.com/jadmadi/sila"
	return []pkgNode{
		{ImportPath: mod + "/cmd/sila", RelDir: "cmd/sila", Deps: []string{mod + "/internal/ingest", mod + "/internal/release", mod + "/internal/store"}},
		{ImportPath: mod + "/internal/goals", RelDir: "internal/goals", Deps: []string{mod + "/internal/render"}},
		{ImportPath: mod + "/internal/ingest", RelDir: "internal/ingest", Deps: []string{mod + "/internal/loaders", mod + "/internal/store"}},
		{ImportPath: mod + "/internal/loaders", RelDir: "internal/loaders", Deps: nil},
		{ImportPath: mod + "/internal/mcp", RelDir: "internal/mcp", Deps: []string{mod + "/internal/store"}},
		{ImportPath: mod + "/internal/release", RelDir: "internal/release", Deps: []string{mod + "/internal/goals", mod + "/internal/loaders", mod + "/internal/store"}},
		{ImportPath: mod + "/internal/render", RelDir: "internal/render", Deps: nil},
		{ImportPath: mod + "/internal/store", RelDir: "internal/store", Deps: nil},
	}, mod
}

func TestSelectTargets_TransitiveReverseDeps(t *testing.T) {
	pkgs, mod := sampleGraph()

	got := selectTargets(pkgs, mod, []string{"internal/loaders/t3.go"}, false)
	want := []string{
		mod + "/cmd/sila",
		mod + "/internal/ingest",
		mod + "/internal/loaders",
		mod + "/internal/release",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("selectTargets(loaders) = %v, want %v", got, want)
	}
}

func TestSelectTargets_DocsRouteToCmdParity(t *testing.T) {
	pkgs, mod := sampleGraph()

	got := selectTargets(pkgs, mod, []string{"docs/t3-code.md", "CHANGELOG.md"}, false)
	want := []string{mod + "/cmd/sila"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("selectTargets(docs) = %v, want %v", got, want)
	}
}

func TestSelectTargets_GlobalTriggersSelectAll(t *testing.T) {
	pkgs, mod := sampleGraph()

	for _, trigger := range []string{"go.mod", "go.sum", "build.sh", ".github/workflows/ci.yml", "internal/deletedpkg/old.go"} {
		got := selectTargets(pkgs, mod, []string{trigger}, false)
		if len(got) != len(pkgs) {
			t.Fatalf("trigger %q selected %d pkgs, want all %d", trigger, len(got), len(pkgs))
		}
	}
}

func TestFilterTargets_OnlyAndExclude(t *testing.T) {
	const mod = "github.com/jadmadi/sila"
	in := []string{
		mod + "/cmd/sila",
		mod + "/internal/goals",
		mod + "/internal/release",
		mod + "/internal/store",
	}

	onlyGoals := filterTargets(in, splitCSV("internal/goals"), nil)
	if !reflect.DeepEqual(onlyGoals, []string{mod + "/internal/goals"}) {
		t.Fatalf("only internal/goals = %v", onlyGoals)
	}

	withoutStoreAndGoals := filterTargets(in, nil, splitCSV("internal/store,internal/goals"))
	want := []string{mod + "/cmd/sila", mod + "/internal/release"}
	if !reflect.DeepEqual(withoutStoreAndGoals, want) {
		t.Fatalf("exclude store,goals = %v, want %v", withoutStoreAndGoals, want)
	}
}
