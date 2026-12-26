# Goal: Test progressive adoption with ten developers

## Goal Description
A good benchmark alone cannot establish whether developers keep using Sila.

## Dependencies & Execution Order
- **Mode**: Independent (prerequisites shipped on `main` and archived in `goals/GOALS_LOG.md`: `resume-first-five-minutes`, `resume-trust-next`)
- **Depends On**: none
- **Sequence**: 577
- **Shape**: scout
- **Tier**: roadmap
- **Memory Protocol**: required

## Files to Touch
- docs/resume-pilot-guide.md
- docs/resume-pilot-results.md

## References
- **Execution Contract**: [`goals/resume-developer-pilot/work-package.json`](work-package.json)
- **Shared Understanding & Fact Sheet**: [`goals/resume-developer-pilot/facts.md`](facts.md)
- **Execution Plan**: [`goals/resume-developer-pilot/plan.md`](plan.md)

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
2. Implementation is committed with `(goals/resume-developer-pilot/goal.md)` or `[goal: resume-developer-pilot]` attribution under a `feat:`, `fix:`, `refactor:`, `perf:`, or `chore:` prefix.
3. Goal is certified (`goals/resume-developer-pilot/certification.json` with `verified: true` or a signed `audit-receipt.json`) and any markdown evidence contains an explicit standalone `Verdict: PASS` declaration.
4. `sila goals --json` reports `status: "implemented"`, `verification_status: "verified"`, and `unverified_count: 0` for delivered goals, with a clean `git status`.

## Acceptance criteria

- AC-001  Store a separate contact key only with consent for follow-up. Store anonymous elapsed seconds, success, hint count, switching direction and failure category only.
- AC-002  Do not ingest logs. Stop observation, delete affected notes, report missing count without identity.
- AC-003  Pass at the boundary with all denominators and self-report labels. Do not infer market-wide retention.
- AC-004  Exclude from successes. Show missingness and mark incomplete when fewer than ten eligible starts remain.

[Program and execution order](../resume-program.md)
