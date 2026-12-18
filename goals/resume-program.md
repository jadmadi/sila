# Start in Claude Code, continue in Codex, finish in OpenCode

Give Claude Code the task once. After each switch, say only “Continue.” The next agent must recover the goal, what changed, why the last approach failed, and the next safe action. The final agent must finish the work and prove it with tests.

## Cloud agent handoff

Select `jadmadi/sila` at `docs/resume-program`. Give the first worker this assignment.

> Implement only [581 · T-001](resume-switch-freshness/tasks/T-001.md) on a new feature branch from the assigned checkout. Read [AGENTS.md](../AGENTS.md), the [goal](resume-switch-freshness/goal.md) and its [work package](resume-switch-freshness/work-package.json). Reproduce two agents closing at the same Git revision within a minute. A retry by the first session must keep its ID. The second session must get its own ID and become the latest handoff on that branch. Follow the card’s file limits and checks. Return the candidate commit, changed paths, evidence for both cases and any blockers for independent review. Stop there.

A fresh checkout needs no prior chat, personal Sila database or provider account. If Sila is unavailable, use the checked-in package and cards for orientation. Report missing required tooling before claiming acceptance. If the package is missing, report the checkout revision and stop.

Dispatch subsequent work separately, carrying forward the reviewed commits.

1. Assign [564](resume-trust-next/goal.md) in task order. Revision `947781f` already filters expired cards and stale handoffs in several views. Check the remaining memo fallback and branch provenance. Preserve existing protections.
2. Once both 581 and 564 have independent acceptance on the combined revision, assign [582](resume-switch-contract/goal.md). Agree on the contract before implementing the isolated round trips.
3. Hold [583](resume-switch-proof/goal.md) for owner-approved live sessions. Return the synthetic evidence separately. Leave research, recruitment and the proposed focus window unstarted.

The original source snapshots refer to `38f719a`. Check each cited interface against the assigned commit, including upstream changes to readiness, claims and context budgets. If a requirement is already met, show the evidence and identify any remaining gap before changing code.

## First milestone

1. [Fix rapid switches](resume-switch-freshness/goal.md) so a second agent cannot silently reuse the first session’s record.
2. [Exercise two switches](resume-switch-contract/goal.md) with isolated clients and a shared local store. Verify the newest evidence in both CLI and MCP.
3. [Observe five real journeys](resume-switch-proof/goal.md) across ten switches. Require ten correct first actions, five accepted changes and zero developer recaps. No demo or benchmark can substitute.

A wrong-branch edit or leaked context stops the trial. An interrupted close should trigger a targeted check of Git and test evidence. Missing evidence remains unknown. A successful transport alone says nothing about completion.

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

Run from the root of `jadmadi/sila`. Use `SILA_GOALS_ROOT="$PWD" sila goals ready --json` to check current eligibility and `sila goals packet resume-switch-freshness T-001 --json` for the first technical task. Never infer eligibility from a packet alone. Check the board, prerequisite evidence, and the task packet together before claiming. Stop on conflicts or stale references and amend the affected contract.

1. Capture the latency baseline alongside the rapid-switch regression. Prioritize the two switches over all supporting studies. The component map and four-arm comparison guide later investment. Neither blocks the first milestone.
2. Verify project identity and handoff visibility with branch-scoped fixtures before tuning stale advice. Reconcile the ready set and budget. Confirm both CLI and MCP preserve trust information. Shared code paths serialize with existing pending work. Do not start unrelated expansions to satisfy the calendar.
3. Test the first-run exercise independently of the full MCP rollout. Verify the connection against the actual configured transport. The public guide owns the first useful example.
4. Freeze one tested candidate for the trial and developer pilot. Prefer a build with the single-scan change. If other roadmap work delays it, report the precise revision tested and repeat affected comparisons before combining results. Pre-register the controlled comparison separately from the voluntary reuse study.
5. At days 14, 30 and 60 after approval, review scope and outstanding evidence even if the final synthesis is blocked. The proposed pause expires automatically. Record inconclusive results honestly.

## Execution map

Sequence IDs are stable identifiers. Follow the dependency graph for execution order. Goals 579 through 583 feed the decision in 578. The first milestone starts at 581. The dependency list in each goal controls scheduling. Where a predecessor shares a file, recheck its changed interface before starting. Internal task IDs are local to the goal.

### 563  [Prioritize the shared engineering workflow for 60 days](resume-focus-window/goal.md)

Protect time for reliable cross-agent resumption while preserving supported workflows.

Prerequisites: none.

