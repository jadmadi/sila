package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jadmadi/sila/internal/audit"
	"github.com/jadmadi/sila/internal/git"
	"github.com/jadmadi/sila/internal/goals"
	"github.com/jadmadi/sila/internal/persona"
)

func (s *Server) uiFleetToolDefinitions() []Tool {
	return []Tool{
		{
			Name:        "ui_goal_audit_and_squad",
			Title:       "UI Goal Audit & Squad",
			Description: "App-only: inspect goal L0-L4 certification, Mystery Audit receipt, linked reports, and recommended 31-persona squad.",
			Category:    ToolCategoryRead,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"project_dir": {Type: "string", Description: "Repository root directory"},
					"slug":        {Type: "string", Description: "Goal slug"},
				},
				Required: []string{"project_dir", "slug"},
			},
			Meta: appOnlyMeta(),
		},
		{
			Name:        "ui_load_fleet_and_upstreams",
			Title:       "UI Load Fleet & Upstreams",
			Description: "App-only: read-only snapshot of git worktrees, merge-slot owner, daemon health, and upstream MCP gateway toggles.",
			Category:    ToolCategoryRead,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"project_dir": {Type: "string", Description: "Optional repository root directory"},
				},
			},
			Meta: appOnlyMeta(),
		},
		{
			Name:        "ui_toggle_upstream",
			Title:       "UI Toggle Upstream MCP",
			Description: "App-only: enable or disable an allowlisted upstream MCP gateway server.",
			Category:    ToolCategoryWrite,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"server":  {Type: "string", Description: "Allowlisted upstream server name"},
					"enabled": {Type: "boolean", Description: "Desired enabled state"},
				},
				Required: []string{"server"},
			},
			Meta: appOnlyMeta(),
		},
	}
}

func (s *Server) handleUIFleetToolCall(req JSONRPCRequest, name string, rawArgs json.RawMessage) bool {
	switch name {
	case "ui_goal_audit_and_squad":
		s.handleUIGoalAuditAndSquad(req, rawArgs)
		return true
	case "ui_load_fleet_and_upstreams":
		s.handleUILoadFleetAndUpstreams(req, rawArgs)
		return true
	case "ui_toggle_upstream":
		s.handleUIToggleUpstream(req, rawArgs)
		return true
	default:
		return false
	}
}

type uiAuditReportSummary struct {
	ID          string `json:"id"`
	PersonaID   string `json:"persona_id,omitempty"`
	PersonaName string `json:"persona_name,omitempty"`
	Status      string `json:"status,omitempty"`
	Summary     string `json:"summary,omitempty"`
	Path        string `json:"path,omitempty"`
}

type uiSquadMember struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Group  string `json:"group"`
	Domain string `json:"domain,omitempty"`
	Reason string `json:"reason"`
}

func uiDefaultDaemonSocketPath() string {
	if configured := strings.TrimSpace(os.Getenv("SILA_DAEMON_SOCKET")); configured != "" {
		return configured
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "share", "sila", "daemon.sock")
}

func computeVerificationLevel(cert *goals.CertificationRecord, receiptValid bool) string {
	if receiptValid {
		return "L4"
	}
	if cert == nil || !cert.Verified {
		return "L0"
	}
	if !cert.SelfCertified && strings.TrimSpace(cert.CertifiedBy) != "" {
		return "L3"
	}
	if strings.TrimSpace(cert.CommitSHA) != "" {
		return "L2"
	}
	return "L1"
}

