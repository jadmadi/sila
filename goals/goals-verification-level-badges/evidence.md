# Evidence: Surface L1/L2/L3 verification levels in goals index and certification output (#50)

## Summary
Exposed `verification_level` (`L1`/`L2`/`L3`) on `Goal` and `sila goals certify --json`, rendered distinct level badges (`reviewed 📜 (L1)`, `verified ✅ (L2)`, `audited 🛡️ (L3)`) in `goals/README.md` and `PrintAuditTable`, added a post-L1 CLI guidance line pointing to `sila goals certify <slug> --auto-run`, and omitted hardcoded `facts_passed`/`facts_total` counts on `review_document` certifications.

## Verification Receipts
- Commit: `122525e` (`feat(goals): show L1/L2/L3 verification levels in index and omit L1 fact counts (goals/goals-verification-level-badges/goal.md)`).
- `gofmt -l cmd internal scripts tools` -> exit 0 (empty stdout).
- `diff -u CHANGELOG.md internal/release/CHANGELOG.md` -> exit 0 (byte-identical).
- `GOTOOLCHAIN=auto go vet ./...` -> exit 0.
- `GOTOOLCHAIN=auto go test -run='^$' ./...` -> exit 0 (all 69 packages compiled).
- `GOTOOLCHAIN=auto go test -race -count=1 -run 'TestVerificationLevelBadgesInReadmeAndTerminal|TestCertifyMarkdownOmitsFactsCounts|TestCertifyGoal' ./internal/goals` -> exit 0 (5.423s).
- `GOTOOLCHAIN=auto go test -race -count=1 -run 'TestOutputGoldenContracts|TestRunChangelogDefaultLineCount' ./cmd/sila` -> exit 0 (26.550s).
- `GOTOOLCHAIN=auto ./build.sh --dev --no-install` -> exit 0 (`sila` binary built).

## Memory Writes

```json
{
  "schema": "sila/memory-writes/v1",
  "goal_slug": "goals-verification-level-badges",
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
