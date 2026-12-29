package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/jadmadi/sila/internal/agents"
	"github.com/jadmadi/sila/internal/assess"
	"github.com/jadmadi/sila/internal/clean"
	"github.com/jadmadi/sila/internal/dream"
	"github.com/jadmadi/sila/internal/gate"
	"github.com/jadmadi/sila/internal/loaders"
	"github.com/jadmadi/sila/internal/store"
)

const (
	maxUIHandoffCardRows  = 8
	maxUIHandoffBoardRows = 40
	maxUIApprovalsRows    = 20
	maxUIDecisionsRows    = 30
)

func (s *Server) uiGovernanceToolDefinitions() []Tool {
	return []Tool{
		{
			Name:        "show_gate_card",
			Title:       "Sila Gate Card",
			Description: "Render an inline MCP App card showing Sila quality gate, scar-tissue, or report-card check results.",
			Category:    ToolCategoryRead,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"project_dir": {Type: "string", Description: "Optional repository directory path"},
					"mode":        {Type: "string", Description: "Gate mode: pre-commit, scoped, scar-tissue, or report-card"},
				},
			},
			Meta: map[string]any{
				"ui": map[string]any{
					"resourceUri": uiCardResourceURI,
				},
				"ui/resourceUri": uiCardResourceURI,
			},
		},
		{
			Name:        "show_handoff_card",
			Title:       "Sila Handoffs Card",
			Description: "Render an inline MCP App card listing up to 8 newest open handoffs with total count.",
			Category:    ToolCategoryRead,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"project_dir":  {Type: "string", Description: "Optional repository directory path"},
					"all_projects": {Type: "boolean", Description: "Include open handoffs across all projects"},
				},
			},
			Meta: map[string]any{
				"ui": map[string]any{
					"resourceUri": uiCardResourceURI,
				},
				"ui/resourceUri": uiCardResourceURI,
			},
		},
		{
			Name:        "ui_load_handoffs",
			Title:       "UI Load Handoffs & Approvals",
			Description: "App-only: load up to 40 open handoffs, 24h digest, harness sources, and pending human approvals.",
			Category:    ToolCategoryRead,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"project_dir": {Type: "string", Description: "Optional project directory"},
				},
			},
			Meta: appOnlyMeta(),
		},
		{
			Name:        "ui_handoff_action",
			Title:       "UI Handoff Action",
			Description: "App-only: resolve a handoff, resolve stale handoffs, or prune expired handoffs.",
			Category:    ToolCategoryCollab,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"project_dir": {Type: "string", Description: "Optional project directory"},
					"action":      {Type: "string", Description: "Action: resolve, resolve_stale, prune"},
					"id":          {Type: "string", Description: "Handoff ID (for action=resolve)"},
				},
				Required: []string{"action"},
			},
			Meta: appOnlyMeta(),
		},
		{
			Name:        "ui_approval_action",
			Title:       "UI Approval Action",
			Description: "App-only: approve or reject a pending human-in-the-loop approval request.",
			Category:    ToolCategoryCollab,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"id":       {Type: "string", Description: "Pending approval ID"},
					"decision": {Type: "string", Description: "Decision: approve or reject"},
					"reason":   {Type: "string", Description: "Decision rationale"},
				},
				Required: []string{"id", "decision"},
			},
			Meta: appOnlyMeta(),
		},
		{
			Name:        "ui_load_decisions",
			Title:       "UI Load Decisions & ADRs",
			Description: "App-only: load Decision Log (D#), MADR ADRs, and Vision Triage items.",
			Category:    ToolCategoryRead,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"project_dir": {Type: "string", Description: "Optional project directory"},
				},
			},
			Meta: appOnlyMeta(),
		},
		{
			Name:        "ui_decision_action",
			Title:       "UI Decision Action",
			Description: "App-only: create or resolve a decision (D#), or compile an ADR from a memo.",
			Category:    ToolCategoryCollab,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"project_dir": {Type: "string", Description: "Optional project directory"},
					"action":      {Type: "string", Description: "Action: create, resolve, adr_from_memo"},
					"id":          {Type: "string", Description: "Decision address/ID (for resolve)"},
					"title":       {Type: "string", Description: "Decision title (for create)"},
					"rationale":   {Type: "string", Description: "Rationale or resolution notes"},
					"choice":      {Type: "string", Description: "Chosen option (for resolve)"},
					"memo_id":     {Type: "string", Description: "Source memo/fact ID (for adr_from_memo)"},
				},
				Required: []string{"action"},
			},
			Meta: appOnlyMeta(),
		},
		{
			Name:        "ui_load_health_and_gates",
			Title:       "UI Health, Gates & Drift",
			Description: "App-only: load store health, repo-only cache clean preview/run, gate sentries, rule drift, and skill bloat.",
			Category:    ToolCategoryRead,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"project_dir":            {Type: "string", Description: "Optional project directory"},
					"run_gate":               {Type: "boolean", Description: "Execute the selected gate mode"},
					"gate_mode":              {Type: "string", Description: "Mode: pre-commit, scoped, scar-tissue, report-card, check"},
					"run_clean":              {Type: "boolean", Description: "Clean repo-only safe caches (--repo, never global/heavy)"},
					"check_rules_and_skills": {Type: "boolean", Description: "Include AGENTS.md rule drift and skill bloat audit"},
				},
			},
			Meta: appOnlyMeta(),
		},
	}
}

