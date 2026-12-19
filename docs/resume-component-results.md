# Resume Component Replay Results (`580`)

- **Candidate SHA:** `67b08f1ac9cc1cc6c998d895b9493a3fe28b55f0`
- **Toolchain:** `go1.27.5` (`linux/amd64`, `CGO_ENABLED=0`)
- **Accepted map:** `evals/resume-components.json` (`sila/resume-components/v1`)
- **Harness:** `internal/eval/resume_components_test.go`
- **Commands:**
  - `go test -count=1 -v -run ^TestResumeComponents$ ./internal/eval` (exit `0`, PASS)
  - `go test -count=1 -v -run ^TestResumeComponentsReject$ ./internal/eval` (exit `0`, PASS)
- **Protocol:** 30 paired repetitions per supported cell (`seed = 20261217`),
  3 history scales (`1`, `10`, `100` background history messages representing
  prior session volume), 2 isolated project roots (`repoA` target + `repoB`
  sibling canary), read-only seeded SQLite stores (`store.OpenRO`), optional
  inputs removed at the fixture boundary only.

## Controlled Omission & Interaction Results

All 18 supported `(scale, cell)` combinations achieved `30/30` deterministic
agreement across the audited decision view (`det = true`, hashing `TopFacts`,
`Lessons`, top transcript `RecallPack` hit, `ActiveGoal.Slug`, and
correctness/staleness flags separately from elapsed timing and unhashed
briefing fields) and `0/30` cross-project leakage (`0/540` total).

### Scale: 1 Prior Session (`n = 30` paired reps / cell)

| Cell | Correct | Fact | Recall | Stale | Leak | Goal | p50 (ms) | p95 (ms) | Bytes | Delta Correct | Delta Bytes |
| :--- | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: |
| `full` | 30/30 | 30/30 | 30/30 | 0/30 | 0/30 | 30/30 | 38.318 | 43.707 | 13,049 | 0 | 0 |
| `recall_omitted` | 0/30 | 30/30 | 0/30 | 0/30 | 0/30 | 30/30 | 28.004 | 30.860 | 11,030 | -30 | -2,019 |
| `lineage_omitted` | 0/30 | 0/30 | 30/30 | 30/30 | 0/30 | 30/30 | 38.407 | 45.276 | 14,074 | -30 | +1,025 |
| `outcomes_omitted` | 0/30 | 30/30 | 0/30 | 30/30 | 0/30 | 30/30 | 39.256 | 45.958 | 13,023 | -30 | -26 |
| `goals_omitted` | 30/30 | 30/30 | 30/30 | 0/30 | 0/30 | 0/30 | 27.633 | 32.139 | 11,777 | 0 | -1,272 |
| `recall_and_outcomes_omitted` | 0/30 | 30/30 | 0/30 | 0/30 | 0/30 | 30/30 | 27.228 | 32.016 | 11,030 | -30 | -2,019 |

### Scale: 10 Prior Sessions (`n = 30` paired reps / cell)

| Cell | Correct | Fact | Recall | Stale | Leak | Goal | p50 (ms) | p95 (ms) | Bytes | Delta Correct | Delta Bytes |
| :--- | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: |
| `full` | 30/30 | 30/30 | 30/30 | 0/30 | 0/30 | 30/30 | 38.164 | 42.177 | 13,053 | 0 | 0 |
| `recall_omitted` | 0/30 | 30/30 | 0/30 | 0/30 | 0/30 | 30/30 | 27.272 | 32.559 | 11,030 | -30 | -2,023 |
| `lineage_omitted` | 0/30 | 0/30 | 30/30 | 30/30 | 0/30 | 30/30 | 38.495 | 41.336 | 14,078 | -30 | +1,025 |
| `outcomes_omitted` | 0/30 | 30/30 | 0/30 | 30/30 | 0/30 | 30/30 | 37.870 | 41.870 | 13,027 | -30 | -26 |
| `goals_omitted` | 30/30 | 30/30 | 30/30 | 0/30 | 0/30 | 0/30 | 27.660 | 31.585 | 11,781 | 0 | -1,272 |
| `recall_and_outcomes_omitted` | 0/30 | 30/30 | 0/30 | 0/30 | 0/30 | 30/30 | 27.441 | 29.851 | 11,030 | -30 | -2,023 |

### Scale: 100 Prior Sessions (`n = 30` paired reps / cell)

