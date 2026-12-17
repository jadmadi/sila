# Facts: Demonstrate a useful handoff in the first five minutes

## Purpose & Architectural Intent
A new user should see verifiable continuity before consenting to index personal logs.

## Architectural Invariants & Constraints
- Only the listed edit/create paths. No new dependencies, changes to user data or network in automated checks. Use synthetic stores and isolated HOME/XDG for automated runs.
- Keep raw histories, identifiers and secrets out of Git. Record candidate SHA and tool versions. Live sessions require separate owner consent and approved cost limits.

## Non-Goals
- No unrelated feature work, data migrations, release changes or remote publication.

## Evidence and limits

The quickstart should separate the built-in fixture from a working connection. Verify both clean and populated stores before documenting the commands.

Public source baseline: 38f719a. Targets are proposed decisions. No future test or study is claimed as complete.

- `README.md`  `## Quickstart`
