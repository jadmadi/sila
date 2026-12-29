package mcp

import (
	"embed"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jadmadi/sila/internal/goals"
	"github.com/jadmadi/sila/internal/store"
)

//go:embed ui/goals.html ui/card.html
var uiAssetsFS embed.FS

const (
	uiResourceMIME       = "text/html;profile=mcp-app"
	uiGoalsResourceURI   = "ui://sila/goals.html"
	uiCardResourceURI    = "ui://sila/card.html"
	maxUIStructuredBytes = 512 * 1024
	maxUICardBytes       = 128 * 1024
	uiPortfolioCacheTTL  = 30 * time.Second
)

type uiPortfolioCache struct {
	fetchedAt time.Time
	payload   *uiPortfolioSummary
}

type uiProjectEntry struct {
	ID         string `json:"id"`
	Path       string `json:"path"`
	GoalsCount int    `json:"goals_count"`
}

type uiGoalItem struct {
	Slug               string           `json:"slug"`
	Title              string           `json:"title"`
	Description        string           `json:"description,omitempty"`
	Status             string           `json:"status"`
	VerificationStatus string           `json:"verification_status,omitempty"`
	ClaimedBy          string           `json:"claimed_by,omitempty"`
	Blocked            bool             `json:"blocked"`
	BlockedReason      string           `json:"blocked_reason,omitempty"`
	DependsOn          []string         `json:"depends_on"`
	UnmetDeps          []string         `json:"unmet_dependencies"`
	DownstreamSlugs    []string         `json:"downstream_slugs"`
	Sequence           int              `json:"sequence,omitempty"`
	Tier               string           `json:"tier,omitempty"`
	Shape              string           `json:"shape,omitempty"`
	StateLabel         string           `json:"state_label,omitempty"`
	FilesToTouch       []string         `json:"files_to_touch"`
	TasksTotal         int              `json:"tasks_total"`
	TasksMet           int              `json:"tasks_met"`
	Tasks              []goals.GoalTask `json:"tasks"`
	DoneConditions     []string         `json:"done_conditions,omitempty"`
	Invariants         []string         `json:"invariants,omitempty"`
	LaunchCmd          string           `json:"launch_cmd,omitempty"`
	GoalMdPath         string           `json:"goal_md_path,omitempty"`
	PlanMdPath         string           `json:"plan_md_path,omitempty"`
	FactsMdPath        string           `json:"facts_md_path,omitempty"`
}

type uiBoard struct {
	Project          string       `json:"project"`
	ProjectDir       string       `json:"project_dir"`
	Total            int          `json:"total"`
	ReadyCount       int          `json:"ready_count"`
	ClaimedCount     int          `json:"claimed_count"`
	BlockedCount     int          `json:"blocked_count"`
	ImplementedCount int          `json:"implemented_count"`
	ArchivedCount    int          `json:"archived_count"`
	TotalTasks       int          `json:"total_tasks"`
	CompletedTasks   int          `json:"completed_tasks"`
	Goals            []uiGoalItem `json:"goals"`
}

type uiBoardPayload struct {
	UpdatedAt  string           `json:"updated_at"`
	SilaBin    string           `json:"sila_bin,omitempty"`
	InitialTab string           `json:"initial_tab,omitempty"`
	Error      string           `json:"error,omitempty"`
	Projects   []uiProjectEntry `json:"projects"`
	Board      *uiBoard         `json:"board,omitempty"`
}

type uiPortfolioProject struct {
	Project       string  `json:"project"`
	ProjectDir    string  `json:"project_dir"`
	Total         int     `json:"total"`
	Done          int     `json:"done"`
	Ready         int     `json:"ready"`
	WIP           int     `json:"wip"`
	Blocked       int     `json:"blocked"`
	CompletionPct float64 `json:"completion_pct"`
}

type uiPortfolioSummary struct {
	TotalProjects int                  `json:"total_projects"`
	TotalGoals    int                  `json:"total_goals"`
	ReadyCount    int                  `json:"ready_count"`
	WIPCount      int                  `json:"wip_count"`
	BlockedCount  int                  `json:"blocked_count"`
	CompletionPct float64              `json:"completion_pct"`
	Projects      []uiPortfolioProject `json:"projects"`
}

func uiResourceMeta() map[string]any {
	return map[string]any{
		"ui": map[string]any{
			"prefersBorder": false,
		},
	}
}

