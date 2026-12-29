# Plan: Add inline AST blast-radius card and Knowledge Graph / Fact Drift explorer to Sila MCP Apps

## Execution Tasks
- [x] **T-001: Implement `show_blast_radius_card`, `ui_graph_and_drift`, and `ui_reconcile_drift` in `internal/mcp/ui_graph.go`** (AC-001, AC-002, AC-003, AC-004).
- [x] **T-002: Add `blast_radius` renderer to `internal/mcp/ui/card.html` and `Graph & Drift` sub-view to `Memory` tab in `internal/mcp/ui/goals.html`** (AC-001).
- [x] **T-003: Add table-driven race tests in `internal/mcp/ui_graph_test.go` using synthetic Go fixture packages and isolated temp SQLite stores** (AC-001, AC-002, AC-003, AC-004).
- [x] **T-004: Run `gofmt -l cmd internal && go vet ./... && go test -race ./internal/mcp/...` and write evidence with `Verdict: PASS`** (AC-001, AC-005).

## Review Boundary
- Independent audit required before certification; return `status: ready_for_review` with exact command receipts.
