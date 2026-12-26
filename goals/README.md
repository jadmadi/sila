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
- 🟡 **Ready to Execute (Pending)**: 0 (0 independent ⚡, 0 unblocked 🔗)
- 🟢 **Implemented**: 7 (7 verified 📜, 0 unverified)
- 🎯 **By Tier**: 3 immediate (Tier 1), 4 roadmap (Tier 2), 0 nice-to-have (Tier 3), 0 wont-fix (Tier 4)
- 📋 **Execution Tasks Progress**: 13/13 completed (100%)

---

## 🟢 Implemented

| Goal Package | Mode | Shape | Verification | Task / Ref | Commit |
| :--- | :---: | :--- | :---: | :--- | :--- |
| [`single-project-onboarding-sync`](single-project-onboarding-sync/goal.md) | `⚡ Indep` | 🚢 SHIP | reviewed 📜 (L1) | Evidence (evidence.md) | `pending` |
| [`disputed-fact-triage-hygiene`](disputed-fact-triage-hygiene/goal.md) | `⚡ Indep` | 🚢 SHIP | reviewed 📜 (L1) | Evidence (evidence.md) | `pending` |
| [`recall-provenance-and-superseded-matrix`](recall-provenance-and-superseded-matrix/goal.md) | `⚡ Indep` | 🚢 SHIP | reviewed 📜 (L1) | Evidence (evidence.md) | `pending` |
| [`deterministic-goals-readme-claims`](deterministic-goals-readme-claims/goal.md) | `⚡ Indep` | 🚢 SHIP | reviewed 📜 (L1) | Evidence (evidence.md) | `pending` |
| [`goals-verification-level-badges`](goals-verification-level-badges/goal.md) | `⚡ Indep` | 🚢 SHIP | reviewed 📜 (L1) | Evidence (evidence.md) | `pending` |
| [`goals-readme-conflict-free-sync`](goals-readme-conflict-free-sync/goal.md) | `⚡ Indep` | 🚢 SHIP | reviewed 📜 (L1) | Evidence (evidence.md) | `pending` |
| [`mcp-archive-goal-parity`](mcp-archive-goal-parity/goal.md) | `⚡ Indep` | 🚢 SHIP | reviewed 📜 (L1) | Evidence (evidence.md) | `pending` |
