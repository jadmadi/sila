package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jadmadi/sila/internal/dream"
	"github.com/jadmadi/sila/internal/importmem"
	"github.com/jadmadi/sila/internal/store"
)

func (s *Server) uiMemoryToolDefinitions() []Tool {
	return []Tool{
		{
			Name:        "show_recall_card",
			Title:       "Sila Recall Card",
			Description: "Render an inline MCP App card showing top recalled lessons, cases, and facts with thumbs-up/down feedback controls.",
			Category:    ToolCategoryRead,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"query":       {Type: "string", Description: "Search query or symptom to recall"},
					"project_dir": {Type: "string", Description: "Optional repository directory path"},
					"as_of":       {Type: "string", Description: "Optional RFC3339 or YYYY-MM-DD point-in-time view"},
				},
				Required: []string{"query"},
			},
			Meta: map[string]any{
				"ui": map[string]any{
					"resourceUri": uiCardResourceURI,
				},
				"ui/resourceUri": uiCardResourceURI,
			},
		},
		{
			Name:        "ui_search_memory",
			Title:       "UI Search Memory",
			Description: "App-only: combined recall, omni-search, capture pause status, and archived memory count.",
			Category:    ToolCategoryRead,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"query":       {Type: "string", Description: "Search query"},
					"project_dir": {Type: "string", Description: "Optional project directory path"},
					"as_of":       {Type: "string", Description: "Optional point-in-time filter"},
				},
				Required: []string{"query"},
			},
			Meta: appOnlyMeta(),
		},
		{
			Name:        "ui_memory_feedback",
			Title:       "UI Memory Feedback",
			Description: "App-only: record retrieval-bound or unbound relevance feedback on a memory record.",
			Category:    ToolCategoryCollab,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"memory_id":    {Type: "string", Description: "Target memory record ID"},
					"signal":       {Type: "string", Description: "Feedback signal: helped, verified, less_important, irrelevant, wrong"},
					"retrieval_id": {Type: "string", Description: "Optional retrieval pack ID"},
					"note":         {Type: "string", Description: "Optional concise note (no secrets or paths)"},
					"project_dir":  {Type: "string", Description: "Optional project directory"},
				},
				Required: []string{"memory_id", "signal"},
			},
			Meta: appOnlyMeta(),
		},
		{
			Name:        "ui_memory_capture",
			Title:       "UI Memory Capture",
			Description: "App-only: save a grounded memo or lesson directly into Sila's store.",
			Category:    ToolCategoryWrite,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"kind":        {Type: "string", Description: "Record kind: memo or lesson"},
					"project_dir": {Type: "string", Description: "Optional project directory"},
					"text":        {Type: "string", Description: "Memo directive or lesson symptom"},
					"cause":       {Type: "string", Description: "Lesson root cause (for kind=lesson)"},
					"fix":         {Type: "string", Description: "Lesson fix (for kind=lesson)"},
					"files":       {Type: "array", Description: "Optional repository files grounding this memory"},
				},
				Required: []string{"kind", "text"},
			},
			Meta: appOnlyMeta(),
		},
		{
			Name:        "ui_memory_lifecycle",
			Title:       "UI Memory Lifecycle",
			Description: "App-only: archive, restore, or list archived memories (hard delete is refused).",
			Category:    ToolCategoryWrite,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"action":      {Type: "string", Description: "Lifecycle action: archive, restore, list_archived"},
					"memory_id":   {Type: "string", Description: "Memory ID or archive ID (for archive/restore)"},
					"reason":      {Type: "string", Description: "Archive reason (wrong, outdated, duplicate, user_requested, other)"},
					"note":        {Type: "string", Description: "Optional archive note"},
					"project_dir": {Type: "string", Description: "Optional project directory"},
				},
				Required: []string{"action"},
			},
			Meta: appOnlyMeta(),
		},
		{
			Name:        "ui_import_memories",
			Title:       "UI Import Memories",
			Description: "App-only: preview or import redacted Claude/Codex/Grok memory files, refusing instruction files.",
			Category:    ToolCategoryWrite,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"source":      {Type: "string", Description: "Source harness: claude, codex, grok, or all"},
					"dry_run":     {Type: "boolean", Description: "Preview without writing to the store"},
					"project_dir": {Type: "string", Description: "Optional repository root directory"},
					"home_dir":    {Type: "string", Description: "Optional home directory override"},
				},
			},
			Meta: appOnlyMeta(),
		},
		{
			Name:        "ui_capture_pause",
			Title:       "UI Capture Pause",
			Description: "App-only: inspect, pause, or resume Sila memory capture for the active project or globally.",
			Category:    ToolCategoryWrite,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"action":      {Type: "string", Description: "Action: status, pause, resume"},
					"reason":      {Type: "string", Description: "Optional pause reason"},
					"project_dir": {Type: "string", Description: "Optional project directory"},
					"global":      {Type: "boolean", Description: "Apply pause/resume globally across all projects"},
				},
				Required: []string{"action"},
			},
			Meta: appOnlyMeta(),
		},
	}
}

