# Issue Closures: November 2026

All six open issues on `jadmadi/sila` were fixed on `main`. Feature-branch
commits are not ancestors after a squash merge, so each row cites the squash
commit that carries the fix and the goal that owns the behavior.

| Issue | Title | Goal | Feature commit | Squash on main |
|---|---|---|---|---|
| #20 | facts verify reports 784 hash mismatches | facts-verify-project-scope-and-quarantine | 625965fa | 9e69eb9c |
| #22 | mark the git hex for each goal lifecycle stage | goal-git-commit-pin-points | ab4d0dce | 74b38f53 |
| #23 | archiving goals without losing them | goal-archiving-period-end-roll-forward | c1000d0f | 74b38f53 |
| #24 | justfile integration for just check and just lint | justfile-check-and-lint-gate-integration | d3970628 | 74b38f53 |
| #25 | CLAUDE.md created despite AGENTS.md | agents-claude-md-symlink-parity + prime-and-mcp-instruction-alias-parity | 6b787b42, 01faf9eb | 9e69eb9c, 372818b9 |
| #26 | claim a goal with a shared documentation file | goal-claim-shared-doc-file-exemption | 5102fb3f | 9e69eb9c |

## Verification

- Ancestry: `git merge-base --is-ancestor <squash> origin/main` exits 0 for
  9e69eb9c, 74b38f53, and 372818b9.
- Issue state: `gh issue list -R jadmadi/sila --state open --json number`
  returns `[]`.
- Behavior checks:
  - `sila facts verify` scopes to the cwd project and `sila facts quarantine`
    exists.
  - `sila goals --json` exposes `pin_points`.
  - `sila goals archive --dry-run` prints the roll-forward entry.
  - `sila gate` reports a `justfile` check (skip when absent).
  - `sila prime` links a missing `AGENTS.md`/`CLAUDE.md`.
  - A claim with only shared docs succeeds with an advisory.

## Community PR

PR #27 by @muayyad-alsadi is ported into the source as
`prime-and-mcp-instruction-alias-parity` (squash 372818b9). The public PR will
be closed when the export carrying the port is published.
