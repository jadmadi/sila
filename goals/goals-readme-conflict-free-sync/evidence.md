# Evidence: Eliminate parallel-PR merge conflicts in generated goals/README.md (#49)

## Summary
Added `GoalsIndexPolicy` (`goals_index_mode: "default-branch" | "never" | "always"` and optional `goals_index_branch`) in `.sila/config.json` so feature branches skip mutating `goals/README.md` while passing `CheckReadmeSync`, honored `--no-sync` on `sila goals certify`, and added `sila goals sync --resolve` to discard Git conflict markers, regenerate `goals/README.md`, and stage it cleanly.

## Verification Receipts
- Commit: `1ad01ee` (`feat(goals): add conflict-free README sync policy, certify --no-sync, and sync --resolve (goals/goals-readme-conflict-free-sync/goal.md)`).
- `gofmt -l cmd internal scripts tools` -> exit 0 (empty stdout).
- `diff -u CHANGELOG.md internal/release/CHANGELOG.md` -> exit 0 (byte-identical).
- `GOTOOLCHAIN=auto go vet ./...` -> exit 0.
- `GOTOOLCHAIN=auto go test -run='^$' ./...` -> exit 0 (all 69 packages compiled).
- `GOTOOLCHAIN=auto go test -race -count=1 -run 'TestGoalsIndexPolicy|TestCertifyNoSync|TestSyncReadmeResolve|TestCheckReadmeSync|TestCertifyGoal' ./internal/goals` -> exit 0 (3.251s).
- `GOTOOLCHAIN=auto go test -race -count=1 -run 'TestGoalsSync|TestOutputGoldenContracts|TestRunChangelogDefaultLineCount' ./cmd/sila` -> exit 0 (39.022s).
- `GOTOOLCHAIN=auto ./build.sh --dev --no-install` -> exit 0 (`sila` binary built).

## Memory Writes

```json
{
  "schema": "sila/memory-writes/v1",
  "goal_slug": "goals-readme-conflict-free-sync",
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
