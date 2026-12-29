# Plan: Add 31-persona squad recommender, Mystery Audit viewer, worktree fleet, and Upstream MCP toggles

## Execution Tasks
- [x] **T-001: Implement `ui_goal_audit_and_squad`, `ui_load_fleet_and_upstreams`, and `ui_toggle_upstream` in `internal/mcp/ui_fleet.go` with nil-safe `upstreamMgr` guards and zero secret leakage** (AC-001, AC-002, AC-003, AC-004).
- [x] **T-002: Update `internal/mcp/ui/goals.html` with Goal Detail `Certification & Audit` card + `Gates` tab `Fleet & Upstreams` sub-view** (AC-001).
- [x] **T-003: Add table-driven race tests in `internal/mcp/ui_fleet_test.go` covering uncertified/certified goals, nil `upstreamMgr`, unknown upstream rejection, and secret redaction** (AC-001, AC-002, AC-003, AC-004).
- [x] **T-004: Run `gofmt -l cmd internal && go vet ./... && go test -race ./internal/mcp/...` and record evidence with `Verdict: PASS`** (AC-001, AC-005).

## Review Boundary
- Independent audit required before certification; return `status: ready_for_review` with receipts.
