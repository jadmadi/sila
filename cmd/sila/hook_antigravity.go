package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jadmadi/sila/internal/dream"
	"github.com/jadmadi/sila/internal/loaders"
	"github.com/jadmadi/sila/internal/store"
)

var (
	secretPatterns = []*regexp.Regexp{
		regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z0-9 ]*PRIVATE KEY-----`),
		regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}\b`),
		regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{20,}\b`),
		regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
		regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}\b`),
		regexp.MustCompile(`\bsk-(?:proj-)?[A-Za-z0-9_-]{24,}\b`),
		regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{30,}\b`),
	}
	destructiveCommandPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\bgit\s+push\b[^\n]*\s(--force|-f|--force-with-lease)\b`),
		regexp.MustCompile(`(?i)\bgit\s+push\s+\S+\s+(\S+:)?\+?(main|master)(\s|$)`),
		regexp.MustCompile(`(?i)\bgit\s+reset\s+--hard\b`),
		regexp.MustCompile(`(?i)\brm\s+-[a-z]*r[a-z]*f[a-z]*\s+(--\s+)?(/|~/?|\$HOME/?)(\s|$)`),
		regexp.MustCompile(`(?i)\brm\s+-[a-z]*f[a-z]*r[a-z]*\s+(--\s+)?(/|~/?|\$HOME/?)(\s|$)`),
	}
	shellMetaChars = []string{"&", ";", "|", "`", "$(", ">", "<", "\n", "\r", "\x00"}
)

func extractCommandFromEnvelope(env *loaders.HookEnvelope) (toolName, cmd string) {
	if env == nil || env.Payload == nil {
		return "", ""
	}
	if tc, ok := env.Payload["toolCall"].(map[string]any); ok {
		if n, ok := tc["name"].(string); ok {
			toolName = strings.TrimSpace(n)
		}
		if args, ok := tc["args"].(map[string]any); ok {
			for _, k := range []string{"CommandLine", "command", "cmd"} {
				if v, ok := args[k].(string); ok && strings.TrimSpace(v) != "" {
					cmd = strings.TrimSpace(v)
					break
				}
			}
		}
	}
	if toolName == "" {
		toolName = hookString(env.Payload, "tool_name", "tool", "name")
	}
	if cmd == "" {
		if ti, ok := env.Payload["tool_input"].(map[string]any); ok {
			for _, k := range []string{"CommandLine", "command", "cmd"} {
				if v, ok := ti[k].(string); ok && strings.TrimSpace(v) != "" {
					cmd = strings.TrimSpace(v)
					break
				}
			}
		}
	}
	if cmd == "" {
		cmd = hookString(env.Payload, "CommandLine", "command")
	}
	return toolName, cmd
}

func isTrustedSilaBinary(bin string) bool {
	switch bin {
	case "sila", "./sila", "./.bin/sila", "/usr/local/bin/sila", "/usr/bin/sila":
		return true
	}
	if !filepath.IsAbs(bin) || strings.Contains(bin, "..") {
		return false
	}
	clean := filepath.Clean(bin)
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if clean == filepath.Join(home, ".local", "bin", "sila") || clean == filepath.Join(home, "go", "bin", "sila") {
			return true
		}
	}
	if exe, err := os.Executable(); err == nil && clean == filepath.Clean(exe) {
		return true
	}
	return false
}

func allFlagsOnly(args []string) bool {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			return false
		}
	}
	return true
}

func isSafeReadOnlySilaCommand(cmd string) bool {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return false
	}
	for i := 0; i < len(cmd); i++ {
		if cmd[i] < 0x20 && cmd[i] != '\t' && cmd[i] != ' ' {
			return false
		}
	}
	for _, meta := range shellMetaChars {
		if strings.Contains(cmd, meta) {
			return false
		}
	}
	fields := strings.Fields(cmd)
	if len(fields) < 2 {
		return false
	}
	if !isTrustedSilaBinary(fields[0]) {
		return false
	}
	sub := fields[1]
	rest := ""
	tail := fields[2:]
	if len(tail) >= 1 {
		rest = tail[0]
	}
	switch sub {
	case "status", "recall", "search", "standup", "digest", "recap", "prime", "salam",
		"doctor", "version", "guide", "edit-check", "safe-delete", "man", "help":
		return true
	case "facts":
		return rest == "verify" || rest == "list" || rest == "show" || (len(tail) > 0 && allFlagsOnly(tail))
	case "goals":
		if rest == "" || rest == "list" || rest == "show" || rest == "status" || allFlagsOnly(tail) {
			return true
		}
		return false
	case "session":
		return rest == "list" || rest == "show" || rest == "status"
	case "handoff":
		return rest == "list" || rest == "show"
	case "graph":
		return rest == "stats" || rest == "query" || rest == "report" || rest == "path"
	case "memory":
		return rest == "list" || rest == "show" || rest == "search"
	case "decision":
		return rest == "list" || rest == "show"
	case "skill":
		return rest == "list" || rest == "search"
	default:
		return false
	}
}

func isDestructiveShellCommand(cmd string) bool {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return false
	}
	for _, re := range destructiveCommandPatterns {
		if re.MatchString(cmd) {
			return true
		}
	}
	return false
}

