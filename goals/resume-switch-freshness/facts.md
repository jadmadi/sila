# Facts: Give each new agent the latest session on this branch

## Purpose & Architectural Intent
The third agent must see what the second agent changed, even when both switches occur within an hour.

## Architectural Invariants & Constraints
- Only the listed edit/create paths. No new dependencies, changes to user data or network in automated checks. Use synthetic stores and isolated HOME/XDG for automated runs.
- Keep raw histories, identifiers and secrets out of Git. Record candidate SHA and tool versions. Live sessions require separate owner consent and approved cost limits.

## Non-Goals
- No unrelated feature work, data migrations, release changes or remote publication.

## Evidence and limits

BuildAutoHandoff checks LatestHandoff(projectID) and can reuse a recent sila-hook record regardless of session. The existing same-session test does not prove distinct-session behavior.

Public source baseline: 38f719a. Targets are proposed decisions. No future test or study is claimed as complete.

- `internal/dream/autohandoff.go`  `func BuildAutoHandoff(st *store.Store, projectID, projectDir, sessionID, requestedSummary string, dryRun bool) (*AutoHandoffResult, error) {`
