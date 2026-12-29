# Goal: Reconcile cli/docs/architecture.md, roadmap.md, mcp.md, and project.jsonc with live counts and MCP Apps

## Goal Description
Bring `docs/architecture.md`, `docs/roadmap.md`, `docs/mcp.md`, and `project.jsonc` into exact agreement with live code counts (13 harness loaders + Git = 14, 91 core public MCP tools + 34 upstream catalog tools, shipped `sila/memory/v1` / recall packs / recall gate / relevance feedback / archive-restore / `sila import`), and add a verified documentation section for `sila mcp --ui` and `plugins/sila/`.

## Context
- Repository / cwd: `/mnt/Jad/github/lab/sila/cli`
- Why: Ecosystem audit surfaced concrete doc-vs-code drift: `docs/architecture.md` still cites 10 loaders and 63 MCP tools, `project.jsonc` cites 90 tools in two places and 91 in one, and `docs/roadmap.md` still lists six shipped memory features under "Next".
- Ordering note: independent documentation reconciliation; document live tree state accurately if executed before sequence 585.

## Dependencies & Execution Order
- **Mode**: Independent
- **Depends On**: none
- **Sequence**: 586
- **Shape**: ship
- **Tier**: roadmap
- **Memory Protocol**: required

## Files to Touch
- docs/architecture.md
- docs/roadmap.md
- docs/mcp.md
- project.jsonc

## Fixed Requirements
1. Derive EVERY number directly from live code (`internal/loaders/registry.go:AllSources()`, `internal/mcp/PublicToolCount`, `internal/mcp/upstream_catalog.go`, `internal/cli/registry.go`) — never hardcode unverified counts.
2. Update `docs/architecture.md`: replace stale "10 loaders" and "63 MCP tools" with live verified counts (13 AI harnesses + Git = 14 sources; 91 core public MCP tools + 34 upstream multiplexed tools across 8 servers).
3. Update `docs/roadmap.md`: move already-shipped features (`sila/memory/v1`, context-aware recall pack, pre-tool recall gate, retrieval-bound relevance feedback, reversible archive/restore, and `sila import`) from "Next" into "Shipped" with file references.
4. Update `docs/mcp.md` and `project.jsonc` (`lastEdit` in `YY-MM-DD-HH-MM`): make tool counts consistent across every field (`91` full, `10` continuity, `13` graph, `34` upstream catalog) and document `--ui` MCP Apps support cleanly.

## Constraints and Non-Goals
- Allowed scope: `docs/architecture.md`, `docs/roadmap.md`, `docs/mcp.md`, and `project.jsonc` only.
- Never copy confidential material from `../research/` into public `cli/docs/`.
- Do not invent unshipped features as shipped.

## Example & Edge Case
- Example: `grep -n "90-tool\|63 MCP" docs/architecture.md project.jsonc` returns zero stale matches after completion.
- Edge case most likely to fail: `project.jsonc` is JSONC with comments — verify valid syntax after edit and keep `lastEdit` formatted `YY-MM-DD-HH-MM`.

## Acceptance Criteria
- AC-001: `cd /mnt/Jad/github/lab/sila/cli && ! grep -nE "10 loaders|63 MCP tools|90-tool|all 90 tools" docs/architecture.md project.jsonc` exits 0 (zero stale counts).
- AC-002: Every file path cited in updated `docs/architecture.md`, `docs/roadmap.md`, and `docs/mcp.md` exists on disk (`sila facts verify` exits 0).
- AC-003: `cd /mnt/Jad/github/lab/sila/cli && go test -race ./internal/mcp/...` exits 0 (no contract test regressions).
- AC-004: Negative case — `grep -rn "sila-research\|competitive/" docs/ project.jsonc` returns 0 matches (zero private research leakage).

## Done Condition
1. All tasks in `plan.md` checked (`- [x]`).
2. Committed on feature branch with `(goals/docs-sync-architecture-and-roadmap-truth/goal.md)` under `chore:` or `feat:`.
3. Independently audited with `Verdict: PASS`.
4. `sila goals --json` reports `status: "implemented"`, `verification_status: "verified"`, and clean `git status`.
