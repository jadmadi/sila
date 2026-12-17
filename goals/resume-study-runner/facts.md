# Facts: Make the four-arm comparison reproducible offline

## Purpose & Architectural Intent
Failures, leakage and duplicate runs can create fictitious productivity gains.

## Architectural Invariants & Constraints
- Only the listed edit/create paths. No new dependencies, changes to user data or network in automated checks. Use synthetic stores and isolated HOME/XDG for automated runs.
- Keep raw histories, identifiers and secrets out of Git. Record candidate SHA and tool versions. Live sessions require separate owner consent and approved cost limits.

## Non-Goals
- No unrelated feature work, data migrations, release changes or remote publication.

## Evidence and limits

internal/eval already defines HarnessRunner and RunResult. Extend the local evaluation path with deterministic tests and a manual live boundary.

Public source baseline: 38f719a. Targets are proposed decisions. No future test or study is claimed as complete.

- `internal/eval/runner.go`  `type HarnessRunner interface {`
- `internal/eval/types.go`  `type GradeResult struct {`
- `internal/eval/runner.go`  `type HarnessRunner interface {`
- `internal/eval/runner.go`  `type HarnessRunner interface {`
