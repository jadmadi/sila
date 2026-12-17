# Facts: Measure verification overhead without weakening evidence

## Purpose & Architectural Intent
Reduce the work paid for unrelated changes while retaining every substantive check.

## Architectural Invariants & Constraints
- Only the listed edit/create paths. No new dependencies, changes to user data or network in automated checks. Use synthetic stores and isolated HOME/XDG for automated runs.
- Keep raw histories, identifiers and secrets out of Git. Record candidate SHA and tool versions. Live sessions require separate owner consent and approved cost limits.
- Manual evidence only. A local UNMET_CAPABILITY is not success. Attach per-case human review with the exact observation and artifact digest.

## Non-Goals
- No unrelated feature work, data migrations, release changes or remote publication.

## Evidence and limits

Measure actual commands and timings on synthetic histories. Do not infer labor from commit counts or treat missing historical receipts as failures.

Public source baseline: 38f719a. Targets are proposed decisions. No future test or study is claimed as complete.

- `internal/goals/verification_reconcile.go`  `func ClassifyStaleReason(changedPaths []string) string {`
