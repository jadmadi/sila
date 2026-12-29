---
name: sila
description: >-
  Run the Sila Cross-Harness Continuity loop: prime context, recall prior
  cross-project fixes, inspect goals, check blast radius, and save handoffs.
---

1. Call `prime_context` (or `open_goals_board`) to orient on active goals and
   prior decisions.
2. Before guessing on an error or package, call `recall` or `omni_search`.
3. Before editing shared symbols, check blast radius via `show_blast_radius_card`
   or `sila edit-check`.
4. Before committing, run `sila gate --pre-commit` and record durable lessons
   or handoffs.