func (s *Server) handleUIMemoryToolCall(req JSONRPCRequest, name string, rawArgs json.RawMessage) bool {
	switch name {
	case "show_recall_card":
		s.handleShowRecallCardUI(req, rawArgs)
		return true
	case "ui_search_memory":
		s.handleUISearchMemory(req, rawArgs)
		return true
	case "ui_memory_feedback":
		s.handleUIMemoryFeedback(req, rawArgs)
		return true
	case "ui_memory_capture":
		s.handleUIMemoryCapture(req, rawArgs)
		return true
	case "ui_memory_lifecycle":
		s.handleUIMemoryLifecycle(req, rawArgs)
		return true
	case "ui_import_memories":
		s.handleUIImportMemories(req, rawArgs)
		return true
	case "ui_capture_pause":
		s.handleUICapturePause(req, rawArgs)
		return true
	default:
		return false
	}
}

type uiRecallHit struct {
	ID          string   `json:"id"`
	MemoryID    string   `json:"memory_id,omitempty"`
	RetrievalID string   `json:"retrieval_id,omitempty"`
	Kind        string   `json:"kind"`
	ProjectID   string   `json:"project_id,omitempty"`
	Symptom     string   `json:"symptom,omitempty"`
	Cause       string   `json:"cause,omitempty"`
	Fix         string   `json:"fix,omitempty"`
	Resolution  string   `json:"resolution,omitempty"`
	Grounded    bool     `json:"grounded"`
	RepoFiles   []string `json:"repo_files,omitempty"`
	Score       float64  `json:"score,omitempty"`
}

type uiOmniItem struct {
	ID          string   `json:"id"`
	MemoryID    string   `json:"memory_id,omitempty"`
	RetrievalID string   `json:"retrieval_id,omitempty"`
	Type        string   `json:"type"`
	ProjectID   string   `json:"project_id,omitempty"`
	Title       string   `json:"title,omitempty"`
	Content     string   `json:"content"`
	Grounded    bool     `json:"grounded"`
	Verified    bool     `json:"verified"`
	RepoFiles   []string `json:"repo_files,omitempty"`
	Timestamp   string   `json:"timestamp,omitempty"`
}

func (s *Server) resolveUIMemoryProject(projectDir string) (string, string) {
	dir := strings.TrimSpace(projectDir)
	if dir != "" {
		if resolved, err := s.resolveTargetProjectDir(dir); err == nil && resolved != "" {
			dir = resolved
		}
		if pid, err := s.resolveTargetProject(dir); err == nil && pid != "" {
			return pid, dir
		}
	}
	dir, _ = s.resolveTargetProjectDir("")
	pid, _ := s.resolveTargetProject("")
	return pid, dir
}

