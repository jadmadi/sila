package mcp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jadmadi/sila/internal/goals"
	"github.com/jadmadi/sila/internal/store"
)

func dirHasGoals(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	fi, err := os.Stat(filepath.Join(dir, "goals"))
	return err == nil && fi.IsDir()
}

func countGoalsDirs(dir string) int {
	entries, err := os.ReadDir(filepath.Join(dir, "goals"))
	if err != nil {
		return 0
	}
	count := 0
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if goals.FileExists(filepath.Join(dir, "goals", e.Name(), "goal.md")) {
			count++
		}
	}
	return count
}

func (s *Server) discoverUIProjects() []uiProjectEntry {
	out := []uiProjectEntry{}
	if s.store == nil {
		return out
	}
	projects, err := s.store.Projects()
	if err != nil {
		return out
	}
	seen := make(map[string]bool)
	for _, p := range projects {
		dir := strings.TrimSpace(p.Path)
		if dir == "" || !dirHasGoals(dir) {
			continue
		}
		realDir, err := filepath.EvalSymlinks(dir)
		if err != nil {
			realDir = filepath.Clean(dir)
		}
		if seen[realDir] {
			continue
		}
		seen[realDir] = true
		out = append(out, uiProjectEntry{
			ID:         p.ID,
			Path:       dir,
			GoalsCount: countGoalsDirs(dir),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].GoalsCount != out[j].GoalsCount {
			return out[i].GoalsCount > out[j].GoalsCount
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (s *Server) resolveUIProjectDir(requested string, projects []uiProjectEntry) (string, error) {
	req := strings.TrimSpace(requested)
	if req != "" {
		dir, err := s.resolveTargetProjectDir(req)
		if err != nil {
			return "", err
		}
		if fi, statErr := os.Stat(dir); statErr != nil || !fi.IsDir() {
			return "", fmt.Errorf("project directory not found: %s", req)
		}
		if resolved := matchGoalDir(dir); resolved != "" {
			return resolved, nil
		}
		return dir, nil
	}
	if dir, err := s.resolveTargetProjectDir(""); err == nil {
		if resolved := matchGoalDir(dir); resolved != "" {
			return resolved, nil
		}
	}
	if active := s.resolveActiveSessionProjectDir(projects); active != "" {
		return active, nil
	}
	if len(projects) > 0 {
		return projects[0].Path, nil
	}
	return "", nil
}

func matchGoalDir(candidate string) string {
	candidate = strings.TrimSpace(candidate)
	if candidate == "" {
		return ""
	}
	clean := filepath.Clean(candidate)
	if dirHasGoals(clean) {
		return clean
	}
	if identity, err := store.ResolveWorkspaceIdentity(clean); err == nil && identity.ActiveDir != "" {
		activeClean := filepath.Clean(identity.ActiveDir)
		if dirHasGoals(activeClean) {
			return activeClean
		}
	}
	cliChild := filepath.Join(clean, "cli")
	if dirHasGoals(cliChild) {
		return cliChild
	}
	return ""
}

func (s *Server) resolveActiveSessionProjectDir(projects []uiProjectEntry) string {
	if s.store == nil {
		return ""
	}
	matchByID := func(projectID string) string {
		id := strings.TrimSpace(projectID)
		if id == "" || id == "no-project" || id == "default" {
			return ""
		}
		for _, p := range projects {
			if strings.EqualFold(p.ID, id) {
				if resolved := matchGoalDir(p.Path); resolved != "" {
					return resolved
				}
			}
		}
		if p, err := s.store.ResolveProject(id); err == nil && p.Path != "" {
			if resolved := matchGoalDir(p.Path); resolved != "" {
				return resolved
			}
		}
		return ""
	}

	// 1. Newest tracked agent session (Antigravity / Claude / Codex hooks update last_seen_at every turn).
	if sessions, err := s.store.ListAgentSessions("", time.Time{}, 15); err == nil {
		for _, sess := range sessions {
			if resolved := matchGoalDir(sess.Cwd); resolved != "" {
				return resolved
			}
			if resolved := matchByID(sess.ProjectID); resolved != "" {
				return resolved
			}
		}
	}

	// 2. Fall back to the most recent handoff project.
	if handoffs, err := s.store.ListHandoffs(context.Background(), "", "all", 10); err == nil {
		for _, h := range handoffs {
			if resolved := matchByID(h.ProjectID); resolved != "" {
				return resolved
			}
		}
	}
	return ""
}
