# Facts: Add Approval Desk, Decision Log/ADRs, inline gate/handoff cards, and deep Gates tab controls

## Live Source Grounding
- `internal/store/approvals.go` and `internal/store/approvals_test.go`: human approval request/resolve lifecycle.
- `internal/store/handoffs.go`: handoff listing, claiming, resolving, pruning.
- `internal/dream/adr.go`, `internal/dream/vision.go`: MADR ADR compilation (`adr from-memo`) and vision triage.
- `internal/gate/` & `internal/assess/`: pre-commit, scar-tissue (`diff.go`), local Go Report Card (`reportcard.go`), skill bloat (`skills.go`, `skill_assess.go`).
- `internal/agents/`: `DetectDrift` for hub-and-spoke rule drift checks.
- `internal/clean/`: `DefaultRegistry` for `--repo` safe residue preview and cleanup.
- Observed production scale on user machine: `sila handoff list --all-projects --json` returns 1,000 rows, making hard row caps mandatory to stay under Antigravity's 1 MiB tool-result limit.

## Invariants
- Never expose `--heavy` or `--global` cache deletion in the UI.
- Always bound returned handoff/approval/decision slices with explicit `total_*` counters.
- Zero external Go dependencies; `CGO_ENABLED=0`.

## Git Pin Points
- goal claimed: `0585ccd`
- goal first verification passed: `b37b671`
- goal last verification passed: `b37b671`
