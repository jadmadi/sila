# Goal: Measure verification overhead without weakening evidence

## Goal Description
Reduce the work paid for unrelated changes while retaining every substantive check.

## Dependencies & Execution Order
- **Mode**: Independent (disjoint, parallelizable)
- **Depends On**: none
- **Sequence**: 571
- **Shape**: scout
- **Tier**: roadmap
- **Memory Protocol**: required

## Files to Touch
- docs/resume-receipts.md
- docs/resume-receipts.json

## References
- **Execution Contract**: [`goals/resume-receipt-cost/work-package.json`](work-package.json)
- **Shared Understanding & Fact Sheet**: [`goals/resume-receipt-cost/facts.md`](facts.md)
- **Execution Plan**: [`goals/resume-receipt-cost/plan.md`](plan.md)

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
2. Implementation is committed with `(goals/resume-receipt-cost/goal.md)` or `[goal: resume-receipt-cost]` attribution under a `feat:`, `fix:`, `refactor:`, `perf:`, or `chore:` prefix.
3. Goal is certified (`goals/resume-receipt-cost/certification.json` with `verified: true` or a signed `audit-receipt.json`) and any markdown evidence contains an explicit standalone `Verdict: PASS` declaration.
4. `sila goals --json` reports `status: "implemented"`, `verification_status: "verified"`, and `unverified_count: 0` for delivered goals, with a clean `git status`.

## Acceptance criteria

- AC-001  One candidate execution and five separately compared decisions. A no-benefit finding is valid evidence.
- AC-002  Separate execution or fail closed. Any false green stops the proposal. Unknown labor remains unknown.

[Program and execution order](../resume-program.md)
