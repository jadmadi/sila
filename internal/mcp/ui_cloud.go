package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jadmadi/sila/internal/cloud"
	"github.com/jadmadi/sila/internal/config"
)

// uiCloudProvider is the narrow adapter seam for remote storage / sync
// providers configurable from the Sila Memory -> Storage & Cloud UI.
// Future providers (for example, Turso/libSQL or Postgres) implement this
// interface and register in uiCloudProviderRegistry without changing the UI RPC.
type uiCloudProvider interface {
	ID() string
	Descriptor() uiCloudProviderDesc
	Read(cfg *config.Config) uiCloudProviderState
	Save(cfg *config.Config, input uiCloudSaveInput) error
	Test(ctx context.Context, cfg *config.Config) uiCloudTestResult
}

type uiCloudProviderDesc struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Summary      string   `json:"summary"`
	Supported    bool     `json:"supported"`
	ScopeChoices []string `json:"scope_choices"`
}

type uiCloudProviderState struct {
	ProviderID       string   `json:"provider_id"`
	Enabled          bool     `json:"enabled"`
	Endpoint         string   `json:"endpoint"`
	AccountID        string   `json:"account_id"`
	DatabaseID       string   `json:"database_id"`
	Scopes           []string `json:"scopes"`
	Projects         []string `json:"projects"`
	HasCloudToken    bool     `json:"has_cloud_token"`
	HasProviderToken bool     `json:"has_provider_token"`
	CLISnippet       string   `json:"cli_snippet"`
}

type uiCloudSaveInput struct {
	ProviderID       string   `json:"provider_id"`
	Enabled          *bool    `json:"enabled"`
	Endpoint         *string  `json:"endpoint"`
	AccountID        *string  `json:"account_id"`
	DatabaseID       *string  `json:"database_id"`
	Scopes           []string `json:"scopes"`
	ScopesSet        bool     `json:"scopes_set"`
	Projects         []string `json:"projects"`
	ProjectsSet      bool     `json:"projects_set"`
	CloudToken       string   `json:"cloud_token"`
	ClearCloudToken  bool     `json:"clear_cloud_token"`
	ProviderToken    string   `json:"provider_token"`
	ClearProviderTok bool     `json:"clear_provider_token"`
}

type uiCloudTestResult struct {
	OK           bool   `json:"ok"`
	Status       string `json:"status"`
	LatencyMS    int64  `json:"latency_ms"`
	PendingCount int    `json:"pending_count,omitempty"`
	Message      string `json:"message"`
}

type cloudflareD1Provider struct{}

func (cloudflareD1Provider) ID() string { return "cloudflare-d1" }

func (cloudflareD1Provider) Descriptor() uiCloudProviderDesc {
	return uiCloudProviderDesc{
		ID:           "cloudflare-d1",
		Name:         "Cloudflare D1 (Sila Edge)",
		Summary:      "Sync memories, goals, and handoffs to your own Cloudflare Worker + D1 database. Local SQLite remains your primary store.",
		Supported:    true,
		ScopeChoices: []string{"facts", "memos", "goals", "handoffs"},
	}
}

func (cloudflareD1Provider) Read(cfg *config.Config) uiCloudProviderState {
	if cfg == nil {
		cfg = &config.Config{}
	}
	scopes := append([]string(nil), cfg.CloudScopes...)
	if scopes == nil {
		scopes = []string{}
	}
	projects := append([]string(nil), cfg.CloudProjects...)
	if projects == nil {
		projects = []string{}
	}
	return uiCloudProviderState{
		ProviderID:       "cloudflare-d1",
		Enabled:          cfg.CloudEnabled,
		Endpoint:         strings.TrimSpace(cfg.CloudEndpoint),
		AccountID:        strings.TrimSpace(cfg.CloudflareAccountID),
		DatabaseID:       strings.TrimSpace(cfg.CloudflareD1DatabaseID),
		Scopes:           scopes,
		Projects:         projects,
		HasCloudToken:    strings.TrimSpace(cfg.CloudToken) != "",
		HasProviderToken: strings.TrimSpace(cfg.CloudflareAPIToken) != "",
		CLISnippet:       "sila config set cloud_enabled true && sila config set cloud_endpoint https://your-worker.example.com && sila config set cloud_token <token>",
	}
}

func validateCloudEndpointURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] < 0x20 || trimmed[i] == 0x7f {
			return "", errors.New("cloud endpoint URL must not contain control characters")
		}
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return "", fmt.Errorf("enter a valid URL starting with https:// (got %q)", trimmed)
	}
	if parsed.User != nil {
		return "", errors.New("cloud endpoint URL must not contain embedded credentials; enter your token in the token field instead")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("cloud endpoint URL must not contain query parameters or fragments")
	}
	host := strings.ToLower(parsed.Hostname())
	isLoopback := host == "127.0.0.1" || host == "localhost" || host == "::1"
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && isLoopback) {
		return "", errors.New("cloud endpoint must use https:// (plain http:// is allowed only for localhost)")
	}
	return strings.TrimRight(trimmed, "/"), nil
}

func cleanStringList(items []string) []string {
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, it := range items {
		v := strings.TrimSpace(it)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func (cloudflareD1Provider) Save(cfg *config.Config, in uiCloudSaveInput) error {
	if cfg == nil {
		return errors.New("config is nil")
	}
	if in.Endpoint != nil {
		cleanURL, err := validateCloudEndpointURL(*in.Endpoint)
		if err != nil {
			return err
		}
		cfg.CloudEndpoint = cleanURL
	}
	if in.AccountID != nil {
		cfg.CloudflareAccountID = strings.TrimSpace(*in.AccountID)
	}
	if in.DatabaseID != nil {
		cfg.CloudflareD1DatabaseID = strings.TrimSpace(*in.DatabaseID)
	}
	if in.ScopesSet {
		cfg.CloudScopes = cleanStringList(in.Scopes)
	}
	if in.ProjectsSet {
		cfg.CloudProjects = cleanStringList(in.Projects)
	}
	if in.ClearCloudToken {
		cfg.CloudToken = ""
	} else if tok := strings.TrimSpace(in.CloudToken); tok != "" {
		cfg.CloudToken = tok
	}
	if in.ClearProviderTok {
		cfg.CloudflareAPIToken = ""
	} else if tok := strings.TrimSpace(in.ProviderToken); tok != "" {
		cfg.CloudflareAPIToken = tok
	}
	if in.Enabled != nil {
		cfg.CloudEnabled = *in.Enabled
	}
	return nil
}

func (cloudflareD1Provider) Test(ctx context.Context, cfg *config.Config) uiCloudTestResult {
	if cfg == nil {
		return uiCloudTestResult{OK: false, Status: "unconfigured", Message: "Config could not be loaded."}
	}
	endpoint := strings.TrimSpace(cfg.CloudEndpoint)
	token := strings.TrimSpace(cfg.CloudToken)
	if endpoint == "" {
		return uiCloudTestResult{OK: false, Status: "missing_endpoint", Message: "Enter your Cloudflare Worker endpoint URL first."}
	}
	if token == "" {
		return uiCloudTestResult{OK: false, Status: "missing_token", Message: "Save your Sila Edge token first, then test the connection."}
	}
	t0 := time.Now()
	testCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	status, err := cloud.NewClient(endpoint, token, nil).Status(testCtx)
	ms := time.Since(t0).Milliseconds()
	if err != nil {
		return uiCloudTestResult{
			OK:        false,
			Status:    "unreachable",
			LatencyMS: ms,
			Message:   fmt.Sprintf("Could not reach %s (%v). Check the endpoint URL and token.", endpoint, err),
		}
	}
	return uiCloudTestResult{
		OK:           true,
		Status:       status.Status,
		LatencyMS:    ms,
		PendingCount: status.PendingCount,
		Message:      fmt.Sprintf("Connected to %s in %dms (%d pending items).", endpoint, ms, status.PendingCount),
	}
}

func uiCloudProviderRegistry() []uiCloudProvider {
	return []uiCloudProvider{
		cloudflareD1Provider{},
	}
}

func lookupUICloudProvider(id string) uiCloudProvider {
	target := strings.ToLower(strings.TrimSpace(id))
	if target == "" {
		target = "cloudflare-d1"
	}
	for _, p := range uiCloudProviderRegistry() {
		if p.ID() == target {
			return p
		}
	}
	return nil
}

func (s *Server) uiCloudToolDefinitions() []Tool {
	return []Tool{
		{
			Name:        "ui_cloud_config",
			Title:       "UI Storage & Cloud Sync Config",
			Description: "App-only: inspect local SQLite stats and configure or test a cloud sync provider (Cloudflare D1 adapter).",
			Category:    ToolCategoryCollab,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"action":               {Type: "string", Description: "Action: get (default), save, or test"},
					"provider_id":          {Type: "string", Description: "Provider adapter ID (default: cloudflare-d1)"},
					"enabled":              {Type: "boolean", Description: "Enable or pause cloud sync"},
					"endpoint":             {Type: "string", Description: "HTTPS Worker/Edge sync URL"},
					"account_id":           {Type: "string", Description: "Cloudflare Account ID"},
					"database_id":          {Type: "string", Description: "Cloudflare D1 Database ID"},
					"scopes":               {Type: "array", Description: "Allowed sync scopes"},
					"scopes_set":           {Type: "boolean", Description: "True when updating scopes"},
					"projects":             {Type: "array", Description: "Allowed project IDs (empty = all)"},
					"projects_set":         {Type: "boolean", Description: "True when updating projects"},
					"cloud_token":          {Type: "string", Description: "Write-only Edge auth token (never echoed back)"},
					"clear_cloud_token":    {Type: "boolean", Description: "Clear stored Edge auth token"},
					"provider_token":       {Type: "string", Description: "Write-only Cloudflare API token (never echoed back)"},
					"clear_provider_token": {Type: "boolean", Description: "Clear stored Cloudflare API token"},
				},
			},
			Meta: appOnlyMeta(),
		},
	}
}

