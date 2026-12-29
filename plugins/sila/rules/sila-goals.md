---
trigger: glob
globs: "goals/**/*.md, goals/**/work-package.json"
description: Sila closed-loop goal attribution and certification discipline
---

When editing files inside `goals/<slug>/`:

1. Keep every completed task checked (`- [x]`) in `goals/<slug>/plan.md`.
2. Write verification evidence with a standalone `Verdict: PASS` line.
3. Attribute commits with `(goals/<slug>/goal.md)` or `[goal: <slug>]` under
   `feat:`, `fix:`, `refactor:`, `perf:`, or `chore:`.
4. Never self-certify as the implementer; delegate verification to the
   `sila-auditor` subagent or run `sila goals audit <slug>`.
5. Verify `sila goals --json` reports `status: "implemented"`,
   `verification_status: "verified"`, and `unverified_count: 0` with a clean
   git status.