func (s *Server) handleUIGoalAuditAndSquad(req JSONRPCRequest, rawArgs json.RawMessage) {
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
	dir := strings.TrimSpace(args.ProjectDir)
	if dir == "" {
		projects := s.discoverUIProjects()
		dir, err = s.resolveUIProjectDir("", projects)
		if err != nil || dir == "" {
			s.sendUIToolError(req.ID, map[string]any{"error": "project_dir is required"}, "project_dir is required")
			return
		}
	}
	goalDir := filepath.Join(dir, "goals", slug)

	// 1. Read certification.json if present
	var cert *goals.CertificationRecord
	certified := false
	reviewer := ""
	if certBytes, cErr := os.ReadFile(filepath.Join(goalDir, "certification.json")); cErr == nil {
		var rec goals.CertificationRecord
		if json.Unmarshal(certBytes, &rec) == nil {
			cert = &rec
			certified = rec.Verified
			reviewer = rec.CertifiedBy
		}
	}

	// 2. Read audit-receipt.json if present
	receiptValid := false
	if rcBytes, rErr := os.ReadFile(filepath.Join(goalDir, "audit-receipt.json")); rErr == nil {
		var ar goals.AuditReceipt
		if json.Unmarshal(rcBytes, &ar) == nil {
			if ar.GoalSlug == slug && ar.AuditorSignature != "" && ar.CommitSHA != "" {
				receiptValid = true
				if reviewer == "" {
					reviewer = "mystery-auditor"
				}
			}
		}
	}

	level := computeVerificationLevel(cert, receiptValid)

	// 3. Collect linked audit reports (capped to 10)
	reports := []uiAuditReportSummary{}
	seenRep := map[string]bool{}
	if linked, lErr := audit.FindReportsForGoal(dir, slug); lErr == nil {
		for _, rep := range linked {
			if len(reports) >= 10 {
				break
			}
			seenRep[rep.ID] = true
			reports = append(reports, uiAuditReportSummary{
				ID:          rep.ID,
				PersonaID:   rep.PersonaID,
				PersonaName: rep.PersonaName,
				Status:      rep.Status,
				Summary:     truncateUIString(rep.Summary, 220),
				Path:        filepath.Join(audit.ReportsDir(dir), rep.ID+".json"),
			})
		}
	}
	if entries, rErr := os.ReadDir(audit.ReportsDir(dir)); rErr == nil {
		for _, e := range entries {
			if len(reports) >= 10 || e.IsDir() {
				continue
			}
			name := e.Name()
			if !strings.Contains(strings.ToLower(name), strings.ToLower(slug)) {
				continue
			}
			id := strings.TrimSuffix(name, filepath.Ext(name))
			if seenRep[id] {
				continue
			}
			seenRep[id] = true
			reports = append(reports, uiAuditReportSummary{
				ID:      id,
				Status:  "recorded",
				Summary: name,
				Path:    filepath.Join(audit.ReportsDir(dir), name),
			})
		}
	}

	// 4. Recommend specialist squad from 31-persona registry
	contextParts := []string{slug}
	if goalBytes, gErr := os.ReadFile(filepath.Join(goalDir, "goal.md")); gErr == nil {
		contextParts = append(contextParts, truncateUIString(string(goalBytes), 1200))
	}
	contextText := strings.Join(contextParts, "\n")

	squad := []uiSquadMember{}
	if s.store != nil {
		pm := persona.NewManager(s.store)
		_ = pm.EnsureSeeded()
		if allPersonas, pErr := pm.List("", ""); pErr == nil && len(allPersonas) > 0 {
			allPersonas = persona.EnrichPersonas(allPersonas)
			recommended := audit.RecommendSquad(allPersonas, "", contextText)
			if len(recommended) == 0 && len(allPersonas) > 0 {
				limit := 3
				if len(allPersonas) < limit {
					limit = len(allPersonas)
				}
				recommended = allPersonas[:limit]
			}
			for i, p := range recommended {
				if i >= 6 {
					break
				}
				grp := p.GroupName
				if grp == "" {
					grp = p.GroupSlug
				}
				if grp == "" {
					grp = p.Domain
				}
				reason := fmt.Sprintf("Matched %s domain expertise", p.Domain)
				if len(p.Tags) > 0 {
					reason = fmt.Sprintf("Matched %s (%s)", p.Domain, strings.Join(p.Tags[:min(3, len(p.Tags))], ", "))
				}
				squad = append(squad, uiSquadMember{
					ID:     p.ID,
					Name:   p.Name,
					Group:  grp,
					Domain: p.Domain,
					Reason: reason,
				})
			}
		}
	}

	payload := map[string]any{
		"slug":               slug,
		"verification_level": level,
		"certified":          certified,
		"reviewer":           reviewer,
		"receipt_valid":      receiptValid,
		"reports":            reports,
		"recommended_squad":  squad,
	}
	s.sendUIToolResult(req.ID, payload, fmt.Sprintf("Goal %s: level %s (certified=%v), %d report(s), %d recommended specialist(s).",
		slug, level, certified, len(reports), len(squad)))
}

