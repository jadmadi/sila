# Goal: Reuse one goal snapshot during session start

## Goal Description
Session setup should stay fast without hiding changed work.

## Dependencies & Execution Order
- **Mode**: Dependent (requires prerequisite goals)
- **Depends On**: resume-latency-baseline, resume-ready-parity, resume-bounded-payload, resume-trust-next
- **Sequence**: 569
- **Shape**: ship
- **Tier**: immediate
- **Memory Protocol**: required

## Files to Touch
- internal/dream/prime.go
- internal/dream/state_block.go
- internal/dream/types.go
- internal/dream/resume_snapshot_test.go
- cmd/sila/prime.go
- internal/mcp/handlers_project.go
- cmd/sila/resume_latency_test.go
- internal/mcp/resume_latency_test.go

## References
- **Execution Contract**: [`goals/resume-single-scan/work-package.json`](work-package.json)
- **Shared Understanding & Fact Sheet**: [`goals/resume-single-scan/facts.md`](facts.md)
- **Execution Plan**: [`goals/resume-single-scan/plan.md`](plan.md)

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
2. Implementation is committed with `(goals/resume-single-scan/goal.md)` or `[goal: resume-single-scan]` attribution under a `feat:`, `fix:`, `refactor:`, `perf:`, or `chore:` prefix.
3. Goal is certified (`goals/resume-single-scan/certification.json` with `verified: true` or a signed `audit-receipt.json`) and any markdown evidence contains an explicit standalone `Verdict: PASS` declaration.
4. `sila goals --json` reports `status: "implemented"`, `verification_status: "verified"`, and `unverified_count: 0` for delivered goals, with a clean `git status`.

## Acceptance criteria

- AC-001  One underlying scan. Summary and block use the same revision and count.
- AC-002  Rescan next request, isolate concurrent roots, omit unavailable totals, preserve handoff. Run go test -race -run ^TestResumeSnapshot ./internal/dream too.
- AC-003  Same relevant action and ready set as reference with both p95 targets met. Compare final emitted budget including the block.
- AC-004  Cancel without shared state or cross-request data. No success from truncated safety information.

[Program and execution order](../resume-program.md)
