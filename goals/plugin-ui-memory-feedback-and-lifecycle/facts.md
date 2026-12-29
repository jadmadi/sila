# Facts: Add active memory feedback, quick capture, archive/restore, import, and privacy pause to Sila MCP Apps

## Live Source Grounding
- `internal/store/memory_feedback.go`: implements retrieval-bound feedback (`helped`, `verified`, `less_important`, `irrelevant`, `wrong`), 90-day half-life decay, +/-120 rank cap.
- `internal/store/memory_lifecycle.go`: implements `ArchiveMemory`, `RestoreMemory`, `SupersedeMemory`, `RefuseMemoryHardDelete`.
- `internal/store/as_of.go`: implements `FactsVisibleAt` and `MemoryRecordsVisibleAt` for point-in-time `--as-of` queries.
- `internal/store/capture.go`: implements capture pause/resume/forget state.
- `internal/importmem/`: implements `discover.go`, `parse.go`, `redact.go` with `IMPORT_INSTRUCTIONS_REFUSED` guard.
- `internal/mcp/ui_apps.go` (created by prerequisite `mcp-apps-native-ui-foundation`): owns the `--ui` tool registry and `ui://` embedded HTML bundles.

## Invariants
- Synthetic isolated `t.TempDir()` SQLite stores for every test; never mutate `~/.local/share/sila/sila.db`.
- Every `structuredContent` response stays under `512 KiB`.
- Host-adaptive CSS tokens only (no hardcoded dark/light clashing colors).

## Git Pin Points
- goal claimed: `45ae3da`
- goal first verification passed: `b37b671`
- goal last verification passed: `b37b671`
