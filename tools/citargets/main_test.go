package main

import (
	"math"
	"os"
	"os/exec"
	"path/filepath"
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

func TestSelectTargets_DirectSkipsReverseDeps(t *testing.T) {
	pkgs, mod := sampleGraph()

	got := selectTargetsWithMode(pkgs, mod, []string{"internal/loaders/t3.go"}, false, true)
	want := []string{mod + "/internal/loaders"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("selectTargetsWithMode(loaders, direct=true) = %v, want %v", got, want)
	}

	// Global triggers still escalate to the full package set even in --direct mode.
	for _, trigger := range []string{"go.mod", "build.sh", ".github/workflows/ci.yml"} {
		all := selectTargetsWithMode(pkgs, mod, []string{trigger}, false, true)
		if len(all) != len(pkgs) {
			t.Fatalf("direct trigger %q selected %d pkgs, want all %d", trigger, len(all), len(pkgs))
		}
	}
}

func TestSelectTargets_OutputGoldensScopedToCmdAndOutputAudit(t *testing.T) {
	pkgs, mod := sampleGraph()
	pkgs = append(pkgs, pkgNode{ImportPath: mod + "/tools/outputaudit", RelDir: "tools/outputaudit"})

	got := selectTargetsWithMode(pkgs, mod, []string{"testdata/output/surfaces/errors/missing-arg.txt"}, false, true)
	want := []string{mod + "/cmd/sila", mod + "/tools/outputaudit"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("selectTargetsWithMode(testdata/output) = %v, want %v", got, want)
	}

	// Unknown root testdata files outside testdata/output/ still safely escalate to all packages.
	all := selectTargetsWithMode(pkgs, mod, []string{"testdata/unknown/fixture.db"}, false, true)
	if len(all) != len(pkgs) {
		t.Fatalf("unknown testdata fixture selected %d pkgs, want all %d", len(all), len(pkgs))
	}
}

func TestShardTargetsDeterministicPartition(t *testing.T) {
	if _, _, has, err := parseShardSpec(""); err != nil || has {
		t.Fatalf("empty shard spec = has=%v err=%v, want false/nil", has, err)
	}
	for _, bad := range []string{"0", "3/3", "-1/3", "0/0", "a/3", "0/b", "0/1/2"} {
		if _, _, _, err := parseShardSpec(bad); err == nil {
			t.Errorf("expected error for invalid shard %q", bad)
		}
	}
	in := []string{"a", "b", "c", "d", "e", "f", "g"}
	seen := make(map[string]int)
	for shard := 0; shard < 3; shard++ {
		idx, total, has, err := parseShardSpec(string(rune('0'+shard)) + "/3")
		if err != nil || !has || idx != shard || total != 3 {
			t.Fatalf("parseShardSpec(%d/3) = (%d,%d,%v,%v)", shard, idx, total, has, err)
		}
		got := shardTargets(in, idx, total)
		for _, p := range got {
			seen[p]++
		}
	}
	if len(seen) != len(in) {
		t.Fatalf("shards covered %d items, want %d: %v", len(seen), len(in), seen)
	}
	for _, p := range in {
		if seen[p] != 1 {
			t.Fatalf("item %q covered %d times across shards, want 1", p, seen[p])
		}
	}

	// Regression guard: huge shard totals (math.MaxInt) must not overflow capacity.
	gotMax := shardTargets(in[:2], 0, math.MaxInt)
	if !reflect.DeepEqual(gotMax, []string{in[0]}) {
		t.Fatalf("shardTargets(in[:2], 0, math.MaxInt) = %v, want [%s]", gotMax, in[0])
	}
}

func TestGitDirtyFiles(t *testing.T) {
	initGitRepo := func(t *testing.T) string {
		t.Helper()
		dir := t.TempDir()
		runGit := func(args ...string) {
			t.Helper()
			cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, string(out))
			}
		}
		runGit("init", "-b", "main")
		runGit("config", "user.name", "Test")
		runGit("config", "user.email", "test@example.com")
		runGit("config", "commit.gpgsign", "false")

		tracked := filepath.Join(dir, "tracked.go")
		if err := os.WriteFile(tracked, []byte("package p\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGit("add", "tracked.go")
		runGit("commit", "-m", "chore: init")
		return dir
	}

	cases := []struct {
		name    string
		setup   func(t *testing.T) string
		want    map[string]bool
		wantErr bool
	}{
		{
			name: "tracked_untracked_and_unicode_filenames",
			setup: func(t *testing.T) string {
				dir := initGitRepo(t)
				if err := os.WriteFile(filepath.Join(dir, "tracked.go"), []byte("package p\n// changed\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "new_file.go"), []byte("package p\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "café.go"), []byte("package p\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				return dir
			},
			want: map[string]bool{
				"tracked.go":  true,
				"new_file.go": true,
				"café.go":     true,
			},
		},
		{
			name: "staged_rename_returns_both_source_and_destination",
			setup: func(t *testing.T) string {
				dir := initGitRepo(t)
				cmd := exec.Command("git", "-C", dir, "mv", "tracked.go", "renamed.go")
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git mv: %v\n%s", err, string(out))
				}
				return dir
			},
			want: map[string]bool{
				"tracked.go": true,
				"renamed.go": true,
			},
		},
		{
			name: "outside_git_repository_returns_error",
			setup: func(t *testing.T) string {
				return t.TempDir()
			},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := tc.setup(t)
			got, err := gitDirtyFiles(dir)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("gitDirtyFiles(%q) = %v, want non-nil error", dir, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("gitDirtyFiles(%q): %v", dir, err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("gitDirtyFiles = %v, want keys %v", got, tc.want)
			}
			for _, f := range got {
				if !tc.want[f] {
					t.Fatalf("unexpected dirty file %q in %v", f, got)
				}
			}
		})
	}
}
