---
name: sila-recall
description: >-
  Search Sila's local memory (lessons, cases, memos, and transcripts across 13
  harnesses) and render an interactive inline recall receipt card in chat.
---

Call `show_recall_card` on the `sila_core` MCP server with the user's error,
symptom, package name, or topic in `query` (and `project_dir` or `as_of` if
relevant).

- Verify any cited file paths against live workspace files before acting on an
  old fix.
- Summarize the most relevant grounded lesson in 2-3 lines and state what to
  do next.
