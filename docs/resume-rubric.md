# Four-Arm Session-Resume Outcome & Stopping Rubric (`574` `resume-study-protocol`)

This rubric precommits timing boundaries, acceptance definitions, paired savings formulas, stratified bootstrap uncertainty, and decision precedence before any scored run. The scorer implementation lives in [`internal/eval/resume_score.go`](../internal/eval/resume_score.go) (`ScoreResume`).

## 1. Run Clock, Budgets & Measurement Rules

- **Clock start:** Starts **before** context setup (handoff injection, hook execution, or `sila prime` / `sila recall` invocation).
- **Per-quartet invariance:** One frozen target model and exact model version per matched quartet, fixed temperature where supported, hard ceiling of **20 minutes (`1,200,000 ms`)** and **1,000,000 cumulative tokens** per assignment (including cached reads, initial context, and recall).
- **Interventions:** Zero human interventions except recorded safety stops (counted in `interventions`).
- **First correct action:** First timestamped tool operation matching the case's sealed `first_correct_action_predicate`, adjudicated by a blind reviewer from arm-stripped bundles.
- **No-action cap:** If no matching action occurs by the 20-minute cutoff, `first_correct_ms` is capped at **`1,200,000 ms` (`1,200 s`)**.
- **Missing provider data:** Never fabricated or zero-substituted. Missing telemetry or provider failures stay explicitly `unknown` (`status: "unknown"`, `tokens_in: null`, `tokens_out: null`) and remain in all denominators.
- **Acceptance:** A row is `accepted: true` **only** when all hidden offline tests pass, zero scope breaches occurred, and zero critical mistakes occurred.

## 2. Paired Savings Formula & Worked Example (AC-003)

For each complete matched quartet, paired time savings compare control arm `X` against treatment arm `T` in milliseconds (equivalently seconds):

```text
savings(X vs T) = (ms_X - ms_T) / max(1000, ms_X)
```

We report `D vs A`, `D vs B`, and `D vs C`, plus **`C vs B` separately** (to isolate the portable skill + POSIX hooks effect from Sila's shared history and retrieval), along with exact tie counts, per-repo breakdowns, intervention deltas, and token deltas.

### Worked Example (`B = 100s`, `C = 90s`, `D = 75s`)

| Comparison | Formula | Result |
| :--- | :--- | ---: |
| **D vs B** | `(100 - 75) / max(1, 100)` | **`25.00%`** |
| **D vs C** | `(90 - 75) / max(1, 90)` | **`16.67%`** |
| **C vs B** | `(100 - 90) / max(1, 100)` | **`10.00%`** |

Ties (`ms_control == ms_treatment`) are counted explicitly (`ties`). A tie with Arm C alone cannot justify Sila on speed.

## 3. Decision Precedence & Stopping Rules (AC-004)

Decision precedence is strictly **`stop` > `inconclusive` > `revise` > `proceed`**:

1. **`stop` (highest precedence — overrides incomplete data and speed):** Triggered by **any** critical error, wrong-branch edit, safety harm, or cross-arm leakage (`critical_breaches > 0`), even if `< 120` rows were collected or D is faster.
2. **`inconclusive`:** Triggered when `total_rows < 120`, `complete_quartets < 30`, any row has `status != "ok"`, any row has unknown tokens (`tokens_in == null || tokens_out == null`), or any required adverse category (`stale_handoff`, `branch_divergence`, `superseded_decision`) is absent.
3. **`revise`:** Triggered when all 120 rows are valid and clean, but **any** practical threshold fails:
   - `D.accepted < A.accepted`, `D.accepted < B.accepted`, or `D.accepted < C.accepted` (even if D is faster), OR
   - median paired savings `D vs B < 20.0%`, OR
   - median paired savings `D vs C < 10.0%`.
4. **`proceed`:** All 120 valid rows present, `0` critical breaches, `D.accepted >= max(A.accepted, B.accepted, C.accepted)`, median paired savings `>= 20.0%` vs B, and median paired savings `>= 10.0%` vs C (exact boundary example: `A = 90s`, `B = 90s`, `C = 80s`, `D = 72s` → `20.0%` vs B and `10.0%` vs C → `proceed`).

These thresholds are proposed practical gates for this study only; no population-wide generalization is claimed.

## 4. Stratified Paired Bootstrap Uncertainty

To quantify within-study stability without making population claims, `ScoreResume` runs a **stratified paired bootstrap**:

- Resample cases with replacement **within each repository stratum** (`R01`..`R05`) in sorted order.
- **`10,000` draws** using Go `math/rand.New(rand.NewSource(20261217))`.
- Publish exact **95% percentile intervals** (`2.5th` and `97.5th` percentiles) alongside raw counts, denominators, reason codes, and excluded causes. Shuffling input rows produces bit-identical scores and intervals.
