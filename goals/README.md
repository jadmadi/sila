# Goals Status & Pragmatic Execution Roadmap

This index tracks all goal packages under `goals/`, their execution mode (Independent ⚡ vs Dependent 🔗), dependencies, and progress status.

## 🤖 Agent Guide: How to Create, Claim & Execute Goals

1. **Create a Goal**: Scaffold a new goal package conforming to standards:
   ```bash
   sila goals create <slug> --title="..." --files="path/to/file.go" [--depends-on="..."] [--independent]
   ```
2. **Claim a Goal**: Lock the goal so no other agent duplicates work:
   ```bash
   sila goals claim <slug> --agent=<name> [--note="evaluating..."]
   ```
3. **Launch & Implement**: Follow `facts.md` and `plan.md` until all tests pass:
   ```bash
   /goal goals/<slug>/goal.md
   ```
4. **Progress Updates**: Report status updates during execution:
   ```bash
   sila goals report <slug> "Running e2e test suite"
   ```
5. **Commit with Goal Reference**: Include the goal path in your commit message:
   ```bash
   git commit -m "feat(scope): implement description (goals/<slug>/goal.md)"
   ```
6. **Auto-Reconciliation**: Run `sila goals` to scan commits, mark 🟢 **Implemented**, and clear the claim lock.

## Summary
- **Total Goals**: 28
- 🟡 **Ready to Execute (Pending)**: 0 (0 independent ⚡, 0 unblocked 🔗)
- ⛔ **Blocked on Prerequisites**: 3
- 🟢 **Implemented**: 25 (0 verified 📜, 18 unbound ○, 7 stale ⚠️, 0 unverified)
- 🎯 **By Tier**: 14 immediate (Tier 1), 14 roadmap (Tier 2), 0 nice-to-have (Tier 3), 0 wont-fix (Tier 4)
- 📋 **Execution Tasks Progress**: 13/43 completed (30%)

---

## 🟡 Ready to Execute (Pending Goals)

| Goal Package | Tier | Mode & Sequence | Dependencies | Focus & Description | Launch Command |
| :--- | :---: | :---: | :--- | :--- | :--- |
| [`resume-developer-pilot`](resume-developer-pilot/goal.md) | `🗺️ Roadmap` | `🔭 SCOUT ⛔ Blocked (#577)` | Prereqs: resume-first-five-minutes, resume-trust-next | Test progressive adoption with ten developers — A good benchmark alone cannot establish whether developers keep using Sila. | `/goal goals/resume-developer-pilot/goal.md` |
| [`resume-paired-trial`](resume-paired-trial/goal.md) | `🗺️ Roadmap` | `🔭 SCOUT ⛔ Blocked (#576)` | Prereqs: resume-adoption-labels, resume-bounded-payload, resume-root-fixtures, resume-study-runner, resume-trust-next | Run 120 matched continuations and report the result — Only real interrupted work can resolve whether the shared engine adds value over... | `/goal goals/resume-paired-trial/goal.md` |
| [`resume-investment-decision`](resume-investment-decision/goal.md) | `🗺️ Roadmap` | `🔭 SCOUT ⛔ Blocked (#578)` | Prereqs: resume-paired-trial, resume-developer-pilot, resume-component-replay, resume-focus-window, resume-receipt-cost, resume-single-scan, resume-switch-proof | Decide which integrated capabilities earn their cost — Make a product decision from outcomes and costs while preserving negative eviden... | `/goal goals/resume-investment-decision/goal.md` |

---

## 🟢 Implemented