func (s *Server) handleUIGovernanceToolCall(req JSONRPCRequest, name string, rawArgs json.RawMessage) bool {
	switch name {
	case "show_gate_card":
		s.handleShowGateCardUI(req, rawArgs)
		return true
	case "show_handoff_card":
		s.handleShowHandoffCardUI(req, rawArgs)
		return true
	case "ui_load_handoffs":
		s.handleUILoadHandoffs(req, rawArgs)
		return true
	case "ui_handoff_action":
		s.handleUIHandoffAction(req, rawArgs)
		return true
	case "ui_approval_action":
		s.handleUIApprovalAction(req, rawArgs)
		return true
	case "ui_load_decisions":
		s.handleUILoadDecisions(req, rawArgs)
		return true
	case "ui_decision_action":
		s.handleUIDecisionAction(req, rawArgs)
		return true
	case "ui_load_health_and_gates":
		s.handleUILoadHealthAndGates(req, rawArgs)
		return true
	default:
		return false
	}
}

type uiGateCheck struct {
	Name       string `json:"name"`
	Status     string `json:"status"` // pass | fail | warn
	Detail     string `json:"detail"`
	DurationMS int64  `json:"duration_ms"`
}

type uiGateReceipt struct {
	Clean  bool          `json:"clean"`
	Tier   string        `json:"tier"`
	Checks []uiGateCheck `json:"checks"`
}

func validateUIGateMode(raw string, allowCheck bool) (string, error) {
	mode := strings.ToLower(strings.TrimSpace(raw))
	if mode == "" {
		return "pre-commit", nil
	}
	switch mode {
	case "pre-commit", "scoped", "scar-tissue", "report-card":
		return mode, nil
	case "check":
		if allowCheck {
			return mode, nil
		}
	}
	return "", fmt.Errorf("invalid gate_mode %q: allowed modes are pre-commit, scoped, scar-tissue, report-card%s", raw, func() string {
		if allowCheck {
			return ", check"
		}
		return ""
	}())
}

