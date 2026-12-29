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
- **Total Goals**: 11
- 🟡 **Ready to Execute (Pending)**: 3 (3 independent ⚡, 0 unblocked 🔗)
- ⛔ **Blocked on Prerequisites**: 1
- 🟢 **Implemented**: 7 (7 verified 📜, 0 unverified)
- 🎯 **By Tier**: 4 immediate (Tier 1), 7 roadmap (Tier 2), 0 nice-to-have (Tier 3), 0 wont-fix (Tier 4)
- 📋 **Execution Tasks Progress**: 28/36 completed (77%)

---

## 🟡 Ready to Execute (Pending Goals)

| Goal Package | Tier | Mode & Sequence | Dependencies | Focus & Description | Launch Command |
| :--- | :---: | :---: | :--- | :--- | :--- |
| [`resume-paired-trial`](resume-paired-trial/goal.md) | `🗺️ Roadmap` | `🔭 SCOUT ⚡ Independent (#576)` | - | Run 120 matched continuations and report the result — Only real interrupted work can resolve whether the shared engine adds value over... | `/goal goals/resume-paired-trial/goal.md` |
| [`resume-developer-pilot`](resume-developer-pilot/goal.md) | `🗺️ Roadmap` | `🔭 SCOUT ⚡ Independent (#577)` | - | Test progressive adoption with ten developers — A good benchmark alone cannot establish whether developers keep using Sila. | `/goal goals/resume-developer-pilot/goal.md` |
| [`docs-sync-architecture-and-roadmap-truth`](docs-sync-architecture-and-roadmap-truth/goal.md) | `🗺️ Roadmap` | `🚢 SHIP ⚡ Independent (#586)` | - | Reconcile cli/docs/architecture.md, roadmap.md, mcp.md, and project.jsonc with live counts and MCP Apps — Bring `docs/architecture.md`, `docs/roadmap.md`, `docs/mcp.md`, and `project.jso... | `/goal goals/docs-sync-architecture-and-roadmap-truth/goal.md` |
| [`resume-investment-decision`](resume-investment-decision/goal.md) | `🗺️ Roadmap` | `🔭 SCOUT ⛔ Blocked (#578)` | Prereqs: resume-paired-trial, resume-developer-pilot | Decide which integrated capabilities earn their cost — Make a product decision from outcomes and costs while preserving negative eviden... | `/goal goals/resume-investment-decision/goal.md` |

---

## 🟢 Implemented

| Goal Package | Mode | Shape | Verification | Task / Ref | Commit |
| :--- | :---: | :--- | :---: | :--- | :--- |
| [`mcp-apps-native-ui-foundation`](mcp-apps-native-ui-foundation/goal.md) | `⚡ Indep` | 🚢 SHIP | reviewed 📜 (L1) | Git Commit | `35fabea` |
| [`plugin-ui-memory-feedback-and-lifecycle`](plugin-ui-memory-feedback-and-lifecycle/goal.md) | `🔗 Dep` | 🚢 SHIP | reviewed 📜 (L1) | Git Commit | `9b1dbac` |
| [`plugin-ui-blast-radius-and-graph-drift`](plugin-ui-blast-radius-and-graph-drift/goal.md) | `🔗 Dep` | 🚢 SHIP | reviewed 📜 (L1) | Git Commit | `0585ccd` |
| [`plugin-ui-approvals-decisions-and-deep-gates`](plugin-ui-approvals-decisions-and-deep-gates/goal.md) | `🔗 Dep` | 🚢 SHIP | reviewed 📜 (L1) | Git Commit | `a772d2c` |
| [`plugin-ui-personas-audits-and-fleet`](plugin-ui-personas-audits-and-fleet/goal.md) | `🔗 Dep` | 🚢 SHIP | reviewed 📜 (L1) | Git Commit | `5fcee39` |
| [`plugin-ui-slsa-skills-and-edge-inbox`](plugin-ui-slsa-skills-and-edge-inbox/goal.md) | `🔗 Dep` | 🚢 SHIP | reviewed 📜 (L1) | Git Commit | `7fa0a7b` |
| [`antigravity-plugin-package-and-hooks-consolidation`](antigravity-plugin-package-and-hooks-consolidation/goal.md) | `🔗 Dep` | 🚢 SHIP | reviewed 📜 (L1) | Git Commit | `b37b671` |
