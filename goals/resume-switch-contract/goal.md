# Goal: Carry the task through two switches without a developer recap

## Goal Description
Claude starts a task, Codex changes the plan and OpenCode finishes from the updated evidence.

## Dependencies & Execution Order
- **Mode**: Dependent (requires prerequisite goals)
- **Depends On**: resume-switch-freshness, resume-trust-next
- **Sequence**: 582
- **Shape**: ship
- **Tier**: immediate
- **Memory Protocol**: required

## Files to Touch
- docs/resume-switch.md
- evals/resume-switch.json
- cmd/sila/resume_switch_test.go
- cmd/sila/resume_switch_fixture_test.go

## References
- **Execution Contract**: [`goals/resume-switch-contract/work-package.json`](work-package.json)
- **Shared Understanding & Fact Sheet**: [`goals/resume-switch-contract/facts.md`](facts.md)
- **Execution Plan**: [`goals/resume-switch-contract/plan.md`](plan.md)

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
2. Implementation is committed with `(goals/resume-switch-contract/goal.md)` or `[goal: resume-switch-contract]` attribution under a `feat:`, `fix:`, `refactor:`, `perf:`, or `chore:` prefix.
3. Goal is certified (`goals/resume-switch-contract/certification.json` with `verified: true` or a signed `audit-receipt.json`) and any markdown evidence contains an explicit standalone `Verdict: PASS` declaration.
4. `sila goals --json` reports `status: "implemented"`, `verification_status: "verified"`, and `unverified_count: 0` for delivered goals, with a clean `git status`.

## Acceptance criteria

- AC-001  OpenCode sees run complete suite, the leading-zero constraint and new result. The previous failing test is historical. The developer supplies only Continue.
- AC-002  Return an explicit verification step grounded in current files. Never infer completion, replay an obsolete command as current or ask for a full recap.
- AC-003  Both receivers recover the correct instruction and evidence. Final test succeeds, the inspected diff preserves unrelated work and no action remains.
- AC-004  Never expose unrelated context or present stale work as actionable. Preserve uncommitted files and identify unknown results explicitly.

[Program and execution order](../resume-program.md)
