# Facts: Measure the effect of disabling one component at a time

## Purpose & Architectural Intent
Distinguish shared value from complexity and overhead before changing product boundaries.

## Architectural Invariants & Constraints
- Only the listed edit/create paths. No new dependencies, changes to user data or network in automated checks. Use synthetic stores and isolated HOME/XDG for automated runs.
- Keep raw histories, identifiers and secrets out of Git. Record candidate SHA and tool versions. Live sessions require separate owner consent and approved cost limits.

## Non-Goals
- No unrelated feature work, data migrations, release changes or remote publication.

## Evidence and limits

The four-arm study measures the combined engine effect. This separate paired replay tests individual contributions.

Public source baseline: 38f719a. Targets are proposed decisions. No future test or study is claimed as complete.

- `internal/eval/types.go`  `type Case struct {`
