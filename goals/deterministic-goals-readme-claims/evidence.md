# Evidence: Deterministic claim timestamps in generated goals/README.md (#48)

## Summary
Updated `SyncReadmeWithOpts` in `internal/goals/goals.go` to render deterministic UTC timestamps (`2006-01-02 15:04Z`) and static `⚠️ (stale)` markers in `goals/README.md`, eliminating minute-tick churn in `CheckReadmeSync` while preserving relative `ago` durations in `PrintAuditTable`.

## Verification Receipts
- Commit: `f53d58e` (`fix(goals): write deterministic UTC claim timestamps in goals/README.md (goals/deterministic-goals-readme-claims/goal.md)`).
- `gofmt -l cmd internal scripts tools` -> exit 0 (empty stdout).
- `diff -u CHANGELOG.md internal/release/CHANGELOG.md` -> exit 0 (byte-identical).
- `GOTOOLCHAIN=auto go vet ./...` -> exit 0.
- `GOTOOLCHAIN=auto go test -run='^$' ./...` -> exit 0 (all 69 packages compiled).
- `GOTOOLCHAIN=auto go test -race -count=1 -run 'TestSyncReadmeUsesDeterministicUTCClaimTimestamp|TestCheckReadmeSync' ./internal/goals` -> exit 0 (1.175s).
- `GOTOOLCHAIN=auto go test -race -count=1 -run 'TestOutputGoldenContracts|TestRunChangelogDefaultLineCount' ./cmd/sila` -> exit 0 (26.550s).
- `GOTOOLCHAIN=auto ./build.sh --dev --no-install` -> exit 0 (`sila` binary built).

## Memory Writes

```json
{
  "schema": "sila/memory-writes/v1",
  "goal_slug": "deterministic-goals-readme-claims",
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