- [T-001  Record the scope decision and exceptions](resume-focus-window/tasks/T-001.md)

### 564  [Keep stale instructions out of the next action](resume-trust-next/goal.md)

An expired suggestion must never outrank the warning that invalidates it.

Prerequisites: none.

- [T-001  Use one eligibility decision for the compact briefing](resume-trust-next/tasks/T-001.md)
- [T-002  Prove that each consumer treats stale content as history](resume-trust-next/tasks/T-002.md)

### 565  [Use the same ready goals in the board and briefing](resume-ready-parity/goal.md)

A session must be able to trust the work queue.

Prerequisites: [resume-trust-next](resume-trust-next/goal.md).

- [T-001  Centralize the ready predicate](resume-ready-parity/tasks/T-001.md)
- [T-002  Derive the compact count from the shared predicate](resume-ready-parity/tasks/T-002.md)

### 566  [Make lineage tests independent of ancestor checkout markers](resume-root-fixtures/goal.md)

A passing lineage case must distinguish two registered projects.

Prerequisites: none.

- [T-001  Establish both repositories before registration](resume-root-fixtures/tasks/T-001.md)

### 567  [Keep the serialized briefing within budget on long paths](resume-bounded-payload/goal.md)

Reliable budgets must include the final serialized metadata.

Prerequisites: none.

- [T-001  Make pruning and measurement converge on final bytes](resume-bounded-payload/tasks/T-001.md)

### 568  [Measure session start before optimizing it](resume-latency-baseline/goal.md)

Separate SQLite, Git, goal scans and rendering so optimization follows measurements.

Prerequisites: none.

- [T-001  Build a repeatable local start benchmark](resume-latency-baseline/tasks/T-001.md)

### 569  [Reuse one goal snapshot during session start](resume-single-scan/goal.md)

Session setup should stay fast without hiding changed work.

Prerequisites: [resume-latency-baseline](resume-latency-baseline/goal.md), [resume-ready-parity](resume-ready-parity/goal.md), [resume-bounded-payload](resume-bounded-payload/goal.md), [resume-trust-next](resume-trust-next/goal.md).

- [T-001  Share request-local audit data across the two builders](resume-single-scan/tasks/T-001.md)
- [T-002  Use the snapshot in both interactive consumers](resume-single-scan/tasks/T-002.md)

### 570  [Separate scripted checks from real adoption evidence](resume-adoption-labels/goal.md)

A scripted first-tool match cannot establish independent agent behavior.

Prerequisites: none.

- [T-001  Label evaluation outputs by evidence source](resume-adoption-labels/tasks/T-001.md)

### 571  [Measure verification overhead without weakening evidence](resume-receipt-cost/goal.md)

Reduce the work paid for unrelated changes while retaining every substantive check.

Prerequisites: none.

- [T-001  Replay invalidations against the release rule](resume-receipt-cost/tasks/T-001.md)

### 572  [Prove safe reuse of identical verification work in shadow mode](resume-receipt-reuse/goal.md)

An optimization must never turn unverified work green.

Prerequisites: [resume-receipt-cost](resume-receipt-cost/goal.md).

- [T-001  Compare per-goal decisions against uncached execution](resume-receipt-reuse/tasks/T-001.md)

### 573  [Demonstrate a useful handoff in the first five minutes](resume-first-five-minutes/goal.md)

A new user should see verifiable continuity before consenting to index personal logs.

Prerequisites: none.

- [T-001  Demonstrate one binary with progressive discovery](resume-first-five-minutes/tasks/T-001.md)

### 574  [Isolate engine value from Markdown, skills and hooks](resume-study-protocol/goal.md)

Separate gains from instructions and automation from gains attributable to shared history and retrieval.

Prerequisites: none.

- [T-001  Freeze eligibility, arms and interruption snapshots](resume-study-protocol/tasks/T-001.md)
- [T-002  Precommit the outcome and stopping rules](resume-study-protocol/tasks/T-002.md)

### 575  [Make the four-arm comparison reproducible offline](resume-study-runner/goal.md)

Failures, leakage and duplicate runs can create fictitious productivity gains.

Prerequisites: [resume-study-protocol](resume-study-protocol/goal.md).

- [T-001  Build an isolated assignment runner](resume-study-runner/tasks/T-001.md)
- [T-002  Score by matched case and expose incomplete results](resume-study-runner/tasks/T-002.md)
- [T-003  Provide an opt-in study driver with a hard spend boundary](resume-study-runner/tasks/T-003.md)
- [T-004  Verify the portable control without a Sila installation](resume-study-runner/tasks/T-004.md)

