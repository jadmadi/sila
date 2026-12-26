# Evidence: Actionable disputed-fact triage and stale conflict auto-suppression

## Summary
Separated active current-branch disputes from stale, expired, orphaned, and other-branch conflicts via `ListDisputedFacts` and `DisputedFactLineForBranch` (wired into `sila prime` and MCP `prime_context`), refined `FindMemoConflictForBranch` to skip stale, superseded, off-branch, and identical corroborating claims, and added `sila memo conflicts [--all] [--auto-supersede-stale] [--dry-run] [--json]` with deterministic batch resolution.

## Verification Receipts
- Commit: `ee8fab3` (`feat(memo): filter prime disputes by branch/staleness and add memo conflicts triage (goals/disputed-fact-triage-hygiene/goal.md)`).
- `gofmt -l cmd internal scripts tools` -> exit 0 (empty stdout).
- `diff -u CHANGELOG.md internal/release/CHANGELOG.md` -> exit 0 (byte-identical).
- `GOTOOLCHAIN=auto go vet ./...` -> exit 0.
- `GOTOOLCHAIN=auto go test -run='^$' ./...` -> exit 0 (all 69 packages compiled).
- `GOTOOLCHAIN=auto go test -race -count=1 -run 'TestDisputedFactLine|TestFindMemoConflict|TestAutoSupersedeStaleDisputes|TestClassifyFact|TestFactsFilter' ./internal/store` -> exit 0 (6.384s).
- `GOTOOLCHAIN=auto go test -race -count=1 -run 'TestMemo|TestPrimeShowsDisputedLine|TestOutputGoldenContracts|TestRunChangelogDefaultLineCount' ./cmd/sila` -> exit 0 (0 golden drift).
- `GOTOOLCHAIN=auto ./build.sh --dev --no-install` -> exit 0 (`sila` binary built).

## Memory Writes

```json
{
  "schema": "sila/memory-writes/v1",
  "goal_slug": "disputed-fact-triage-hygiene",
  "project": "sila",
  "prime": {
    "ran": true,
    "command": "sila prime --json",
    "recorded_at": "2026-12-18T14:37:23Z"
  },
  "recall": [
    {
      "query": "disputed fact triage recall provenance",
      "matches": 1,
      "recorded_at": "2026-12-18T14:37:23Z"
    }
  ],
  "memos": [],
  "lessons": [],
  "cases": [
    {
      "id": "fact_a2d469e6",
      "intent": "Branch-scoped disputed-fact triage and recall provenance rationale"
    }
  ],
  "facts_verify": {
    "exit_code": 0,
    "violations": 0
  },
  "handoff": {
    "id": "hoff_936c8dd1a662",
    "summary": "Implemented and verified remaining goals 585 (disputed-fact triage) and 586 (recall provenance matrix) on dev; all 7 goals implemented and verified"
  }
}
```

Verdict: PASS
