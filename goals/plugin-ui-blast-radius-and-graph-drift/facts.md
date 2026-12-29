# Facts: Add inline AST blast-radius card and Knowledge Graph / Fact Drift explorer to Sila MCP Apps

## Live Source Grounding
- `internal/contract/`: `EditCheck` and `VerifySafeDelete` compute AST signature compatibility and live callers.
- `internal/graph/`: `builder.go`, `cluster.go` (`ClusterCommunities`, `ModularityQ`), `analyze.go` (`AnalyzeGraph`, `GraphDoctor`), `affected.go` (`AffectedBy`).
- `internal/testmatrix/`: `BuildTestCallGraph` and `SelectTargetedTests` map symbols to tests.
- `internal/store/facts_integrity.go`: `VerifyChainExplained`, `QuarantineCorruptFacts`, `AuditFileGrounding`.
- `internal/mcp/ui_memory.go` (prerequisite `580`) and `internal/mcp/ui_apps.go` (`579`).

## Invariants
- Keep `card.html` and `goals.html` under `10 MiB` (target `< 400 KiB`) with strict CSP compliance.
- `ui_reconcile_drift` defaults to `dry_run: true` when `dry_run` is omitted so accidental mutations cannot happen.
- No network calls in automated tests.

## Git Pin Points
- goal claimed: `9b1dbac`
- goal first verification passed: `b37b671`
- goal last verification passed: `b37b671`
