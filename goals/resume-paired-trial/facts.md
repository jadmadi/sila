# Facts: Run 120 matched continuations and report the result

## Purpose & Architectural Intent
Only real interrupted work can resolve whether the shared engine adds value over a good skill and hooks.

## Architectural Invariants & Constraints
- Only the listed edit/create paths. No new dependencies, changes to user data or network in automated checks. Use synthetic stores and isolated HOME/XDG for automated runs.
- Keep raw histories, identifiers and secrets out of Git. Record candidate SHA and tool versions. Live sessions require separate owner consent and approved cost limits.
- Manual evidence only. A local UNMET_CAPABILITY is not success. Attach per-case human review with the exact observation and artifact digest.

## Non-Goals
- No unrelated feature work, data migrations, release changes or remote publication.

## Evidence and limits

Offline scripted checks answer a different question. Use the frozen study, isolated candidate and approved corpus.

Public source baseline: 38f719a. Targets are proposed decisions. No future test or study is claimed as complete.

- `internal/eval/runner.go`  `type HarnessRunner interface {`