| Goal Package | Mode | Shape | Verification | Task / Ref | Commit |
| :--- | :---: | :--- | :---: | :--- | :--- |
| [`resume-focus-window`](resume-focus-window/goal.md) | `⚡ Indep` | 🔭 SCOUT | unbound ○ | Retrospective | `0f46621` |
| [`resume-trust-next`](resume-trust-next/goal.md) | `⚡ Indep` | 🚢 SHIP | unbound ○ | Retrospective | `f3ab67c` |
| [`resume-root-fixtures`](resume-root-fixtures/goal.md) | `⚡ Indep` | 🚢 SHIP | unbound ○ | Retrospective | `499fe16` |
| [`resume-bounded-payload`](resume-bounded-payload/goal.md) | `⚡ Indep` | 🚢 SHIP | unbound ○ | Retrospective | `499fe16` |
| [`resume-latency-baseline`](resume-latency-baseline/goal.md) | `⚡ Indep` | 🚢 SHIP | unbound ○ | Retrospective | `66f35b5` |
| [`resume-adoption-labels`](resume-adoption-labels/goal.md) | `⚡ Indep` | 🚢 SHIP | unbound ○ | Retrospective | `a1db757` |
| [`resume-receipt-cost`](resume-receipt-cost/goal.md) | `⚡ Indep` | 🔭 SCOUT | unbound ○ | Retrospective | `30a7a0e` |
| [`resume-first-five-minutes`](resume-first-five-minutes/goal.md) | `⚡ Indep` | 🚢 SHIP | unbound ○ | Retrospective | `0e597ab` |
| [`resume-study-protocol`](resume-study-protocol/goal.md) | `⚡ Indep` | 🔭 SCOUT | unbound ○ | Retrospective | `67b08f1` |
| [`resume-component-map`](resume-component-map/goal.md) | `⚡ Indep` | 🔭 SCOUT | unbound ○ | Retrospective | `edaffcd` |
| [`resume-switch-freshness`](resume-switch-freshness/goal.md) | `⚡ Indep` | 🚢 SHIP | unbound ○ | Git Commit | `71f9e17` |
| [`single-project-onboarding-sync`](single-project-onboarding-sync/goal.md) | `⚡ Indep` | 🚢 SHIP | stale ⚠️ | Evidence (evidence.md) | `6f6122e` |
| [`disputed-fact-triage-hygiene`](disputed-fact-triage-hygiene/goal.md) | `⚡ Indep` | 🚢 SHIP | stale ⚠️ | Evidence (evidence.md) | `ee8fab3` |
| [`recall-provenance-and-superseded-matrix`](recall-provenance-and-superseded-matrix/goal.md) | `⚡ Indep` | 🚢 SHIP | stale ⚠️ | Evidence (evidence.md) | `afe610d` |
| [`deterministic-goals-readme-claims`](deterministic-goals-readme-claims/goal.md) | `⚡ Indep` | 🚢 SHIP | stale ⚠️ | Evidence (evidence.md) | `f53d58e` |
| [`goals-verification-level-badges`](goals-verification-level-badges/goal.md) | `⚡ Indep` | 🚢 SHIP | stale ⚠️ | Evidence (evidence.md) | `122525e` |
| [`goals-readme-conflict-free-sync`](goals-readme-conflict-free-sync/goal.md) | `⚡ Indep` | 🚢 SHIP | stale ⚠️ | Evidence (evidence.md) | `1ad01ee` |
| [`mcp-archive-goal-parity`](mcp-archive-goal-parity/goal.md) | `⚡ Indep` | 🚢 SHIP | stale ⚠️ | Evidence (evidence.md) | `b7400cd` |
| [`resume-ready-parity`](resume-ready-parity/goal.md) | `🔗 Dep` | 🚢 SHIP | unbound ○ | Retrospective | `f3ab67c` |
| [`resume-receipt-reuse`](resume-receipt-reuse/goal.md) | `🔗 Dep` | 🚢 SHIP | unbound ○ | Retrospective | `30a7a0e` |
| [`resume-study-runner`](resume-study-runner/goal.md) | `🔗 Dep` | 🚢 SHIP | unbound ○ | Retrospective | `67b08f1` |
| [`resume-component-replay`](resume-component-replay/goal.md) | `🔗 Dep` | 🚢 SHIP | unbound ○ | Retrospective | `edaffcd` |
| [`resume-switch-contract`](resume-switch-contract/goal.md) | `🔗 Dep` | 🚢 SHIP | unbound ○ | Git Commit | `3387068` |
| [`resume-single-scan`](resume-single-scan/goal.md) | `🔗 Dep` | 🚢 SHIP | unbound ○ | Retrospective | `66f35b5` |
| [`resume-switch-proof`](resume-switch-proof/goal.md) | `🔗 Dep` | 🔭 SCOUT | unbound ○ | Retrospective | `d29a647` |
