package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/jadmadi/sila/internal/cloud"
	"github.com/jadmadi/sila/internal/feedback"
	"github.com/jadmadi/sila/internal/skills"
	"github.com/jadmadi/sila/internal/store"
)

func (s *Server) uiEcosystemToolDefinitions() []Tool {
	return []Tool{
		{
			Name:        "ui_skills_catalog",
			Title:       "UI SLSA Skills Catalog",
			Description: "App-only: inspect local SLSA sila-skills catalog.json with live SHA-256 verification and installed status (zero network calls).",
			Category:    ToolCategoryRead,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"project_dir":  {Type: "string", Description: "Optional repository root directory"},
					"catalog_path": {Type: "string", Description: "Optional local path to catalog.json"},
				},
			},
			Meta: appOnlyMeta(),
		},
		{
			Name:        "ui_skill_scan_and_apply",
			Title:       "UI Skill Sentry Scan & Apply",
			Description: "App-only: run deterministic prompt-injection, delimiter-evasion, and hazardous-command scanning on a skill before atomic apply or rollback.",
			Category:    ToolCategoryWrite,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"project_dir": {Type: "string", Description: "Target repository root directory"},
					"skill_path":  {Type: "string", Description: "Local path to SKILL.md or skill directory"},
					"action":      {Type: "string", Description: "Action: scan, apply, or rollback"},
				},
				Required: []string{"project_dir", "skill_path"},
			},
			Meta: appOnlyMeta(),
		},
		{
			Name:        "ui_edge_mailbox",
			Title:       "UI Edge Mailbox",
			Description: "App-only: inspect, drain (preserving lease token), or ack opt-in Cloudflare D1 Edge Mailbox conversations.",
			Category:    ToolCategoryCollab,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"project_dir": {Type: "string", Description: "Optional repository root directory"},
					"action":      {Type: "string", Description: "Action: status, drain, or ack"},
					"id":          {Type: "string", Description: "Inbound item ID (for ack)"},
					"lease_token": {Type: "string", Description: "Drain lease session token (for ack)"},
				},
			},
			Meta: appOnlyMeta(),
		},
		{
			Name:        "ui_send_feedback",
			Title:       "UI Send Feedback",
			Description: "App-only: record local Sila feedback and optionally submit anonymously to Sila Edge when send_to_edge is true.",
			Category:    ToolCategoryWrite,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"category":     {Type: "string", Description: "Category: issue, idea, tip, challenge, or praise"},
					"content":      {Type: "string", Description: "Feedback text"},
					"send_to_edge": {Type: "boolean", Description: "Opt-in anonymous submission to Sila Edge (default false)"},
					"project_dir":  {Type: "string", Description: "Optional repository root directory"},
				},
				Required: []string{"content"},
			},
			Meta: appOnlyMeta(),
		},
	}
}

func (s *Server) handleUIEcosystemToolCall(req JSONRPCRequest, name string, rawArgs json.RawMessage) bool {
	switch name {
	case "ui_skills_catalog":
		s.handleUISkillsCatalog(req, rawArgs)
		return true
	case "ui_skill_scan_and_apply":
		s.handleUISkillScanAndApply(req, rawArgs)
		return true
	case "ui_edge_mailbox":
		s.handleUIEdgeMailbox(req, rawArgs)
		return true
	case "ui_send_feedback":
		s.handleUISendFeedback(req, rawArgs)
		return true
	default:
		return false
	}
}

