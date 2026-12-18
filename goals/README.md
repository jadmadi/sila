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
- **Total Goals**: 7
- 🟡 **Ready to Execute (Pending)**: 2 (2 independent ⚡, 0 unblocked 🔗)
- 🟢 **Implemented**: 5 (5 verified 📜, 0 unverified)
- 🎯 **By Tier**: 3 immediate (Tier 1), 4 roadmap (Tier 2), 0 nice-to-have (Tier 3), 0 wont-fix (Tier 4)
- 📋 **Execution Tasks Progress**: 11/13 completed (84%)

---

## 🟡 Ready to Execute (Pending Goals)

| Goal Package | Tier | Mode & Sequence | Dependencies | Focus & Description | Launch Command |
| :--- | :---: | :---: | :--- | :--- | :--- |
| [`disputed-fact-triage-hygiene`](disputed-fact-triage-hygiene/goal.md) | `🗺️ Roadmap` | `🚢 SHIP ⚡ Independent (#585)` | - | Actionable disputed-fact triage and stale conflict auto-suppression — Eliminate noisy multi-dozen disputed-fact banners in sila prime by separating ac... | `/goal goals/disputed-fact-triage-hygiene/goal.md` |
| [`recall-provenance-and-superseded-matrix`](recall-provenance-and-superseded-matrix/goal.md) | `🗺️ Roadmap` | `🚢 SHIP ⚡ Independent (#586)` | - | Surface recall inclusion rationale and test branch-switch and superseded-decision recall — Make recall and prime explain why each recalled item was included (current branc... | `/goal goals/recall-provenance-and-superseded-matrix/goal.md` |

---

## 🟢 Implemented

| Goal Package | Mode | Shape | Verification | Task / Ref | Commit |
| :--- | :---: | :--- | :---: | :--- | :--- |
| [`single-project-onboarding-sync`](single-project-onboarding-sync/goal.md) | `⚡ Indep` | 🚢 SHIP | reviewed 📜 (L1) | Git Commit | `6f6122e` |
| [`deterministic-goals-readme-claims`](deterministic-goals-readme-claims/goal.md) | `⚡ Indep` | 🚢 SHIP | reviewed 📜 (L1) | Git Commit | `f53d58e` |
| [`goals-verification-level-badges`](goals-verification-level-badges/goal.md) | `⚡ Indep` | 🚢 SHIP | reviewed 📜 (L1) | Git Commit | `122525e` |
| [`goals-readme-conflict-free-sync`](goals-readme-conflict-free-sync/goal.md) | `⚡ Indep` | 🚢 SHIP | reviewed 📜 (L1) | Git Commit | `1ad01ee` |
| [`mcp-archive-goal-parity`](mcp-archive-goal-parity/goal.md) | `⚡ Indep` | 🚢 SHIP | reviewed 📜 (L1) | Git Commit | `b7400cd` |