func (s *Server) buildLocalSQLiteSummary() map[string]any {
	out := map[string]any{
		"db_path":        "",
		"size_bytes":     int64(0),
		"projects":       0,
		"messages":       0,
		"facts":          0,
		"verified_facts": 0,
	}
	if s.store == nil {
		return out
	}
	out["db_path"] = s.store.Path
	if s.store.Path != "" {
		if fi, err := os.Stat(s.store.Path); err == nil {
			out["size_bytes"] = fi.Size()
		}
	}
	if st, err := s.store.Status(); err == nil && st != nil {
		out["projects"] = st.Projects
		out["messages"] = st.Messages
		out["facts"] = st.Facts
		out["verified_facts"] = st.VerifiedFacts
	}
	return out
}

func (s *Server) handleUICloudConfig(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		Action string `json:"action"`
		uiCloudSaveInput
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "get"
	}
	provider := lookupUICloudProvider(args.ProviderID)
	if provider == nil {
		msg := fmt.Sprintf("unknown cloud provider %q", args.ProviderID)
		s.sendUIToolError(req.ID, map[string]any{"error": msg}, msg)
		return
	}

	cfgPath := s.uiConfigPath
	cfg, err := config.Load(cfgPath)
	if err != nil {
		cfg = &config.Config{}
	}

	descs := make([]uiCloudProviderDesc, 0, len(uiCloudProviderRegistry()))
	for _, p := range uiCloudProviderRegistry() {
		descs = append(descs, p.Descriptor())
	}

	switch action {
	case "get":
		state := provider.Read(cfg)
		s.sendUIToolResult(req.ID, map[string]any{
			"local_sqlite":    s.buildLocalSQLiteSummary(),
			"active_provider": provider.ID(),
			"providers":       descs,
			"config":          state,
		}, fmt.Sprintf("Loaded storage config (provider: %s, enabled: %v).", provider.ID(), state.Enabled))

	case "save":
		if err := provider.Save(cfg, args.uiCloudSaveInput); err != nil {
			s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
			return
		}
		if err := config.Save(cfgPath, cfg); err != nil {
			s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
			return
		}
		state := provider.Read(cfg)
		s.sendUIToolResult(req.ID, map[string]any{
			"saved":           true,
			"local_sqlite":    s.buildLocalSQLiteSummary(),
			"active_provider": provider.ID(),
			"providers":       descs,
			"config":          state,
		}, fmt.Sprintf("Saved %s settings.", provider.Descriptor().Name))

	case "test":
		res := provider.Test(context.Background(), cfg)
		state := provider.Read(cfg)
		s.sendUIToolResult(req.ID, map[string]any{
			"test":            res,
			"active_provider": provider.ID(),
			"providers":       descs,
			"config":          state,
		}, res.Message)

	default:
		msg := fmt.Sprintf("unsupported cloud config action %q: expected get, save, or test", action)
		s.sendUIToolError(req.ID, map[string]any{"error": msg}, msg)
	}
}