func uiResourceContents(uri, html string) map[string]any {
	return map[string]any{
		"contents": []map[string]any{{
			"uri":      uri,
			"mimeType": uiResourceMIME,
			"text":     html,
			"_meta":    uiResourceMeta(),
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

func isUIToolName(name string) bool {
	switch name {
	case "open_goals_board",
		"load_project_goals",
		"get_goal_detail",
		"toggle_goal_task",
		"goal_action",
		"load_portfolio",
		"show_recall_card",
		"ui_search_memory",
		"ui_memory_feedback",
		"ui_memory_capture",
		"ui_memory_lifecycle",
		"ui_import_memories",
		"ui_capture_pause",
		"show_blast_radius_card",
		"ui_graph_and_drift",
		"ui_reconcile_drift",
		"show_gate_card",
		"show_handoff_card",
		"ui_load_handoffs",
		"ui_handoff_action",
		"ui_approval_action",
		"ui_load_decisions",
		"ui_decision_action",
		"ui_load_health_and_gates",
		"ui_goal_audit_and_squad",
		"ui_load_fleet_and_upstreams",
		"ui_toggle_upstream",
		"ui_skills_catalog",
		"ui_skill_scan_and_apply",
		"ui_edge_mailbox",
		"ui_send_feedback":
		return true
	default:
		return false
	}
}

func appOnlyMeta() map[string]any {
	return map[string]any{
		"ui": map[string]any{
			"visibility": []string{"app"},
		},
	}
}

func (s *Server) uiToolDefinitions() []Tool {
	tools := []Tool{
		{
			Name:        "open_goals_board",
			Title:       "Sila Goals",
			Description: "Open the interactive Sila Goals Command Center with goals, tasks, dependency DAG, and portfolio views.",
			Category:    ToolCategoryRead,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"project_dir": {Type: "string", Description: "Optional repository directory containing goals/"},
					"initial_tab": {Type: "string", Description: "Optional initial tab: goals, handoffs, memory, gates"},
				},
			},
			Meta: map[string]any{
				"ui": map[string]any{
					"resourceUri": uiGoalsResourceURI,
				},
				"com.google.antigravity/ui": map[string]any{
					"entrypoints": []map[string]any{
						{"type": "aux_pane", "title": "Sila Goals", "tabKey": "resourceUri"},
						{"type": "global", "title": "Sila Goals"},
					},
				},
			},
		},
		{
			Name:        "load_project_goals",
			Title:       "Load Project Goals",
			Description: "App-only: load the goals board for a project directory.",
			Category:    ToolCategoryRead,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"project_dir": {Type: "string", Description: "Repository directory path"},
					"initial_tab": {Type: "string", Description: "Optional initial tab"},
				},
			},
			Meta: appOnlyMeta(),
		},
		{
			Name:        "get_goal_detail",
			Title:       "Get Goal Detail",
			Description: "App-only: load full task checklist, done conditions, invariants, and file paths for a single goal.",
			Category:    ToolCategoryRead,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"project_dir": {Type: "string", Description: "Repository directory path"},
					"slug":        {Type: "string", Description: "Goal slug"},
				},
				Required: []string{"slug"},
			},
			Meta: appOnlyMeta(),
		},
		{
			Name:        "toggle_goal_task",
			Title:       "Toggle Goal Task",
			Description: "App-only: check or uncheck a 1-based task index inside a goal's plan.md.",
			Category:    ToolCategoryCollab,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"project_dir": {Type: "string", Description: "Repository directory path"},
					"slug":        {Type: "string", Description: "Goal slug"},
					"index":       {Type: "integer", Description: "1-based task index"},
					"completed":   {Type: "boolean", Description: "Desired completion state"},
				},
				Required: []string{"slug", "index"},
			},
			Meta: appOnlyMeta(),
		},
		{
			Name:        "goal_action",
			Title:       "Goal Action",
			Description: "App-only: execute claim, release, report, archive, or create on a goal.",
			Category:    ToolCategoryCollab,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"project_dir": {Type: "string", Description: "Repository directory path"},
					"action":      {Type: "string", Description: "Action: claim, release, report, archive, create"},
					"slug":        {Type: "string", Description: "Goal slug"},
					"note":        {Type: "string", Description: "Progress note (for report/claim)"},
					"agent":       {Type: "string", Description: "Agent identity (optional)"},
					"title":       {Type: "string", Description: "Goal title (for create)"},
					"description": {Type: "string", Description: "Goal description (for create)"},
					"files":       {Type: "string", Description: "Comma-separated target files (for create)"},
					"depends_on":  {Type: "string", Description: "Comma-separated dependency slugs (for create)"},
				},
				Required: []string{"action"},
			},
			Meta: appOnlyMeta(),
		},
		{
			Name:        "load_portfolio",
			Title:       "Load Goals Portfolio",
			Description: "App-only: scan goals across all registered repositories (cached).",
			Category:    ToolCategoryRead,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"force": {Type: "boolean", Description: "Bypass 30s cache and rescan all projects"},
				},
			},
			Meta: appOnlyMeta(),
		},
	}
	tools = append(tools, s.uiMemoryToolDefinitions()...)
	tools = append(tools, s.uiGraphToolDefinitions()...)
	tools = append(tools, s.uiGovernanceToolDefinitions()...)
	tools = append(tools, s.uiFleetToolDefinitions()...)
	tools = append(tools, s.uiEcosystemToolDefinitions()...)
	return tools
}

