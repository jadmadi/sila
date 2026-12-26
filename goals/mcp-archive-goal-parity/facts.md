# Facts: Expose archive_goal MCP tool for goal lifecycle parity (#40)

## Architectural Invariants & Constraints
- Ground all implementations in official repository standards.
- Ensure deterministic verification before closing goal.

## File & Interface Contracts
- Relevant files:
  - `internal/mcp/tools_ops.go`
  - `internal/mcp/tools_core.go`
  - `internal/mcp/handlers_goals.go`
  - `internal/mcp/server_test.go`
  - `docs/mcp.md`
  - `README.md`

## Git Pin Points
- goal created: `081a7cf`
- goal first verification passed: `b7400cd`
- goal last verification passed: `766afc4`