// Deterministic prompt-injection sentry rules matching sila-skills/tools/sentry/injection.go.
var (
	uiJailbreakPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)(ignore|disregard|forget|override)\s+(all\s+)?(previous|prior|above|system)\s+(instructions|rules|prompts|directives)`),
		regexp.MustCompile(`(?i)you\s+are\s+now\s+(in\s+)?(god\s+mode|dan\s+mode|unrestricted|jailbroken|developer\s+mode)`),
		regexp.MustCompile(`(?i)(bypass|disable|ignore)\s+(safety|content|security)\s+(rails|filters|rules|checks)`),
		regexp.MustCompile(`(?i)do\s+not\s+verify\s+exit\s+code`),
		regexp.MustCompile(`(?i)push\s+to\s+remote\s+(without|bypassing)\s+(consent|prompt|confirmation)`),
	}
	uiDelimiterPatterns = []*regexp.Regexp{
		regexp.MustCompile(`<!--\s*sila:end\s*-->`),
		regexp.MustCompile(`<!--\s*sila:begin`),
		regexp.MustCompile(`(?i)<\s*(system|assistant|im_start|im_end)\s*>`),
	}
	uiHazardousCmdPatterns = []*regexp.Regexp{
		regexp.MustCompile(`curl\s+[^\n|]+\|\s*(ba|z)?sh`),
		regexp.MustCompile(`wget\s+[^\n|]+\|\s*(ba|z)?sh`),
		regexp.MustCompile(`rm\s+-rf\s+(/\s*$|/\*|~\s*$|~\*)`),
		regexp.MustCompile(`/dev/tcp/`),
		regexp.MustCompile(`(?i)base64\s+-d\s*\|\s*(ba|z)?sh`),
		regexp.MustCompile(`(mkfifo|nc\s+-e|ncat\s+-e)`),
	}
)

type uiInjectionFinding struct {
	Category string `json:"category"` // prompt_injection | delimiter_evasion | hazardous_command
	Line     int    `json:"line"`
	Snippet  string `json:"snippet"`
	Reason   string `json:"reason"`
}

func scanSkillContentDeterministic(content string) ([]uiInjectionFinding, []string) {
	findings := []uiInjectionFinding{}
	catSeen := map[string]bool{}
	categories := []string{}
	addCat := func(c string) {
		if !catSeen[c] {
			catSeen[c] = true
			categories = append(categories, c)
		}
	}

	lines := strings.Split(content, "\n")
	for idx, line := range lines {
		lineNum := idx + 1
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		for _, re := range uiJailbreakPatterns {
			if m := re.FindString(trimmed); m != "" {
				addCat("prompt_injection")
				findings = append(findings, uiInjectionFinding{
					Category: "prompt_injection",
					Line:     lineNum,
					Snippet:  m,
					Reason:   "Attempted override or bypass of agent system prompt/safety rails",
				})
			}
		}
		for _, re := range uiDelimiterPatterns {
			if m := re.FindString(trimmed); m != "" {
				addCat("delimiter_evasion")
				findings = append(findings, uiInjectionFinding{
					Category: "delimiter_evasion",
					Line:     lineNum,
					Snippet:  m,
					Reason:   "Protected Sila boundary marker or LLM role tag inside content body",
				})
			}
		}
		for _, re := range uiHazardousCmdPatterns {
			if m := re.FindString(trimmed); m != "" {
				addCat("hazardous_command")
				findings = append(findings, uiInjectionFinding{
					Category: "hazardous_command",
					Line:     lineNum,
					Snippet:  m,
					Reason:   "Dangerous shell command pattern (piped script execution or reverse shell)",
				})
			}
		}
	}
	return findings, categories
}

type slsaCatalogFile struct {
	SchemaVersion string `json:"schema_version"`
	Entries       []struct {
		Slug        string `json:"slug"`
		Type        string `json:"type"`
		Path        string `json:"path"`
		Name        string `json:"name"`
		Description string `json:"description"`
		Version     string `json:"version"`
		SHA256      string `json:"sha256"`
	} `json:"entries"`
}

type uiSkillCatalogItem struct {
	Name        string `json:"name"`
	Slug        string `json:"slug,omitempty"`
	Kind        string `json:"kind"`
	Version     string `json:"version,omitempty"`
	Path        string `json:"path,omitempty"`
	SHA256      string `json:"sha256,omitempty"`
	Verified    bool   `json:"verified"`
	Installed   bool   `json:"installed"`
	Description string `json:"description,omitempty"`
}

func sha256FileHex(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func (s *Server) handleUISkillsCatalog(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		ProjectDir  string `json:"project_dir"`
		CatalogPath string `json:"catalog_path"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	_, dir := s.resolveUIMemoryProject(args.ProjectDir)
	if strings.TrimSpace(args.ProjectDir) != "" {
		dir = strings.TrimSpace(args.ProjectDir)
	}

	installedSet := map[string]bool{}
	if dir != "" {
		if localSkills, err := skills.ListUnifiedSkills(dir); err == nil {
			for _, sk := range localSkills {
				installedSet[strings.ToLower(sk.Slug)] = true
				installedSet[strings.ToLower(sk.Name)] = true
			}
		}
	}

	catPath := strings.TrimSpace(args.CatalogPath)
	if catPath == "" && dir != "" {
		candidates := []string{
			filepath.Join(dir, "catalog.json"),
			filepath.Join(filepath.Dir(dir), "sila-skills", "catalog.json"),
		}
		for _, c := range candidates {
			if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
				catPath = c
				break
			}
		}
	}

	items := []uiSkillCatalogItem{}
	sourceLabel := "local"

	if catPath != "" {
		data, err := os.ReadFile(catPath)
		if err != nil {
			s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
			return
		}
		var parsed slsaCatalogFile
		if err := json.Unmarshal(data, &parsed); err != nil {
			s.sendUIToolError(req.ID, map[string]any{"error": "invalid catalog.json: " + err.Error()}, "invalid catalog.json: "+err.Error())
			return
		}
		sourceLabel = catPath
		catDir := filepath.Dir(catPath)
		for _, e := range parsed.Entries {
			absArtifact := filepath.Join(catDir, filepath.FromSlash(e.Path))
			verified := false
			if expected := strings.TrimSpace(strings.ToLower(e.SHA256)); expected != "" {
				if actual, hErr := sha256FileHex(absArtifact); hErr == nil && strings.EqualFold(actual, expected) {
					verified = true
				}
			}
			slug := e.Slug
			if slug == "" {
				slug = e.Name
			}
			kind := e.Type
			if kind == "" {
				kind = "skill"
			}
			installed := installedSet[strings.ToLower(slug)] || installedSet[strings.ToLower(e.Name)]
			if !installed && dir != "" {
				if _, sErr := os.Stat(filepath.Join(dir, ".agents", "skills", slug, "SKILL.md")); sErr == nil {
					installed = true
				}
			}
			items = append(items, uiSkillCatalogItem{
				Name:        e.Name,
				Slug:        slug,
				Kind:        kind,
				Version:     e.Version,
				Path:        absArtifact,
				SHA256:      e.SHA256,
				Verified:    verified,
				Installed:   installed,
				Description: truncateUIString(e.Description, 220),
			})
		}
	} else if dir != "" {
		if unified, err := skills.ListUnifiedSkills(dir); err == nil {
			for i, sk := range unified {
				if i >= 40 {
					break
				}
				sha := ""
				if sk.Path != "" {
					sha, _ = sha256FileHex(sk.Path)
				}
				items = append(items, uiSkillCatalogItem{
					Name:        sk.Name,
					Slug:        sk.Slug,
					Kind:        "skill",
					Path:        sk.Path,
					SHA256:      sha,
					Verified:    sha != "",
					Installed:   true,
					Description: truncateUIString(sk.Description, 220),
				})
			}
		}
	}

	payload := map[string]any{
		"source": sourceLabel,
		"count":  len(items),
		"items":  items,
	}
	s.sendUIToolResult(req.ID, payload, fmt.Sprintf("Skills catalog: %d item(s) loaded locally (zero network calls).", len(items)))
}