func (s *Server) runUIMemoryQuery(query, projectDir, asOf string, maxRecall, maxOmni int) ([]uiRecallHit, int, []uiOmniItem, int, string, bool, error) {
	projectID, resolvedDir := s.resolveUIMemoryProject(projectDir)
	hits := []uiRecallHit{}
	omniItems := []uiOmniItem{}
	retrievalID := ""
	totalRecall := 0
	totalOmni := 0
	historical := false

	if strings.TrimSpace(asOf) != "" {
		when, _, parseMsg := parseAsOfArg(asOf)
		if parseMsg != "" {
			return nil, 0, nil, 0, "", false, fmt.Errorf("%s", parseMsg)
		}
		historical = true
		facts, err := s.store.FactsVisibleAt(projectID, when, 100)
		if err != nil {
			return nil, 0, nil, 0, "", true, err
		}
		records, err := s.store.MemoryRecordsVisibleAt(projectID, when, 100)
		if err != nil {
			return nil, 0, nil, 0, "", true, err
		}
		qLower := strings.ToLower(strings.TrimSpace(query))
		for _, rec := range records {
			hay := strings.ToLower(rec.Title + " " + rec.Summary)
			if qLower != "" && !strings.Contains(hay, qLower) {
				continue
			}
			hits = append(hits, uiRecallHit{
				ID:         rec.ID,
				MemoryID:   rec.ID,
				Kind:       rec.Kind,
				ProjectID:  rec.ProjectID,
				Symptom:    rec.Title,
				Resolution: rec.Summary,
				Grounded:   true,
			})
			if len(hits) >= maxRecall {
				break
			}
		}
		for _, f := range facts {
			if qLower != "" && !strings.Contains(strings.ToLower(f.Claim), qLower) {
				continue
			}
			omniItems = append(omniItems, uiOmniItem{
				ID:        f.ID,
				MemoryID:  "mem_" + f.ID,
				Type:      "fact",
				ProjectID: f.ProjectID,
				Content:   truncateUIString(f.Claim, 420),
				Grounded:  f.FileRefsExist,
				Verified:  f.FileRefsExist,
				RepoFiles: f.RepoFiles,
				Timestamp: f.FirstSeen,
			})
			if len(omniItems) >= maxOmni {
				break
			}
		}
		return hits, len(hits), omniItems, len(omniItems), "", historical, nil
	}

	recallRes, err := dream.RecallSolutions(s.store, query, dream.RecallOptions{
		Project:    projectID,
		ProjectDir: resolvedDir,
		Limit:      maxRecall,
	})
	if err != nil {
		return nil, 0, nil, 0, "", false, err
	}
	totalRecall = recallRes.Total
	if recallRes.Pack != nil {
		retrievalID = recallRes.Pack.RetrievalID
	}

	factIDs := make([]string, 0, len(recallRes.Hits))
	for _, h := range recallRes.Hits {
		if h.MemoryID == "" && h.ID != "" {
			factIDs = append(factIDs, h.ID)
		}
	}
	factToMem := map[string]string{}
	if len(factIDs) > 0 && s.store != nil {
		if mapped, mErr := s.store.MemoryIDsForFactIDs(factIDs); mErr == nil {
			factToMem = mapped
		}
	}

	var retItems []store.MemoryRetrievalItem
	for i, h := range recallRes.Hits {
		if i >= maxRecall {
			break
		}
		memID := h.MemoryID
		if memID == "" {
			memID = factToMem[h.ID]
		}
		if memID != "" {
			retItems = append(retItems, store.MemoryRetrievalItem{
				MemoryID: memID,
				Rank:     i + 1,
				Kind:     h.Kind,
				Score:    h.Score,
			})
		}
		hits = append(hits, uiRecallHit{
			ID:         h.ID,
			MemoryID:   memID,
			Kind:       h.Kind,
			ProjectID:  h.ProjectID,
			Symptom:    truncateUIString(h.Symptom, 280),
			Cause:      truncateUIString(h.Cause, 280),
			Fix:        truncateUIString(h.Fix, 320),
			Resolution: truncateUIString(h.Resolution, 320),
			Grounded:   h.Grounded,
			RepoFiles:  h.RepoFiles,
			Score:      h.Score,
		})
	}
	if retrievalID == "" && len(retItems) > 0 && s.store != nil && !s.store.ReadOnly {
		if recID, recErr := s.store.RecordRetrieval(context.Background(), projectID, s.ledgerAgent(), s.sessionID, query, retItems); recErr == nil {
			retrievalID = recID
		}
	}
	for i := range hits {
		hits[i].RetrievalID = retrievalID
	}

	omniRes, err := dream.OmniSearchFiltered(s.store, query, dream.OmniOptions{
		Project: projectID,
		Limit:   maxOmni,
	})
	if err == nil && omniRes != nil {
		totalOmni = omniRes.Returned
		omniFactIDs := make([]string, 0, len(omniRes.Items))
		for _, it := range omniRes.Items {
			if it.ID != "" {
				omniFactIDs = append(omniFactIDs, it.ID)
			}
		}
		omniMemMap := map[string]string{}
		if len(omniFactIDs) > 0 && s.store != nil {
			if mapped, mErr := s.store.MemoryIDsForFactIDs(omniFactIDs); mErr == nil {
				omniMemMap = mapped
			}
		}
		for i, it := range omniRes.Items {
			if i >= maxOmni {
				break
			}
			omniItems = append(omniItems, uiOmniItem{
				ID:          it.ID,
				MemoryID:    omniMemMap[it.ID],
				RetrievalID: retrievalID,
				Type:        string(it.Type),
				ProjectID:   it.ProjectID,
				Title:       truncateUIString(it.Title, 180),
				Content:     truncateUIString(it.Content, 420),
				Grounded:    it.Verified,
				Verified:    it.Verified,
				RepoFiles:   it.RepoFiles,
				Timestamp:   it.Timestamp,
			})
		}
	}

	return hits, totalRecall, omniItems, totalOmni, retrievalID, historical, nil
}

