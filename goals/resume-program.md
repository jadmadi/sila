# Start in Claude Code, continue in Codex, finish in OpenCode

Give Claude Code the task once. After each switch, say only “Continue.” The next agent must recover the goal, what changed, why the last approach failed, and the next safe action. The final agent must finish the work and prove it with tests.

## Cloud agent handoff

Use the [full cloud assignment](resume-cloud.md) on `jadmadi/sila` at `main`.
18 of the 21 planned goals (`563`–`575`, `579`–`583`) have landed and are
archived in [GOALS_LOG.md](GOALS_LOG.md); see
[docs/resume-sprint.md](../docs/resume-sprint.md) for current sprint status.
Only the **3 live-gate goals** (`576`, `577`, `578`) remain in the active
execution queue below.

The original source snapshots refer to `38f719a`. Check each cited interface against the assigned commit, including upstream changes to readiness, claims and context budgets. If a requirement is already met, show the evidence and identify any remaining gap before changing code.

## First milestone (shipped)

The three-goal rapid-switch milestone (`581` `resume-switch-freshness`, `582` `resume-switch-contract`, `583` `resume-switch-proof`) has landed on `main` and is archived in [GOALS_LOG.md](GOALS_LOG.md) with live proof recorded in [docs/resume-switch-results.md](../docs/resume-switch-results.md):

1. Fixed rapid switches (`581`) so a second agent cannot silently reuse the first session’s record.
2. Exercised two switches (`582`, [docs/resume-switch.md](../docs/resume-switch.md)) with isolated clients and a shared local store across CLI and MCP.
3. Observed five real journeys (`583`, [docs/resume-switch-results.md](../docs/resume-switch-results.md)) across ten switches with ten correct first actions, five accepted changes, and zero developer recaps.

A wrong-branch edit or leaked context stops any live trial. An interrupted close should trigger a targeted check of Git and test evidence. Missing evidence remains unknown. A successful transport alone says nothing about completion.

## Supporting work

Keep Sila as one binary with one shared local store. Let a developer recover a decision before asking them to adopt goals, gates or coordination. Preserve safeguards in projects that already require them.

## What the integration must prove

Trace a decision from ingestion through retrieval, execution and verification into the next session. Identify which component reads each output. Record missing edges explicitly. Compare the intact workflow with controlled omissions and measure both benefits and overhead. Keep distribution choices separate from the core workflow.

| Arm | What the next agent receives |
| --- | --- |
| A | Repository and partial changes |
| B | A plus a reviewed Markdown handoff |
| C | B plus a portable skill and local hooks, without Sila |
| D | The same skill and trigger timing with Sila handling context |

C tests what disciplined instructions alone can achieve. D versus C measures the added value of the integrated engine. The portable fixture stays inside the study. No separate product is proposed. Require acceptance parity or better against all controls and zero critical harm. Proposed median time savings for D are at least 20% against B and 10% against C. Report C versus B separately.

The component replay measures individual contributions and interactions. It cannot establish developer productivity by itself.

This is a proposal dated 2026-12-17. It does not enact a freeze, authorize outreach, approve provider spend or certify any implementation. No sample result in a task is a measurement.

## Execution notes

Run from the root of `jadmadi/sila`. Use `SILA_GOALS_ROOT="$PWD" sila goals ready --json` to check current eligibility and `sila goals packet resume-paired-trial T-001 --json` to inspect the active live-trial contract. Never infer eligibility from a packet alone. Check the board, prerequisite evidence, and the task packet together before claiming. Stop on conflicts or stale references and amend the affected contract.

1. Capture the latency baseline alongside the rapid-switch regression. Prioritize the two switches over all supporting studies. The component map and four-arm comparison guide later investment. Neither blocks the first milestone.
2. Verify project identity and handoff visibility with branch-scoped fixtures before tuning stale advice. Reconcile the ready set and budget. Confirm both CLI and MCP preserve trust information. Shared code paths serialize with existing pending work. Do not start unrelated expansions to satisfy the calendar.
3. Test the first-run exercise independently of the full MCP rollout. Verify the connection against the actual configured transport. The public guide owns the first useful example.
4. Freeze one tested candidate for the trial and developer pilot. Prefer a build with the single-scan change. If other roadmap work delays it, report the precise revision tested and repeat affected comparisons before combining results. Pre-register the controlled comparison separately from the voluntary reuse study.
5. At days 14, 30 and 60 after approval, review scope and outstanding evidence even if the final synthesis is blocked. The proposed pause expires automatically. Record inconclusive results honestly.

## Execution map

Sequence IDs are stable identifiers. Only the three live-gate goals (`576`, `577`, `578`) remain open in `goals/`; the 18 shipped prerequisite goals are summarized in the historical reference table below.

### 576  [Run 120 matched continuations and report the result](resume-paired-trial/goal.md)

Only real interrupted work can resolve whether the shared engine adds value over a good skill and hooks.

