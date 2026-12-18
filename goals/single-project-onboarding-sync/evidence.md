# Evidence: Project-scoped sync preview and first-handoff onboarding

## Summary
Implemented strict single-project onboarding preview (`sila sources --project=<dir>` and `sila sync --dry-run --project=<dir>`), nil-store read-only dry-run before `sila.db` exists, strict canonical path/subdirectory filtering in `internal/ingest`, and end-to-end verification of a two-agent handoff (`claude-code` -> `codex`) in a single-project scoped store.

## Verification Receipts
- `gofmt -l cmd internal scripts tools` -> exit 0 (empty stdout).
- `diff -u CHANGELOG.md internal/release/CHANGELOG.md` -> exit 0 (byte-identical).
- `GOTOOLCHAIN=auto go vet ./...` -> exit 0.
- `GOTOOLCHAIN=auto go test -run='^$' ./...` -> exit 0 (all 69 packages compiled).
- `GOTOOLCHAIN=auto go test -race -count=1 ./internal/sources ./internal/ingest` -> exit 0 (`internal/sources` 11.150s, `internal/ingest` 14.774s, including `TestDirMatchesStrictPathAndSubdir` and `TestProjectScopedPreviewAndIngestExcludesUnrelatedAndUnscoped`).
- `GOTOOLCHAIN=auto go test -v -race -count=1 -run 'TestSingleProjectOnboardingSyncPreviewAndTwoAgentHandoff|TestSyncAndReconcileDryRun|TestSyncProgress|TestRunChangelogDefaultLineCount|TestOutputGoldenContracts' ./cmd/sila` -> exit 0 (30.886s; 0 golden drift).
- `GOTOOLCHAIN=auto ./build.sh --dev --no-install` -> exit 0 (`sila` binary built and removed before final status check).

## Memory Writes

```json
{
  "schema": "sila/memory-writes/v1",
  "goal_slug": "single-project-onboarding-sync",
  "project": "sila",
  "prime": {
    "ran": true,
    "command": "sila prime --json",
    "recorded_at": "2026-12-18T11:35:56Z"
  },
  "recall": [
    {
      "query": "project scoped sync",
      "matches": 0,
      "recorded_at": "2026-12-18T11:35:56Z"
    }
  ],
  "memos": [],
  "lessons": [],
  "cases": [
    {
      "id": "fact_332a1d42",
      "intent": "Strict single-project sync and nil-store dry-run preview"
    }
  ],
  "facts_verify": {
    "exit_code": 0,
    "violations": 0
  },
  "handoff": {
    "id": "hoff_2830d1f39cea",
    "summary": "Implemented goal 584 single-project onboarding sync preview and strict path-scoped ingestion on dev"
  }
}
```

Verdict: PASS
