# Facts: Make lineage tests independent of ancestor checkout markers

## Purpose & Architectural Intent
A passing lineage case must distinguish two registered projects.

## Architectural Invariants & Constraints
- Only the listed edit/create paths. No new dependencies, changes to user data or network in automated checks. Use synthetic stores and isolated HOME/XDG for automated runs.
- Keep raw histories, identifiers and secrets out of Git. Record candidate SHA and tool versions. Live sessions require separate owner consent and approved cost limits.

## Non-Goals
- No unrelated feature work, data migrations, release changes or remote publication.

## Evidence and limits

TestLineageProjectScopeAndStaleReconciliation must distinguish sibling projects when an ancestor contains Git metadata. Test isolated and nested roots.

Public source baseline: 38f719a. Targets are proposed decisions. No future test or study is claimed as complete.

- `internal/store/assertions_test.go`  `func TestLineageProjectScopeAndStaleReconciliation(t *testing.T) {`
