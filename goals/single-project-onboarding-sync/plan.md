# Plan: Project-scoped sync preview and first-handoff onboarding

## Execution Steps
- [x] **Phase 1**: Add per-project session preview counts to `sila sources --project=<dir>` and `sila sync --dry-run --project=<dir>` (working read-only before `sila.db` exists).
- [x] **Phase 2**: Filter harness ingestion strictly to the selected project directory (including subdirectories/worktrees, excluding unrelated repos sharing a basename and unscoped empty-`ProjectDir` messages).
- [x] **Phase 3**: Add end-to-end test proving Agent A writes a grounded memo and handoff and Agent B receives the brief in a single-project scoped store, and document the flow in `docs/reference.md`.
