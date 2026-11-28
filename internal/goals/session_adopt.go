package goals

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// AdoptGoalParams configures ad-hoc session goal creation and binding.
type AdoptGoalParams struct {
	RootDir      string
	Title        string
	Slug         string
	FilesToTouch []string
	Agent        string
	SessionID    string
	Note         string
}

// AdoptResult summarizes an adopted and session-bound goal.
type AdoptResult struct {
	Slug    string     `json:"slug"`
	Title   string     `json:"title"`
	GoalDir string     `json:"goal_dir"`
	Goal    *Goal      `json:"goal"`
	Claim   *GoalClaim `json:"claim"`
}

// ResolveSessionActiveGoal returns the slug of the active non-stale, pending goal
// whose claim matches sessionID (checking both worktree-local claim.json and shared
// common-dir claim mirrors), picking the most recently updated claim on ties.
func ResolveSessionActiveGoal(rootDir, sessionID string) string {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return ""
	}
	root := resolveGoalsRootDir(rootDir)
	slugSet := make(map[string]bool)
	if localMatches, err := filepath.Glob(filepath.Join(root, "goals", "*", "claim.json")); err == nil {
		for _, p := range localMatches {
			slug := filepath.Base(filepath.Dir(p))
			if slug != "" && slug != "." {
				slugSet[slug] = true
			}
		}
	}
	if sharedMatches, err := filepath.Glob(filepath.Join(ClaimsDir(root), "*.json")); err == nil {
		for _, p := range sharedMatches {
			slug := strings.TrimSuffix(filepath.Base(p), ".json")
			if slug != "" && slug != "." {
				slugSet[slug] = true
			}
		}
	}
	if len(slugSet) == 0 {
		return ""
	}
	closed := map[string]bool{}
	if audit, aErr := ScanGoals(root); aErr == nil && audit != nil {
		for _, g := range audit.Goals {
			if g.Status == "implemented" || g.Status == "superseded" {
				closed[g.Slug] = true
			}
		}
	}
	type candidate struct {
		slug    string
		updated time.Time
	}
	var found []candidate
	for slug := range slugSet {
		cl, err := LoadEffectiveClaim(root, slug)
		if err != nil || cl == nil {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(cl.SessionID), sessionID) {
			continue
		}
		if cl.Stale {
			continue
		}
		if stale, _, _ := cl.CheckStale(); stale {
			continue
		}
		effSlug := strings.TrimSpace(cl.GoalSlug)
		if effSlug == "" {
			effSlug = slug
		}
		if closed[effSlug] {
			continue
		}
		ts := cl.UpdatedAt
		if ts.IsZero() {
			ts = cl.ClaimedAt
		}
		found = append(found, candidate{slug: effSlug, updated: ts})
	}
	if len(found) == 0 {
		return ""
	}
	sort.Slice(found, func(i, j int) bool {
		if !found[i].updated.Equal(found[j].updated) {
			return found[i].updated.After(found[j].updated)
		}
		return found[i].slug < found[j].slug
	})
	return found[0].slug
}

// AdoptSessionGoal scaffolds a lightweight immediate goal package, claims it,
// and binds it to SessionID so gates and hooks resolve it without SILA_ACTIVE_GOAL.
func AdoptSessionGoal(params AdoptGoalParams) (*AdoptResult, error) {
	title := strings.TrimSpace(params.Title)
	rawSlug := strings.TrimSpace(params.Slug)
	if title == "" && rawSlug == "" {
		return nil, fmt.Errorf("goal title or --slug is required")
	}
	rootDir := resolveGoalsRootDir(params.RootDir)
	explicitSlug := rawSlug != ""
	if rawSlug == "" {
		rawSlug = title
	}
	slug := cleanSlug(rawSlug)
	if slug == "" {
		return nil, fmt.Errorf("could not derive valid goal slug from %q", rawSlug)
	}
	if title == "" {
		title = slugToTitle(slug)
	}

	if explicitSlug {
		if fileExists(filepath.Join(rootDir, "goals", slug, "goal.md")) {
			return nil, fmt.Errorf("goal %q already exists in goals/%s", slug, slug)
		}
	} else {
		base := slug
		for idx := 1; fileExists(filepath.Join(rootDir, "goals", slug, "goal.md")); idx++ {
			slug = fmt.Sprintf("%s-%d", base, idx)
		}
	}

	files := cleanTouchFiles(params.FilesToTouch)
	if len(files) == 0 {
		files = detectDirtyRepoFiles(rootDir)
	}
	if len(files) == 0 {
		files = []string{"AGENTS.md"}
	}

	created, err := CreateGoal(CreateGoalParams{
		RootDir:      rootDir,
		Slug:         slug,
		Title:        title,
		Description:  fmt.Sprintf("Ad-hoc session objective: %s. Requires evidence.md (Verdict: PASS) or --auto-run before closure.", title),
		Tier:         "immediate",
		Shape:        "ship",
		FilesToTouch: files,
		Tasks: []string{
			"Complete implementation for " + title,
			"Verify tests and write goals/" + slug + "/evidence.md with Verdict: PASS",
		},
	})
	if err != nil {
		return nil, err
	}

	agent := strings.TrimSpace(params.Agent)
	if agent == "" {
		agent = "agent"
	}
	note := strings.TrimSpace(params.Note)
	if note == "" {
		note = "Adopted session objective: " + title
	}
	sessID := strings.TrimSpace(params.SessionID)
	var cl *GoalClaim
	if sessID != "" {
		focused, fErr := FocusGoal(rootDir, slug, agent, note, sessID, true)
		if fErr != nil {
			return nil, fmt.Errorf("goal created in goals/%s, focus failed: %w", slug, fErr)
		}
		cl = focused
	} else {
		claimed, cErr := ClaimGoalWithSession(rootDir, slug, agent, note, "", false)
		if cErr != nil {
			return nil, fmt.Errorf("goal created in goals/%s, claim failed: %w", slug, cErr)
		}
		cl = claimed
	}

	return &AdoptResult{
		Slug:    slug,
		Title:   title,
		GoalDir: filepath.Join(rootDir, "goals", slug),
		Goal:    created,
		Claim:   cl,
	}, nil
}

func cleanTouchFiles(in []string) []string {
	var out []string
	seen := make(map[string]bool, len(in))
	for _, f := range in {
		f = strings.TrimSpace(f)
		if f == "" || seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
	}
	return out
}

func detectDirtyRepoFiles(rootDir string) []string {
	out, err := exec.Command("git", "-C", rootDir, "status", "--porcelain").Output()
	if err != nil {
		return nil
	}
	var files []string
	seen := make(map[string]bool)
	for _, line := range strings.Split(string(out), "\n") {
		if len(line) < 4 {
			continue
		}
		path := strings.TrimSpace(line[3:])
		if idx := strings.Index(path, " -> "); idx != -1 {
			path = strings.TrimSpace(path[idx+4:])
		}
		path = strings.Trim(path, `"`)
		if path != "" && !strings.HasPrefix(path, "goals/") && !seen[path] {
			seen[path] = true
			files = append(files, path)
		}
		if len(files) >= 12 {
			break
		}
	}
	return files
}
