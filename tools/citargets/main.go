// Command citargets computes the blast-radius Go packages for pull-request CI.
//
// Given a Git base ref, it inspects changed files and the Go package dependency
// graph (`go list ./...`) to emit every touched package plus every transitive
// reverse-dependent package in the module. Global build/workflow changes fall
// back to the full package set.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type pkgNode struct {
	ImportPath string
	RelDir     string
	Deps       []string
}

func main() {
	var (
		repoDir      string
		baseRef      string
		allFlag      bool
		directFlag   bool
		includeDirty bool
		exclude      string
		only         string
		shardSpec    string
	)
	flag.StringVar(&repoDir, "repo", ".", "repository root directory")
	flag.StringVar(&baseRef, "base", "", "git base ref to diff against (e.g. origin/main)")
	flag.BoolVar(&allFlag, "all", false, "select all packages in the module")
	flag.BoolVar(&directFlag, "direct", false, "select only directly touched packages without transitive reverse-dependency expansion")
	flag.BoolVar(&includeDirty, "include-dirty", false, "include uncommitted tracked and untracked working-tree files")
	flag.StringVar(&exclude, "exclude", "", "comma-separated package path suffixes to omit")
	flag.StringVar(&only, "only", "", "comma-separated package path suffixes to retain")
	flag.StringVar(&shardSpec, "shard", "", "optional deterministic shard selector in index/total form (e.g. 0/3)")
	flag.Parse()

	shardIdx, shardTotal, hasShard, err := parseShardSpec(shardSpec)
	if err != nil {
		fmt.Fprintf(os.Stderr, "citargets: %v\n", err)
		os.Exit(2)
	}

	absRepo, err := filepath.Abs(repoDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "citargets: %v\n", err)
		os.Exit(1)
	}

	pkgs, modPath, err := loadPackages(absRepo)
	if err != nil {
		fmt.Fprintf(os.Stderr, "citargets: %v\n", err)
		os.Exit(1)
	}

	var changed []string
	trimmedBase := strings.TrimSpace(baseRef)
	fullRun := allFlag || (trimmedBase == "" && !includeDirty)
	if !fullRun {
		seen := make(map[string]bool)
		addFiles := func(files []string) {
			for _, f := range files {
				if f != "" && !seen[f] {
					seen[f] = true
					changed = append(changed, f)
				}
			}
		}
		if trimmedBase != "" {
			files, diffErr := gitChangedFiles(absRepo, trimmedBase)
			if diffErr != nil {
				fullRun = true
			} else {
				addFiles(files)
			}
		}
		if !fullRun && includeDirty {
			dirty, dirtyErr := gitDirtyFiles(absRepo)
			if dirtyErr != nil {
				fullRun = true
			} else {
				addFiles(dirty)
			}
		}
	}

	selected := selectTargetsWithMode(pkgs, modPath, changed, fullRun, directFlag)
	filtered := filterTargets(selected, splitCSV(only), splitCSV(exclude))
	if hasShard {
		filtered = shardTargets(filtered, shardIdx, shardTotal)
	}
	for _, p := range filtered {
		fmt.Println(p)
	}
}

func loadPackages(repoDir string) ([]pkgNode, string, error) {
	modCmd := exec.Command("go", "list", "-m")
	modCmd.Dir = repoDir
	modOut, err := modCmd.Output()
	if err != nil {
		return nil, "", fmt.Errorf("go list -m: %w", err)
	}
	modPath := strings.TrimSpace(string(modOut))

	const format = `{{.ImportPath}}|{{.Dir}}|{{join .Imports ","}}|{{join .TestImports ","}}|{{join .XTestImports ","}}`
	cmd := exec.Command("go", "list", "-f", format, "./...")
	cmd.Dir = repoDir
	out, err := cmd.Output()
	if err != nil {
		return nil, "", fmt.Errorf("go list ./...: %w", err)
	}

	var nodes []pkgNode
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "|", 5)
		if len(parts) < 5 {
			continue
		}
		imp := strings.TrimSpace(parts[0])
		dir := strings.TrimSpace(parts[1])
		rel, relErr := filepath.Rel(repoDir, dir)
		if relErr != nil {
			rel = "."
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
			rel = ""
		}

		depSet := make(map[string]bool)
		for _, group := range parts[2:] {
			for _, dep := range strings.Split(group, ",") {
				dep = strings.TrimSpace(dep)
				if dep != "" && (dep == modPath || strings.HasPrefix(dep, modPath+"/")) {
					depSet[dep] = true
				}
			}
		}
		var deps []string
		for dep := range depSet {
			deps = append(deps, dep)
		}
		sort.Strings(deps)
		nodes = append(nodes, pkgNode{
			ImportPath: imp,
			RelDir:     rel,
			Deps:       deps,
		})
	}
	return nodes, modPath, nil
}

