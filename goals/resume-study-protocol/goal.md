# Goal: Isolate engine value from Markdown, skills and hooks

## Goal Description
Separate gains from instructions and automation from gains attributable to shared history and retrieval.

## Dependencies & Execution Order
- **Mode**: Independent (disjoint, parallelizable)
- **Depends On**: none
- **Sequence**: 574
- **Shape**: scout
- **Tier**: roadmap
- **Memory Protocol**: required

## Files to Touch
- docs/resume-protocol.md
- evals/resume-cases.json
- docs/resume-rubric.md

## References
- **Execution Contract**: [`goals/resume-study-protocol/work-package.json`](work-package.json)
- **Shared Understanding & Fact Sheet**: [`goals/resume-study-protocol/facts.md`](facts.md)
- **Execution Plan**: [`goals/resume-study-protocol/plan.md`](plan.md)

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
2. Implementation is committed with `(goals/resume-study-protocol/goal.md)` or `[goal: resume-study-protocol]` attribution under a `feat:`, `fix:`, `refactor:`, `perf:`, or `chore:` prefix.
3. Goal is certified (`goals/resume-study-protocol/certification.json` with `verified: true` or a signed `audit-receipt.json`) and any markdown evidence contains an explicit standalone `Verdict: PASS` declaration.
4. `sila goals --json` reports `status: "implemented"`, `verification_status: "verified"`, and `unverified_count: 0` for delivered goals, with a clean `git status`.

## Acceptance criteria

- AC-001  Exactly 30 unique cases and 120 assignments, all 24 permutations and position counts of seven or eight. Acceptance tests remain private from agents.
- AC-002  Exclude before freeze and replace within the same stratum. After freeze count missing runs as unknown. No selective replacement.
- AC-003  D saves 25 percent against B and 16.67 percent against C. C saves 10 percent against B. Report ties.
- AC-004  Revise for lower acceptance, inconclusive for missing data, stop for critical harm regardless of speed. Precedence stop, inconclusive, revise, proceed.

[Program and execution order](../resume-program.md)
