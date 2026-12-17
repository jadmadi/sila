# Goal: Make the four-arm comparison reproducible offline

## Goal Description
Failures, leakage and duplicate runs can create fictitious productivity gains.

## Dependencies & Execution Order
- **Mode**: Dependent (requires prerequisite goals)
- **Depends On**: resume-study-protocol
- **Sequence**: 575
- **Shape**: ship
- **Tier**: roadmap
- **Memory Protocol**: required

## Files to Touch
- internal/eval/resume_runner.go
- internal/eval/resume_runner_test.go
- internal/eval/resume_score.go
- internal/eval/resume_score_test.go
- internal/eval/resume_driver_test.go
- docs/resume-runbook.md
- internal/eval/resume_control_test.go
- evals/resume-skill.md
- evals/resume-start.sh
- evals/resume-end.sh

## References
- **Execution Contract**: [`goals/resume-study-runner/work-package.json`](work-package.json)
- **Shared Understanding & Fact Sheet**: [`goals/resume-study-runner/facts.md`](facts.md)
- **Execution Plan**: [`goals/resume-study-runner/plan.md`](plan.md)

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
2. Implementation is committed with `(goals/resume-study-runner/goal.md)` or `[goal: resume-study-runner]` attribution under a `feat:`, `fix:`, `refactor:`, `perf:`, or `chore:` prefix.
3. Goal is certified (`goals/resume-study-runner/certification.json` with `verified: true` or a signed `audit-receipt.json`) and any markdown evidence contains an explicit standalone `Verdict: PASS` declaration.
4. `sila goals --json` reports `status: "implemented"`, `verification_status: "verified"`, and `unverified_count: 0` for delivered goals, with a clean `git status`.

## Acceptance criteria

- AC-001  Four isolated environments and one row per arm. Only D can query Sila. C and D use identical workflow instructions. Record exact model and binary hashes.
- AC-002  Fail closed before running untrusted input. Preserve failed row, never import an unrelated history or retry selectively.
- AC-003  Proceed exactly at threshold, same score and interval on shuffled input.
- AC-004  No proceed. Duplicate is an error. Breach overrides incomplete data. Show excluded counts and causes.
- AC-005  Local tests exercise run and score without invoking a real provider. Only approved assignments run once.
- AC-006  No provider calls without opt-in. Block before overspend. Keep unknown rows and reject unblinding before review.
- AC-007  Identical bytes survive both hooks. One delivery and no network, user state or Sila process in C.
- AC-008  Missing or unsafe paths fail closed. A literal expression stays inert. Changed digest prevents a scored run.

[Program and execution order](../resume-program.md)