func gitChangedFiles(repoDir, baseRef string) ([]string, error) {
	cmd := exec.Command("git", "diff", "-z", "--no-renames", "--name-only", baseRef+"...HEAD")
	cmd.Dir = repoDir
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	return splitNULPaths(out), nil
}

func gitDirtyFiles(repoDir string) ([]string, error) {
	seen := make(map[string]bool)
	var files []string
	addPaths := func(raw []byte) {
		for _, f := range splitNULPaths(raw) {
			if !seen[f] {
				seen[f] = true
				files = append(files, f)
			}
		}
	}

	diffCmd := exec.Command("git", "diff", "-z", "--no-renames", "--name-only", "HEAD")
	diffCmd.Dir = repoDir
	diffOut, err := diffCmd.Output()
	if err != nil {
		return nil, err
	}
	addPaths(diffOut)

	untrackedCmd := exec.Command("git", "ls-files", "-z", "--others", "--exclude-standard")
	untrackedCmd.Dir = repoDir
	untrackedOut, err := untrackedCmd.Output()
	if err != nil {
		return nil, err
	}
	addPaths(untrackedOut)
	return files, nil
}

func splitNULPaths(raw []byte) []string {
	var files []string
	for _, entry := range strings.Split(string(raw), "\x00") {
		if f := filepath.ToSlash(strings.TrimSpace(entry)); f != "" {
			files = append(files, f)
		}
	}
	return files
}

func selectTargets(pkgs []pkgNode, modPath string, changedFiles []string, forceAll bool) []string {
	return selectTargetsWithMode(pkgs, modPath, changedFiles, forceAll, false)
}

