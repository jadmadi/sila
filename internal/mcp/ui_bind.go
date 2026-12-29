package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	uiBindDefaultTTL      = 60 * time.Second
	uiBindDefaultMaxSlots = 64
	uiBindDefaultMaxWait  = 12 * time.Second
	uiBindMinTokenLen     = 24
	uiBindMaxTokenLen     = 64
)

type uiBindSlot struct {
	projectDir   string
	fulfilled    bool
	rejected     bool
	rejectReason string
	expiresAt    time.Time
	seq          uint64
	ready        chan struct{}
}

// uiBindStore is a bounded, concurrency-safe, single-use rendezvous table for
// Bind to Workspace handshakes between Sila's MCP App UI and the host agent.
type uiBindStore struct {
	mu      sync.Mutex
	nextSeq uint64
	slots   map[string]*uiBindSlot
}

func newUIBindStore() *uiBindStore {
	return &uiBindStore{slots: make(map[string]*uiBindSlot)}
}

func isValidUIBindToken(token string) bool {
	if len(token) < uiBindMinTokenLen || len(token) > uiBindMaxTokenLen {
		return false
	}
	for i := 0; i < len(token); i++ {
		c := token[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_'
		if !ok {
			return false
		}
	}
	return true
}

// resolvePathPrefixWithSymlinks resolves symlinks even when trailing path
// segments do not yet exist by walking up to the deepest existing ancestor.
func resolvePathPrefixWithSymlinks(p string) string {
	clean := filepath.Clean(strings.TrimSpace(p))
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	if real, err := filepath.EvalSymlinks(clean); err == nil {
		return real
	}
	var tail []string
	cur := clean
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			parts := make([]string, 0, len(tail)+1)
			parts = append(parts, real)
			for i := len(tail) - 1; i >= 0; i-- {
				parts = append(parts, tail[i])
			}
			return filepath.Join(parts...)
		}
	}
}

