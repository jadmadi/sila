# Goal: Add Approval Desk, Decision Log/ADRs, inline gate/handoff cards, and deep Gates tab controls

## Goal Description
Wire human-in-the-loop approvals, addressed Decision Log (`D#`), MADR ADRs, vision triage, inline `show_gate_card` and `show_handoff_card` (strictly capped under 1 MiB), and deep Gates tab checks (`sila check`, `scar-tissue`, `report-card`, `agents` rule drift, `doctor --skills` bloat audit, `clean --repo`) into native `sila mcp --ui`.

## Context
- Repository / cwd: `/mnt/Jad/github/lab/sila/cli`
- Why: Sila's governance engine (`internal/store/{approvals,decisions}.go`, `internal/dream/{adr,vision}.go`) and rich engineering sentries (`internal/gate`, `internal/assess`, `internal/agents`, `internal/clean`) currently require terminal commands. Surfacing them visually lets developers approve risky actions, resolve decisions, and run specialized sentries in one click.
- Ordering note: executes after `plugin-ui-blast-radius-and-graph-drift` to keep `goals.html` and `card.html` conflict-free.

## Dependencies & Execution Order
- **Mode**: Dependent
- **Depends On**: plugin-ui-blast-radius-and-graph-drift
- **Sequence**: 582
- **Shape**: ship
- **Tier**: immediate
- **Memory Protocol**: required

## Files to Touch
- internal/mcp/ui_governance.go
- internal/mcp/ui_governance_test.go
- internal/mcp/ui/goals.html
- internal/mcp/ui/card.html

## Fixed Interfaces & Signatures
1. Inline model-callable tools (when `--ui` enabled, `_meta.ui.resourceUri = "ui://sila/card.html"`):
   - `show_gate_card`: `{ "project_dir": string, "mode": "pre-commit"|"scoped"|"scar-tissue"|"report-card" }` -> returns `card_type: "gate"`, `clean: bool`, `tier: string`, `checks: []{name, status, detail, duration_ms}`.
   - `show_handoff_card`: `{ "project_dir": string, "all_projects": bool }` -> returns `card_type: "handoff"`, `total_handoffs: int`, `handoffs: []` capped strictly to <=8 newest rows (guarantees `< 32 KiB` payload even when 1,000+ handoffs exist).
2. App-only helper tools (`_meta.ui.visibility = ["app"]`):
   - `ui_load_handoffs`: `{ "project_dir": string }` -> capped <=40 handoffs + `total_handoffs`, 24h digest, 13-harness source matrix, AND pending human approvals (`approvals` array, capped <=20).
   - `ui_handoff_action`: `{ "project_dir": string, "action": "resolve"|"resolve_stale"|"prune", "id": string }`.
   - `ui_approval_action`: `{ "id": string (required), "decision": "approve"|"reject", "reason": string }` -> resolves pending approval via `internal/store/approvals.go`.
   - `ui_load_decisions`: `{ "project_dir": string }` -> lists Decisions `D#`, MADR ADRs (`internal/dream/adr.go`), and Vision Triage items (`internal/dream/vision.go`).
   - `ui_decision_action`: `{ "action": "create"|"resolve"|"adr_from_memo", "id": string, "title": string, "rationale": string, "memo_id": string }`.
   - `ui_load_health_and_gates`: `{ "project_dir": string, "run_gate": bool, "gate_mode": "pre-commit"|"scoped"|"scar-tissue"|"report-card"|"check", "run_clean": bool, "check_rules_and_skills": bool }` -> returns store status, clean preview, optional gate receipt, `internal/agents.DetectDrift` summary, and `internal/assess` skill-bloat audit summary.
3. UI updates (`internal/mcp/ui/goals.html` & `card.html`):
   - `Handoffs` tab: adds sub-toggle `Handoffs & Sources | Approvals & Decisions` with live pending-approval count badge, one-click Approve/Reject, Decision Log `D#`, and MADR ADRs list.
   - `Gates` tab: adds buttons for `Pre-Commit`, `Scoped (-race)`, `Scar Tissue`, `Report Card`, `Rule Drift & Skill Bloat`, and `Clean Repo Caches`.

## Constraints and Non-Goals
- Pure Go `CGO_ENABLED=0`; in-process calls to `internal/store`, `internal/gate`, `internal/assess`, `internal/agents`, `internal/clean`, `internal/dream`.
- Enforce strict payload caps: `show_handoff_card` <= 8 rows, `ui_load_handoffs` <= 40 rows, total `structuredContent` < `256 KiB`.
- Never execute destructive global cache wipes (`--heavy` / `--global`) from the UI; scope `run_clean` strictly to `--repo`.

## Example & Edge Case
- Example: Store contains 1,000 open handoffs -> `show_handoff_card` returns `total_handoffs: 1000`, `len(handoffs) == 8`, serialized response `< 32 KiB`.
- Edge case most likely to fail: `ui_approval_action` called on an already-resolved or nonexistent approval ID -> MUST return `isError: true` with clear message and zero duplicate state transitions.

## Acceptance Criteria
- AC-001: `cd /mnt/Jad/github/lab/sila/cli && go test -race ./internal/mcp/...` exits 0 including `internal/mcp/ui_governance_test.go`.
- AC-002: Payload-cap regression test inserts 120 synthetic handoffs and proves `show_handoff_card` returns `total_handoffs == 120` and `len(handoffs) == 8` with total JSON `< 64 KiB`, while `ui_load_handoffs` returns `len(handoffs) == 40`.
- AC-003: Positive & negative approval tests verify pending approval resolves cleanly to approved/rejected and rejecting an unknown/already-resolved ID returns `isError: true`.
- AC-004: Negative case — `ui_load_health_and_gates` with invalid `gate_mode: "rm-rf"` returns `isError: true`.
- AC-005: `gofmt -l cmd internal && go vet ./...` exits 0.

## Done Condition
1. All tasks in `plan.md` checked (`- [x]`).
2. Committed on feature branch with `(goals/plugin-ui-approvals-decisions-and-deep-gates/goal.md)` under `feat:`.
3. Independently audited with `Verdict: PASS`.
4. `sila goals --json` reports `status: "implemented"`, `verification_status: "verified"`, and clean `git status`.