func (s *Server) handleUILoadFleetAndUpstreams(req JSONRPCRequest, rawArgs json.RawMessage) {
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

	// 1. Read-only git worktrees snapshot
	worktrees := []map[string]any{}
	if dir != "" {
		if mgr, err := git.NewManager(dir); err == nil {
			if list, lErr := mgr.List(); lErr == nil {
				for i, wt := range list {
					if i >= 20 {
						break
					}
					worktrees = append(worktrees, map[string]any{
						"path":       wt.Path,
						"branch":     wt.Branch,
						"head":       wt.Head,
						"is_primary": wt.IsPrimary,
						"locked":     wt.Locked,
						"prunable":   wt.Prunable,
					})
				}
			}
		}
	}

	// 2. Read-only merge-slot state (NEVER return Token)
	var mergeSlot any
	if s.store != nil {
		if slot, err := s.store.MergeSlot(context.Background(), projectID); err == nil && slot != nil {
			mergeSlot = map[string]any{
				"project_id":     slot.ProjectID,
				"holder":         slot.Holder,
				"expiry":         slot.Expiry.UTC().Format(time.RFC3339),
				"reclaimed_from": slot.ReclaimedFrom,
			}
		}
	}

	// 3. Read-only daemon health probe (avoids internal/daemon -> internal/mcp cycle)
	daemonSocket := uiDefaultDaemonSocketPath()
	daemonRunning := false
	if daemonSocket != "" {
		if conn, err := net.DialTimeout("unix", daemonSocket, 200*time.Millisecond); err == nil {
			daemonRunning = true
			_ = conn.Close()
		}
	}

	// 4. Upstream MCP servers (strict allowlisted fields only — ZERO secrets/env/headers)
	upstreams := []map[string]any{}
	if s.upstreamMgr != nil {
		statuses := s.upstreamMgr.GetStatuses()
		sort.Slice(statuses, func(i, j int) bool {
			return statuses[i].Name < statuses[j].Name
		})
		for _, st := range statuses {
			cachedDocs := 0
			if s.store != nil {
				_ = s.store.DB.QueryRow(`SELECT COUNT(*) FROM docs WHERE source LIKE ?`, "%"+st.Name+"%").Scan(&cachedDocs)
			}
			upstreams = append(upstreams, map[string]any{
				"name":              st.Name,
				"enabled":           st.Enabled,
				"on_demand":         st.OnDemand,
				"running":           st.Running,
				"configured":        st.Configured,
				"tool_count":        len(st.Tools),
				"transport":         st.Type,
				"cached_docs_count": cachedDocs,
			})
		}
	}

	payload := map[string]any{
		"project_id":  projectID,
		"project_dir": dir,
		"worktrees":   worktrees,
		"merge_slot":  mergeSlot,
		"daemon": map[string]any{
			"running": daemonRunning,
			"socket":  daemonSocket,
		},
		"upstreams": upstreams,
	}
	s.sendUIToolResult(req.ID, payload, fmt.Sprintf("Fleet (%s): %d worktree(s), daemon running=%v, %d upstream MCP server(s).",
		projectID, len(worktrees), daemonRunning, len(upstreams)))
}

func (s *Server) handleUIToggleUpstream(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		Server  string `json:"server"`
		Enabled bool   `json:"enabled"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	serverName := strings.TrimSpace(args.Server)
	if serverName == "" {
		s.sendUIToolError(req.ID, map[string]any{"error": "server is required"}, "server is required")
		return
	}
	if s.upstreamMgr == nil {
		msg := "upstream manager unavailable"
		s.sendUIToolError(req.ID, map[string]any{"error": msg}, msg)
		return
	}

	// Verify serverName is in the registered allowlist before toggling.
	allowed := false
	for _, st := range s.upstreamMgr.GetStatuses() {
		if st.Name == serverName {
			allowed = true
			break
		}
	}
	if !allowed {
		msg := fmt.Sprintf("unknown upstream server %q", serverName)
		s.sendUIToolError(req.ID, map[string]any{"error": msg}, msg)
		return
	}

	newState, err := s.upstreamMgr.ToggleServer(serverName, args.Enabled)
	if err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}
	verb := "disabled"
	if newState {
		verb = "enabled"
	}
	s.sendUIToolResult(req.ID, map[string]any{
		"server":  serverName,
		"enabled": newState,
		"message": fmt.Sprintf("Upstream MCP %s %s.", serverName, verb),
	}, fmt.Sprintf("Upstream MCP %s %s.", serverName, verb))
}