func validateUIGoalSlug(raw string) (string, error) {
	slug := strings.TrimSpace(raw)
	if slug == "" {
		return "", fmt.Errorf("goal slug is required")
	}
	if strings.Contains(slug, "..") || strings.ContainsAny(slug, `/\`) || strings.ContainsRune(slug, 0) {
		return "", fmt.Errorf("invalid goal slug %q: path separators and '..' are not allowed", raw)
	}
	return slug, nil
}

func capUIStructuredPayload(structured any) any {
	if structured == nil {
		return nil
	}
	raw, err := json.Marshal(structured)
	if err != nil || len(raw) <= maxUIStructuredBytes {
		return structured
	}
	// If it's a uiBoardPayload, strip per-goal task arrays from list items first
	// (details remain lazily loaded via get_goal_detail).
	if bp, ok := structured.(*uiBoardPayload); ok && bp != nil && bp.Board != nil {
		trimmed := *bp
		boardCopy := *bp.Board
		goalsCopy := make([]uiGoalItem, len(bp.Board.Goals))
		for i, g := range bp.Board.Goals {
			g.Tasks = []goals.GoalTask{}
			g.DoneConditions = nil
			g.Invariants = nil
			goalsCopy[i] = g
		}
		boardCopy.Goals = goalsCopy
		trimmed.Board = &boardCopy
		if raw2, err2 := json.Marshal(&trimmed); err2 == nil && len(raw2) <= maxUIStructuredBytes {
			return &trimmed
		}
		// Still oversized: bound goal count to fit budget safely.
		for limit := len(goalsCopy) / 2; limit > 0; limit /= 2 {
			boardCopy.Goals = goalsCopy[:limit]
			if raw3, err3 := json.Marshal(&trimmed); err3 == nil && len(raw3) <= maxUIStructuredBytes {
				return &trimmed
			}
		}
	}
	return map[string]any{
		"truncated":      true,
		"original_bytes": len(raw),
		"max_bytes":      maxUIStructuredBytes,
	}
}

func (s *Server) sendUIToolResult(id any, structured any, text string) {
	s.mu.Lock()
	if s.currentSentryWarning != "" {
		text = s.currentSentryWarning + "\n\n" + text
		s.currentSentryWarning = ""
	}
	s.mu.Unlock()
	capped := capUIStructuredPayload(structured)
	s.sendResult(id, map[string]any{
		"content": []map[string]any{{
			"type": "text",
			"text": text,
		}},
		"structuredContent": capped,
	})
}

func (s *Server) sendUIToolError(id any, structured any, text string) {
	s.mu.Lock()
	s.lastToolError = true
	if s.currentSentryWarning != "" {
		text = s.currentSentryWarning + "\n\n" + text
		s.currentSentryWarning = ""
	}
	s.mu.Unlock()
	capped := capUIStructuredPayload(structured)
	s.sendResult(id, map[string]any{
		"content": []map[string]any{{
			"type": "text",
			"text": text,
		}},
		"isError":           true,
		"structuredContent": capped,
	})
}

func (s *Server) handleUIToolCall(req JSONRPCRequest, name string, rawArgs json.RawMessage) {
	switch name {
	case "open_goals_board", "load_project_goals":
		s.handleOpenOrLoadGoalsBoard(req, rawArgs)
	case "get_goal_detail":
		s.handleGetGoalDetailUI(req, rawArgs)
	case "toggle_goal_task":
		s.handleToggleGoalTaskUI(req, rawArgs)
	case "goal_action":
		s.handleGoalActionUI(req, rawArgs)
	case "load_portfolio":
		s.handleLoadPortfolioUI(req, rawArgs)
	default:
		if s.handleUIMemoryToolCall(req, name, rawArgs) {
			return
		}
		if s.handleUIGraphToolCall(req, name, rawArgs) {
			return
		}
		if s.handleUIGovernanceToolCall(req, name, rawArgs) {
			return
		}
		if s.handleUIFleetToolCall(req, name, rawArgs) {
			return
		}
		if s.handleUIEcosystemToolCall(req, name, rawArgs) {
			return
		}
		s.sendError(req.ID, -32601, "Tool not found", fmt.Sprintf("Unknown UI tool %q", name))
	}
}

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
		return dir, nil
	}
	if dir, err := s.resolveTargetProjectDir(""); err == nil && dirHasGoals(dir) {
		return dir, nil
	}
	if len(projects) > 0 {
		return projects[0].Path, nil
	}
	return "", nil
}

func buildDownstreamMap(all []goals.Goal) map[string][]string {
	down := make(map[string][]string, len(all))
	for _, g := range all {
		for _, dep := range g.DependsOn {
			dep = strings.TrimSpace(dep)
			if dep == "" {
				continue
			}
			down[dep] = append(down[dep], g.Slug)
		}
	}
	for k := range down {
		sort.Strings(down[k])
	}
	return down
}

func goalClaimedBy(g *goals.Goal) string {
	if g == nil || g.Claim == nil {
		return ""
	}
	if strings.TrimSpace(g.Claim.Agent) != "" {
		return g.Claim.Agent
	}
	return g.Claim.ClaimedBy
}

func toUIGoalItem(rootDir string, g goals.Goal, downstream map[string][]string, includeTasks bool) uiGoalItem {
	deps := g.DependsOn
	if deps == nil {
		deps = []string{}
	}
	unmet := g.UnmetDeps
	if unmet == nil {
		unmet = []string{}
	}
	down := downstream[g.Slug]
	if down == nil {
		down = []string{}
	}
	files := g.FilesToTouch
	if files == nil {
		files = []string{}
	}
	goalDir := filepath.Join(rootDir, "goals", g.Slug)
	item := uiGoalItem{
		Slug:               g.Slug,
		Title:              g.Title,
		Description:        g.Description,
		Status:             g.Status,
		VerificationStatus: g.VerificationStatus,
		ClaimedBy:          goalClaimedBy(&g),
		Blocked:            g.Blocked,
		BlockedReason:      g.BlockedReason,
		DependsOn:          deps,
		UnmetDeps:          unmet,
		DownstreamSlugs:    down,
		Sequence:           g.Sequence,
		Tier:               g.Tier,
		Shape:              g.Shape,
		StateLabel:         g.StateLabel,
		FilesToTouch:       files,
		TasksTotal:         g.TasksTotal,
		TasksMet:           g.TasksMet,
		Tasks:              []goals.GoalTask{},
		LaunchCmd:          g.LaunchCmd,
	}
	if g.HasGoalMd {
		item.GoalMdPath = filepath.Join(goalDir, "goal.md")
	}
	if g.HasPlanMd {
		item.PlanMdPath = filepath.Join(goalDir, "plan.md")
	}
	if g.HasFactsMd {
		item.FactsMdPath = filepath.Join(goalDir, "facts.md")
	}
	if includeTasks && g.HasPlanMd {
		if tasks, err := goals.GetGoalTasks(rootDir, g.Slug); err == nil && len(tasks) > 0 {
			item.Tasks = tasks
		}
	}
	return item
}

func (s *Server) buildUIBoard(dir string, includeTasks bool) (*uiBoard, error) {
	audit, err := goals.ScanGoalsReadOnly(dir)
	if err != nil {
		return nil, err
	}
	projName := audit.Project
	if projName == "" {
		if s.store != nil {
			projName = s.store.ProjectID(dir)
		} else {
			projName = store.ProjectID(dir)
		}
	}
	downstream := buildDownstreamMap(audit.Goals)
	items := make([]uiGoalItem, 0, len(audit.Goals))
	for i, g := range audit.Goals {
		// Populate inline tasks for top 30 goals so initial render is instant
		// while staying comfortably inside the 512 KiB structured payload cap.
		items = append(items, toUIGoalItem(dir, g, downstream, includeTasks && i < 30))
	}
	return &uiBoard{
		Project:          projName,
		ProjectDir:       dir,
		Total:            audit.Total,
		ReadyCount:       audit.ReadyCount,
		ClaimedCount:     audit.ClaimedCount,
		BlockedCount:     audit.BlockedCount,
		ImplementedCount: audit.ImplementedCount,
		ArchivedCount:    audit.ArchivedCount,
		TotalTasks:       audit.TotalTasks,
		CompletedTasks:   audit.CompletedTasks,
		Goals:            items,
	}, nil
}

func (s *Server) buildUIBoardPayload(projectDir, initialTab string) (*uiBoardPayload, string) {
	silaBin, _ := os.Executable()
	projects := s.discoverUIProjects()
	payload := &uiBoardPayload{
		UpdatedAt:  time.Now().UTC().Format(time.RFC3339),
		SilaBin:    silaBin,
		InitialTab: strings.TrimSpace(initialTab),
		Projects:   projects,
	}

	targetDir, err := s.resolveUIProjectDir(projectDir, projects)
	if err != nil {
		payload.Error = err.Error()
		return payload, fmt.Sprintf("Failed to resolve project directory: %v", err)
	}
	if targetDir == "" {
		payload.Error = "No Sila projects with a goals/ directory were found. Run 'sila goals create' in a repository first."
		return payload, payload.Error
	}

	// Ensure the resolved target directory appears in the project selector.
	found := false
	for _, p := range payload.Projects {
		if filepath.Clean(p.Path) == filepath.Clean(targetDir) {
			found = true
			break
		}
	}
	if !found && dirHasGoals(targetDir) {
		pid := store.ProjectID(targetDir)
		if s.store != nil {
			pid = s.store.ProjectID(targetDir)
		}
		payload.Projects = append([]uiProjectEntry{{
			ID:         pid,
			Path:       targetDir,
			GoalsCount: countGoalsDirs(targetDir),
		}}, payload.Projects...)
	}

	board, err := s.buildUIBoard(targetDir, true)
	if err != nil {
		payload.Error = err.Error()
		return payload, fmt.Sprintf("Failed to scan goals in %s: %v", targetDir, err)
	}
	payload.Board = board
	summary := fmt.Sprintf("Loaded %s: %d goals (%d ready, %d claimed, %d blocked, %d/%d tasks).",
		board.Project, board.Total, board.ReadyCount, board.ClaimedCount, board.BlockedCount, board.CompletedTasks, board.TotalTasks)
	return payload, summary
}

func (s *Server) handleOpenOrLoadGoalsBoard(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		ProjectDir string `json:"project_dir"`
		InitialTab string `json:"initial_tab"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	payload, summary := s.buildUIBoardPayload(args.ProjectDir, args.InitialTab)
	s.sendUIToolResult(req.ID, payload, summary)
}

func (s *Server) loadUIGoalDetail(dir, slug string) (*uiGoalItem, error) {
	audit, err := goals.ScanGoalsReadOnly(dir)
	if err != nil {
		return nil, err
	}
	downstream := buildDownstreamMap(audit.Goals)
	var matched *goals.Goal
	for i := range audit.Goals {
		if audit.Goals[i].Slug == slug {
			matched = &audit.Goals[i]
			break
		}
	}
	if matched == nil {
		return nil, fmt.Errorf("goal %q not found in %s", slug, dir)
	}
	view, err := goals.BuildGoalView(dir, matched)
	if err != nil {
		return nil, err
	}
	item := toUIGoalItem(dir, *matched, downstream, false)
	if view.Tasks != nil {
		item.Tasks = view.Tasks
	}
	item.TasksTotal = view.TasksTotal
	item.TasksMet = view.TasksMet
	item.DoneConditions = view.DoneConditions
	item.Invariants = view.Invariants
	if view.GoalMdPath != "" {
		item.GoalMdPath = view.GoalMdPath
	}
	if view.PlanMdPath != "" {
		item.PlanMdPath = view.PlanMdPath
	}
	if view.FactsMdPath != "" {
		item.FactsMdPath = view.FactsMdPath
	}
	return &item, nil
}

func (s *Server) handleGetGoalDetailUI(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		ProjectDir string `json:"project_dir"`
		Slug       string `json:"slug"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	slug, err := validateUIGoalSlug(args.Slug)
	if err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}
	projects := s.discoverUIProjects()
	dir, err := s.resolveUIProjectDir(args.ProjectDir, projects)
	if err != nil || dir == "" {
		msg := "project directory not found"
		if err != nil {
			msg = err.Error()
		}
		s.sendUIToolError(req.ID, map[string]any{"error": msg}, msg)
		return
	}
	detail, err := s.loadUIGoalDetail(dir, slug)
	if err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}
	s.sendUIToolResult(req.ID, detail, fmt.Sprintf("Goal %s: %d/%d tasks complete.", detail.Slug, detail.TasksMet, detail.TasksTotal))
}

func (s *Server) handleToggleGoalTaskUI(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		ProjectDir string `json:"project_dir"`
		Slug       string `json:"slug"`
		Index      int    `json:"index"`
		Completed  bool   `json:"completed"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	slug, err := validateUIGoalSlug(args.Slug)
	if err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}
	if args.Index <= 0 {
		msg := fmt.Sprintf("invalid task index %d: must be >= 1", args.Index)
		s.sendUIToolError(req.ID, map[string]any{"error": msg}, msg)
		return
	}
	projects := s.discoverUIProjects()
	dir, err := s.resolveUIProjectDir(args.ProjectDir, projects)
	if err != nil || dir == "" {
		msg := "project directory not found"
		if err != nil {
			msg = err.Error()
		}
		s.sendUIToolError(req.ID, map[string]any{"error": msg}, msg)
		return
	}
	task, err := goals.ToggleGoalTask(dir, slug, args.Index, args.Completed)
	if err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}
	s.invalidatePortfolioCache()
	board, _ := s.buildUIBoard(dir, true)
	detail, _ := s.loadUIGoalDetail(dir, slug)
	verb := "reopened"
	if args.Completed {
		verb = "completed"
	}
	s.sendUIToolResult(req.ID, map[string]any{
		"task":  task,
		"goal":  detail,
		"board": board,
	}, fmt.Sprintf("Task #%d on %s %s.", args.Index, slug, verb))
}

