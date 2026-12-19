# Shadow-Mode Verification Replay Report (`572` `resume-receipt-reuse`)

This report documents the **test-only** single-run shadow replay planner implemented in [`internal/release/resume_replay_test.go`](../internal/release/resume_replay_test.go). No production code path, persistent cache, or release cutoff rule was modified.

## Prerequisite Gate Check

Before implementing the shadow planner, [`docs/resume-receipts.json`](resume-receipts.json) (`571` `resume-receipt-cost`, candidate `a1db757f01109a030226abc993c3698f816f3534`, `go1.27.5`) was verified against the precommitted gates:

- `verdict_discrepancies == 0` (PASS)
- `command_reduction_pct == 76.19%` (`>= 30.0%` threshold, PASS)
- `historical_labor_status == "unknown (not inferred from commit counts)"` (preserved honestly)

## Cache-Key & Fail-Closed Design (Test-Only)

- **Key composition:** Collision-resistant SHA-256 over length-delimited (`uint64` big-endian length prefix) fields: schema tag (`shadow-key-v1`), Git tree OID (`HEAD^{tree}`), binary, argv, normalized `cwd`, sorted allowlisted environment key/value pairs, sorted complete input file SHA-256 digests, toolchain (`go version | GOOS/GOARCH`), and policy version (`sila/verification/v2 | 2026-04-06`).
- **Scope & reuse rules:**
  - In-memory map scoped strictly to one replay run (no on-disk or cross-run cache).
  - Reuses **only** successful (`Passed == true`, `err == nil`), deterministic checks (`Deterministic && !NetworkAccess && !TimeDependent && InputsComplete`).
  - Preserves per-goal `GoalSlug`, original `SubjectID`, `VerificationClassification`, `StaleReason`, and verdict reason independently on every decision.
  - Re-verifies every declared input digest on disk before and after execution to reject mid-run file mutations.
  - Verifies each receipt's `Subject.Hash` against its `Subject.Paths` before entering either verified or stale paths.
- **Adverse rejection matrix (`TestResumeReplayReject`):**
  1. Different `cwd` → distinct cache key, 2 executions, 0 reuse.
  2. Mutated file mid-run → `rejected_mutated`, 0 reuse, evidence file byte-identical.
  3. Failed check (exit 1) → never cached, 2 executions, 0 reuse.
  4. Timeout (`context.DeadlineExceeded`) → `rejected_timeout`, never cached, 2 executions, 0 reuse.
  5. Malformed JSON & tampered `Subject.Hash` → `rejected_evidence` / `rejected_tampered`, never reuse a clean goal's cached pass, original evidence files preserved byte-identical.
  6. Unknown/disallowed environment variable (`UNTRUSTED_FEATURE=1`) → `rejected_env`, fails closed before execution, 0 reuse.
  7. Network, time-dependent, and incomplete-input checks → never reuse (2 executions each).
  8. Decision comparator (`compareShadowDecisions`) → reports exact field-level mismatches on any divergence in slug, subject ID, classification, stale reason, verdict, or reason.

## Measured Shadow Savings

Command:

```bash
GOTOOLCHAIN=auto go test -race -count=1 -v -run '^(TestResumeReplay|TestResumeReplayReject)$' ./internal/release
```

| Metric | Uncached Reference | Shadow Planner | Delta |
| :--- | ---: | ---: | ---: |
| **AC-001 (2 identical valid goals)** | `2` executions | `1` execution | `-50.0%` commands, `0` discrepancies |
| **7-scenario corpus (5 goals)** | `21` executions | `5` executions | **`-76.19%` commands**, `0` discrepancies |
| **Corpus wall time (real `go test`)** | `8,939.5 ms` | `2,645.1 ms` | **`-70.41%` wall time (`-6,294.4 ms`, 3.38x speedup)** |
| **AC-002 adverse suite (8 cases)** | Fail closed | Fail closed | `0` false greens, `0` evidence mutations |

## Request for Separate Production Review

Production adoption of in-run deterministic check deduplication inside `sila goals audit` / `sila gate` is **not** part of this PR and requires a separate owner/maintainer review covering:

1. Exact command-class allowlist (which audit commands are guaranteed deterministic, network-free, and side-effect-free).
2. Whether `ComputeVerificationState` in `internal/goals/verification.go` should also validate `Subject.Hash` self-consistency in production (currently caught by the shadow planner's `verifyReceiptSelfDigest`).
3. Strict process-local lifetime guarantees (no cross-invocation cache persistence).
