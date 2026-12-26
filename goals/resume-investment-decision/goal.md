# Goal: Decide which integrated capabilities earn their cost

## Goal Description
Make a product decision from outcomes and costs while preserving negative evidence.

## Dependencies & Execution Order
- **Mode**: Dependent (requires remaining live-gate prerequisites; `resume-focus-window`, `resume-single-scan`, `resume-receipt-cost`, `resume-component-replay`, and `resume-switch-proof` shipped on `main` and are archived in `goals/GOALS_LOG.md`)
- **Depends On**: resume-paired-trial, resume-developer-pilot
- **Sequence**: 578
- **Shape**: scout
- **Tier**: roadmap
- **Memory Protocol**: required

## Files to Touch
- docs/resume-decision.md
- docs/resume-decision.json

## References
- **Execution Contract**: [`goals/resume-investment-decision/work-package.json`](work-package.json)
- **Shared Understanding & Fact Sheet**: [`goals/resume-investment-decision/facts.md`](facts.md)
- **Execution Plan**: [`goals/resume-investment-decision/plan.md`](plan.md)

## Memory Plan
- **Prime**: run `sila prime` (CLI) or `prime_context` (MCP) at task start and record the briefing timestamp.
- **Recall**: run `sila recall "<symptom or design question>"` before implementation; record each query and match count.
- **Writes**: record at least one `memo`, `lesson`, or `case` grounded to a file in this goal; use a `case` when the goal introduces a reusable mechanism.
- **Facts**: run `sila facts verify` before certification and record the exit code and violation delta.
- **Handoff**: run `sila handoff "<summary>" --open="..."` at session end and record the handoff ID.
- **Evidence**: embed a `sila/memory-writes/v1` block under `## Memory Writes`, per `memory-protocol-goal-contract`.

## Cleanup After Implementation
- **Workspace artifacts**: delete build and cache output created by this goal (`dist/`, `bin/`, `sila`, `.cache/`, coverage and profile dumps, `*.test`) before certification; these are gitignored and must not outlive the work.
- **Temp state**: remove goal-specific temp stores, fixtures, worktrees, and home/XDG sandboxes; no wildcard deletes, remove only what this goal created.
- **Verify**: `sila clean --repo --dry-run` reports nothing attributable to this goal, and `git status` stays clean.

## Done Condition
1. All tasks in `plan.md` are checked (`- [x]`); unchecked tasks block the `implemented` transition.
2. Implementation is committed with `(goals/resume-investment-decision/goal.md)` or `[goal: resume-investment-decision]` attribution under a `feat:`, `fix:`, `refactor:`, `perf:`, or `chore:` prefix.
3. Goal is certified (`goals/resume-investment-decision/certification.json` with `verified: true` or a signed `audit-receipt.json`) and any markdown evidence contains an explicit standalone `Verdict: PASS` declaration.
4. `sila goals --json` reports `status: "implemented"`, `verification_status: "verified"`, and `unverified_count: 0` for delivered goals, with a clean `git status`.

## Acceptance criteria

- AC-001  Recommend one bounded change with measurable acceptance and explicit maintainer approval.
- AC-002  Narrow on regression. Inconclusive on missing live evidence. Never convert forecast into a published claim.

[Program and execution order](../resume-program.md)
