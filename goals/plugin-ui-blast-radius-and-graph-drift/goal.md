# Goal: Add inline AST blast-radius card and Knowledge Graph / Fact Drift explorer to Sila MCP Apps

## Goal Description
Add an inline `show_blast_radius_card` MCP App tool that combines AST caller checks (`edit-check` / `safe-delete`), graph impact (`AffectedBy`), targeted tests (`testmatrix`), and symbol-pinned notes (`sila note --symbol`), plus a Graph Doctor and SHA-256 Fact Drift sub-view inside the Command Center Memory tab.

## Context
- Repository / cwd: `/mnt/Jad/github/lab/sila/cli`
- Why: Sila's unified code+memory graph (`internal/graph`, `internal/contract`, `internal/testmatrix`) and SHA-256 file-grounded fact ledger (`internal/store/facts_integrity.go`) are core differentiators that prevent breaking refactors and expose stale documentation/claims — neither is visible in the plugin yet.
- Ordering note: executes after `plugin-ui-memory-feedback-and-lifecycle` to keep `goals.html` edits conflict-free.

## Dependencies & Execution Order
- **Mode**: Dependent
- **Depends On**: plugin-ui-memory-feedback-and-lifecycle
- **Sequence**: 581
- **Shape**: ship
- **Tier**: immediate
- **Memory Protocol**: required

## Files to Touch
- internal/mcp/ui_graph.go
- internal/mcp/ui_graph_test.go
- internal/mcp/ui/goals.html
- internal/mcp/ui/card.html

## Fixed Interfaces & Signatures
1. Inline model-callable tool (when `--ui` enabled):
   - `show_blast_radius_card`: `_meta.ui.resourceUri = "ui://sila/card.html"`. Input: `{ "symbol": string (required), "project_dir": string, "mode": "edit"|"delete" }`.
   - Calls `internal/contract.EditCheck` (or `VerifySafeDelete` when `mode == "delete"`), `internal/graph.AffectedBy`, `internal/testmatrix.SelectTargetedTests`, and symbol notes lookup.
   - Returns `card_type: "blast_radius"`, `safe_to_delete: bool`, `callers: []{file, line, snippet}` (max 30), `affected_nodes: []string` (max 30), `targeted_tests: []string` (max 25), `symbol_notes: []string` (max 10).
2. App-only helper tools (`_meta.ui.visibility = ["app"]`):
   - `ui_graph_and_drift`: `{ "project_dir": string }` -> calls `internal/graph.AnalyzeGraph` / `GraphDoctor` (god nodes, surprising bridges, community count, modularity Q) AND `internal/store.VerifyChainExplained` + `AuditFileGrounding` (hash chain valid bool, broken file refs capped to 30, total drifted count).
   - `ui_reconcile_drift`: `{ "project_dir": string, "dry_run": bool }` -> previews or executes drift reconciliation via existing store/reconcile logic (never silently deletes facts; marks/quarantines cleanly).
3. UI updates (`internal/mcp/ui/card.html` & `goals.html`):
   - `card.html`: renders `card_type === "blast_radius"` with traffic-light safety badge (`Safe to delete` / `N callers affected`), clickable caller file chips (`toggle-aux-pane`), targeted `go test` command copy/attach chip, and symbol notes.
   - `goals.html`: adds `Search | Graph & Drift` sub-toggle inside the `Memory` tab displaying Graph Doctor findings, Fact Ledger chain badge, and broken file references with one-click file open + `Preview Reconcile` / `Reconcile`.

## Constraints and Non-Goals
- Pure Go `CGO_ENABLED=0`; zero external graph/JS visualization libraries (use clean lightweight HTML/CSS/SVG).
- Read-only for `show_blast_radius_card` and `ui_graph_and_drift`; `ui_reconcile_drift` defaults to `dry_run: true` if omitted.
- Cap all list fields so `structuredContent` never exceeds `256 KiB`.

## Example & Edge Case
- Example: `show_blast_radius_card` with `{"symbol":"ResolveIdentity","mode":"delete","project_dir":"<repo>"}` -> `safe_to_delete: false`, non-empty `callers` with exact `file:line`, and matching `targeted_tests`.
- Edge case most likely to fail: calling `show_blast_radius_card` on a non-Go project (no `.go` files) or a symbol that does not exist -> MUST return a clean structured result (`callers: []`, `note: "no Go AST matches"`, `isError: false`), never panic or hang.

## Acceptance Criteria
- AC-001: `cd /mnt/Jad/github/lab/sila/cli && go test -race ./internal/mcp/...` exits 0 including `internal/mcp/ui_graph_test.go`.
- AC-002: Positive case — on a synthetic Go package fixture in `t.TempDir()`, `show_blast_radius_card` finds an existing caller (`safe_to_delete: false`) and returns `safe_to_delete: true` for an unreferenced helper function.
- AC-003: Negative case — empty `symbol` returns `isError: true`; missing/non-Go directory returns valid empty structured card without error panic.
- AC-004: `ui_graph_and_drift` reports `chain_valid: true` on a clean synthetic store and surfaces broken `file_refs_exist` entries when a cited file is absent on disk.
- AC-005: `gofmt -l cmd internal && go vet ./...` exits 0.

## Done Condition
1. All tasks in `plan.md` checked (`- [x]`).
2. Committed on feature branch with `(goals/plugin-ui-blast-radius-and-graph-drift/goal.md)` under `feat:`.
3. Independently audited with `Verdict: PASS`.
4. `sila goals --json` reports `status: "implemented"`, `verification_status: "verified"`, and clean `git status`.
