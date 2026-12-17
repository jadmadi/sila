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
- **Total Goals**: 21
- 🟡 **Ready to Execute (Pending)**: 11 (11 independent ⚡, 0 unblocked 🔗)
- ⛔ **Blocked on Prerequisites**: 10
- 🟢 **Implemented**: 0 (0 verified 📜, 0 unverified)
- 🎯 **By Tier**: 11 immediate (Tier 1), 10 roadmap (Tier 2), 0 nice-to-have (Tier 3), 0 wont-fix (Tier 4)
- 📋 **Execution Tasks Progress**: 0/30 completed (0%)

---

## 🟡 Ready to Execute (Pending Goals)

| Goal Package | Tier | Mode & Sequence | Dependencies | Focus & Description | Launch Command |
| :--- | :---: | :---: | :--- | :--- | :--- |
| [`resume-focus-window`](resume-focus-window/goal.md) | `🎯 Immediate` | `🔭 SCOUT ⚡ Independent (#563)` | - | Prioritize the shared engineering workflow for 60 days — Protect time for reliable cross-agent resumption while preserving supported work... | `/goal goals/resume-focus-window/goal.md` |
| [`resume-trust-next`](resume-trust-next/goal.md) | `🎯 Immediate` | `🚢 SHIP ⚡ Independent (#564)` | - | Keep stale instructions out of the next action — An expired suggestion must never outrank the warning that invalidates it. | `/goal goals/resume-trust-next/goal.md` |
| [`resume-root-fixtures`](resume-root-fixtures/goal.md) | `🎯 Immediate` | `🚢 SHIP ⚡ Independent (#566)` | - | Make lineage tests independent of ancestor checkout markers — A passing lineage case must distinguish two registered projects. | `/goal goals/resume-root-fixtures/goal.md` |
| [`resume-bounded-payload`](resume-bounded-payload/goal.md) | `🎯 Immediate` | `🚢 SHIP ⚡ Independent (#567)` | - | Keep the serialized briefing within budget on long paths — Reliable budgets must include the final serialized metadata. | `/goal goals/resume-bounded-payload/goal.md` |
| [`resume-latency-baseline`](resume-latency-baseline/goal.md) | `🎯 Immediate` | `🚢 SHIP ⚡ Independent (#568)` | - | Measure session start before optimizing it — Separate SQLite, Git, goal scans and rendering so optimization follows measureme... | `/goal goals/resume-latency-baseline/goal.md` |
| [`resume-adoption-labels`](resume-adoption-labels/goal.md) | `🗺️ Roadmap` | `🚢 SHIP ⚡ Independent (#570)` | - | Separate scripted checks from real adoption evidence — A scripted first-tool match cannot establish independent agent behavior. | `/goal goals/resume-adoption-labels/goal.md` |
| [`resume-receipt-cost`](resume-receipt-cost/goal.md) | `🗺️ Roadmap` | `🔭 SCOUT ⚡ Independent (#571)` | - | Measure verification overhead without weakening evidence — Reduce the work paid for unrelated changes while retaining every substantive che... | `/goal goals/resume-receipt-cost/goal.md` |
| [`resume-first-five-minutes`](resume-first-five-minutes/goal.md) | `🎯 Immediate` | `🚢 SHIP ⚡ Independent (#573)` | - | Demonstrate a useful handoff in the first five minutes — A new user should see verifiable continuity before consenting to index personal ... | `/goal goals/resume-first-five-minutes/goal.md` |
| [`resume-study-protocol`](resume-study-protocol/goal.md) | `🗺️ Roadmap` | `🔭 SCOUT ⚡ Independent (#574)` | - | Isolate engine value from Markdown, skills and hooks — Separate gains from instructions and automation from gains attributable to share... | `/goal goals/resume-study-protocol/goal.md` |
| [`resume-component-map`](resume-component-map/goal.md) | `🗺️ Roadmap` | `🔭 SCOUT ⚡ Independent (#579)` | - | Trace how Sila components feed one another — Show why each capability belongs in the same binary and what happens when it is ... | `/goal goals/resume-component-map/goal.md` |
| [`resume-switch-freshness`](resume-switch-freshness/goal.md) | `🎯 Immediate` | `🚢 SHIP ⚡ Independent (#581)` | - | Give each new agent the latest session on this branch — The third agent must see what the second agent changed, even when both switches ... | `/goal goals/resume-switch-freshness/goal.md` |
| [`resume-ready-parity`](resume-ready-parity/goal.md) | `🎯 Immediate` | `🚢 SHIP ⛔ Blocked (#565)` | Prereqs: resume-trust-next | Use the same ready goals in the board and briefing — A session must be able to trust the work queue. | `/goal goals/resume-ready-parity/goal.md` |
| [`resume-receipt-reuse`](resume-receipt-reuse/goal.md) | `🗺️ Roadmap` | `🚢 SHIP ⛔ Blocked (#572)` | Prereqs: resume-receipt-cost | Prove safe reuse of identical verification work in shadow mode — An optimization must never turn unverified work green. | `/goal goals/resume-receipt-reuse/goal.md` |
| [`resume-study-runner`](resume-study-runner/goal.md) | `🗺️ Roadmap` | `🚢 SHIP ⛔ Blocked (#575)` | Prereqs: resume-study-protocol | Make the four-arm comparison reproducible offline — Failures, leakage and duplicate runs can create fictitious productivity gains. | `/goal goals/resume-study-runner/goal.md` |
| [`resume-developer-pilot`](resume-developer-pilot/goal.md) | `🗺️ Roadmap` | `🔭 SCOUT ⛔ Blocked (#577)` | Prereqs: resume-first-five-minutes, resume-trust-next | Test progressive adoption with ten developers — A good benchmark alone cannot establish whether developers keep using Sila. | `/goal goals/resume-developer-pilot/goal.md` |
| [`resume-component-replay`](resume-component-replay/goal.md) | `🗺️ Roadmap` | `🚢 SHIP ⛔ Blocked (#580)` | Prereqs: resume-component-map, resume-latency-baseline | Measure the effect of disabling one component at a time — Distinguish shared value from complexity and overhead before changing product bo... | `/goal goals/resume-component-replay/goal.md` |
| [`resume-switch-contract`](resume-switch-contract/goal.md) | `🎯 Immediate` | `🚢 SHIP ⛔ Blocked (#582)` | Prereqs: resume-switch-freshness, resume-trust-next | Carry the task through two switches without a developer recap — Claude starts a task, Codex changes the plan and OpenCode finishes from the upda... | `/goal goals/resume-switch-contract/goal.md` |
| [`resume-single-scan`](resume-single-scan/goal.md) | `🎯 Immediate` | `🚢 SHIP ⛔ Blocked (#569)` | Prereqs: resume-latency-baseline, resume-ready-parity, resume-bounded-payload, resume-trust-next | Reuse one goal snapshot during session start — Session setup should stay fast without hiding changed work. | `/goal goals/resume-single-scan/goal.md` |
| [`resume-paired-trial`](resume-paired-trial/goal.md) | `🗺️ Roadmap` | `🔭 SCOUT ⛔ Blocked (#576)` | Prereqs: resume-study-runner, resume-trust-next, resume-bounded-payload, resume-root-fixtures, resume-adoption-labels | Run 120 matched continuations and report the result — Only real interrupted work can resolve whether the shared engine adds value over... | `/goal goals/resume-paired-trial/goal.md` |
| [`resume-switch-proof`](resume-switch-proof/goal.md) | `🎯 Immediate` | `🔭 SCOUT ⛔ Blocked (#583)` | Prereqs: resume-switch-contract | Prove Claude to Codex to OpenCode on real work — Make the two-switch experience the first product acceptance decision. | `/goal goals/resume-switch-proof/goal.md` |
| [`resume-investment-decision`](resume-investment-decision/goal.md) | `🗺️ Roadmap` | `🔭 SCOUT ⛔ Blocked (#578)` | Prereqs: resume-focus-window, resume-single-scan, resume-paired-trial, resume-developer-pilot, resume-receipt-cost, resume-component-replay, resume-switch-proof | Decide which integrated capabilities earn their cost — Make a product decision from outcomes and costs while preserving negative eviden... | `/goal goals/resume-investment-decision/goal.md` |

---