func truncateUIString(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	if max <= 3 {
		return s[:max]
	}
	return s[:max-3] + "..."
}

func capUICardPayload(payload map[string]any) map[string]any {
	raw, err := json.Marshal(payload)
	if err != nil || len(raw) <= maxUICardBytes {
		return payload
	}
	// Trim omni items first, then recall hits to stay safely below 128 KiB.
	if omni, ok := payload["omni"].(map[string]any); ok {
		omni["items"] = []uiOmniItem{}
		omni["truncated"] = true
	}
	if raw2, err2 := json.Marshal(payload); err2 == nil && len(raw2) <= maxUICardBytes {
		return payload
	}
	if recall, ok := payload["recall"].(map[string]any); ok {
		if hits, ok2 := recall["hits"].([]uiRecallHit); ok2 && len(hits) > 2 {
			recall["hits"] = hits[:2]
			recall["truncated"] = true
		}
	}
	return payload
}

func (s *Server) handleShowRecallCardUI(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		Query      string `json:"query"`
		ProjectDir string `json:"project_dir"`
		AsOf       string `json:"as_of"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	query := strings.TrimSpace(args.Query)
	if query == "" {
		s.sendUIToolError(req.ID, map[string]any{"error": "query is required"}, "query is required")
		return
	}
	_, resolvedDir := s.resolveUIMemoryProject(args.ProjectDir)
	hits, totalRecall, omniItems, totalOmni, retrievalID, historical, err := s.runUIMemoryQuery(query, args.ProjectDir, args.AsOf, 6, 4)
	if err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}
	payload := capUICardPayload(map[string]any{
		"card_type":    "recall",
		"query":        query,
		"project_dir":  resolvedDir,
		"retrieval_id": retrievalID,
		"as_of":        strings.TrimSpace(args.AsOf),
		"historical":   historical,
		"recall": map[string]any{
			"hits":         hits,
			"total":        totalRecall,
			"retrieval_id": retrievalID,
		},
		"omni": map[string]any{
			"items":    omniItems,
			"returned": totalOmni,
		},
	})
	summary := fmt.Sprintf("Recall card for %q: %d recall hit(s), %d omni item(s).", query, len(hits), len(omniItems))
	s.sendUIToolResult(req.ID, payload, summary)
}

func (s *Server) handleUISearchMemory(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		Query      string `json:"query"`
		ProjectDir string `json:"project_dir"`
		AsOf       string `json:"as_of"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	query := strings.TrimSpace(args.Query)
	if query == "" {
		s.sendUIToolError(req.ID, map[string]any{"error": "query is required"}, "query is required")
		return
	}
	projectID, resolvedDir := s.resolveUIMemoryProject(args.ProjectDir)
	hits, totalRecall, omniItems, totalOmni, retrievalID, historical, err := s.runUIMemoryQuery(query, args.ProjectDir, args.AsOf, 12, 10)
	if err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}
	capturePaused := false
	if s.store != nil {
		if paused, pErr := s.store.CapturePaused(projectID); pErr == nil {
			capturePaused = paused
		}
	}
	archivedCount := 0
	if s.store != nil {
		if archived, aErr := s.store.ListArchivedMemories(projectID); aErr == nil {
			archivedCount = len(archived)
		}
	}
	payload := map[string]any{
		"query":          query,
		"project_id":     projectID,
		"project_dir":    resolvedDir,
		"retrieval_id":   retrievalID,
		"as_of":          strings.TrimSpace(args.AsOf),
		"historical":     historical,
		"capture_paused": capturePaused,
		"archived_count": archivedCount,
		"recall": map[string]any{
			"hits":         hits,
			"total":        totalRecall,
			"retrieval_id": retrievalID,
		},
		"omni": map[string]any{
			"items":    omniItems,
			"returned": totalOmni,
		},
	}
	summary := fmt.Sprintf("Memory search for %q: %d recall hit(s), %d omni item(s), %d archived.", query, len(hits), len(omniItems), archivedCount)
	s.sendUIToolResult(req.ID, payload, summary)
}

