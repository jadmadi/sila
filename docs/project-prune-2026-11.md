# Project Registration Prune: November 2026

## Change

`sila projects prune` now removes only project registrations. Messages, facts, and other scoped rows are preserved, so an unmounted or wrongly registered path can never destroy data. It also covers every missing path, not only temp directories.

## Result

| Metric | Before | After |
|---|---|---|
| project registrations | 221 | 153 |
| facts | 36044 | 36045 (one daemon sync) |
| messages | 583709 | 583729 (daemon sync) |
| doctor project check | WARN 68 missing | PASS, all 153 exist |

Pruned 68 registrations. No fact or message rows were deleted; the counts rose because the daemon synced during the run.
