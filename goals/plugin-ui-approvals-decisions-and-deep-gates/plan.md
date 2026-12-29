# Plan: Add Approval Desk, Decision Log/ADRs, inline gate/handoff cards, and deep Gates tab controls

## Execution Tasks
- [x] **T-001: Implement `show_gate_card`, `show_handoff_card`, `ui_load_handoffs`, `ui_handoff_action`, `ui_approval_action`, `ui_load_decisions`, `ui_decision_action`, and `ui_load_health_and_gates` in `internal/mcp/ui_governance.go`** (AC-001, AC-002, AC-003, AC-004).
- [x] **T-002: Update `internal/mcp/ui/goals.html` (Approvals & Decisions sub-view + deep Gates controls) and `internal/mcp/ui/card.html` (total handoffs counter + gate modes)** (AC-001).
- [x] **T-003: Add table-driven race tests in `internal/mcp/ui_governance_test.go` covering 120-handoff cap regression, approval state transitions, decision/ADR CRUD, and invalid mode rejection** (AC-001, AC-002, AC-003, AC-004).
- [x] **T-004: Run `gofmt -l cmd internal && go vet ./... && go test -race ./internal/mcp/...` and capture evidence with `Verdict: PASS`** (AC-001, AC-005).

## Review Boundary
- Independent audit required before certification; return `status: ready_for_review` with receipts.