func (s *Server) handleUIMemoryFeedback(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		MemoryID    string `json:"memory_id"`
		Signal      string `json:"signal"`
		RetrievalID string `json:"retrieval_id"`
		Note        string `json:"note"`
		ProjectDir  string `json:"project_dir"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	memoryID := strings.TrimSpace(args.MemoryID)
	if memoryID == "" {
		s.sendUIToolError(req.ID, map[string]any{"error": "memory_id is required"}, "memory_id is required")
		return
	}
	sig, ok := store.ParseMemoryFeedbackSignal(args.Signal)
	if !ok {
		msg := fmt.Sprintf("invalid feedback signal %q: must be one of %s", args.Signal, strings.Join(store.MemoryFeedbackSignalValues(), ", "))
		s.sendUIToolError(req.ID, map[string]any{"error": msg, "code": store.MemoryCodeFeedbackSignal}, msg)
		return
	}
	if s.store == nil {
		s.sendUIToolError(req.ID, map[string]any{"error": "store unavailable"}, "store unavailable")
		return
	}
	projectID := ""
	if strings.TrimSpace(args.ProjectDir) != "" {
		projectID, _ = s.resolveUIMemoryProject(args.ProjectDir)
	}
	retrievalID := strings.TrimSpace(args.RetrievalID)
	outcome, err := s.store.RecordMemoryFeedback(context.Background(), store.MemoryFeedbackInput{
		ProjectID:   projectID,
		MemoryID:    memoryID,
		RetrievalID: retrievalID,
		Signal:      sig,
		Note:        strings.TrimSpace(args.Note),
		Agent:       s.ledgerAgent(),
		SessionRef:  s.sessionID,
		Unbound:     retrievalID == "",
	})
	if err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}
	payload := map[string]any{
		"recorded":           true,
		"memory_id":          outcome.Feedback.MemoryID,
		"signal":             string(outcome.Feedback.Signal),
		"retrieval_id":       outcome.Feedback.RetrievalID,
		"unbound":            outcome.Feedback.Unbound,
		"weight":             outcome.Feedback.Weight,
		"adjustment":         outcome.Adjustment.Adjustment,
		"recommended_action": outcome.RecommendedAction,
	}
	summary := fmt.Sprintf("Recorded %s feedback for %s (rank adjustment %+.1f).", outcome.Feedback.Signal, outcome.Feedback.MemoryID, outcome.Adjustment.Adjustment)
	s.sendUIToolResult(req.ID, payload, summary)
}

func (s *Server) handleUIMemoryCapture(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		Kind       string   `json:"kind"`
		ProjectDir string   `json:"project_dir"`
		Text       string   `json:"text"`
		Cause      string   `json:"cause"`
		Fix        string   `json:"fix"`
		Files      []string `json:"files"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	kind := strings.ToLower(strings.TrimSpace(args.Kind))
	if kind != "memo" && kind != "lesson" {
		msg := fmt.Sprintf("invalid kind %q: must be memo or lesson", args.Kind)
		s.sendUIToolError(req.ID, map[string]any{"error": msg}, msg)
		return
	}
	text := strings.TrimSpace(args.Text)
	if text == "" {
		s.sendUIToolError(req.ID, map[string]any{"error": "text is required"}, "text is required")
		return
	}
	if s.store == nil {
		s.sendUIToolError(req.ID, map[string]any{"error": "store unavailable"}, "store unavailable")
		return
	}
	projectID, resolvedDir := s.resolveUIMemoryProject(args.ProjectDir)
	if s.capturePausedForProject(projectID) {
		msg := "CAPTURE_PAUSED: capture is paused for this project; resume capture before saving"
		s.sendUIToolError(req.ID, map[string]any{"error": msg, "code": "CAPTURE_PAUSED"}, msg)
		return
	}

	content := text
	storeKind := ""
	if kind == "lesson" {
		content = store.FormatLesson(text, strings.TrimSpace(args.Cause), strings.TrimSpace(args.Fix), "")
		storeKind = "lesson"
	}
	fact, err := s.store.InsertMemoWithProvenance(projectID, content, s.ledgerAgent(), resolvedDir, args.Files, storeKind, store.Provenance{
		ToolName:   "ui_memory_capture",
		ClientKind: "mcp-app",
		SessionRef: s.sessionID,
	})
	if err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}
	memID := "mem_" + fact.ID
	payload := map[string]any{
		"saved":      true,
		"kind":       kind,
		"fact_id":    fact.ID,
		"memory_id":  memID,
		"project_id": projectID,
		"grounded":   fact.FileRefsExist,
		"files":      fact.RepoFiles,
	}
	s.sendUIToolResult(req.ID, payload, fmt.Sprintf("Saved %s %s (%s).", kind, memID, projectID))
}

