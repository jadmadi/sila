---
name: sila-doctor
description: >-
  Run Sila's quality gate, scar-tissue check, local Go Report Card, rule drift,
  skill bloat, and Knowledge Graph / Fact Ledger health diagnostics.
disable-model-invocation: true
---

When the user asks to diagnose repository health or run quality gates:

- Call `show_gate_card` on `sila_core` with `mode` (`"pre-commit"`,
  `"scoped"`, `"scar-tissue"`, or `"report-card"`) and `project_dir`.
- For deeper inspection (rule drift, skill bloat, fact-ledger chain integrity,
  worktree fleet, or SLSA skills sentry), open `open_goals_board` with
  `initial_tab: "gates"`.
- Report any failing checks clearly with the exact remediation step.
