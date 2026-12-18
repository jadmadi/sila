# Evidence: Expose archive_goal MCP tool for goal lifecycle parity (#40)

## Summary
Registered the `archive_goal` MCP tool (`slugs`/`slug`, `dry_run`, `force`, `project`) under `ToolCategoryCollab` wrapping `goals.ArchiveGoalsWithOptions` and syncing `goals/README.md` on non-dry-run archival, updated `PublicToolCount` (90 -> 91), the pinned commandcode contract marker, `docs/mcp.md`, `README.md`, and `AGENTS.md` while keeping the default 10-tool `continuity` profile unchanged, and added `TestGoalLifecycleMCPParity` + `TestArchiveGoalMCPDryRunLiveAndErrors`.

## Verification Receipts
- Commit: `b7400cd` (`feat(mcp): expose archive_goal tool for goal-lifecycle parity (goals/mcp-archive-goal-parity/goal.md)`).
- `gofmt -l cmd internal scripts tools` -> exit 0 (empty stdout).
- `diff -u CHANGELOG.md internal/release/CHANGELOG.md` -> exit 0 (byte-identical).
- `GOTOOLCHAIN=auto go vet ./...` -> exit 0.
- `GOTOOLCHAIN=auto go test -run='^$' ./...` -> exit 0 (all 69 packages compiled).
- `GOTOOLCHAIN=auto go test -race -count=1 ./internal/mcp` (including `TestCommandCodeBridgeContractMarker`, `TestArchiveGoalMCPDryRunLiveAndErrors`, `TestGoalLifecycleMCPParity`, `TestPublicToolCount`) -> exit 0.
- `GOTOOLCHAIN=auto go test -race -count=1 -run 'TestDocumentedMCP|TestRunDoctorSkills|TestOutputGoldenContracts|TestRunChangelogDefaultLineCount' ./cmd/sila` -> exit 0 (26.550s).
- `GOTOOLCHAIN=auto ./build.sh --dev --no-install` -> exit 0 (`sila` binary built).

## Memory Writes

```json
{
  "schema": "sila/memory-writes/v1",
  "goal_slug": "mcp-archive-goal-parity",
  "project": "sila",
  "prime": {
    "ran": true,
    "command": "sila prime --json",
    "recorded_at": "2026-12-18T13:10:52Z"
  },
  "recall": [
    {
      "query": "goals README verification archive_goal",
      "matches": 1,
      "recorded_at": "2026-12-18T13:10:52Z"
    }
  ],
  "memos": [],
  "lessons": [],
  "cases": [
    {
      "id": "fact_4289b603",
      "intent": "Deterministic conflict-free goals/README.md, L1/L2/L3 verification badges, and archive_goal MCP parity"
    }
  ],
  "facts_verify": {
    "exit_code": 0,
    "violations": 0
  },
  "handoff": {
    "id": "hoff_cd42eade3ece",
    "summary": "Implemented and verified issue goals 587 (#48), 588 (#50), 589 (#49), and 590 (#40) on dev"
  }
}
```

Verdict: PASS
