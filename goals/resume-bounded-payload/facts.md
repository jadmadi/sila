# Facts: Keep the serialized briefing within budget on long paths

## Purpose & Architectural Intent
Reliable budgets must include the final serialized metadata.

## Architectural Invariants & Constraints
- Only the listed edit/create paths. No new dependencies, changes to user data or network in automated checks. Use synthetic stores and isolated HOME/XDG for automated runs.
- Keep raw histories, identifiers and secrets out of Git. Record candidate SHA and tool versions. Live sessions require separate owner consent and approved cost limits.

## Non-Goals
- No unrelated feature work, data migrations, release changes or remote publication.

## Evidence and limits

TestPrimeSerializedBudgetAndProjections enforces a 600-token budget. Measure the final serialized cost with short and long roots.

Public source baseline: 38f719a. Targets are proposed decisions. No future test or study is claimed as complete.

- `internal/dream/prime_test.go`  `func TestPrimeSerializedBudgetAndProjections(t *testing.T) {`
