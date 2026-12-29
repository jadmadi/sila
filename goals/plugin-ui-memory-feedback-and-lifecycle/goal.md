# Goal: Add active memory feedback, quick capture, archive/restore, import, and privacy pause to Sila MCP Apps

## Goal Description
Wire Sila's active memory lifecycle directly into the Command Center and inline `show_recall_card`: retrieval-bound relevance feedback (`helped`, `verified`, `less_important`, `irrelevant`, `wrong`), quick Save Memo / Save Lesson capture, reversible archive/restore (24h undo), redacted Claude/Codex/Grok memory import, and a header Privacy Pause toggle.

## Context
- Repository / cwd: `/mnt/Jad/github/lab/sila/cli`
- Why: Recall is currently read-only in the UI. Surfacing Sila's existing `memory_feedback` (90-day half-life, +/-120 rank cap), `memory_lifecycle` (reversible archive, refused hard delete), `importmem`, and `capture` pause controls makes memory actively self-improving and privacy-controllable from Antigravity.
- Ordering note: executes immediately after `mcp-apps-native-ui-foundation`.

## Dependencies & Execution Order
- **Mode**: Dependent
- **Depends On**: mcp-apps-native-ui-foundation
- **Sequence**: 580
- **Shape**: ship
- **Tier**: immediate
- **Memory Protocol**: required

## Files to Touch
- internal/mcp/ui_memory.go
- internal/mcp/ui_memory_test.go
- internal/mcp/ui/goals.html
- internal/mcp/ui/card.html

## Fixed Interfaces & Signatures
1. Inline model-callable tool (when `--ui` enabled):
   - `show_recall_card`: `_meta.ui.resourceUri = "ui://sila/card.html"` (no `aux_pane`/`global`). Input: `{ "query": string (required), "project_dir": string (optional), "as_of": string (optional RFC3339) }`. Returns top <=6 recall hits + <=4 omni items, each carrying `memory_id`, `retrieval_id`, `grounded`, `repo_files`, capped under `128 KiB`.
2. App-only helper tools (`_meta.ui.visibility = ["app"]`):
   - `ui_search_memory`: `{ "query": string (required), "project_dir": string, "as_of": string }` -> combined `recall` + `omni` + `capture_paused: bool` + `archived_count: int`.
   - `ui_memory_feedback`: `{ "memory_id": string (required), "signal": "helped"|"verified"|"less_important"|"irrelevant"|"wrong", "retrieval_id": string, "note": string }` -> persists via `internal/store` (`memory_feedback.go`) and returns updated rank delta.
   - `ui_memory_capture`: `{ "kind": "memo"|"lesson", "project_dir": string, "text": string (required), "cause": string, "fix": string, "files": []string }` -> writes grounded memo or lesson via `internal/store`.
   - `ui_memory_lifecycle`: `{ "action": "archive"|"restore"|"list_archived", "memory_id": string, "reason": string }` -> uses `ArchiveMemory` / `RestoreMemory`; hard-delete is forbidden (`RefuseMemoryHardDelete`).
   - `ui_import_memories`: `{ "source": "claude"|"codex"|"grok"|"all", "dry_run": bool, "project_dir": string }` -> calls `internal/importmem` (redacts secrets; refuses instruction files with `IMPORT_INSTRUCTIONS_REFUSED`).
   - `ui_capture_pause`: `{ "action": "status"|"pause"|"resume", "reason": string }` -> calls `internal/store/capture.go`.
3. UI updates (`internal/mcp/ui/goals.html` & `card.html`):
   - Thumbs-up (`helped`) and thumbs-down (`irrelevant`) buttons on every recall hit in BOTH Memory tab and inline `show_recall_card`.
   - Quick `+ Memo / Lesson` drawer, `Archived` toggle with `Restore` button, `Import Memories` button (preview dry-run first, then confirm), and a compact `Paused` / `Recording` indicator pill in the topbar.

## Constraints and Non-Goals
- Pure Go `CGO_ENABLED=0`; zero external Go deps; keep `goals.html` + `card.html` self-contained under CSP `default-src 'none'` using host theme tokens.
- Never allow hard deletion of memories; never import `AGENTS.md`/`CLAUDE.md`/`GEMINI.md` instruction files (`IMPORT_INSTRUCTIONS_REFUSED`).
- Do NOT touch `PublicToolCount` (91) or `ContinuityToolOrder` (10).

## Example & Edge Case
- Example: `ui_memory_feedback` with `{"memory_id":"mem_fact_123","signal":"helped"}` -> returns `{ "recorded": true, "signal": "helped" }` and persists feedback row in SQLite.
- Edge case most likely to fail: `ui_import_memories` given a path containing an instruction file (`CLAUDE.md`) or raw API token -> MUST redact secret patterns and refuse instruction files cleanly without partial writes.

## Acceptance Criteria
- AC-001: `cd /mnt/Jad/github/lab/sila/cli && go test -race ./internal/mcp/...` exits 0 including all new tests in `internal/mcp/ui_memory_test.go`.
- AC-002: Negative case — `ui_memory_feedback` with unknown signal `"delete"` or empty `memory_id` returns `isError: true` and writes 0 rows.
- AC-003: Negative case — `ui_memory_lifecycle` with `action: "delete"` returns `isError: true` (refuses hard delete).
- AC-004: Negative case — `ui_import_memories` skips/refuses instruction files (`CLAUDE.md`/`AGENTS.md`) and redacts synthetic secret tokens in imported content.
- AC-005: `ui_capture_pause` toggles pause -> status=`paused` -> resume -> status=`active` cleanly in an isolated temp DB.

## Done Condition
1. All tasks in `plan.md` checked (`- [x]`).
2. Committed on feature branch with `(goals/plugin-ui-memory-feedback-and-lifecycle/goal.md)` under `feat:`.
3. Independently audited with `Verdict: PASS`.
4. `sila goals --json` reports `status: "implemented"`, `verification_status: "verified"`, and clean `git status`.
