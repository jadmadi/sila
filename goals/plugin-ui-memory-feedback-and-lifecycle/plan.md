# Plan: Add active memory feedback, quick capture, archive/restore, import, and privacy pause to Sila MCP Apps

## Execution Tasks
- [x] **T-001: Implement `show_recall_card`, `ui_search_memory`, `ui_memory_feedback`, `ui_memory_capture`, `ui_memory_lifecycle`, `ui_import_memories`, and `ui_capture_pause` in `internal/mcp/ui_memory.go`** (AC-001, AC-002, AC-003, AC-004, AC-005).
- [x] **T-002: Update `internal/mcp/ui/goals.html` (Memory tab + topbar pause pill) and `internal/mcp/ui/card.html` (thumbs up/down feedback on recall hits) keeping strict CSP and host theme tokens** (AC-001).
- [x] **T-003: Write table-driven race tests in `internal/mcp/ui_memory_test.go` covering positive flows plus invalid signals, refused hard delete, instruction-file import refusal, secret redaction, and pause/resume** (AC-001, AC-002, AC-003, AC-004, AC-005).
- [x] **T-004: Run `gofmt -l cmd internal && go vet ./... && go test -race ./internal/mcp/...` and capture evidence with `Verdict: PASS`** (AC-001).

## Review Boundary
- Independent audit required; return `status: ready_for_review` with files, commands/exits, and receipts.