func (s *Server) handleUIMemoryLifecycle(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		Action     string `json:"action"`
		MemoryID   string `json:"memory_id"`
		Reason     string `json:"reason"`
		Note       string `json:"note"`
		ProjectDir string `json:"project_dir"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "delete" || action == "hard_delete" || action == "purge" || action == "remove" {
		refusal := store.RefuseMemoryHardDelete()
		s.sendUIToolError(req.ID, map[string]any{
			"error": refusal.Error(),
			"code":  store.MemoryCodeHardDeleteRefused,
		}, refusal.Error())
		return
	}
	if s.store == nil {
		s.sendUIToolError(req.ID, map[string]any{"error": "store unavailable"}, "store unavailable")
		return
	}
	projectID, _ := s.resolveUIMemoryProject(args.ProjectDir)
	actor := s.ledgerAgent()

	switch action {
	case "archive":
		memoryID := strings.TrimSpace(args.MemoryID)
		if memoryID == "" {
			s.sendUIToolError(req.ID, map[string]any{"error": "memory_id is required"}, "memory_id is required")
			return
		}
		reason := store.ArchiveReason(strings.TrimSpace(args.Reason))
		if reason == "" {
			reason = store.ArchiveReasonUserRequested
		}
		authority := store.ArchiveAuthorityUserRequest
		if reason == store.ArchiveReasonSensitive {
			authority = store.ArchiveAuthoritySensitive
		}
		rec, err := s.store.ArchiveMemory(context.Background(), projectID, memoryID, authority, reason, strings.TrimSpace(args.Note), actor, "")
		if err != nil {
			s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
			return
		}
		s.sendUIToolResult(req.ID, map[string]any{
			"action": "archive",
			"record": rec,
		}, fmt.Sprintf("Archived %s (restorable until %s).", rec.MemoryID, rec.RestoreDeadline))
	case "restore":
		memoryID := strings.TrimSpace(args.MemoryID)
		if memoryID == "" {
			s.sendUIToolError(req.ID, map[string]any{"error": "memory_id is required"}, "memory_id is required")
			return
		}
		res, err := s.store.RestoreMemory(context.Background(), projectID, memoryID, actor, store.ArchiveAuthorityUserRequest, time.Now().UTC())
		if err != nil {
			s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
			return
		}
		s.sendUIToolResult(req.ID, map[string]any{
			"action": "restore",
			"result": res,
		}, fmt.Sprintf("Restored %s (state: %s).", res.MemoryID, res.State))
	case "list_archived":
		records, err := s.store.ListArchivedMemories(projectID)
		if err != nil {
			s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
			return
		}
		if records == nil {
			records = []store.ArchiveRecord{}
		}
		s.sendUIToolResult(req.ID, map[string]any{
			"action":     "list_archived",
			"project_id": projectID,
			"archived":   records,
			"count":      len(records),
		}, fmt.Sprintf("%d archived memory record(s) in %s.", len(records), projectID))
	default:
		msg := fmt.Sprintf("unsupported lifecycle action %q: expected archive, restore, or list_archived", args.Action)
		s.sendUIToolError(req.ID, map[string]any{"error": msg}, msg)
	}
}

func (s *Server) handleUIImportMemories(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		Source     string `json:"source"`
		DryRun     bool   `json:"dry_run"`
		ProjectDir string `json:"project_dir"`
		HomeDir    string `json:"home_dir"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	source := strings.ToLower(strings.TrimSpace(args.Source))
	if source == "" {
		source = string(importmem.SourceAll)
	}
	if _, err := importmem.ParseSources(source); err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}
	if s.store == nil {
		s.sendUIToolError(req.ID, map[string]any{"error": "store unavailable"}, "store unavailable")
		return
	}
	projectID, resolvedDir := s.resolveUIMemoryProject(args.ProjectDir)
	report, err := importmem.Run(context.Background(), s.store, importmem.ImportOptions{
		ProjectID: projectID,
		RepoRoot:  resolvedDir,
		HomeDir:   strings.TrimSpace(args.HomeDir),
		From:      source,
		DryRun:    args.DryRun,
	})
	if err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error(), "code": importmem.CodeOf(err), "report": report}, err.Error())
		return
	}
	mode := "imported"
	if args.DryRun {
		mode = "previewed"
	}
	summary := fmt.Sprintf("Memory import (%s, %s): %d file(s) scanned, %d candidate(s), %d created, %d instruction file(s) refused.",
		source, mode, report.FilesScanned, report.Candidates, report.Created, report.InstructionsRefused)
	s.sendUIToolResult(req.ID, map[string]any{
		"report": report,
	}, summary)
}

