# Facts: Prove Claude to Codex to OpenCode on real work

## Purpose & Architectural Intent
Make the two-switch experience the first product acceptance decision.

## Architectural Invariants & Constraints
- Only the listed edit/create paths. No new dependencies, changes to user data or network in automated checks. Use synthetic stores and isolated HOME/XDG for automated runs.
- Keep raw histories, identifiers and secrets out of Git. Record candidate SHA and tool versions. Live sessions require separate owner consent and approved cost limits.
- Manual evidence only. A local UNMET_CAPABILITY is not success. Attach per-case human review with the exact observation and artifact digest.

## Non-Goals
- No unrelated feature work, data migrations, release changes or remote publication.

## Evidence and limits

A green transport test proves delivery only. Real agents must resume independently and finish without repeating a rejected approach.

Public source baseline: 38f719a. Targets are proposed decisions. No future test or study is claimed as complete.

- `cmd/sila/handoff.go`  `func runHandoff(ui render.UI, dbPath, project, branch, agent, openItems, decisions, files string, jsonOut, verbose bool, args []string) {`
