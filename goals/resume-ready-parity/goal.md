# Goal: Use the same ready goals in the board and briefing

## Goal Description
A session must be able to trust the work queue.

## Dependencies & Execution Order
- **Mode**: Dependent (requires prerequisite goals)
- **Depends On**: resume-trust-next
- **Sequence**: 565
- **Shape**: ship
- **Tier**: immediate
- **Memory Protocol**: required

## Files to Touch
- internal/goals/goals.go
- internal/goals/ready.go
- internal/goals/resume_ready_test.go
- internal/dream/state_block.go
- internal/dream/resume_ready_test.go

## References
- **Execution Contract**: [`goals/resume-ready-parity/work-package.json`](work-package.json)
- **Shared Understanding & Fact Sheet**: [`goals/resume-ready-parity/facts.md`](facts.md)
- **Execution Plan**: [`goals/resume-ready-parity/plan.md`](plan.md)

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
2. Implementation is committed with `(goals/resume-ready-parity/goal.md)` or `[goal: resume-ready-parity]` attribution under a `feat:`, `fix:`, `refactor:`, `perf:`, or `chore:` prefix.
3. Goal is certified (`goals/resume-ready-parity/certification.json` with `verified: true` or a signed `audit-receipt.json`) and any markdown evidence contains an explicit standalone `Verdict: PASS` declaration.
4. `sila goals --json` reports `status: "implemented"`, `verification_status: "verified"`, and `unverified_count: 0` for delivered goals, with a clean `git status`.

## Acceptance criteria

- AC-001  Both appear once in ready. Independent filter still returns one.
- AC-002  No such slug is ready. Contested remains visible in its own group.
- AC-003  Both surfaces show 12 with matching source slugs.
- AC-004  The exact set changes together. A count-only test must fail the swapped-slug mutant.

[Program and execution order](../resume-program.md)
