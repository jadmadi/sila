# Goal: Add 31-persona squad recommender, Mystery Audit viewer, worktree fleet, and Upstream MCP toggles

## Goal Description
Surface Sila's multi-agent specialist moat inside the Command Center: Goal Detail L1-L4 certification/audit receipt viewer and 31-persona squad recommender (`internal/persona`, `internal/audit`), plus a read-only Fleet & Upstream MCP sub-view showing active git worktrees, merge-slot owner, daemon health, and interactive toggles for Sila's 8 upstream MCP gateways (34 tools + auto-cached offline docs count).

## Context
- Repository / cwd: `/mnt/Jad/github/lab/sila/cli`
- Why: Sila ships a 31-persona registry across 8 groups, Ed25519 Mystery Audit receipts, worktree/merge-slot coordination, and an Upstream MCP Multiplexer (`internal/mcp/upstream_registry.go`) that auto-caches fetched docs into SQLite — surfacing them makes Sila's unique multi-agent governance immediately actionable from Antigravity.
- Ordering note: executes after `plugin-ui-approvals-decisions-and-deep-gates`.

## Dependencies & Execution Order
- **Mode**: Dependent
- **Depends On**: plugin-ui-approvals-decisions-and-deep-gates
- **Sequence**: 583
- **Shape**: ship
- **Tier**: roadmap
- **Memory Protocol**: required

## Files to Touch
- internal/mcp/ui_fleet.go
- internal/mcp/ui_fleet_test.go
- internal/mcp/ui/goals.html

## Fixed Interfaces & Signatures
1. App-only helper tools (when `--ui` enabled, `_meta.ui.visibility = ["app"]`):
   - `ui_goal_audit_and_squad`: `{ "project_dir": string (required), "slug": string (required) }` -> reads `goals/<slug>/certification.json`, `audit-receipt.json`, matching `.sila/reports/*<slug>*` files (capped to 10 summaries), and calls `internal/audit.RecommendSquad` against the 31-persona registry (`internal/persona`). Returns `{ "verification_level": "L0".."L4", "certified": bool, "reviewer": string, "receipt_valid": bool, "reports": [], "recommended_squad": []{id, name, group, reason} }`.
   - `ui_load_fleet_and_upstreams`: `{ "project_dir": string }` -> returns read-only snapshot of git worktrees (`internal/git/worktree.go`), current merge-slot state (`internal/store/merge_slot.go`), daemon status (`internal/daemon`), and `s.upstreamMgr` server list (`name`, `enabled`, `tool_count`, `transport`, `cached_docs_count`).
   - `ui_toggle_upstream`: `{ "server": string (required), "enabled": bool }` -> toggles an allowlisted upstream server on `s.upstreamMgr` (rejects unknown server names with `isError: true`).
2. UI updates (`internal/mcp/ui/goals.html`):
   - Inside Goal Detail: adds collapsible `Certification & Audit` card (L1-L4 badge, reviewer Isnad, clickable report files, and `Recommend Squad` chips with one-click `Attach squad prompt` via `updateModelContext`).
   - Inside `Gates` tab: adds `Gates & Health | Fleet & Upstreams` sub-toggle displaying active worktrees, merge-slot owner, daemon health badge, and interactive switches for Sila's 8 upstream MCP servers (Drizzle, Cloudflare, Astro, AlphaXiv, Science, Stitch, gopls, uicraft).

## Constraints and Non-Goals
- Pure Go `CGO_ENABLED=0`; zero external dependencies; zero tmux spawning or destructive worktree deletion from the UI (Fleet panel is read-only; only `ui_toggle_upstream` mutates upstream enablement).
- Never expose upstream server credentials or env secrets in `ui_load_fleet_and_upstreams` output.

## Example & Edge Case
- Example: `ui_goal_audit_and_squad` on a goal without `certification.json` -> returns `verification_level: "L0"`, `certified: false`, and non-empty `recommended_squad` based on `files_to_touch` and goal description.
- Edge case most likely to fail: `s.upstreamMgr` is `nil` in minimal/test server configurations -> `ui_load_fleet_and_upstreams` MUST return `upstreams: []` cleanly and `ui_toggle_upstream` MUST return `isError: true` ("upstream manager unavailable") without nil-pointer panic.

## Acceptance Criteria
- AC-001: `cd /mnt/Jad/github/lab/sila/cli && go test -race ./internal/mcp/...` exits 0 including `internal/mcp/ui_fleet_test.go`.
- AC-002: Positive test proves `ui_goal_audit_and_squad` parses a synthetic `certification.json`, verifies L1-L4 level, and returns persona recommendations.
- AC-003: Negative tests prove `ui_toggle_upstream` with unknown server `"evil-mcp"` or nil `upstreamMgr` returns `isError: true` with no panic.
- AC-004: Security check — `ui_load_fleet_and_upstreams` output never contains secret environment variable values or auth tokens.
- AC-005: `gofmt -l cmd internal && go vet ./...` exits 0.

## Done Condition
1. All tasks in `plan.md` checked (`- [x]`).
2. Committed on feature branch with `(goals/plugin-ui-personas-audits-and-fleet/goal.md)` under `feat:`.
3. Independently audited with `Verdict: PASS`.
4. `sila goals --json` reports `status: "implemented"`, `verification_status: "verified"`, and clean `git status`.
