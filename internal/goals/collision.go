package goals

import (
	"path/filepath"
	"sort"
	"strings"
)

// sharedDocBasenames are documentation files that many goals legitimately touch
// at the same time. Their overlap never blocks a claim; agents serialize the
// doc edits, the commit, and the certification instead.
var sharedDocBasenames = map[string]bool{
	"readme.md":       true,
	"changelog.md":    true,
	"history.md":      true,
	"contributing.md": true,
	"license":         true,
	"license.md":      true,
	"goals_log.md":    true,
}

// sharedDocExtensions are the prose formats allowed under docs/ and html-docs/.
var sharedDocExtensions = map[string]bool{
	".md":  true,
	".mdx": true,
	".txt": true,
	".rst": true,
}

// IsSharedDocPath reports whether path is a shared documentation file whose
// overlap must not block a goal claim. Source code, configuration, AGENTS.md,
// CLAUDE.md, GEMINI.md, and per-goal contract files stay blocking.
func IsSharedDocPath(path string) bool {
	norm := NormalizeGoalPath(path)
	if norm == "" {
		return false
	}
	norm = filepath.ToSlash(norm)
	// Goal contracts are authored relative to the repository root, but older
	// ledger rows carry the cli/ prefix used by workspace-level scans.
	norm = strings.TrimPrefix(norm, "cli/")
	base := strings.ToLower(filepath.Base(norm))
	if sharedDocBasenames[base] {
		return true
	}
	if strings.HasPrefix(norm, "docs/") || strings.HasPrefix(norm, "html-docs/") {
		return sharedDocExtensions[strings.ToLower(filepath.Ext(base))]
	}
	return false
}

// PartitionOverlaps splits the overlapping paths of two file sets into blocking
// paths and shared documentation paths. Callers gate claims on blocking only
// and surface sharedDocs as a serialize-your-docs advisory.
func PartitionOverlaps(candidateFiles, activeFiles []string) (blocking, sharedDocs []string) {
	for _, p := range OverlappingPaths(candidateFiles, activeFiles) {
		if IsSharedDocPath(p) {
			sharedDocs = append(sharedDocs, p)
			continue
		}
		blocking = append(blocking, p)
	}
	return blocking, sharedDocs
}

// SharedDocAdvisories returns the shared documentation paths that slug declares
// in common with other in-flight goals. The CLI prints them so an agent knows
// which doc edits, commits, and certifications to serialize.
func SharedDocAdvisories(rootDir, slug string) []string {
	audit, err := ScanGoals(rootDir)
	if err != nil || audit == nil {
		return nil
	}
	var self *Goal
	for i := range audit.Goals {
		if audit.Goals[i].Slug == slug {
			self = &audit.Goals[i]
			break
		}
	}
	if self == nil || len(self.FilesToTouch) == 0 {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	for _, other := range audit.Goals {
		if other.Slug == slug || other.Claim == nil || other.Claim.Stale {
			continue
		}
		otherFiles := other.Claim.FilesToTouch
		if len(otherFiles) == 0 {
			otherFiles = other.FilesToTouch
		}
		_, shared := PartitionOverlaps(self.FilesToTouch, otherFiles)
		for _, p := range shared {
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	sort.Strings(out)
	return out
}
