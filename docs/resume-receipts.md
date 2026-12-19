# Verification Receipt Invalidation Replay (`571` `resume-receipt-cost`)

This report measures verification invalidation costs and shadow-plan command deduplication against Sila's content-bound L2 release rule (`internal/release/preflight.go` `checkGoalVerificationLevels`, `internal/goals/verification.go`, and `internal/goals/verification_reconcile.go` `ClassifyStaleReason`).

## Frozen Inputs & Decision Rule

| Field | Value |
| :--- | :--- |
| **Candidate revision** | `a1db757f01109a030226abc993c3698f816f3534` |
| **Go toolchain** | `go1.27.5` (`CGO_ENABLED=0`) |
| **Synthetic corpus** | 5 implemented post-cutoff goals (`goal-01`..`goal-05`) on a fixed Git base commit, all L2-verified via `goals.RecordVerification`; `goal-01`..`goal-03` touch `pkg/core/core.go`, `docs/guide.md`, and `AGENTS.md`, while `goal-04`..`goal-05` touch `pkg/core/core.go` (all 5 bind `go.mod`/`go.sum` automatically via `HashSubject`). |
| **Baseline capture** | `sila goals --no-sync --json` in isolated `HOME`/`XDG_*` → `total=5`, `implemented=5`, `verified=5`, `unverified=0`; `checkGoalVerificationLevels(repo, false)` → `PASS`. |
| **Shared deterministic check** | `go test -count=1 ./pkg/core` with pinned allowlisted env (`CGO_ENABLED=0`, `LC_ALL=C`, `TZ=UTC`), Git tree hash, binary, argv, cwd, complete input SHA-256 digests, toolchain, and policy version (`sila/verification/v2\|2026-04-06`). |
| **Decision rule (precommitted)** | Recommend shadow-mode replay implementation **only** if `verdict_discrepancies == 0` AND repeated command reduction is `>= 30.0%`. No automatic rebind or policy weakening. |
| **Historical labor** | `unknown` — never inferred from commit counts or missing historical receipts. |

Machine-readable redacted output: [`docs/resume-receipts.json`](resume-receipts.json).

## Replay Results Across 7 Isolated Scenarios

Each scenario clones the fixed base commit into a fresh temporary repository, applies one isolated mutation, classifies every goal with `ClassifyGoalVerification` + `ClassifyStaleReason`, previews shared-file eligibility via `RebindSharedFilesAllDryRun`, checks `checkGoalVerificationLevels(dir, false)`, and compares full per-goal recheck against the single-run shadow planner (keeping per-goal verdicts and original subject IDs):

| Scenario | Preflight | Impacted Goals | Subject Files | Dry-Run Rebinds | Reason Counts | Uncached Cmds | Shadow Cmds | Cache Hits / Misses | Discrepancies | Uncached Wall | Shadow Wall |
| :--- | :---: | ---: | ---: | ---: | :--- | ---: | ---: | :---: | ---: | ---: | ---: |
| `docs_only` | `FAIL` | `3` | `1` | `3` | `docs: 3` | `3` | `1` | `2 / 1` | `0` | `1386.9 ms` | `539.4 ms` |
| `mixed` | `FAIL` | `5` | `2` | `0` | `source: 5` | `5` | `1` | `4 / 1` | `0` | `1998.9 ms` | `479.6 ms` |
| `code_only` | `FAIL` | `5` | `1` | `0` | `source: 5` | `5` | `1` | `4 / 1` | `0` | `2068.1 ms` | `506.2 ms` |
| `policy` | `FAIL` | `3` | `1` | `0` | `agent_rules: 3` | `3` | `1` | `2 / 1` | `0` | `1288.7 ms` | `483.1 ms` |
| `lockfile` | `FAIL` | `5` | `1` | `5` | `dependency: 5` | `5` | `1` | `4 / 1` | `0` | `2043.7 ms` | `487.6 ms` |
| `missing_evidence` | `FAIL` | `2` | `0` | `0` | `unbound: 2` | `0` | `0` | `0 / 0` | `0` | `59.0 ms` | `54.6 ms` |
| `tampered_evidence` | `FAIL` | `2` | `0` | `0` | `unbound: 1, tampered_digest: 1` | `0` | `0` | `0 / 0` | `0` | `94.4 ms` | `94.6 ms` |
| **Total** | — | — | — | **8** | — | **21** | **5** | **16 / 5** | **0** | **8939.5 ms** | **2645.1 ms** |

## Findings & Adversarial Observations

1. **Repeated command reduction:** Shadow deduplication reduced repeated deterministic `go test -count=1 ./pkg/core` invocations from **21 to 5** (**76.19% fewer commands**) and reduced measured wall time from **8,939.5 ms to 2,645.1 ms** (**70.41% faster / 3.38x speedup**) with **0 verdict discrepancies**.
2. **Dry-run shared rebinding scope:** `RebindSharedFilesAllDryRun` identified `3/3` impacted goals as eligible on `docs_only` (`docs/guide.md`) and `5/5` on `lockfile` (`go.mod`), while refusing `policy` (`AGENTS.md`), `code_only`, `mixed`, `missing_evidence`, and `tampered_evidence` without mutating any receipt.
3. **Adverse scenarios fail closed (zero false greens):**
   - `missing_evidence` (`goal-01`, `goal-02` receipts removed) fails `checkGoalVerificationLevels` and rejects both goals (`rejected_evidence`) without executing or reusing any cached command.
   - `tampered_evidence` (`goal-03` top-level `Subject.Hash` tampered, `goal-04` malformed JSON) fails closed on both goals (`rejected_tampered` and `rejected_evidence`). Note: `ComputeVerificationState` currently compares `Subject.Paths` without re-verifying the top-level `Subject.Hash`, so the shadow planner's receipt self-digest check explicitly catches independent top-level hash tampering.
   - Environment drift, changed dependencies, different `cwd`, mid-run input mutations, failures, and timeouts are verified separately in `TestResumeReplayReject` (`internal/release/resume_replay_test.go`).

## Recommendation

**Proceed to test-only shadow replay (`572` `resume-receipt-reuse`).** Both precommitted gates are satisfied (`verdict_discrepancies == 0` and `76.19% >= 30.0%` command reduction) with zero policy changes and zero automatic receipt rebinding.
