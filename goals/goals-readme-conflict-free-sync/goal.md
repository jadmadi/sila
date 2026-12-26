# Goal: Eliminate parallel-PR merge conflicts in generated goals/README.md (#49)

## Goal Description
Add default-branch-only goals index sync policy in .sila/config.json so feature PRs never conflict on goals/README.md, honor --no-sync across certify and goal commands, and add sila goals sync --resolve to cleanly rebuild and stage conflicted goals/README.md.

## Dependencies & Execution Order
- **Mode**: Independent (disjoint, parallelizable)
- **Depends On**: none
- **Sequence**: 589
- **Shape**: ship
- **Tier**: immediate
- **Memory Protocol**: required

## Files to Touch
- internal/goals/readme_policy.go
- internal/goals/goals.go
- cmd/sila/goals_render.go
- cmd/sila/goals_ops.go
- cmd/sila/goals_actions.go
- cmd/sila/goals_create_update.go

## References
- **Shared Understanding & Fact Sheet**: [`goals/goals-readme-conflict-free-sync/facts.md`](facts.md)
- **Execution Plan**: [`goals/goals-readme-conflict-free-sync/plan.md`](plan.md)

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
2. Implementation is committed with `(goals/goals-readme-conflict-free-sync/goal.md)` or `[goal: goals-readme-conflict-free-sync]` attribution under a `feat:`, `fix:`, `refactor:`, `perf:`, or `chore:` prefix.
3. Goal is certified (`goals/goals-readme-conflict-free-sync/certification.json` with `verified: true` or a signed `audit-receipt.json`) and any markdown evidence contains an explicit standalone `Verdict: PASS` declaration.
4. `sila goals --json` reports `status: "implemented"`, `verification_status: "verified"`, and `unverified_count: 0` for delivered goals, with a clean `git status`.
