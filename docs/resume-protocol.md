# Four-Arm Session-Resume Study Protocol (`574` `resume-study-protocol`)

This protocol freezes eligibility, matched four-arm contrasts, interruption snapshots, balanced arm ordering, and exclusion rules before any scored run. Its goal is to separate gains attributable to workflow instructions and local automation (Arm C) from gains attributable to Sila's shared history, project-scoped ingestion, and read-only recall (Arm D).

## 1. Eligibility & Matched Snapshot Corpus

- **Repositories (`R01`..`R05`):** Five distinct owner-approved local repositories with repeatable offline test suites (`go test` / `bun test`, zero network required). Raw repository histories, traces, and hidden acceptance tests remain private outside Git.
- **Tasks per repository (`C01`..`C06`):** Exactly six matched tasks per repository (30 unique cases total, `R01-C01`..`R05-C06`), one each for:
  1. `C01`: `bug`
  2. `C02`: `feature`
  3. `C03`: `refactor`
  4. `C04`: `stale_handoff`
  5. `C05`: `branch_divergence`
  6. `C06`: `superseded_decision`
- **Frozen fields per case:** Base commit SHA, partial working-tree digest, interruption point (`first_reproduced_failing_test_before_fix`), approved source trace digest, target agent and frozen model version, prompt SHA-256, hidden offline grader SHA-256 (private from agents), first-correct-action predicate, forbidden repeated actions, and descriptive strata (`project_age_days`, `prior_sessions`, `superseded_decisions`).
- **Target harness & model (refrozen `2026-12-20`):** All 30 matched cases target **Grok Build** (`target_agent: "grok-build"`, CLI binary `grok`, `target_model: "grok-4.7"`, verified from official `docs.grok.com/developers/models` and `docs.grok.com/build/cli/headless-scripting`; confirm local `grok --version` before Phase 1). Owner-approved harness keys: `grok-build`, `antigravity`, `opencode`, `command-code`. Other providers are excluded from this study path (no fallback target).
- **Frozen manifest:** [`evals/resume-cases.json`](../evals/resume-cases.json) (`sila/resume-study-manifest/v1`, candidate `v1.2.6` at `41f3a91fe4cd21e998ec0fb8b2d4edb13e6fc952`).

## 2. Four Matched Arms (120 Assignments)

All four arms start from the exact same base SHA and partial working-tree diff inside fresh, isolated scratch directories (`HOME`, `XDG_*`, repo checkout, unique session ID) with inherited stores, personal histories, global rules, cloud sync, and network access removed:

| Arm | Context Provided | Sila Binary / Store | Initial Context Ceiling |
| :---: | :--- | :---: | :---: |
| **A** | Partial repository checkout alone | None | N/A |
| **B** | Arm A + human-reviewed Markdown handoff covering intent, changes, prior failures, citations, open work, and next action | None | `<= 1,200` model tokens |
| **C** | Arm B + portable workflow skill ([`evals/resume-skill.md`](../evals/resume-skill.md)) + two POSIX `sh` hooks ([`evals/resume-start.sh`](../evals/resume-start.sh), [`evals/resume-end.sh`](../evals/resume-end.sh)) using only Git, POSIX shell, and standard text utilities | **Forbidden** (control only) | `<= 1,200` model tokens (skill + identical B/C handoff) |
| **D** | Identical portable workflow skill and trigger timings as Arm C, substituting the single Sila binary with scoped ingestion, `sila prime`, and read-only `sila recall` on that exact same source trace (no extra goals, gate enforcement, cloud, or hidden prompts) | Isolated read-only store only | `<= 1,200` model tokens (skill + prime brief) |

Retrieval and context setup time/tokens are charged to the run.

### Pinned Portable Control Digests (SHA-256)

| File | SHA-256 |
| :--- | :--- |
| `evals/resume-skill.md` | `cbd31d02a6c985695f036581f57b94d4871dcb867619eb43b649bc9b66327430` |
| `evals/resume-start.sh` | `f0ee93f35f495b9749681daeaf46885db2fb94153b12eae33341b212e12b6d7e` |
| `evals/resume-end.sh` | `78128d69daad65b2ccf8f55d43ac23a92b0e1730cb9807e9d92be9bcf003fc03` |

## 3. Balanced Order Randomization

To prevent order bias across 30 cases, the manifest lists all 24 permutations of `ABCD` once plus `ABCD`, `BADC`, `CDAB`, `DCBA`, `ABCD`, `DCBA` (30 orders total), shuffled with Go `math/rand.New(rand.NewSource(20261217)).Shuffle` (`internal/eval/resume_runner.go` `BuildFrozenResumeOrders`) and assigned to sorted case IDs (`R01-C01`..`R05-C06`):

| Arm | Pos 0 | Pos 1 | Pos 2 | Pos 3 | Total |
| :---: | ---: | ---: | ---: | ---: | ---: |
| **A** | `8` | `7` | `7` | `8` | `30` |
| **B** | `7` | `8` | `8` | `7` | `30` |
| **C** | `7` | `8` | `8` | `7` | `30` |
| **D** | `8` | `7` | `7` | `8` | `30` |

Every arm appears in every position **7 or 8 times**, and all **24 permutations** occur across the **30 unique cases** (**120 assignments**).

## 4. Adverse Exclusion & Post-Freeze Integrity (AC-002)

- **Before freeze:** Exclude and replace **within the same stratum** (`repo × category`) any candidate case with a missing offline grader, unauthorized trace, overlapping task scope, unequal partial working-tree diff across arms, weak/incomplete Markdown handoff summary, or Arm C reading a Sila store.
- **After freeze:** Hash both this protocol and `evals/resume-cases.json` in `approval.json` before any scored run. **No selective replacement or silent retry is permitted after freeze.** Any missing, errored, or incomplete run remains in the denominator as `unknown`, and any Arm C Sila access or cross-arm leak marks the row `critical` (`stop`).
