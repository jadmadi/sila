# Facts: Carry the task through two switches without a developer recap

## Purpose & Architectural Intent
Claude starts a task, Codex changes the plan and OpenCode finishes from the updated evidence.

## Architectural Invariants & Constraints
- Only the listed edit/create paths. No new dependencies, changes to user data or network in automated checks. Use synthetic stores and isolated HOME/XDG for automated runs.
- Keep raw histories, identifiers and secrets out of Git. Record candidate SHA and tool versions. Live sessions require separate owner consent and approved cost limits.
- Manual evidence only. A local UNMET_CAPABILITY is not success. Attach per-case human review with the exact observation and artifact digest.

## Non-Goals
- No unrelated feature work, data migrations, release changes or remote publication.

## Evidence and limits

The CLI already records summary, decisions, open items and files. Auto-generated file counts cannot establish why work stopped. A session may be resumed through either CLI or MCP.

Public source baseline: 38f719a. Targets are proposed decisions. No future test or study is claimed as complete.

- `cmd/sila/handoff.go`  `func runHandoff(ui render.UI, dbPath, project, branch, agent, openItems, decisions, files string, jsonOut, verbose bool, args []string) {`
- `cmd/sila/hook_session.go`  `func runHookSessionStart(ui render.UI, st *store.Store, project, cwd, sessionID, harnessAgent string, budget int, jsonOut bool) (receipt loaders.PrimeReceipt) {`
