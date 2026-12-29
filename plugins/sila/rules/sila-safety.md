---
trigger: model_decision
description: >-
  Apply when editing secrets, OAuth/auth code, git history, pre-commit gates,
  or refactoring shared symbols across files.
---

# Sila Safety & Continuity Guardrails

- Run `show_blast_radius_card` (or `sila edit-check --symbol=<sym>`) before
  renaming or deleting a shared symbol.
- Never hardcode API keys, tokens, or private keys; read from gitignored `.env`.
- Run `show_gate_card` (or `sila gate --pre-commit`) before committing.
- Never bypass hooks (`--no-verify`) or push directly to `main`.
