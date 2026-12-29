---
name: sila-handoff
description: >-
  Show, resume, record, or clean up Sila session handoffs across all 13 AI
  coding harnesses with an interactive inline handoff card.
---

When the user asks to check, resume, or clean up handoffs:
- Call `show_handoff_card` on `sila_core` (set `all_projects: true` for a
  global inbox, or pass `project_dir` for the active repository).
- If the user wants to save a new handoff, summarize decisions, open items,
  and touched files, then call `save_handoff` (or `sila handoff`).
- Keep your chat message concise and end with the next action.
