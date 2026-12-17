# Facts: Reuse one goal snapshot during session start

## Purpose & Architectural Intent
Session setup should stay fast without hiding changed work.

## Architectural Invariants & Constraints
- Only the listed edit/create paths. No new dependencies, changes to user data or network in automated checks. Use synthetic stores and isolated HOME/XDG for automated runs.
- Keep raw histories, identifiers and secrets out of Git. Record candidate SHA and tool versions. Live sessions require separate owner consent and approved cost limits.

## Non-Goals
- No unrelated feature work, data migrations, release changes or remote publication.

## Evidence and limits

Use the accepted latency baseline. Reuse only within a single request and preserve project identity, error behavior and cancellation across CLI and MCP.

Public source baseline: 38f719a. Targets are proposed decisions. No future test or study is claimed as complete.

- `internal/dream/types.go`  `type PrimeOptions struct {`
- `cmd/sila/prime.go`  `func runPrimeWithOptions(ui render.UI, dbPath, project string, jsonOut, toonOut bool, top int, budgetStr string, opts primeRunOptions) {`
