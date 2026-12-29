---
name: sila-standup
description: >-
  Show a 24-hour cross-harness activity standup across all indexed AI coding
  tools, pending approvals, and open Sila handoffs.
disable-model-invocation: true
---

Call `open_goals_board` on `sila_core` with `initial_tab: "handoffs"` (and
`project_dir` if inside a workspace) so the user gets the live Handoffs,
Approvals, and 13-Harness Activity panel alongside a concise 24-hour summary
in chat.