func splitCSV(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func (s *Server) handleGoalActionUI(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		ProjectDir  string `json:"project_dir"`
		Action      string `json:"action"`
		Slug        string `json:"slug"`
		Note        string `json:"note"`
		Agent       string `json:"agent"`
		Title       string `json:"title"`
		Description string `json:"description"`
		Files       string `json:"files"`
		DependsOn   string `json:"depends_on"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		s.sendUIToolError(req.ID, map[string]any{"error": "action is required"}, "action is required")
		return
	}
	projects := s.discoverUIProjects()
	dir, err := s.resolveUIProjectDir(args.ProjectDir, projects)
	if err != nil || dir == "" {
		msg := "project directory not found"
		if err != nil {
			msg = err.Error()
		}
		s.sendUIToolError(req.ID, map[string]any{"error": msg}, msg)
		return
	}

	slug, err := validateUIGoalSlug(args.Slug)
	if err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}

	var msg string
	switch action {
	case "claim":
		agent := strings.TrimSpace(args.Agent)
		if agent == "" {
			agent = s.effectiveAgent()
		}
		if agent == "" {
			agent = "antigravity"
		}
		if _, err := goals.ClaimGoal(dir, slug, agent, strings.TrimSpace(args.Note), false); err != nil {
			s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
			return
		}
		msg = fmt.Sprintf("Claimed goal %s as %s.", slug, agent)
	case "release":
		if err := goals.ReleaseGoal(dir, slug); err != nil {
			s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
			return
		}
		msg = fmt.Sprintf("Released goal %s.", slug)
	case "report":
		note := strings.TrimSpace(args.Note)
		if note == "" {
			s.sendUIToolError(req.ID, map[string]any{"error": "note is required for report"}, "note is required for report")
			return
		}
		if _, err := goals.ReportGoal(dir, slug, note, ""); err != nil {
			s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
			return
		}
		msg = fmt.Sprintf("Logged progress note on %s.", slug)
	case "archive":
		if _, err := goals.ArchiveGoals(dir, []string{slug}, false); err != nil {
			s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
			return
		}
		msg = fmt.Sprintf("Archived goal %s.", slug)
	case "create":
		files := splitCSV(args.Files)
		if len(files) == 0 {
			s.sendUIToolError(req.ID, map[string]any{"error": "files is required to create a goal"}, "files is required to create a goal")
			return
		}
		deps := splitCSV(args.DependsOn)
		for _, dep := range deps {
			if _, depErr := validateUIGoalSlug(dep); depErr != nil {
				s.sendUIToolError(req.ID, map[string]any{"error": depErr.Error()}, depErr.Error())
				return
			}
		}
		indep := len(deps) == 0
		_, err := goals.CreateGoal(goals.CreateGoalParams{
			RootDir:      dir,
			Slug:         slug,
			Title:        strings.TrimSpace(args.Title),
			Description:  strings.TrimSpace(args.Description),
			FilesToTouch: files,
			DependsOn:    deps,
			Independent:  &indep,
		})
		if err != nil {
			s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
			return
		}
		msg = fmt.Sprintf("Created goal %s.", slug)
	default:
		errMsg := fmt.Sprintf("unsupported goal action %q", action)
		s.sendUIToolError(req.ID, map[string]any{"error": errMsg}, errMsg)
		return
	}

	s.invalidatePortfolioCache()
	payload, _ := s.buildUIBoardPayload(dir, "goals")
	s.sendUIToolResult(req.ID, map[string]any{
		"message": msg,
		"payload": payload,
	}, msg)
}

func (s *Server) invalidatePortfolioCache() {
	s.portfolioMu.Lock()
	s.portfolioCache = nil
	s.portfolioMu.Unlock()
}

func (s *Server) handleLoadPortfolioUI(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		Force bool `json:"force"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}

	s.portfolioMu.Lock()
	if !args.Force && s.portfolioCache != nil && time.Since(s.portfolioCache.fetchedAt) < uiPortfolioCacheTTL {
		cached := s.portfolioCache.payload
		s.portfolioMu.Unlock()
		s.sendUIToolResult(req.ID, map[string]any{
			"portfolio": cached,
			"cached":    true,
		}, fmt.Sprintf("Portfolio (cached): %d projects, %d goals (%.0f%% complete).", cached.TotalProjects, cached.TotalGoals, cached.CompletionPct))
		return
	}
	s.portfolioMu.Unlock()

	if s.store == nil {
		empty := &uiPortfolioSummary{Projects: []uiPortfolioProject{}}
		s.sendUIToolResult(req.ID, map[string]any{"portfolio": empty, "cached": false}, "Portfolio: 0 projects.")
		return
	}

	global, err := goals.ScanAllProjectsGoals(s.store)
	if err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}

	rows := make([]uiPortfolioProject, 0, len(global.Projects))
	totalDone := 0
	totalAll := 0
	for id, res := range global.Projects {
		if res == nil {
			continue
		}
		done := res.ImplementedCount + res.ArchivedCount
		tot := res.Total + res.ArchivedCount
		pct := 0.0
		if tot > 0 {
			pct = math.Round((float64(done) / float64(tot)) * 100)
		}
		totalDone += done
		totalAll += tot
		rows = append(rows, uiPortfolioProject{
			Project:       id,
			ProjectDir:    res.ProjectDir,
			Total:         tot,
			Done:          done,
			Ready:         res.ReadyCount,
			WIP:           res.ClaimedCount,
			Blocked:       res.BlockedCount,
			CompletionPct: pct,
		})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Total != rows[j].Total {
			return rows[i].Total > rows[j].Total
		}
		return rows[i].Project < rows[j].Project
	})
	overallPct := 0.0
	if totalAll > 0 {
		overallPct = math.Round((float64(totalDone) / float64(totalAll)) * 100)
	}
	summary := &uiPortfolioSummary{
		TotalProjects: len(rows),
		TotalGoals:    global.TotalGoals,
		ReadyCount:    global.ReadyCount,
		WIPCount:      global.ClaimedCount,
		BlockedCount:  global.BlockedCount,
		CompletionPct: overallPct,
		Projects:      rows,
	}

	s.portfolioMu.Lock()
	s.portfolioCache = &uiPortfolioCache{
		fetchedAt: time.Now(),
		payload:   summary,
	}
	s.portfolioMu.Unlock()

	s.sendUIToolResult(req.ID, map[string]any{
		"portfolio": summary,
		"cached":    false,
	}, fmt.Sprintf("Portfolio: %d projects, %d goals (%.0f%% complete).", summary.TotalProjects, summary.TotalGoals, summary.CompletionPct))
}
