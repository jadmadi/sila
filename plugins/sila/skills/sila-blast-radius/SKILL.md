---
name: sila-blast-radius
description: >-
  Check AST callers, safe-delete verdict, knowledge graph impact, targeted Go
  tests, and pinned symbol notes before refactoring or deleting a symbol.
---

Call `show_blast_radius_card` on the `sila_core` MCP server with the target
`symbol`, `project_dir` (when inside a repository), and `mode` (`"edit"` or
`"delete"`).

- Inspect every reported caller and pinned symbol note before editing or
  removing the symbol.
- Run the returned targeted `go test` command after applying changes to verify
  zero regressions.