func (s *Server) runUIGateMode(ctx context.Context, projectID, repoDir, mode string) *uiGateReceipt {
	receipt := &uiGateReceipt{
		Clean:  true,
		Tier:   mode,
		Checks: []uiGateCheck{},
	}
	addCheck := func(name string, ok bool, detail string, d time.Duration) {
		st := "pass"
		if !ok {
			st = "fail"
			receipt.Clean = false
		}
		receipt.Checks = append(receipt.Checks, uiGateCheck{
			Name:       name,
			Status:     st,
			Detail:     truncateUIString(detail, 260),
			DurationMS: d.Milliseconds(),
		})
	}

	switch mode {
	case "scar-tissue":
		t0 := time.Now()
		rules := assess.CompileProjectRules(repoDir, s.store, projectID)
		rep, err := assess.AuditRepoDiff(ctx, repoDir, rules)
		if err != nil {
			addCheck("scar-tissue", false, err.Error(), time.Since(t0))
		} else {
			detail := fmt.Sprintf("%d rule(s), %d file(s) scanned, %d violation(s)", rep.TotalRules, rep.FilesScanned, len(rep.Violations))
			addCheck("scar-tissue", rep.Clean, detail, time.Since(t0))
		}

	case "report-card":
		t0 := time.Now()
		rc, err := assess.AuditReportCard(repoDir)
		if err != nil {
			addCheck("report-card", false, err.Error(), time.Since(t0))
		} else {
			addCheck("overall-grade", rc.Clean, fmt.Sprintf("Grade %s (%.1f/100 across %d files)", rc.Grade, rc.Score, rc.FilesScanned), time.Since(t0))
			for _, comp := range rc.Components {
				addCheck(comp.Name, comp.Passed, fmt.Sprintf("%.1f%% — %s", comp.Score, comp.Detail), 0)
			}
		}

	default:
		// pre-commit, scoped, check: fast deterministic in-process sentries
		t0 := time.Now()
		archRes := gate.RunArchSentry(gate.ArchSentryOptions{
			RepoRoot: repoDir,
			Store:    s.store,
		})
		archDetail := fmt.Sprintf("%d error(s), %d warning(s)", len(archRes.Errors), len(archRes.Warnings))
		if len(archRes.Errors) > 0 {
			archDetail = archRes.Errors[0]
		}
		addCheck("arch-sentry", archRes.Clean, archDetail, time.Since(t0))

		t1 := time.Now()
		rules := assess.CompileProjectRules(repoDir, s.store, projectID)
		stRep, stErr := assess.AuditRepoDiff(ctx, repoDir, rules)
		if stErr != nil {
			addCheck("scar-tissue", true, "skipped: "+stErr.Error(), time.Since(t1))
		} else {
			addCheck("scar-tissue", stRep.Clean, fmt.Sprintf("%d violation(s) across %d file(s)", len(stRep.Violations), stRep.FilesScanned), time.Since(t1))
		}

		if s.store != nil {
			t2 := time.Now()
			chain, err := s.store.VerifyChainExplained(projectID)
			if err != nil {
				addCheck("fact-ledger", false, err.Error(), time.Since(t2))
			} else {
				addCheck("fact-ledger", chain.Intact, fmt.Sprintf("%d/%d blocks verified (%d violations)", chain.VerifiedBlocks, chain.TotalBlocks, len(chain.Violations)), time.Since(t2))
			}
		}

		if mode == "scoped" || mode == "check" {
			t3 := time.Now()
			drift, err := agents.DetectDrift(repoDir, agents.CompileOptions{})
			if err != nil {
				addCheck("rule-drift", true, "skipped: "+err.Error(), time.Since(t3))
			} else {
				detail := "rules synchronized"
				if drift.HasDrift {
					detail = fmt.Sprintf("drift detected (%s)", drift.DriftKind)
				}
				addCheck("rule-drift", !drift.HasDrift, detail, time.Since(t3))
			}
		}
	}

	return receipt
}

