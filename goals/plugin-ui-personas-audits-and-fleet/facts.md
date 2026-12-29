# Facts: Add 31-persona squad recommender, Mystery Audit viewer, worktree fleet, and Upstream MCP toggles

## Live Source Grounding
- `internal/persona/`: 31-persona specialist registry across 8 canonical groups (`groups.go`, `persona.go`).
- `internal/audit/`: `RecommendSquad`, `AssessSquadForGoals`, `.sila/reports/` ledger (`report.go`).
- `internal/assess/receipt.go` & `internal/goals/certify.go`: Ed25519 `audit-receipt.json` and `certification.json` (L1-L4).
- `internal/git/worktree.go`, `internal/store/merge_slot.go`, `internal/daemon/`: worktree discovery, merge slot leases, daemon socket status.
- `internal/mcp/upstream_registry.go`, `internal/mcp/upstream_catalog.go`, `internal/mcp/upstream_cache.go`: 8 upstream MCP servers (34 tools) with `UpstreamManager` and SQLite doc auto-caching.

## Invariants
- Fleet & worktree view is strictly read-only (no `git worktree remove` or `tmux` commands from UI).
- Never serialize env vars, API keys, or headers from upstream server configs.
- Zero external Go dependencies; `CGO_ENABLED=0`.

## Git Pin Points
- goal claimed: `a772d2c`
- goal first verification passed: `b37b671`
- goal last verification passed: `b37b671`
