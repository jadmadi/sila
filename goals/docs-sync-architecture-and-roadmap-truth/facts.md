# Facts: Reconcile cli/docs/architecture.md, roadmap.md, mcp.md, and project.jsonc with live counts and MCP Apps

## Live Source Grounding
- `internal/loaders/registry.go`: `AllSources()` registers 13 AI coding harnesses + Git (14 sources).
- `internal/mcp/`: `PublicToolCount = 91` (10 continuity, 13 graph, 91 full), plus 34 upstream catalog tools across 8 servers in `internal/mcp/upstream_catalog.go`.
- `internal/store/memory_lifecycle.go`, `memory_feedback.go`, `internal/importmem/`, `internal/loaders/preflight_gate.go`: all six features still listed under "Next" in `docs/roadmap.md` are already implemented and tested.
- `project.jsonc:56,82`: still mentions "90-tool" / "90 tools" while line 10 says "91 full".

## Invariants
- Never reference private `../research/` files or confidential competitor material in public docs.
- Verify every documented count directly against live Go constants before writing.

## Git Pin Points
- goal first verification passed: `5de042b`
- goal last verification passed: `5de042b`