Shipped prerequisites: `resume-study-runner`, `resume-trust-next`, `resume-bounded-payload`, `resume-root-fixtures`, `resume-adoption-labels` (archived in [GOALS_LOG.md](GOALS_LOG.md); evidence in [docs/resume-protocol.md](../docs/resume-protocol.md), [docs/resume-runbook.md](../docs/resume-runbook.md), [docs/resume-sprint.md](../docs/resume-sprint.md)).

- [T-001  Run the frozen comparison with blinded review](resume-paired-trial/tasks/T-001.md)

### 577  [Test progressive adoption with ten developers](resume-developer-pilot/goal.md)

A good benchmark alone cannot establish whether developers keep using Sila.

Shipped prerequisites: `resume-first-five-minutes`, `resume-trust-next` (archived in [GOALS_LOG.md](GOALS_LOG.md); evidence in [README.md](../README.md), [docs/resume-sprint.md](../docs/resume-sprint.md)).

- [T-001  Freeze consent, observation and deletion procedures](resume-developer-pilot/tasks/T-001.md)
- [T-002  Measure unprompted reuse after seven days](resume-developer-pilot/tasks/T-002.md)

### 578  [Decide which integrated capabilities earn their cost](resume-investment-decision/goal.md)

Make a product decision from outcomes and costs while preserving negative evidence.

Live prerequisites: [resume-paired-trial](resume-paired-trial/goal.md), [resume-developer-pilot](resume-developer-pilot/goal.md). Shipped prerequisites: `resume-focus-window`, `resume-single-scan`, `resume-receipt-cost`, `resume-component-replay`, `resume-switch-proof` (archived in [GOALS_LOG.md](GOALS_LOG.md); evidence in [docs/resume-window.md](../docs/resume-window.md), [docs/resume-latency.md](../docs/resume-latency.md), [docs/resume-receipts.md](../docs/resume-receipts.md), [docs/resume-component-results.md](../docs/resume-component-results.md), [docs/resume-switch-results.md](../docs/resume-switch-results.md)).

- [T-001  Write a version-bound decision with counterevidence](resume-investment-decision/tasks/T-001.md)

### Historical reference (18 shipped & archived goals)

| ID  | Slug                      | Outcome / Evidence |
| --- | ------------------------- | ------------------ |
| 563 | `resume-focus-window`     | Shipped; [docs/resume-window.md](../docs/resume-window.md) |
| 564 | `resume-trust-next`       | Shipped; archived in [GOALS_LOG.md](GOALS_LOG.md) |
| 565 | `resume-ready-parity`     | Shipped; archived in [GOALS_LOG.md](GOALS_LOG.md) |
| 566 | `resume-root-fixtures`    | Shipped; archived in [GOALS_LOG.md](GOALS_LOG.md) |
| 567 | `resume-bounded-payload`  | Shipped; archived in [GOALS_LOG.md](GOALS_LOG.md) |
| 568 | `resume-latency-baseline` | Shipped; [docs/resume-latency.md](../docs/resume-latency.md) |
| 569 | `resume-single-scan`      | Shipped; archived in [GOALS_LOG.md](GOALS_LOG.md) |
| 570 | `resume-adoption-labels`  | Shipped; archived in [GOALS_LOG.md](GOALS_LOG.md) |
| 571 | `resume-receipt-cost`     | Shipped; [docs/resume-receipts.md](../docs/resume-receipts.md) |
| 572 | `resume-receipt-reuse`    | Shipped; [docs/resume-shadow.md](../docs/resume-shadow.md) |
| 573 | `resume-first-five-minutes` | Shipped; [README.md](../README.md) |
| 574 | `resume-study-protocol`   | Shipped; [docs/resume-protocol.md](../docs/resume-protocol.md) |
| 575 | `resume-study-runner`     | Shipped; [docs/resume-runbook.md](../docs/resume-runbook.md) |
| 579 | `resume-component-map`    | Shipped; [docs/resume-components.md](../docs/resume-components.md) |
| 580 | `resume-component-replay` | Shipped; [docs/resume-component-results.md](../docs/resume-component-results.md) |
| 581 | `resume-switch-freshness` | Shipped; archived in [GOALS_LOG.md](GOALS_LOG.md) |
| 582 | `resume-switch-contract`  | Shipped; [docs/resume-switch.md](../docs/resume-switch.md) |
| 583 | `resume-switch-proof`     | Shipped; [docs/resume-switch-results.md](../docs/resume-switch-results.md) |

## Review and evidence

Every directory includes the Sila charter, facts, plan, structured contract, planner review and task cards. The planner attestation reviews the design only. Implementation requires separate review. Manual checks need dated evidence and an explicit verdict. A local runner reporting an unmet capability is never proof of success.

For implementation changes, follow [the repository checks](../AGENTS.md) from the repository root. Isolate test homes and databases. Use a short temporary root outside any repository and separately exercise long and nested paths in the regression fixtures. Never delete unrelated artifacts. Keep release notes and any required shared-file updates serialized with the owning goal. Amend the file contract before touching undeclared paths.

The live study is 30 matched tasks across five repos and four conditions, totaling 120 continuations. The separate ten-developer pilot measures onboarding and voluntary reuse. No participants have been contacted. The comparison thresholds and performance targets are proposals. Do not change them after seeing outcomes.
