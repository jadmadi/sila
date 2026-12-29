---
name: sila
description: >-
  Run the unified Sila continuity loop: orient with salam/prime, pick or claim
  a ready goal, recall prior fixes before editing, check blast radius, run the
  quality gate, and record memos, lessons, or handoffs.
---

Execute the Sila continuity workflow cleanly:

1. Orient: run `prime_context` or `sila salam`, and inspect ready goals via
   `open_goals_board` (`sila_core`) or `list_goals`.
2. Recall first: before debugging or making architecture changes, call
   `show_recall_card` (or `recall` / `omni_search`) for prior cross-project
   fixes.
3. Check blast radius: before changing or deleting an exported symbol, call
   `show_blast_radius_card` on `sila_core`.
4. Gate before commit: call `show_gate_card` (or `sila gate`) and fix every
   failing check.
5. Persist continuity: record architectural decisions with `save_memo`, bug
   fixes with `save_lesson`, and open work with `save_handoff`.
