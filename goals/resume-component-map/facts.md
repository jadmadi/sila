# Facts: Trace how Sila components feed one another

## Purpose & Architectural Intent
Show why each capability belongs in the same binary and what happens when it is absent.

## Architectural Invariants & Constraints
- Only the listed edit/create paths. No new dependencies, changes to user data or network in automated checks. Use synthetic stores and isolated HOME/XDG for automated runs.
- Keep raw histories, identifiers and secrets out of Git. Record candidate SHA and tool versions. Live sessions require separate owner consent and approved cost limits.
- Manual evidence only. A local UNMET_CAPABILITY is not success. Attach per-case human review with the exact observation and artifact digest.

## Non-Goals
- No unrelated feature work, data migrations, release changes or remote publication.

## Evidence and limits

The public guide describes local ingestion, grounding, profiles and governance. A documented feature does not prove a working feedback loop.

Public source baseline: 38f719a. Targets are proposed decisions. No future test or study is claimed as complete.

- `internal/dream/prime.go`  `func BuildPrimeBriefWithOptions(st *store.Store, opts PrimeOptions) (*PrimeSummary, error) {`
