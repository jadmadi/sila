# Plan: Add SLSA skills browser with prompt-injection sentry and opt-in Edge Mailbox inbox

## Execution Tasks
- [x] **T-001: Implement `ui_skills_catalog`, deterministic prompt-injection scanner + `ui_skill_scan_and_apply`, `ui_edge_mailbox`, and `ui_send_feedback` in `internal/mcp/ui_ecosystem.go`** (AC-001, AC-002, AC-003, AC-004).
- [x] **T-002: Update `internal/mcp/ui/goals.html` with `Skills & Sentry`, opt-in `Edge Inbox`, and About drawer `Send Feedback` form** (AC-001).
- [x] **T-003: Add table-driven race tests in `internal/mcp/ui_ecosystem_test.go` covering SHA-256 mismatch, all 3 injection classes, unconfigured-cloud zero-network check, and `httptest` 409 lease conflict handling** (AC-001, AC-002, AC-003, AC-004).
- [x] **T-004: Run `gofmt -l cmd internal && go vet ./... && go test -race ./internal/mcp/...` and record evidence with `Verdict: PASS`** (AC-001, AC-005).

## Review Boundary
- Independent audit required before certification; return `status: ready_for_review` with receipts.
