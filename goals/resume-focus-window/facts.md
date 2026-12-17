# Facts: Prioritize the shared engineering workflow for 60 days

## Purpose & Architectural Intent
Protect time for reliable cross-agent resumption while preserving supported workflows.

## Architectural Invariants & Constraints
- Only the listed edit/create paths. No new dependencies, changes to user data or network in automated checks. Use synthetic stores and isolated HOME/XDG for automated runs.
- Keep raw histories, identifiers and secrets out of Git. Record candidate SHA and tool versions. Live sessions require separate owner consent and approved cost limits.
- Manual evidence only. A local UNMET_CAPABILITY is not success. Attach per-case human review with the exact observation and artifact digest.

## Non-Goals
- No unrelated feature work, data migrations, release changes or remote publication.

## Evidence and limits

The public quickstart lists six steps and the full MCP profile lists 90 tools. The default already narrows discovery. Breadth alone does not establish user harm.

Public source baseline: 38f719a. Targets are proposed decisions. No future test or study is claimed as complete.

- `README.md`  `## Quickstart`