func (s *Server) handleShowGateCardUI(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		ProjectDir string `json:"project_dir"`
		Mode       string `json:"mode"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	mode, err := validateUIGateMode(args.Mode, false)
	if err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}
	projectID, dir := s.resolveUIMemoryProject(args.ProjectDir)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	receipt := s.runUIGateMode(ctx, projectID, dir, mode)
	payload := map[string]any{
		"card_type":   "gate",
		"project_dir": dir,
		"mode":        mode,
		"clean":       receipt.Clean,
		"tier":        receipt.Tier,
		"checks":      receipt.Checks,
		"gate":        receipt,
	}
	verdict := "PASS"
	if !receipt.Clean {
		verdict = "FAIL"
	}
	s.sendUIToolResult(req.ID, payload, fmt.Sprintf("Gate card (%s): %s (%d checks).", mode, verdict, len(receipt.Checks)))
}

type uiHandoffRow struct {
	ID        string   `json:"id"`
	ProjectID string   `json:"project_id"`
	Branch    string   `json:"branch,omitempty"`
	Agent     string   `json:"agent,omitempty"`
	Status    string   `json:"status"`
	Summary   string   `json:"summary"`
	OpenItems []string `json:"open_items,omitempty"`
	CreatedAt string   `json:"created_at,omitempty"`
}

func (s *Server) queryOpenHandoffsBounded(ctx context.Context, projectSel string, limit int) ([]uiHandoffRow, int, error) {
	if s.store == nil {
		return []uiHandoffRow{}, 0, nil
	}
	var total int
	var countErr error
	if strings.TrimSpace(projectSel) == "" {
		countErr = s.store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM handoffs WHERE status IN ('open', 'pending')`).Scan(&total)
	} else {
		countErr = s.store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM handoffs WHERE project_id = ? AND status IN ('open', 'pending')`, projectSel).Scan(&total)
	}
	if countErr != nil {
		total = 0
	}

	rawRows, err := s.store.ListHandoffs(ctx, projectSel, "open", limit)
	if err != nil {
		return nil, 0, err
	}
	if total < len(rawRows) {
		total = len(rawRows)
	}
	rows := make([]uiHandoffRow, 0, len(rawRows))
	for i, h := range rawRows {
		if i >= limit {
			break
		}
		openItems := h.OpenItems
		if len(openItems) > 5 {
			openItems = openItems[:5]
		}
		rows = append(rows, uiHandoffRow{
			ID:        h.ID,
			ProjectID: h.ProjectID,
			Branch:    h.Branch,
			Agent:     h.Agent,
			Status:    h.Status,
			Summary:   truncateUIString(h.Summary, 240),
			OpenItems: openItems,
			CreatedAt: h.CreatedAt,
		})
	}
	return rows, total, nil
}

func (s *Server) handleShowHandoffCardUI(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		ProjectDir  string `json:"project_dir"`
		AllProjects bool   `json:"all_projects"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	projectSel := ""
	if !args.AllProjects && strings.TrimSpace(args.ProjectDir) != "" {
		projectSel, _ = s.resolveUIMemoryProject(args.ProjectDir)
	}
	rows, total, err := s.queryOpenHandoffsBounded(context.Background(), projectSel, maxUIHandoffCardRows)
	if err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}
	payload := map[string]any{
		"card_type":      "handoff",
		"total_handoffs": total,
		"handoffs":       rows,
	}
	s.sendUIToolResult(req.ID, payload, fmt.Sprintf("Handoff card: showing %d of %d open handoff(s).", len(rows), total))
}

