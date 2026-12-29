package mcp

import (
	"context"
	"encoding/json"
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

func (s *Server) handleOpenOrLoadGoalsBoard(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		ProjectDir string `json:"project_dir"`
		InitialTab string `json:"initial_tab"`
		BindToken  string `json:"bind_token"`
		BindError  string `json:"bind_error"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	token := strings.TrimSpace(args.BindToken)
	if token != "" && strings.TrimSpace(args.BindError) != "" {
		if err := s.bindStore().Fail(token, args.BindError); err != nil {
			s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
			return
		}
		s.sendUIToolResult(req.ID, map[string]any{
			"status":     "bind_rejected",
			"bind_error": strings.TrimSpace(args.BindError),
		}, fmt.Sprintf("Bind rejected: %s", strings.TrimSpace(args.BindError)))
		return
	}
	payload, summary := s.buildUIBoardPayload(args.ProjectDir, args.InitialTab)
	if token != "" {
		boundDir := strings.TrimSpace(args.ProjectDir)
		if payload.Board != nil && payload.Board.ProjectDir != "" {
			boundDir = payload.Board.ProjectDir
		}
		if err := s.bindStore().Fulfill(token, boundDir); err != nil {
			s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
			return
		}
	}
	s.sendUIToolResult(req.ID, payload, summary)
}

func (s *Server) handleOpenSilaFileUI(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		File struct {
			Name        string `json:"name"`
			ResourceURI string `json:"resourceUri"`
		} `json:"file"`
	}
	if len(rawArgs) > 0 {
		_ = json.Unmarshal(rawArgs, &args)
	}
	name := strings.TrimSpace(args.File.Name)
	uri := strings.TrimSpace(args.File.ResourceURI)
	if name == "" && uri != "" {
		name = filepath.Base(uri)
	}
	if name == "" {
		name = "pack.sila"
	}
	s.sendUIToolResult(req.ID, map[string]any{
		"file": map[string]any{
			"name":        name,
			"resourceUri": uri,
		},
	}, fmt.Sprintf("Opened Sila Pack Viewer for %s.", name))
}

func uiResourceMeta() map[string]any {
	return map[string]any{
		"ui": map[string]any{
			"prefersBorder": false,
		},
	}
}

func uiCardResourceMeta() map[string]any {
	return map[string]any{
		"ui": map[string]any{
			"prefersBorder": false,
		},
		"com.google.antigravity/ui": map[string]any{
			"scrollable": false,
		},
	}
}

func uiResourceMetaForURI(uri string) map[string]any {
	if uri == uiCardResourceURI {
		return uiCardResourceMeta()
	}
	return uiResourceMeta()
}

func uiResourceContents(uri, html string) map[string]any {
	return map[string]any{
		"contents": []map[string]any{{
			"uri":      uri,
			"mimeType": uiResourceMIME,
			"text":     html,
			"_meta":    uiResourceMetaForURI(uri),
		}},
	}
}

func readUIResourceHTML(uri string) (string, error) {
	var filename string
	switch uri {
	case uiGoalsResourceURI:
		filename = "goals.html"
	case uiCardResourceURI:
		filename = "card.html"
	case uiFileResourceURI:
		filename = "file.html"
	default:
		return "", fmt.Errorf("unknown UI resource %q", uri)
	}
	if overrideDir := strings.TrimSpace(os.Getenv("SILA_UI_DIR")); overrideDir != "" {
		overridePath := filepath.Join(overrideDir, filename)
		data, err := os.ReadFile(overridePath)
		if err == nil && len(data) > 0 {
			return string(data), nil
		}
	}
	data, err := uiAssetsFS.ReadFile("ui/" + filename)
	if err != nil {
		return "", err
	}
	return string(data), nil
}
