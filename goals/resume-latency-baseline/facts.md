# Facts: Measure session start before optimizing it

## Purpose & Architectural Intent
Separate SQLite, Git, goal scans and rendering so optimization follows measurements.

## Architectural Invariants & Constraints
- Only the listed edit/create paths. No new dependencies, changes to user data or network in automated checks. Use synthetic stores and isolated HOME/XDG for automated runs.
- Keep raw histories, identifiers and secrets out of Git. Record candidate SHA and tool versions. Live sessions require separate owner consent and approved cost limits.

## Non-Goals
- No unrelated feature work, data migrations, release changes or remote publication.

## Evidence and limits

BuildPrimeBriefWithOptions and LoadStateBlock both call ScanGoals. Measure their separate and combined cost on a pinned public revision.

Public source baseline: 38f719a. Targets are proposed decisions. No future test or study is claimed as complete.

- `internal/dream/prime.go`  `func BuildPrimeBriefWithOptions(st *store.Store, opts PrimeOptions) (*PrimeSummary, error) {`