### 576  [Run 120 matched continuations and report the result](resume-paired-trial/goal.md)

Only real interrupted work can resolve whether the shared engine adds value over a good skill and hooks.

Prerequisites: [resume-study-runner](resume-study-runner/goal.md), [resume-trust-next](resume-trust-next/goal.md), [resume-bounded-payload](resume-bounded-payload/goal.md), [resume-root-fixtures](resume-root-fixtures/goal.md), [resume-adoption-labels](resume-adoption-labels/goal.md).

- [T-001  Run the frozen comparison with blinded review](resume-paired-trial/tasks/T-001.md)

### 577  [Test progressive adoption with ten developers](resume-developer-pilot/goal.md)

A good benchmark alone cannot establish whether developers keep using Sila.

Prerequisites: [resume-first-five-minutes](resume-first-five-minutes/goal.md), [resume-trust-next](resume-trust-next/goal.md).

- [T-001  Freeze consent, observation and deletion procedures](resume-developer-pilot/tasks/T-001.md)
- [T-002  Measure unprompted reuse after seven days](resume-developer-pilot/tasks/T-002.md)

### 579  [Trace how Sila components feed one another](resume-component-map/goal.md)

Show why each capability belongs in the same binary and what happens when it is absent.

Prerequisites: none.

- [T-001  Map producers, consumers and missing links](resume-component-map/tasks/T-001.md)

### 580  [Measure the effect of disabling one component at a time](resume-component-replay/goal.md)

Distinguish shared value from complexity and overhead before changing product boundaries.

Prerequisites: [resume-component-map](resume-component-map/goal.md), [resume-latency-baseline](resume-latency-baseline/goal.md).

- [T-001  Replay controlled omissions and one interaction](resume-component-replay/tasks/T-001.md)

### 581  [Give each new agent the latest session on this branch](resume-switch-freshness/goal.md)

The third agent must see what the second agent changed, even when both switches occur within an hour.

Prerequisites: none.

- [T-001  Distinguish a retried close from a second agent closing](resume-switch-freshness/tasks/T-001.md)

### 582  [Carry the task through two switches without a developer recap](resume-switch-contract/goal.md)

Claude starts a task, Codex changes the plan and OpenCode finishes from the updated evidence.

Prerequisites: [resume-switch-freshness](resume-switch-freshness/goal.md), [resume-trust-next](resume-trust-next/goal.md).

- [T-001  Define the smallest useful handoff for participating agents](resume-switch-contract/tasks/T-001.md)
- [T-002  Run isolated CLI and MCP round trips across fresh processes](resume-switch-contract/tasks/T-002.md)

### 583  [Prove Claude to Codex to OpenCode on real work](resume-switch-proof/goal.md)

Make the two-switch experience the first product acceptance decision.

Prerequisites: [resume-switch-contract](resume-switch-contract/goal.md).

- [T-001  Observe five complete three-agent journeys with no recap](resume-switch-proof/tasks/T-001.md)

### 578  [Decide which integrated capabilities earn their cost](resume-investment-decision/goal.md)

Make a product decision from outcomes and costs while preserving negative evidence.

Prerequisites: [resume-focus-window](resume-focus-window/goal.md), [resume-single-scan](resume-single-scan/goal.md), [resume-paired-trial](resume-paired-trial/goal.md), [resume-developer-pilot](resume-developer-pilot/goal.md), [resume-receipt-cost](resume-receipt-cost/goal.md), [resume-component-replay](resume-component-replay/goal.md), [resume-switch-proof](resume-switch-proof/goal.md).

- [T-001  Write a version-bound decision with counterevidence](resume-investment-decision/tasks/T-001.md)

## Review and evidence

Every directory includes the Sila charter, facts, plan, structured contract, planner review and task cards. The planner attestation reviews the design only. Implementation requires separate review. Manual checks need dated evidence and an explicit verdict. A local runner reporting an unmet capability is never proof of success.

For implementation changes, follow [the repository checks](../AGENTS.md) from the repository root. Isolate test homes and databases. Use a short temporary root outside any repository and separately exercise long and nested paths in the regression fixtures. Never delete unrelated artifacts. Keep release notes and any required shared-file updates serialized with the owning goal. Amend the file contract before touching undeclared paths.

The live study is 30 matched tasks across five repos and four conditions, totaling 120 continuations. The separate ten-developer pilot measures onboarding and voluntary reuse. No participants have been contacted. The comparison thresholds and performance targets are proposals. Do not change them after seeing outcomes.