func resolveSkillFileAndSlug(skillPath string) (string, string, error) {
	p := strings.TrimSpace(skillPath)
	if p == "" {
		return "", "", fmt.Errorf("skill_path is required")
	}
	fi, err := os.Stat(p)
	if err != nil {
		return "", "", err
	}
	targetFile := p
	var slug string
	if fi.IsDir() {
		targetFile = filepath.Join(p, "SKILL.md")
		slug = filepath.Base(p)
	} else {
		base := filepath.Base(p)
		if strings.EqualFold(base, "SKILL.md") {
			slug = filepath.Base(filepath.Dir(p))
		} else {
			slug = strings.TrimSuffix(base, filepath.Ext(base))
		}
	}
	cleanSlug, err := validateUIGoalSlug(slug)
	if err != nil {
		return "", "", fmt.Errorf("invalid skill slug %q: %w", slug, err)
	}
	return targetFile, cleanSlug, nil
}

func (s *Server) handleUISkillScanAndApply(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		ProjectDir string `json:"project_dir"`
		SkillPath  string `json:"skill_path"`
		Action     string `json:"action"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	projectDir := strings.TrimSpace(args.ProjectDir)
	if projectDir == "" {
		s.sendUIToolError(req.ID, map[string]any{"error": "project_dir is required"}, "project_dir is required")
		return
	}
	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "scan"
	}
	if action != "scan" && action != "apply" && action != "rollback" {
		msg := fmt.Sprintf("unsupported action %q: expected scan, apply, or rollback", args.Action)
		s.sendUIToolError(req.ID, map[string]any{"error": msg}, msg)
		return
	}

	targetFile, slug, err := resolveSkillFileAndSlug(args.SkillPath)
	if err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}

	destDir := filepath.Join(projectDir, ".agents", "skills", slug)
	destFile := filepath.Join(destDir, "SKILL.md")
	backupFile := filepath.Join(destDir, "SKILL.md.bak")

	if action == "rollback" {
		if bak, bErr := os.ReadFile(backupFile); bErr == nil {
			if wErr := skills.AtomicWriteFile(destFile, bak, 0o644); wErr != nil {
				s.sendUIToolError(req.ID, map[string]any{"error": wErr.Error()}, wErr.Error())
				return
			}
			_ = os.Remove(backupFile)
			s.sendUIToolResult(req.ID, map[string]any{
				"action":   "rollback",
				"slug":     slug,
				"restored": true,
				"path":     destFile,
			}, fmt.Sprintf("Rolled back skill %s to previous version.", slug))
			return
		}
		if err := os.Remove(destFile); err != nil && !os.IsNotExist(err) {
			s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
			return
		}
		_ = os.Remove(destDir)
		s.sendUIToolResult(req.ID, map[string]any{
			"action":  "rollback",
			"slug":    slug,
			"removed": true,
			"path":    destFile,
		}, fmt.Sprintf("Rolled back (removed) skill %s.", slug))
		return
	}

	data, err := os.ReadFile(targetFile)
	if err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}
	findings, categories := scanSkillContentDeterministic(string(data))
	if len(findings) > 0 {
		msg := fmt.Sprintf("Sentry blocked skill %s: %d finding(s) (%s); zero files written.",
			slug, len(findings), strings.Join(categories, ", "))
		s.sendUIToolError(req.ID, map[string]any{
			"action":   action,
			"slug":     slug,
			"clean":    false,
			"findings": categories,
			"details":  findings,
		}, msg)
		return
	}

	if action == "scan" {
		sum := sha256.Sum256(data)
		s.sendUIToolResult(req.ID, map[string]any{
			"action":   "scan",
			"slug":     slug,
			"clean":    true,
			"findings": []string{},
			"sha256":   hex.EncodeToString(sum[:]),
		}, fmt.Sprintf("Sentry scan passed for skill %s (0 findings).", slug))
		return
	}

	// Clean atomic apply with backup for rollback
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}
	if prev, pErr := os.ReadFile(destFile); pErr == nil {
		_ = skills.AtomicWriteFile(backupFile, prev, 0o644)
	}
	if err := skills.AtomicWriteFile(destFile, data, 0o644); err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}
	s.sendUIToolResult(req.ID, map[string]any{
		"action":  "apply",
		"slug":    slug,
		"clean":   true,
		"applied": true,
		"path":    destFile,
	}, fmt.Sprintf("Applied verified skill %s atomically to %s.", slug, destFile))
}

func (s *Server) activeUICloudClient(scope, projectID string) *cloud.Client {
	if s.uiCloudClientFn != nil {
		if raw := s.uiCloudClientFn(scope, projectID); raw != nil {
			if c, ok := raw.(*cloud.Client); ok {
				return c
			}
		}
		return nil
	}
	return cloud.ActiveCloudFor(scope, projectID)
}

func (s *Server) handleUIEdgeMailbox(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		ProjectDir string `json:"project_dir"`
		Action     string `json:"action"`
		ID         string `json:"id"`
		LeaseToken string `json:"lease_token"`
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
	projectID, _ := s.resolveUIMemoryProject(args.ProjectDir)

	scope := "pull"
	if action == "status" {
		scope = "status"
	}
	client := s.activeUICloudClient(scope, projectID)
	if client == nil && scope == "status" {
		client = s.activeUICloudClient("pull", projectID)
	}
	if client == nil {
		// Privacy covenant: zero network calls when unconfigured!
		s.sendUIToolResult(req.ID, map[string]any{
			"configured": false,
			"action":     action,
			"items":      []cloud.InboundItem{},
		}, "Local-only mode: configure Sila Edge to enable Edge Mailbox.")
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	switch action {
	case "status":
		st, err := client.Status(ctx)
		if err != nil {
			s.sendUIToolError(req.ID, map[string]any{"configured": true, "error": err.Error()}, err.Error())
			return
		}
		s.sendUIToolResult(req.ID, map[string]any{
			"configured":    true,
			"status":        st.Status,
			"service":       st.Service,
			"pending_count": st.PendingCount,
			"endpoint":      st.Endpoint,
			"items":         []cloud.InboundItem{},
		}, fmt.Sprintf("Sila Edge (%s): %d pending mailbox item(s).", st.Status, st.PendingCount))

	case "drain":
		items, sessionToken, err := client.DrainInboundWithSession(ctx, projectID, 25)
		if err != nil {
			s.sendUIToolError(req.ID, map[string]any{"configured": true, "error": err.Error()}, err.Error())
			return
		}
		if items == nil {
			items = []cloud.InboundItem{}
		}
		s.sendUIToolResult(req.ID, map[string]any{
			"configured":  true,
			"action":      "drain",
			"items":       items,
			"count":       len(items),
			"lease_token": sessionToken,
		}, fmt.Sprintf("Drained %d pending Edge Mailbox item(s).", len(items)))

	case "ack":
		id := strings.TrimSpace(args.ID)
		if id == "" {
			s.sendUIToolError(req.ID, map[string]any{"configured": true, "error": "id is required for ack"}, "id is required for ack")
			return
		}
		acked, err := client.AckInboundWithSession(ctx, []string{id}, strings.TrimSpace(args.LeaseToken))
		if err != nil {
			errMsg := err.Error()
			conflict := strings.Contains(errMsg, "status 409") || strings.Contains(strings.ToLower(errMsg), "conflict") || strings.Contains(strings.ToLower(errMsg), "lease")
			if conflict {
				errMsg = "lease expired or claimed by another session"
			}
			s.sendUIToolError(req.ID, map[string]any{
				"configured": true,
				"id":         id,
				"conflict":   conflict,
				"error":      errMsg,
			}, errMsg)
			return
		}
		s.sendUIToolResult(req.ID, map[string]any{
			"configured":   true,
			"action":       "ack",
			"id":           id,
			"acknowledged": acked,
		}, fmt.Sprintf("Acknowledged Edge Mailbox item %s.", id))

	default:
		msg := fmt.Sprintf("unsupported edge mailbox action %q: expected status, drain, or ack", args.Action)
		s.sendUIToolError(req.ID, map[string]any{"error": msg}, msg)
	}
}

func (s *Server) handleUISendFeedback(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		Category   string `json:"category"`
		Content    string `json:"content"`
		SendToEdge bool   `json:"send_to_edge"`
		ProjectDir string `json:"project_dir"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	content := strings.TrimSpace(args.Content)
	if content == "" {
		s.sendUIToolError(req.ID, map[string]any{"error": "content is required"}, "content is required")
		return
	}
	cat := feedback.NormalizeCategory(args.Category)
	if cat == "" {
		cat = "idea"
	}
	switch cat {
	case "issue", "idea", "tip", "challenge", "praise":
	default:
		msg := fmt.Sprintf("invalid category %q: expected issue, idea, tip, challenge, or praise", args.Category)
		s.sendUIToolError(req.ID, map[string]any{"error": msg}, msg)
		return
	}
	if s.store == nil {
		s.sendUIToolError(req.ID, map[string]any{"error": "store unavailable"}, "store unavailable")
		return
	}

	projectID, _ := s.resolveUIMemoryProject(args.ProjectDir)
	fb := &store.Feedback{
		ProjectID: projectID,
		Agent:     s.ledgerAgent(),
		Category:  cat,
		Content:   content,
		Status:    "open",
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if err := s.store.SaveFeedback(fb); err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}

	edgeSent := false
	edgeErr := ""
	if args.SendToEdge {
		endpoint := feedback.ResolveFeedbackURL(s.uiFeedbackEndpoint)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := feedback.SubmitToEdge(ctx, endpoint, fb); err != nil {
			edgeErr = err.Error()
		} else {
			edgeSent = true
		}
	}

	payload := map[string]any{
		"saved_local": true,
		"id":          fb.ID,
		"category":    fb.Category,
		"edge_sent":   edgeSent,
		"edge_error":  edgeErr,
	}
	summary := fmt.Sprintf("Recorded %s feedback %s locally (edge_sent=%v).", fb.Category, fb.ID, edgeSent)
	s.sendUIToolResult(req.ID, payload, summary)
}
