# Facts: Use the same ready goals in the board and briefing

## Purpose & Architectural Intent
A session must be able to trust the work queue.

## Architectural Invariants & Constraints
- Only the listed edit/create paths. No new dependencies, changes to user data or network in automated checks. Use synthetic stores and isolated HOME/XDG for automated runs.
- Keep raw histories, identifiers and secrets out of Git. Record candidate SHA and tool versions. Live sessions require separate owner consent and approved cost limits.

## Non-Goals
- No unrelated feature work, data migrations, release changes or remote publication.

## Evidence and limits

Compare isReadyGoal and PrintAuditTable on one synthetic snapshot. Independent status alone cannot establish readiness.

Public source baseline: 38f719a. Targets are proposed decisions. No future test or study is claimed as complete.

- `internal/goals/goals.go`  `func PrintAuditTable(ui render.UI, res *AuditResult, filterMode string, showAll ...bool) {`
- `internal/dream/state_block.go`  `func isReadyGoal(g goals.Goal) bool {`