func selectTargetsWithMode(pkgs []pkgNode, modPath string, changedFiles []string, forceAll, directOnly bool) []string {
	allPaths := make([]string, 0, len(pkgs))
	byPath := make(map[string]pkgNode, len(pkgs))
	byDir := make(map[string]string, len(pkgs))
	revDeps := make(map[string][]string, len(pkgs))

	for _, p := range pkgs {
		allPaths = append(allPaths, p.ImportPath)
		byPath[p.ImportPath] = p
		byDir[p.RelDir] = p.ImportPath
		for _, dep := range p.Deps {
			if dep != p.ImportPath {
				revDeps[dep] = append(revDeps[dep], p.ImportPath)
			}
		}
	}
	sort.Strings(allPaths)

	if forceAll {
		return allPaths
	}
	if len(changedFiles) == 0 {
		return nil
	}

	seeds := make(map[string]bool)
	for _, f := range changedFiles {
		f = strings.TrimPrefix(filepath.ToSlash(f), "./")
		if isGlobalFullRunTrigger(f) {
			return allPaths
		}

		// Direct or nearest ancestor Go package directory match.
		dir := filepath.ToSlash(filepath.Dir(f))
		if dir == "." {
			dir = ""
		}
		matchedPkg := false
		for cur := dir; ; {
			if imp, ok := byDir[cur]; ok {
				seeds[imp] = true
				matchedPkg = true
				break
			}
			if cur == "" || !strings.Contains(cur, "/") {
				if cur != "" {
					if imp, ok := byDir[""]; ok {
						seeds[imp] = true
						matchedPkg = true
					}
				}
				break
			}
			cur = filepath.ToSlash(filepath.Dir(cur))
		}

		// Documentation, contracts, and metadata surfaces are validated by cmd/sila parity tests.
		if isDocOrContractFile(f) {
			cmdPkg := modPath + "/cmd/sila"
			if _, ok := byPath[cmdPkg]; ok {
				seeds[cmdPkg] = true
			}
		}
		if strings.HasPrefix(f, "evals/") {
			for _, candidate := range []string{modPath + "/internal/adoption", modPath + "/internal/eval"} {
				if _, ok := byPath[candidate]; ok {
					seeds[candidate] = true
				}
			}
		}
		if strings.HasPrefix(f, "testdata/output/") {
			for _, candidate := range []string{modPath + "/cmd/sila", modPath + "/tools/outputaudit"} {
				if _, ok := byPath[candidate]; ok {
					seeds[candidate] = true
					matchedPkg = true
				}
			}
		}
		if !matchedPkg && (strings.HasPrefix(f, "testdata/") || strings.HasSuffix(f, ".go")) {
			return allPaths
		}
	}

	if directOnly {
		out := make([]string, 0, len(seeds))
		for imp := range seeds {
			out = append(out, imp)
		}
		sort.Strings(out)
		return out
	}

	// BFS over reverse dependencies so every downstream importer is race-tested.
	affected := make(map[string]bool, len(seeds))
	queue := make([]string, 0, len(seeds))
	for s := range seeds {
		affected[s] = true
		queue = append(queue, s)
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, dependent := range revDeps[cur] {
			if !affected[dependent] {
				affected[dependent] = true
				queue = append(queue, dependent)
			}
		}
	}

	out := make([]string, 0, len(affected))
	for imp := range affected {
		out = append(out, imp)
	}
	sort.Strings(out)
	return out
}

func isGlobalFullRunTrigger(path string) bool {
	switch path {
	case "go.mod", "go.sum", "build.sh":
		return true
	}
	return strings.HasPrefix(path, ".github/workflows/") || strings.HasPrefix(path, "scripts/")
}

func isDocOrContractFile(path string) bool {
	if strings.HasPrefix(path, "docs/") || strings.HasPrefix(path, "contracts/") || strings.HasPrefix(path, "html-docs/") {
		return true
	}
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".md" || ext == ".jsonc"
}

func filterTargets(targets, onlySuffixes, excludeSuffixes []string) []string {
	var out []string
	for _, t := range targets {
		if len(onlySuffixes) > 0 && !matchesAnySuffix(t, onlySuffixes) {
			continue
		}
		if len(excludeSuffixes) > 0 && matchesAnySuffix(t, excludeSuffixes) {
			continue
		}
		out = append(out, t)
	}
	return out
}

func matchesAnySuffix(importPath string, suffixes []string) bool {
	for _, s := range suffixes {
		s = strings.TrimPrefix(strings.TrimSpace(s), "./")
		if s == "" {
			continue
		}
		if importPath == s || strings.HasSuffix(importPath, "/"+s) {
			return true
		}
	}
	return false
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for _, p := range strings.Split(raw, ",") {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func parseShardSpec(spec string) (int, int, bool, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return 0, 0, false, nil
	}
	parts := strings.Split(spec, "/")
	if len(parts) != 2 {
		return 0, 0, false, fmt.Errorf("invalid --shard %q: expected index/total (e.g. 0/3)", spec)
	}
	idx, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil {
		return 0, 0, false, fmt.Errorf("invalid --shard index in %q: %w", spec, err)
	}
	total, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil {
		return 0, 0, false, fmt.Errorf("invalid --shard total in %q: %w", spec, err)
	}
	if total < 1 || idx < 0 || idx >= total {
		return 0, 0, false, fmt.Errorf("invalid --shard %q: require 0 <= index < total and total >= 1", spec)
	}
	return idx, total, true, nil
}

func shardTargets(targets []string, index, total int) []string {
	if total <= 1 || len(targets) == 0 {
		return targets
	}
	out := make([]string, 0, (len(targets)+total-1)/total)
	for i, t := range targets {
		if i%total == index {
			out = append(out, t)
		}
	}
	return out
}
