# Goal: Embed native SEP-1865 MCP Apps UI resources and core Goals board tools in sila mcp

## Goal Description
Add optional `Title` and `Meta` (`_meta`) fields to `mcp.Tool`, embed `ui://sila/goals.html` and `ui://sila/card.html` into `internal/mcp` via `//go:embed`, and add an opt-in `--ui` flag (`SILA_MCP_UI=1`) on `sila mcp` serving in-process Goals, Tasks, Dependency DAG, and Portfolio handlers without breaking the existing 10-tool continuity or 91-tool full contracts.

## Context
- Repository / cwd: `/mnt/Jad/github/lab/sila/cli`
- Why: Eliminates the prototype external `sila-ui-mcp` binary and CLI subprocess overhead; lets Antigravity talk directly to one `sila mcp --ui` server with ~2ms in-process `internal/store` and `internal/goals` access while preserving all non-UI MCP clients untouched.
- Ordering note: foundation for sequence 580 through 585.

## Dependencies & Execution Order
- **Mode**: Independent
- **Depends On**: none
- **Sequence**: 579
- **Shape**: ship
- **Tier**: immediate
- **Memory Protocol**: required

## Files to Touch
- internal/mcp/server.go
- internal/mcp/resources.go
- internal/mcp/ui_apps.go
- internal/mcp/ui_apps_test.go
- internal/mcp/ui/goals.html
- internal/mcp/ui/card.html
- cmd/sila/mcp.go

## Fixed Interfaces & Signatures
1. `internal/mcp/server.go`:
   - Extend `Tool` struct (zero bytes added when omitted):
     ```go
     type Tool struct {
         Name        string         `json:"name"`
         Title       string         `json:"title,omitempty"`
         Description string         `json:"description"`
         Category    string         `json:"category,omitempty"`
         InputSchema InputSchema    `json:"inputSchema"`
         Meta        map[string]any `json:"_meta,omitempty"`
     }
     ```
   - Add `uiAppsEnabled bool` field and `SetUIApps(enabled bool)` / `UIAppsEnabled() bool` methods on `*Server`.
   - In `handleRequest` `"tools/list"`: ONLY when `s.uiAppsEnabled` is true, append `s.uiToolDefinitions()` AFTER `FilterToolsByProfile` so `TestContinuityProfileOrderAndBudget` (`<= 12288` bytes) and `TestPublicToolCount` (91) remain 100% intact when `--ui` is false!
   - In `handleRequest` `"tools/call"`: route UI tool names (`open_goals_board`, `load_project_goals`, `get_goal_detail`, `toggle_goal_task`, `goal_action`, `load_portfolio`) to `s.handleUIToolCall` when `s.uiAppsEnabled` is true; return JSON-RPC error `-32602` when disabled.
2. `internal/mcp/resources.go`:
   - When `s.uiAppsEnabled` is true:
     - `resources/list` appends `ui://sila/goals.html` and `ui://sila/card.html` with `mimeType: "text/html;profile=mcp-app"` and `_meta: {"ui": {"prefersBorder": false}}`.
     - `resources/read` serves embedded `ui/goals.html` / `ui/card.html` (or live file override if `SILA_UI_DIR` env var is set for local UI iteration!), returning MIME `text/html;profile=mcp-app`.
     - Unknown `ui://` URIs return JSON-RPC `-32602`.
3. `internal/mcp/ui_apps.go`:
   - Embed `//go:embed ui/goals.html ui/card.html` (seed from the validated host-themed adaptive HTML bundles currently in `~/.gemini/config/plugins/sila/ui/`).
   - Tool `_meta` contract:
     - `open_goals_board`: `_meta.ui.resourceUri = "ui://sila/goals.html"`, `_meta["com.google.antigravity/ui"].entrypoints = [{type:"aux_pane",title:"Sila Goals",tabKey:"resourceUri"}, {type:"global",title:"Sila Goals"}]`.
     - `load_project_goals`, `get_goal_detail`, `toggle_goal_task`, `goal_action`, `load_portfolio`: `_meta.ui.visibility = ["app"]`.
   - All handlers return BOTH concise plain-text `content` AND `structuredContent` capped safely under `512 KiB` (well below Antigravity's `1 MiB` persisted tool-result ceiling).
   - Call `internal/goals` and `s.store` directly in-process (zero `exec.Command("sila", ...)` calls!).
4. `cmd/sila/mcp.go`:
   - Add `--ui` bool flag (default `false`; also enabled when `SILA_MCP_UI=1`), calling `srv.SetUIApps(true)`.

## Constraints and Non-Goals
- Pure Go with `CGO_ENABLED=0`; zero new third-party Go dependencies; zero `node_modules` inside `cli/`.
- Do NOT modify `PublicToolCount` (91) or `ContinuityToolOrder` (10 tools, `<= 12288` bytes).
- Do NOT add Memory feedback, Blast Radius, Approvals, Fleet, or Edge tools in this goal (owned by `580`..`584`).

## Example & Edge Case
- Example: `sila mcp --ui` receives `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"open_goals_board","arguments":{}}}` -> returns `content` text summary + `structuredContent` with `projects`, `board.goals` (including `downstream_slugs`, `tasks`), and `sila_bin`.
- Edge case most likely to fail: `open_goals_board` called with empty `{}` when `cwd` has no `goals/` folder (Antigravity side pane `+` launch passes `{}`). Handler MUST fall back to registered projects in `s.store` that contain a `goals/` directory and return a valid empty-state error string (never a panic or nil slice JSON crash) when zero projects exist.

## Acceptance Criteria
- AC-001: `cd /mnt/Jad/github/lab/sila/cli && go test -race ./internal/mcp/... ./cmd/sila/...` exits 0, including `TestContinuityProfileOrderAndBudget` and `TestPublicToolCount`.
- AC-002: `TestUIAppsDisabledByDefault` proves default `sila mcp` (without `--ui`) omits `ui://` resources from `resources/list`, omits UI tools from `tools/list`, and rejects `open_goals_board` with JSON-RPC error.
- AC-003: `TestUIAppsEnabledWireContract` proves `SetUIApps(true)` lists both `ui://` resources with MIME `text/html;profile=mcp-app`, returns non-empty HTML under `10 MiB`, exposes `open_goals_board` with `aux_pane` + `global` entrypoints, and hides app-only helpers via `visibility: ["app"]`.
- AC-004: Negative case — `toggle_goal_task` with invalid `index: 0` or path-traversal `slug: "../etc"` returns `isError: true` with zero disk writes.
- AC-005: `cd /mnt/Jad/github/lab/sila/cli && gofmt -l cmd internal && go vet ./... && CGO_ENABLED=0 go build ./...` exits 0 with clean output.

## Done Condition
1. All tasks in `plan.md` are checked (`- [x]`).
2. Committed on a feature branch with `(goals/mcp-apps-native-ui-foundation/goal.md)` under `feat:`.
3. Certified with independent audit and standalone `Verdict: PASS`.
4. `sila goals --json` reports `status: "implemented"`, `verification_status: "verified"`, and clean `git status`.