func (s *Server) handleUILoadHandoffs(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		ProjectDir string `json:"project_dir"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	ctx := context.Background()
	projectID, _ := s.resolveUIMemoryProject(args.ProjectDir)

	globalRows, globalTotal, err := s.queryOpenHandoffsBounded(ctx, "", maxUIHandoffBoardRows)
	if err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}
	projectRows := []uiHandoffRow{}
	projectTotal := 0
	if strings.TrimSpace(projectID) != "" {
		if pRows, pTotal, pErr := s.queryOpenHandoffsBounded(ctx, projectID, maxUIHandoffBoardRows); pErr == nil {
			projectRows = pRows
			projectTotal = pTotal
		}
	}

	// 24h message count digest
	msg24h := 0
	if s.store != nil {
		since := time.Now().UTC().Add(-24 * time.Hour).Format(time.RFC3339)
		_ = s.store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages WHERE ts >= ?`, since).Scan(&msg24h)
	}

	// 13-harness source matrix
	allSrc := loaders.AllSources()
	names := loaders.SortedNames(allSrc)
	toolMatrix := make([]map[string]any, 0, len(names))
	for _, name := range names {
		src := allSrc[name]
		_, found := src.ResolvePath()
		sessCount := 0
		if s.store != nil {
			_ = s.store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages WHERE tool = ?`, name).Scan(&sessCount)
		}
		toolMatrix = append(toolMatrix, map[string]any{
			"name":     name,
			"display":  src.Name,
			"found":    found,
			"indexed":  sessCount > 0,
			"sessions": sessCount,
		})
	}

	// Pending human approvals (capped <= 20)
	approvals := []store.Approval{}
	pendingCount := 0
	if s.store != nil {
		if list, aErr := s.store.ListPendingApprovals(""); aErr == nil {
			pendingCount = len(list)
			if len(list) > maxUIApprovalsRows {
				list = list[:maxUIApprovalsRows]
			}
			approvals = list
		}
	}

	payload := map[string]any{
		"project_id":              projectID,
		"project_total":           projectTotal,
		"project_handoffs":        projectRows,
		"global_total":            globalTotal,
		"global_handoffs":         globalRows,
		"total_handoffs":          globalTotal,
		"handoffs":                globalRows,
		"digest":                  map[string]any{"total_messages": msg24h},
		"sources":                 map[string]any{"tools": toolMatrix},
		"approvals":               approvals,
		"pending_approvals_count": pendingCount,
	}
	s.sendUIToolResult(req.ID, payload, fmt.Sprintf("Loaded %d project and %d global open handoff(s), %d pending approval(s).", projectTotal, globalTotal, pendingCount))
}

func (s *Server) handleUIHandoffAction(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		ProjectDir string `json:"project_dir"`
		Scope      string `json:"scope"`
		Action     string `json:"action"`
		ID         string `json:"id"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	if s.store == nil {
		s.sendUIToolError(req.ID, map[string]any{"error": "store unavailable"}, "store unavailable")
		return
	}
	ctx := context.Background()
	projectID, _ := s.resolveUIMemoryProject(args.ProjectDir)
	scope := strings.ToLower(strings.TrimSpace(args.Scope))
	bulkProject := ""
	if scope == "project" && projectID != "" {
		bulkProject = projectID
	}
	action := strings.ToLower(strings.TrimSpace(args.Action))
	var msg string

	switch action {
	case "resolve":
		id := strings.TrimSpace(args.ID)
		if id == "" {
			s.sendUIToolError(req.ID, map[string]any{"error": "handoff id is required"}, "handoff id is required")
			return
		}
		if err := s.store.ResolveHandoff(ctx, id); err != nil {
			s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
			return
		}
		msg = fmt.Sprintf("Resolved handoff %s.", id)
	case "resolve_stale":
		res, err := s.store.ResolveHandoffs(ctx, store.HandoffBulkFilter{
			ProjectSel: bulkProject,
			StaleOnly:  true,
			Now:        time.Now().UTC(),
		})
		if err != nil {
			s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
			return
		}
		msg = fmt.Sprintf("Resolved %d stale handoff(s).", res.Updated)
	case "prune":
		res, err := s.store.PruneExpiredHandoffs(ctx, store.HandoffBulkFilter{
			ProjectSel: bulkProject,
			Now:        time.Now().UTC(),
		})
		if err != nil {
			s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
			return
		}
		msg = fmt.Sprintf("Pruned %d expired handoff(s).", res.Updated)
	default:
		errMsg := fmt.Sprintf("unsupported handoff action %q: expected resolve, resolve_stale, or prune", args.Action)
		s.sendUIToolError(req.ID, map[string]any{"error": errMsg}, errMsg)
		return
	}

	globalRows, globalTotal, _ := s.queryOpenHandoffsBounded(ctx, "", maxUIHandoffBoardRows)
	projectRows := []uiHandoffRow{}
	projectTotal := 0
	if projectID != "" {
		if pRows, pTotal, pErr := s.queryOpenHandoffsBounded(ctx, projectID, maxUIHandoffBoardRows); pErr == nil {
			projectRows = pRows
			projectTotal = pTotal
		}
	}
	s.sendUIToolResult(req.ID, map[string]any{
		"message":          msg,
		"project_id":       projectID,
		"project_total":    projectTotal,
		"project_handoffs": projectRows,
		"global_total":     globalTotal,
		"global_handoffs":  globalRows,
		"total_handoffs":   globalTotal,
		"handoffs":         globalRows,
	}, msg)
}

func (s *Server) handleUIApprovalAction(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		ID       string `json:"id"`
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	id := strings.TrimSpace(args.ID)
	if id == "" {
		s.sendUIToolError(req.ID, map[string]any{"error": "approval id is required"}, "approval id is required")
		return
	}
	decision := strings.ToLower(strings.TrimSpace(args.Decision))
	var status string
	switch decision {
	case "approve", "approved":
		status = "approved"
	case "reject", "rejected":
		status = "rejected"
	default:
		msg := fmt.Sprintf("invalid decision %q: expected approve or reject", args.Decision)
		s.sendUIToolError(req.ID, map[string]any{"error": msg}, msg)
		return
	}
	if s.store == nil {
		s.sendUIToolError(req.ID, map[string]any{"error": "store unavailable"}, "store unavailable")
		return
	}
	decidedBy := s.ledgerAgent()
	if err := s.store.UpdateApprovalDecision(id, status, decidedBy, strings.TrimSpace(args.Reason)); err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}
	updated, _ := s.store.GetApproval(id)
	msg := fmt.Sprintf("Approval %s marked %s by %s.", id, status, decidedBy)
	s.sendUIToolResult(req.ID, map[string]any{
		"id":         id,
		"status":     status,
		"decided_by": decidedBy,
		"approval":   updated,
		"message":    msg,
	}, msg)
}

