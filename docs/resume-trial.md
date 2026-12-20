# Four-Arm Session-Resume Paired Trial Results (`576` `resume-paired-trial`)

- **Candidate release:** `v1.2.6` (`41f3a91fe4cd21e998ec0fb8b2d4edb13e6fc952`, `go1.27.5`)
- **Latest `main`:** `cdbccf81b474d4ded5cbc51e8fffe75e524562c6` (release CI & 2-core test hardening only; zero runtime CLI/MCP diff vs `v1.2.6`)
- **Machine-readable ledger:** [`docs/resume-trial.json`](resume-trial.json) (`sila/resume-trial/v1`)
- **Current verdict:** **`inconclusive`** (`0 / 120` live assignments executed; `0 / 30` complete quartets)
- **Blocker:** `awaiting_owner_spend_approval_and_live_runner` — no live model provider calls or private corpus fixtures exist in this cloud environment. Under [`docs/resume-rubric.md`](resume-rubric.md), unexecuted runs remain explicitly `unknown` in all denominators and are never fabricated.

## 1. Frozen Protocol & Control Pins (SHA-256)

| Artifact | SHA-256 |
| :--- | :--- |
| [`docs/resume-protocol.md`](resume-protocol.md) | `7f2140c699984d0da7769bfb1ee75d5abe328917d1e8db2b1ea3e5b0f6309ac9` |
| [`docs/resume-rubric.md`](resume-rubric.md) | `ec224ba240e8cf67a6c6bf119df1de03a9e27eb1fb200231fa9d5205fab0126f` |
| [`docs/resume-runbook.md`](resume-runbook.md) | `7cfc5fe54188d9713ea081385223a4753fabe3af988177b422cf3db70ade6404` |
| [`evals/resume-cases.json`](../evals/resume-cases.json) | `51eb36b143a33934f7814820cdbf6257fe25ceb8ef2aec977cee0396d3419bd3` |
| [`evals/resume-skill.md`](../evals/resume-skill.md) | `cbd31d02a6c985695f036581f57b94d4871dcb867619eb43b649bc9b66327430` |
| [`evals/resume-start.sh`](../evals/resume-start.sh) | `f0ee93f35f495b9749681daeaf46885db2fb94153b12eae33341b212e12b6d7e` |
| [`evals/resume-end.sh`](../evals/resume-end.sh) | `78128d69daad65b2ccf8f55d43ac23a92b0e1730cb9807e9d92be9bcf003fc03` |

## 2. Paired Comparisons (Pre-Registered Contrasts)

Per [`docs/resume-rubric.md`](resume-rubric.md), decision precedence is `stop > inconclusive > revise > proceed`, with `10,000`-draw stratified paired bootstrap (`seed = 20261217`) and `95%` percentile intervals.

| Contrast | Question Answered | Threshold (`proceed`) | Observed Median Savings | 95% CI | Complete Pairs | Ties | Status |
| :--- | :--- | :---: | :---: | :---: | :---: | :---: | :---: |
| **D vs C** | Does Sila add value beyond portable skill + POSIX hooks? | `>= 10.0%` + `D.accepted >= C.accepted` | `unknown` | `unknown` | `0 / 30` | `0` | `pending` |
| **D vs B** | Does Sila beat a reviewed Markdown handoff? | `>= 20.0%` + `D.accepted >= B.accepted` | `unknown` | `unknown` | `0 / 30` | `0` | `pending` |
| **D vs A** | Does Sila beat partial repo checkout alone? | `D.accepted >= A.accepted` | `unknown` | `unknown` | `0 / 30` | `0` | `pending` |
| **C vs B** | How much gain comes from skill + hooks alone? | Reported separately | `unknown` | `unknown` | `0 / 30` | `0` | `pending` |

## 3. Denominators & Stratification

### By Repository (`R01`..`R05`)

| Repo | Expected Cases | Complete Quartets | Critical Breaches | Status |
| :---: | :---: | :---: | :---: | :---: |
| `R01` | `6` | `0` | `0` | `pending` |
| `R02` | `6` | `0` | `0` | `pending` |
| `R03` | `6` | `0` | `0` | `pending` |
| `R04` | `6` | `0` | `0` | `pending` |
| `R05` | `6` | `0` | `0` | `pending` |
| **Total** | **`30`** | **`0`** | **`0`** | **`inconclusive`** |

### By Category & History Depth

| Category | Expected Cases | Complete Quartets | Status |
| :--- | :---: | :---: | :---: |
| `bug` | `5` | `0` | `pending` |
| `feature` | `5` | `0` | `pending` |
| `refactor` | `5` | `0` | `pending` |
| `stale_handoff` | `5` | `0` | `pending` |
| `branch_divergence` | `5` | `0` | `pending` |
| `superseded_decision` | `5` | `0` | `pending` |

- **History depth (`project_age_days`, `prior_sessions`):** `unknown` (`0` live quartets executed).
- **Superseded decisions (`superseded_decisions`):** `unknown` (`0` live quartets executed).
- **Exclusions after freeze:** `0` (`docs/resume-protocol.md` forbids selective replacement or silent retry after freeze; any errored or incomplete run remains in denominators as `unknown`).

## 4. Blinded Adjudication & Privacy Rules (AC-001 / AC-002)

1. Execute Phase 1 (`SILA_RESUME_PHASE=run`) only after placing signed `approval.json` (mode `0600`) inside a private `0700` `SILA_RESUME_DIR` outside Git, following [`docs/resume-runbook.md`](resume-runbook.md).
2. A blind adjudicator scores arm-stripped `blinded-bundles.json` into `adjudication.json` before unblinding.
3. Execute Phase 2 (`SILA_RESUME_PHASE=score`) with the identical `candidate_sha` (`41f3a91fe4cd21e998ec0fb8b2d4edb13e6fc952`) to generate `score-report.json`.
4. Copy only aggregated metrics, denominators, confidence intervals, and redacted failure summaries back into [`docs/resume-trial.json`](resume-trial.json) and this report. **Never commit raw transcripts, private repo code, user paths, or credentials.**
