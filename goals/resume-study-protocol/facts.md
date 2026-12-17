# Facts: Isolate engine value from Markdown, skills and hooks

## Purpose & Architectural Intent
Separate gains from instructions and automation from gains attributable to shared history and retrieval.

## Architectural Invariants & Constraints
- Only the listed edit/create paths. No new dependencies, changes to user data or network in automated checks. Use synthetic stores and isolated HOME/XDG for automated runs.
- Keep raw histories, identifiers and secrets out of Git. Record candidate SHA and tool versions. Live sessions require separate owner consent and approved cost limits.
- Manual evidence only. A local UNMET_CAPABILITY is not success. Attach per-case human review with the exact observation and artifact digest.

## Non-Goals
- No unrelated feature work, data migrations, release changes or remote publication.

## Evidence and limits

Freeze a protocol that distinguishes better instructions from the benefits of shared history. A trigger match alone does not measure task completion.

Public source baseline: 38f719a. Targets are proposed decisions. No future test or study is claimed as complete.

- `internal/eval/types.go`  `type Case struct {`
- `internal/eval/types.go`  `type RunResult struct {`
