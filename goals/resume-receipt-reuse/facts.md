# Facts: Prove safe reuse of identical verification work in shadow mode

## Purpose & Architectural Intent
An optimization must never turn unverified work green.

## Architectural Invariants & Constraints
- Only the listed edit/create paths. No new dependencies, changes to user data or network in automated checks. Use synthetic stores and isolated HOME/XDG for automated runs.
- Keep raw histories, identifiers and secrets out of Git. Record candidate SHA and tool versions. Live sessions require separate owner consent and approved cost limits.

## Non-Goals
- No unrelated feature work, data migrations, release changes or remote publication.

## Evidence and limits

Only the preceding replay can establish whether deduplication is useful. Existing receipts and cutoff rules remain authoritative.

Public source baseline: 38f719a. Targets are proposed decisions. No future test or study is claimed as complete.

- `internal/release/preflight.go`  `func checkGoalVerificationLevels(repoDir string, allowDirty bool) CheckResult {`