func (s *Server) handleUILoadDecisions(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		ProjectDir string `json:"project_dir"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	projectID, dir := s.resolveUIMemoryProject(args.ProjectDir)

	decisions := []*store.Decision{}
	if s.store != nil {
		if list, err := s.store.ListDecisions(store.DecisionFilter{
			ProjectID: projectID,
			Status:    "all",
			Limit:     maxUIDecisionsRows,
		}); err == nil && list != nil {
			decisions = list
		}
	}

	adrs := []*dream.ADR{}
	if dir != "" {
		if loaded, err := dream.LoadADRs(filepath.Join(dir, "docs", "adr")); err == nil && loaded != nil {
			if len(loaded) > 25 {
				loaded = loaded[:25]
			}
			adrs = loaded
		}
	}

	visionItems := []map[string]any{}
	if s.store != nil {
		if vList, err := dream.ListVisionItems(s.store, projectID); err == nil {
			for i, f := range vList {
				if i >= 20 {
					break
				}
				visionItems = append(visionItems, map[string]any{
					"id":      f.ID,
					"kind":    f.Kind,
					"claim":   truncateUIString(f.Claim, 240),
					"created": f.FirstSeen,
				})
			}
		}
	}

	payload := map[string]any{
		"project_id":   projectID,
		"project_dir":  dir,
		"decisions":    decisions,
		"adrs":         adrs,
		"vision_items": visionItems,
	}
	s.sendUIToolResult(req.ID, payload, fmt.Sprintf("Decisions (%s): %d decision(s), %d ADR(s), %d vision item(s).", projectID, len(decisions), len(adrs), len(visionItems)))
}

func (s *Server) handleUIDecisionAction(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		ProjectDir     string                 `json:"project_dir"`
		Action         string                 `json:"action"`
		ID             string                 `json:"id"`
		Title          string                 `json:"title"`
		Rationale      string                 `json:"rationale"`
		Choice         string                 `json:"choice"`
		MemoID         string                 `json:"memo_id"`
		Options        []store.DecisionOption `json:"options"`
		Recommendation string                 `json:"recommendation"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	if s.store == nil {
		s.sendUIToolError(req.ID, map[string]any{"error": "store unavailable"}, "store unavailable")
		return
	}
	projectID, dir := s.resolveUIMemoryProject(args.ProjectDir)
	action := strings.ToLower(strings.TrimSpace(args.Action))

	switch action {
	case "create":
		title := strings.TrimSpace(args.Title)
		if title == "" {
			s.sendUIToolError(req.ID, map[string]any{"error": "title is required"}, "title is required")
			return
		}
		opts := args.Options
		if len(opts) < 2 {
			opts = []store.DecisionOption{
				{Letter: "A", Title: "Adopt: " + title},
				{Letter: "B", Title: "Defer / keep status quo"},
			}
		}
		rec := strings.TrimSpace(args.Recommendation)
		if rec == "" {
			rec = opts[0].Letter
		}
		created, err := s.store.CreateDecision(&store.Decision{
			ProjectID:      projectID,
			Title:          title,
			Options:        opts,
			Recommendation: rec,
			Rationale:      strings.TrimSpace(args.Rationale),
			CreatedBy:      s.ledgerAgent(),
			SessionID:      s.sessionID,
		})
		if err != nil {
			s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
			return
		}
		s.sendUIToolResult(req.ID, map[string]any{
			"action":   "create",
			"decision": created,
			"message":  fmt.Sprintf("Created decision %s: %s", created.Address, created.Title),
		}, fmt.Sprintf("Created decision %s: %s.", created.Address, created.Title))

	case "resolve":
		id := strings.TrimSpace(args.ID)
		if id == "" {
			s.sendUIToolError(req.ID, map[string]any{"error": "decision id/address is required"}, "decision id/address is required")
			return
		}
		choice := strings.TrimSpace(args.Choice)
		if choice == "" {
			choice = "A"
		}
		resolved, err := s.store.ResolveDecision(projectID, id, choice, strings.TrimSpace(args.Rationale), s.ledgerAgent())
		if err != nil {
			s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
			return
		}
		s.sendUIToolResult(req.ID, map[string]any{
			"action":   "resolve",
			"decision": resolved,
			"message":  fmt.Sprintf("Resolved %s -> %s", resolved.Address, resolved.Resolution),
		}, fmt.Sprintf("Resolved decision %s (%s).", resolved.Address, resolved.Resolution))

	case "adr_from_memo":
		memoID := strings.TrimSpace(args.MemoID)
		if memoID == "" {
			s.sendUIToolError(req.ID, map[string]any{"error": "memo_id is required"}, "memo_id is required")
			return
		}
		adrDir := filepath.Join(dir, "docs", "adr")
		path, adr, err := dream.FromMemo(s.store, adrDir, projectID, memoID)
		if err != nil {
			s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
			return
		}
		s.sendUIToolResult(req.ID, map[string]any{
			"action":  "adr_from_memo",
			"path":    path,
			"adr":     adr,
			"message": fmt.Sprintf("Compiled ADR from memo %s -> %s", memoID, path),
		}, fmt.Sprintf("Compiled ADR from memo %s at %s.", memoID, path))

	default:
		msg := fmt.Sprintf("unsupported decision action %q: expected create, resolve, or adr_from_memo", args.Action)
		s.sendUIToolError(req.ID, map[string]any{"error": msg}, msg)
	}
}