func (s *Server) handleUICapturePause(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		Action     string `json:"action"`
		Reason     string `json:"reason"`
		ProjectDir string `json:"project_dir"`
		Global     bool   `json:"global"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "status"
	}
	if s.store == nil {
		s.sendUIToolError(req.ID, map[string]any{"error": "store unavailable"}, "store unavailable")
		return
	}
	projectID, _ := s.resolveUIMemoryProject(args.ProjectDir)

	switch action {
	case "status":
		// read-only
	case "pause":
		if err := s.store.PauseCapture(projectID, strings.TrimSpace(args.Reason), s.ledgerAgent(), args.Global); err != nil {
			s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
			return
		}
	case "resume":
		if err := s.store.ResumeCapture(projectID, args.Global); err != nil {
			s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
			return
		}
	default:
		msg := fmt.Sprintf("unsupported capture action %q: expected status, pause, or resume", args.Action)
		s.sendUIToolError(req.ID, map[string]any{"error": msg}, msg)
		return
	}

	st, err := s.store.CaptureState(projectID)
	if err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}
	statusStr := "active"
	if st.Paused {
		statusStr = "paused"
	}
	since := ""
	if !st.Since.IsZero() {
		since = st.Since.UTC().Format(time.RFC3339)
	}
	payload := map[string]any{
		"status":     statusStr,
		"paused":     st.Paused,
		"global":     st.Global,
		"reason":     st.Reason,
		"since":      since,
		"project_id": projectID,
	}
	s.sendUIToolResult(req.ID, payload, fmt.Sprintf("Capture for %s is %s.", projectID, statusStr))
}
