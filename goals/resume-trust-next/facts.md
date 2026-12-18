# Facts: Keep stale instructions out of the next action

## Purpose & Architectural Intent
An expired suggestion must never outrank the warning that invalidates it.

## Architectural Invariants & Constraints
- Only the listed edit/create paths. No new dependencies, changes to user data or network in automated checks. Use synthetic stores and isolated HOME/XDG for automated runs.
- Keep raw histories, identifiers and secrets out of Git. Record candidate SHA and tool versions. Live sessions require separate owner consent and approved cost limits.

## Non-Goals
- No unrelated feature work, data migrations, release changes or remote publication.

## Evidence and limits

Preserve the existing card TTL guard. nextAction still falls back to memo text and accepts recent cards without verifying handoff provenance. Test a four-day-old suggestion against a 24-hour TTL. Require a current branch-scoped handoff before recommending an action.

Public source baseline: 947781f. Targets are proposed decisions. No future test or study is claimed as complete.

- `internal/dream/state_block.go`  `func nextAction(cards []store.SessionCard, facts []store.Fact, now time.Time) string {`
- `cmd/sila/prime.go`  `func runPrimeWithOptions(ui render.UI, dbPath, project string, jsonOut, toonOut bool, top int, budgetStr string, opts primeRunOptions) {`