func (s *Server) handleUILoadHealthAndGates(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		ProjectDir          string `json:"project_dir"`
		RunGate             bool   `json:"run_gate"`
		GateMode            string `json:"gate_mode"`
		RunClean            bool   `json:"run_clean"`
		CheckRulesAndSkills bool   `json:"check_rules_and_skills"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}

	var validatedMode string
	if strings.TrimSpace(args.GateMode) != "" || args.RunGate {
		m, err := validateUIGateMode(args.GateMode, true)
		if err != nil {
			s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
			return
		}
		validatedMode = m
	}

	projectID, dir := s.resolveUIMemoryProject(args.ProjectDir)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	// Store health status
	statusMap := map[string]any{
		"projects":    0,
		"messages":    0,
		"facts":       0,
		"verified":    0,
		"stale_facts": 0,
	}
	if s.store != nil {
		if st, err := s.store.Status(); err == nil && st != nil {
			statusMap["projects"] = st.Projects
			statusMap["messages"] = st.Messages
			statusMap["facts"] = st.Facts
			statusMap["verified"] = st.VerifiedFacts
		}
		if fg := s.store.AuditFileGrounding(projectID, dir); fg != nil {
			statusMap["stale_facts"] = fg.StaleFacts
		}
	}

	// Strictly repo-scoped, non-heavy clean preview or execution!
	cleanMap := map[string]any{
		"scope":             string(clean.ScopeRepo),
		"reclaimable_bytes": int64(0),
		"reclaimed_bytes":   int64(0),
		"executed":          false,
	}
	if dir != "" {
		reg := clean.DefaultRegistry()
		if args.RunClean {
			results, cErr := reg.CleanAll(ctx, dir, nil, clean.ScopeRepo, false, false)
			if cErr == nil {
				var reclaimed int64
				for _, r := range results {
					reclaimed += r.TotalReclaimed
				}
				cleanMap["reclaimed_bytes"] = reclaimed
				cleanMap["executed"] = true
			}
		}
		if reports, iErr := reg.InspectAll(ctx, dir, nil, clean.ScopeRepo, false); iErr == nil {
			var reclaimable int64
			for _, r := range reports {
				reclaimable += r.SafeBytes
			}
			cleanMap["reclaimable_bytes"] = reclaimable
		}
	}

	payload := map[string]any{
		"project_id":  projectID,
		"project_dir": dir,
		"status":      statusMap,
		"clean":       cleanMap,
	}

	if args.RunGate {
		payload["gate"] = s.runUIGateMode(ctx, projectID, dir, validatedMode)
	}

	if args.CheckRulesAndSkills {
		if dir != "" {
			if drift, err := agents.DetectDrift(dir, agents.CompileOptions{}); err == nil && drift != nil {
				payload["rule_drift"] = map[string]any{
					"has_drift":          drift.HasDrift,
					"drift_kind":         drift.DriftKind,
					"root_agents_exists": drift.RootAgentsExists,
					"claude_link_exists": drift.ClaudeLinkExists,
					"missing_files":      drift.MissingFiles,
					"details":            drift.Details,
				}
			}
		}
		if s.store != nil {
			if bloat, err := assess.AuditSkillBloat(ctx, s.store, assess.AuditOptions{
				ProjectID:  projectID,
				ProjectDir: dir,
			}); err == nil && bloat != nil {
				payload["skill_bloat"] = map[string]any{
					"total_registered":       bloat.TotalRegistered,
					"active_count":           bloat.ActiveCount,
					"dormant_count":          bloat.DormantCount,
					"wasted_tokens_per_turn": bloat.WastedTokensTurn,
					"recommendations":        bloat.Recommendations,
				}
			}
		}
	}

	s.sendUIToolResult(req.ID, payload, fmt.Sprintf("Health & Gates (%s): %v facts (%v verified), %v bytes repo-cleanable.",
		projectID, statusMap["facts"], statusMap["verified"], cleanMap["reclaimable_bytes"]))
}
