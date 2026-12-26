# Facts: Test progressive adoption with ten developers

## Purpose & Architectural Intent
A good benchmark alone cannot establish whether developers keep using Sila.

## Architectural Invariants & Constraints
- Only the listed edit/create paths. No new dependencies, changes to user data or network in automated checks. Use synthetic stores and isolated HOME/XDG for automated runs.
- Keep raw histories, identifiers and secrets out of Git. Record candidate SHA and tool versions. Live sessions require separate owner consent and approved cost limits.
- Manual evidence only. A local UNMET_CAPABILITY is not success. Attach per-case human review with the exact observation and artifact digest.

## Non-Goals
- No unrelated feature work, data migrations, release changes or remote publication.

## Evidence and limits

The target audience regularly switches between two coding agents. No recruitment, telemetry or outreach is authorized by this plan.

Public source baseline: 38f719a. Targets are proposed decisions. No future test or study is claimed as complete.

- `README.md`  `## Quickstart`
- `cmd/sila/connect.go`  `func runConnectDemo(dbPath string, jsonOut bool) {`
