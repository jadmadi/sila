# Evidence: Surface recall inclusion rationale and test branch-switch and superseded-decision recall

## Summary
Extended `RecallSolutions` and `ApplyRecallContext` to emit `current_branch`, `current_head`, `other_branch:<branch>`, and `historical` match reasons, rendered concise `*(why: ...)*` inclusion rationale in `sila prime` Context Recall Packs, updated `NonCurrentMemoryFactIDs` to exclude archived and `supersedes_id`-superseded facts from default reads, separated historical/stale hits and completed goals from active next actions, and added the table-driven regression matrix in `internal/dream/recall_provenance_matrix_test.go`.

## Verification Receipts
- Commit: `afe610d` (`feat(recall): emit branch/head inclusion rationale and superseded-decision matrix (goals/recall-provenance-and-superseded-matrix/goal.md)`).
- `gofmt -l cmd internal scripts tools` -> exit 0 (empty stdout).
- `diff -u CHANGELOG.md internal/release/CHANGELOG.md` -> exit 0 (byte-identical).
- `GOTOOLCHAIN=auto go vet ./...` -> exit 0.
- `GOTOOLCHAIN=auto go test -run='^$' ./...` -> exit 0 (all 69 packages compiled).
- `GOTOOLCHAIN=auto go test -race -count=1 -short ./internal/dream` -> exit 0 (64.665s, including `TestBuildRecallMatchReasonsEmitsBranchHeadAndHistorical` and `TestRecallAndPrimeBranchSwitchCompletedGoalsAndSupersededMatrix`).
- `GOTOOLCHAIN=auto go test -race -count=1 -run 'TestMemory|TestDisputedFactLine|TestFindMemoConflict|TestAutoSupersedeStaleDisputes' ./internal/store` -> exit 0 (9.114s).
- `GOTOOLCHAIN=auto go test -race -count=1 -run 'TestRunChangelogDefaultLineCount|TestOutputGoldenContracts' ./cmd/sila` -> exit 0 (28.088s; 0 golden drift).
- `GOTOOLCHAIN=auto ./build.sh --dev --no-install` -> exit 0 (`sila` binary built).

## Memory Writes

```json
{
  "schema": "sila/memory-writes/v1",
  "goal_slug": "recall-provenance-and-superseded-matrix",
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