func isPluginProtectedPath(dir string) bool {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" || filepath.Clean(trimmed) == "." {
		return false
	}
	clean := resolvePathPrefixWithSymlinks(trimmed)
	for _, envKey := range []string{"PLUGIN_ROOT", "PLUGIN_DATA", "SILA_PLUGIN_DATA"} {
		v := strings.TrimSpace(os.Getenv(envKey))
		if v == "" || strings.Contains(v, "${") {
			continue
		}
		root := resolvePathPrefixWithSymlinks(v)
		if clean == root || strings.HasPrefix(clean, root+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func (b *uiBindStore) pruneLocked(now time.Time) {
	for k, sl := range b.slots {
		if now.After(sl.expiresAt) {
			delete(b.slots, k)
		}
	}
	for len(b.slots) >= uiBindDefaultMaxSlots {
		var oldestKey string
		var oldestSeq uint64
		for k, sl := range b.slots {
			if oldestKey == "" || sl.seq < oldestSeq {
				oldestKey = k
				oldestSeq = sl.seq
			}
		}
		if oldestKey == "" {
			break
		}
		delete(b.slots, oldestKey)
	}
}

func (b *uiBindStore) Fulfill(token, projectDir string) error {
	if !isValidUIBindToken(token) {
		return errors.New("invalid bind_token format")
	}
	dir := strings.TrimSpace(projectDir)
	if dir == "" {
		return errors.New("project_dir is required to fulfill bind_token")
	}
	if isPluginProtectedPath(dir) {
		return fmt.Errorf("refused to bind plugin directory %q as a workspace", dir)
	}
	now := time.Now()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pruneLocked(now)
	sl, ok := b.slots[token]
	if !ok {
		b.nextSeq++
		sl = &uiBindSlot{expiresAt: now.Add(uiBindDefaultTTL), seq: b.nextSeq, ready: make(chan struct{})}
		b.slots[token] = sl
	}
	if sl.fulfilled || sl.rejected {
		return nil
	}
	sl.projectDir = dir
	sl.fulfilled = true
	close(sl.ready)
	return nil
}

func (b *uiBindStore) Fail(token, reason string) error {
	if !isValidUIBindToken(token) {
		return errors.New("invalid bind_token format")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "No active workspace is attached to this conversation."
	}
	now := time.Now()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pruneLocked(now)
	sl, ok := b.slots[token]
	if !ok {
		b.nextSeq++
		sl = &uiBindSlot{expiresAt: now.Add(uiBindDefaultTTL), seq: b.nextSeq, ready: make(chan struct{})}
		b.slots[token] = sl
	}
	if sl.fulfilled || sl.rejected {
		return nil
	}
	sl.rejected = true
	sl.rejectReason = reason
	close(sl.ready)
	return nil
}

func (b *uiBindStore) Wait(ctx context.Context, token string, timeout time.Duration) (status, projectDir, reason string, err error) {
	if !isValidUIBindToken(token) {
		return "error", "", "", errors.New("invalid bind_token format")
	}
	if timeout <= 0 || timeout > uiBindDefaultMaxWait {
		timeout = uiBindDefaultMaxWait
	}
	now := time.Now()
	b.mu.Lock()
	b.pruneLocked(now)
	sl, ok := b.slots[token]
	if !ok {
		b.nextSeq++
		sl = &uiBindSlot{expiresAt: now.Add(uiBindDefaultTTL), seq: b.nextSeq, ready: make(chan struct{})}
		b.slots[token] = sl
	}
	ready := sl.ready
	b.mu.Unlock()

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-ready:
		b.mu.Lock()
		defer b.mu.Unlock()
		delete(b.slots, token)
		if sl.rejected {
			return "rejected", "", sl.rejectReason, nil
		}
		return "bound", sl.projectDir, "", nil
	case <-timer.C:
		return "pending", "", "", nil
	case <-ctx.Done():
		return "pending", "", "", ctx.Err()
	}
}

// SetUIApps enables or disables embedded SEP-1865 MCP Apps UI resources and tools.
func (s *Server) SetUIApps(enabled bool) {
	s.uiAppsEnabled = enabled
}

// UIAppsEnabled reports whether embedded MCP Apps UI resources and tools are enabled.
func (s *Server) UIAppsEnabled() bool {
	return s.uiAppsEnabled
}

// uiAppsActive reports whether MCP Apps UI resources and tools should be exposed
// to the current client (explicitly enabled via --ui or advertised via
// capabilities.extensions["io.modelcontextprotocol/ui"]).
func (s *Server) uiAppsActive() bool {
	return s.uiAppsEnabled || s.clientSupportsUI
}

// ClientSupportsUI reports whether the connected client advertised the
// io.modelcontextprotocol/ui extension during initialize.
func (s *Server) ClientSupportsUI() bool {
	return s.clientSupportsUI
}

func detectClientUICapability(params json.RawMessage) bool {
	var p struct {
		Capabilities struct {
			Extensions   map[string]any `json:"extensions"`
			Experimental map[string]any `json:"experimental"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return false
	}
	if _, ok := p.Capabilities.Extensions["io.modelcontextprotocol/ui"]; ok {
		return true
	}
	_, ok := p.Capabilities.Experimental["io.modelcontextprotocol/ui"]
	return ok
}

func (s *Server) bindStore() *uiBindStore {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.uiBind == nil {
		s.uiBind = newUIBindStore()
	}
	return s.uiBind
}

func (s *Server) uiBindToolDefinitions() []Tool {
	return []Tool{
		{
			Name:        "ui_wait_bind",
			Title:       "UI Wait Workspace Bind",
			Description: "App-only: wait up to 12 seconds for a pending Bind to Workspace handshake token.",
			Category:    ToolCategoryRead,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"bind_token": {Type: "string", Description: "Single-use URL-safe bind token (24..64 chars)"},
					"timeout_ms": {Type: "integer", Description: "Wait burst in ms (max 12000)"},
				},
				Required: []string{"bind_token"},
			},
			Meta: appOnlyMeta(),
		},
	}
}

func (s *Server) handleUIWaitBind(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		BindToken string `json:"bind_token"`
		TimeoutMS int    `json:"timeout_ms"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	timeout := uiBindDefaultMaxWait
	if args.TimeoutMS > 0 {
		timeout = time.Duration(args.TimeoutMS) * time.Millisecond
		if timeout > uiBindDefaultMaxWait {
			timeout = uiBindDefaultMaxWait
		}
	}
	status, dir, reason, err := s.bindStore().Wait(context.Background(), strings.TrimSpace(args.BindToken), timeout)
	if err != nil {
		s.sendUIToolError(req.ID, map[string]any{"status": "error", "error": err.Error()}, err.Error())
		return
	}
	out := map[string]any{"status": status}
	if dir != "" {
		out["project_dir"] = dir
	}
	if reason != "" {
		out["reason"] = reason
	}
	s.sendUIToolResult(req.ID, out, fmt.Sprintf("Bind status: %s", status))
}
