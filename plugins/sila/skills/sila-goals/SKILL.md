---
name: sila-goals
description: >-
  Open the interactive 4-tab Sila workspace cockpit (Goals & DAG, Handoffs &
  Approvals, Memory & Graph Drift, Gates & Fleet) in the side pane.
---

Call `open_goals_board` on the `sila_core` MCP server.

- Pass `project_dir` when working in a repository with a `goals/` folder;
  otherwise pass `{}`.
- Pass `initial_tab` (`"goals"`, `"handoffs"`, `"memory"`, or `"gates"`) if
  the user asked for a specific section.
- Reply in 2-3 plain lines with the headline counts and tell the user they can
  manage tasks, approvals, memory, and gates in the pane.
