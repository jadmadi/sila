---
trigger: manual
description: Sila release, changelog, metadata sync, and plugin packaging checklist
---

# Sila Release Checklist (`@sila-release`)

1. Update `CHANGELOG.md` under `[Unreleased]` with plain-English benefits and
   contributor credits.
2. Sync `project.jsonc` (`version`, `lastEdit`, `features`, `stats`) and
   `plugins/sila/plugin.json` (`version`).
3. Validate plugin bundles cleanly with `agy plugin validate --strict ./plugins/sila`
   and `agy plugin validate --strict ./plugins/sila-portable`.
4. Run full `go test -race ./...` on the merged `main` state before tagging.
