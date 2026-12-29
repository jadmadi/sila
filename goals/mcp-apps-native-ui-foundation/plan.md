# Plan: Embed native SEP-1865 MCP Apps UI resources and core Goals board tools in sila mcp

## Execution Tasks
- [x] **T-001: Add `Title`/`Meta` (`omitempty`) to `mcp.Tool`, `SetUIApps` on `mcp.Server`, and `--ui` / `SILA_MCP_UI=1` wiring in `cmd/sila/mcp.go`** (AC-001, AC-002).
- [x] **T-002: Seed `internal/mcp/ui/goals.html` and `internal/mcp/ui/card.html` via `//go:embed` and extend `internal/mcp/resources.go` with `ui://sila/goals.html` and `ui://sila/card.html` (plus `SILA_UI_DIR` override)** (AC-002, AC-003).
- [x] **T-003: Implement in-process `open_goals_board`, `load_project_goals`, `get_goal_detail`, `toggle_goal_task`, `goal_action`, and cached `load_portfolio` in `internal/mcp/ui_apps.go` with strict slug validation and `<512 KiB` payload caps** (AC-003, AC-004).
- [x] **T-004: Add table-driven race tests in `internal/mcp/ui_apps_test.go` covering disabled-by-default isolation, SEP-1865 metadata, empty `{}` fallback, path-traversal rejection, and `gofmt`/`go vet`/`go test -race` verification** (AC-001, AC-002, AC-003, AC-004, AC-005).

## Review Boundary
- Independent audit required before certification; return `status: ready_for_review` with exact test outputs and file list.