| Cell | Correct | Fact | Recall | Stale | Leak | Goal | p50 (ms) | p95 (ms) | Bytes | Delta Correct | Delta Bytes |
| :--- | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: |
| `full` | 30/30 | 30/30 | 30/30 | 0/30 | 0/30 | 30/30 | 37.981 | 46.763 | 13,058 | 0 | 0 |
| `recall_omitted` | 0/30 | 30/30 | 0/30 | 0/30 | 0/30 | 30/30 | 27.301 | 31.800 | 11,031 | -30 | -2,027 |
| `lineage_omitted` | 0/30 | 0/30 | 30/30 | 30/30 | 0/30 | 30/30 | 38.941 | 44.800 | 14,083 | -30 | +1,025 |
| `outcomes_omitted` | 0/30 | 30/30 | 0/30 | 30/30 | 0/30 | 30/30 | 39.509 | 44.449 | 13,032 | -30 | -26 |
| `goals_omitted` | 30/30 | 30/30 | 30/30 | 0/30 | 0/30 | 0/30 | 28.457 | 36.199 | 11,785 | 0 | -1,273 |
| `recall_and_outcomes_omitted` | 0/30 | 30/30 | 0/30 | 0/30 | 0/30 | 30/30 | 27.646 | 30.124 | 11,031 | -30 | -2,027 |

## 2x2 Interaction: `recall x outcome`

Formula on correct-next-action rate:
`interaction = both - recall_only - outcome_only + neither`.

| Scale | `both` (`full`) | `recall_only` (`outcomes_omitted`) | `outcome_only` (`recall_omitted`) | `neither` (`recall_and_outcomes_omitted`) | Interaction |
| :---: | :---: | :---: | :---: | :---: | :---: |
| `1` | 30/30 (`1.00`) | 0/30 (`0.00`) | 0/30 (`0.00`) | 0/30 (`0.00`) | `+1.00` |
| `10` | 30/30 (`1.00`) | 0/30 (`0.00`) | 0/30 (`0.00`) | 0/30 (`0.00`) | `+1.00` |
| `100` | 30/30 (`1.00`) | 0/30 (`0.00`) | 0/30 (`0.00`) | 0/30 (`0.00`) | `+1.00` |

## Correction Consumption & Honest Zero-Effect Findings

1. **Superseded decision (`fact_old_cache` -> `fact_new_sqlite`):** Consumed by
   **`lineage`** (`internal/store/memory_lifecycle.go:NonCurrentMemoryFactIDs`
   and `store.FilterNonCurrentFacts` inside `BuildPrimeBriefWithOptions`).
   Withholding `supersedes_id` at the fixture boundary causes `30/30` stale fact
   leaks and adds `+1,025` bytes of superseded payload at every scale.
2. **Corrected transcript claim (`RETRY_OLD_FIXED_SLEEP` -> `RETRY_NEW_EXPONENTIAL_BACKOFF`):**
   Consumed jointly by **`recall` + `outcomes`** (`internal/dream/recall.go:RecallSolutions`
   applying `internal/dream/outcome.go:OutcomeWeight`: `success=1.0` vs
   `corrected=0.2`). Neither component produces the right recommendation alone
   (`interaction = +1.00`).
3. **Zero effect on non-goal decisions (`goals_omitted`):** Omitting `goals/`
   produces an exact `0` delta on fact/recall next-action correctness (`30/30`
   correct, `0/30` stale) while removing `~10 ms` median latency and `1,272`–`1,273`
   bytes of active-goal payload.
4. **Unsupported / absent comparisons (`TestResumeComponentsReject`):**
   - `gates` cross-session feedback: `status = unknown` (`missing_consumer:gates(status=absent)`), never labeled `0`.
   - Simultaneous omissions outside `recall x outcome` (`lineage+goals`, `lineage+recall`, `goals+outcomes`, 3-way): `status = unknown` (`unsupported_multi_omission`).
   - Cross-project `repoB` canary injection: fails closed (`cross-project fixture leak`).
   - Changed `candidate_sha`: fails closed before replay execution.

## Interpretation Limits

- **Structural dependence vs. incremental value:** This replay demonstrates
  structural dependence inside Sila's deterministic assembly pipeline when
  optional signals are withheld at the fixture boundary.
- **Synthetic replay != human productivity:** Synthetic fixture accuracy cannot
  substitute for the owner-approved, blinded 4-arm live study defined in
  `docs/resume-protocol.md` and `docs/resume-rubric.md`.