// evaluateAntigravityPreToolUse returns an Antigravity PreToolUse decision
// object when Sila should auto-approve a safe read-only sila query or force
// confirmation on a destructive shell command.
func evaluateAntigravityPreToolUse(env *loaders.HookEnvelope) (map[string]any, bool) {
	if env == nil || !isAntigravityAgent(env.Agent) {
		return nil, false
	}
	toolName, cmd := extractCommandFromEnvelope(env)
	if toolName != "run_command" || cmd == "" {
		return nil, false
	}
	if isDestructiveShellCommand(cmd) {
		return map[string]any{
			"decision": "force_ask",
			"reason":   "Sila safety guard: confirm destructive shell command before execution.",
		}, true
	}
	if isSafeReadOnlySilaCommand(cmd) {
		return map[string]any{
			"decision": "auto_approve",
			"reason":   "Sila guard: read-only sila inspection command.",
		}, true
	}
	return nil, false
}

// redactSecretsInText scrubs high-confidence credentials and private keys.
func redactSecretsInText(text string) (string, bool) {
	if text == "" {
		return text, false
	}
	out := text
	changed := false
	for _, re := range secretPatterns {
		if re.MatchString(out) {
			out = re.ReplaceAllString(out, "[REDACTED by Sila hook]")
			changed = true
		}
	}
	return out, changed
}

// runAntigravityPostToolUse applies secret redaction and in-band failure recall
// nudges via Antigravity's PostToolUse overwriteResult contract.
func runAntigravityPostToolUse(st *store.Store, env *loaders.HookEnvelope, jsonOut bool) bool {
	if !jsonOut || env == nil || env.Event != loaders.EventPostToolUse || !isAntigravityAgent(env.Agent) {
		return false
	}
	rawResult, _ := env.Payload["result"].(string)
	updated, redacted := redactSecretsInText(rawResult)

	nudgeAttached := false
	if st != nil {
		if nudge := dream.BuildFailureNudge(st, env.ProjectID, env.Payload, 3); nudge != nil && len(nudge.Matches) > 0 {
			var sb strings.Builder
			if updated != "" {
				sb.WriteString(updated)
				if !strings.HasSuffix(updated, "\n") {
					sb.WriteByte('\n')
				}
				sb.WriteByte('\n')
			}
			sb.WriteString(fmt.Sprintf("[Sila Recall] Prior matches for %q:\n", nudge.Query))
			for _, m := range nudge.Matches {
				if trimmed := strings.TrimSpace(m); trimmed != "" {
					sb.WriteString("- ")
					sb.WriteString(trimmed)
					sb.WriteByte('\n')
				}
			}
			updated = sb.String()
			nudgeAttached = true
		}
	}

	if !redacted && !nudgeAttached {
		return false
	}
	b, err := json.Marshal(map[string]any{"overwriteResult": updated})
	if err != nil {
		return false
	}
	_, _ = fmt.Fprintln(os.Stdout, string(b))
	return true
}

// isStopContinuationOrBusy prevents Stop-hook infinite loops and respects
// Antigravity's continuationActive / fullyIdle signals.
func isStopContinuationOrBusy(payload map[string]any) bool {
	if payload == nil {
		return false
	}
	for _, key := range []string{"stop_hook_active", "continuationActive", "continuation_active"} {
		if active, ok := payload[key].(bool); ok && active {
			return true
		}
	}
	if idle, ok := payload["fullyIdle"].(bool); ok && !idle {
		return true
	}
	return false
}

// runPortableHook handles the Agent Plugins 1.1.0 snake_case hook protocol.
// Unlike native hooks, no-opinion MUST write empty stdout (never "{}") and exit 0.
func runPortableHook(dbPath string, stdin io.Reader, stdout io.Writer) {
	raw, err := io.ReadAll(io.LimitReader(stdin, loaders.MaxToolHookPayloadBytes+1))
	if err != nil || len(raw) == 0 || len(raw) > loaders.MaxToolHookPayloadBytes {
		return
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return
	}
	event := hookString(payload, "hook_event_name")
	cwd := hookString(payload, "cwd")
	switch event {
	case "SessionStart":
		if st, err := store.Open(dbPath); err == nil {
			defer st.Close()
			pid := store.ProjectID(cwd)
			if brief, err := dream.BuildPrimeBrief(st, pid, cwd, 5, 600); err == nil && strings.TrimSpace(brief.Markdown) != "" {
				_ = json.NewEncoder(stdout).Encode(map[string]string{"additional_context": brief.Markdown})
			}
		}
	case "PreToolUse":
		toolName := hookString(payload, "tool_name")
		cmd := ""
		if ti, ok := payload["tool_input"].(map[string]any); ok {
			for _, k := range []string{"CommandLine", "command", "cmd"} {
				if v, ok := ti[k].(string); ok && strings.TrimSpace(v) != "" {
					cmd = strings.TrimSpace(v)
					break
				}
			}
		}
		if (toolName == "run_command" || toolName == "Bash") && isDestructiveShellCommand(cmd) {
			_ = json.NewEncoder(stdout).Encode(map[string]string{
				"decision": "deny",
				"reason":   "Sila portable safety guard blocked a destructive shell command.",
			})
		}
	case "PostToolUse":
		if st, err := store.Open(dbPath); err == nil {
			defer st.Close()
			pid := store.ProjectID(cwd)
			if nudge := dream.BuildFailureNudge(st, pid, payload, 3); nudge != nil && len(nudge.Matches) > 0 {
				var lines []string
				for _, m := range nudge.Matches {
					if trimmed := strings.TrimSpace(m); trimmed != "" {
						lines = append(lines, "- "+trimmed)
					}
				}
				_ = json.NewEncoder(stdout).Encode(map[string]string{
					"additional_context": fmt.Sprintf("[Sila Recall] Prior matches for %q:\n%s", nudge.Query, strings.Join(lines, "\n")),
				})
			}
		}
	case "UserPromptSubmit", "Stop":
		// Fail-open no-opinion (empty stdout) unless explicitly configured.
	}
}
