# Resume Component Map (`579`)

- **Candidate SHA:** `67b08f1ac9cc1cc6c998d895b9493a3fe28b55f0`
- **Toolchain:** `go1.27.5` (`CGO_ENABLED=0`, pure Go)
- **Machine-readable inventory:** `evals/resume-components.json` (`sila/resume-components/v1`)
- **Evaluated:** `2026-12-19`

## Frozen Scope & Decision Rule

All 15 capabilities below were frozen before inspection under one binary
installation and one local SQLite store. A component is marked `exercised` only
when an executable, repeatable test traces its producer to its consumer. Any
missing cross-session feedback link is marked `absent` or `unknown`; receipt
creation or a call graph alone never implies cross-session learning. This map
documents structural producer-consumer seams and does not propose splitting the
binary based on feature count.

## 15-Component Inventory

| ID | Role | Producer | Consumer | Scope / Default | Status |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `ingestion` | `core` | `internal/ingest/ingest.go:Run` | `internal/dream/recall.go:RecallSolutions` | `project` / `enabled` | `exercised` |
| `shared_store` | `core` | `internal/store/facts_write.go:(*Store).SaveFact` | `internal/dream/prime.go:BuildPrimeBriefWithOptions` | `project` / `enabled` | `exercised` |
| `lineage` | `core` | `internal/store/memory_lifecycle.go:(*Store).NonCurrentMemoryFactIDs` | `internal/dream/prime.go:BuildPrimeBriefWithOptions` | `project` / `enabled` | `exercised` |
| `recall` | `core` | `internal/dream/recall.go:RecallSolutions` | `internal/dream/prime.go:BuildPrimeBriefWithOptions` | `project` / `enabled` | `exercised` |
| `handoffs` | `core` | `internal/store/revision.go:(*Store).SaveHandoffChecked` | `internal/dream/prime.go:BuildPrimeBriefWithOptions` | `project+branch` / `enabled` | `exercised` |
| `rules_and_skills` | `optional` | `internal/skills/catalog.go:SearchCatalogWithLessons` | `internal/mcp/skills_tools.go:(*Server).handleSkillSearch` | `project+user` / `opt_in_sync` | `exercised` |
| `goals` | `optional` | `internal/goals/goals.go:ScanGoalsReadOnly` | `internal/dream/prime.go:BuildPrimeBriefWithOptions` | `repo` / `opt_in_when_goals_dir_present` | `exercised` |
| `ownership` | `optional` | `internal/goals/worktree_state.go:LoadEffectiveClaimReadOnly` | `internal/dream/prime.go:BuildPrimeBriefWithOptions` | `repo+worktree` / `opt_in_when_claimed` | `exercised` |
| `gates` | `optional` | `cmd/sila/gate_compact.go:writeGateRunReceipt` | *(none — feedback edge absent)* | `repo` / `opt_in` | `absent` |
| `evaluations` | `optional` | `internal/adoption/eval.go:RunOfflineEvalWithOptions` | `cmd/sila/adoption.go:runEvalAdoption` | `repo` / `opt_in` | `exercised` |
| `cli` | `delivery` | `cmd/sila/main.go:main` | `internal/dream/prime.go:BuildPrimeBriefWithOptions` | `local_process` / `enabled` | `exercised` |
| `mcp` | `delivery` | `internal/mcp/tools_core.go:ToolDefinitions` | `internal/dream/prime.go:BuildPrimeBriefWithOptions` | `session` / `enabled_continuity_profile` | `exercised` |
| `conversational_aliases` | `delivery` | `internal/ccli/router.go:(*Router).Route` | `cmd/sila/main.go:main` | `local_process` / `enabled_fallback` | `exercised` |
| `registry` | `delivery` | `internal/harness/registry/registry.go:All` | `cmd/sila/main.go:main` | `user+project` / `enabled` | `exercised` |
| `cloud_bridge` | `optional` | `internal/cloud/publish.go:BuildPublishPayload` | `internal/cloud/publish.go:(*Client).PublishKnowledge` | `external_opt_in` / `disabled` | `exercised` |

Full `input`, `output`, `disabled_behavior`, `cost_metric`, `quality_metric`,
and test `evidence` fields for all 15 rows are pinned in
`evals/resume-components.json` and validated against live files on disk by
`internal/eval/resume_components_test.go`.

## Traced End-to-End Flows

### 1. Recorded Lesson to Later Session Briefing (`exercised`, AC-001)

1. **Producer:** `internal/store/facts_write.go:(*Store).SaveFact` persists a
   project-scoped record in `facts` (and `facts_fts`) carrying `project_id`,
   `repo_files`, `branch`, `head_sha`, and optional `supersedes_id`.
2. **Lineage exclusion:** `internal/store/memory_lifecycle.go:(*Store).NonCurrentMemoryFactIDs`
   collects superseded and archived fact IDs.
3. **Consumer:** `internal/dream/prime.go:BuildPrimeBriefWithOptions` loads
   project-scoped facts (`FactsByProject`, `TopFactsForProject`, `LessonFacts`),
   removes non-current IDs via `store.FilterNonCurrentFacts`, and optionally
   builds a task-scoped `RecallPack` via `internal/dream/pack.go:BuildRecallPackForContext`
   -> `internal/dream/recall.go:RecallSolutions`.
4. **Repeatable tests:**
   - `internal/dream/prime_test.go:TestPrimeContextWithHandoffAndFacts`
   - `internal/dream/recall_provenance_matrix_test.go:TestRecallAndPrimeBranchSwitchCompletedGoalsAndSupersededMatrix`
   - `internal/eval/resume_components_test.go:TestResumeComponents`

### 2. Corrected vs. Accepted Turn Outcome to Next Session (`exercised`)

1. **Producer:** `internal/ingest/ingest.go:Run` writes project-scoped
   `messages` rows with turn `outcome` labels (`success`, `neutral`,
   `corrected`), verified by `internal/store/outcome_label_test.go:TestWriteRunLabelsOutcomes`.
2. **Consumer:** `internal/dream/recall.go:RecallSolutions` weights transcript
   candidates with `internal/dream/outcome.go:OutcomeWeight` (`success=1.0`,
   `neutral/""=0.6`, `corrected=0.2`), demoting corrected turns below verified
   solutions when surfaced through `BuildRecallPackForContext`.
3. **Repeatable tests:**
   - `internal/dream/outcome_weight_test.go:TestCorrectedTurnRanksBelowNeutral`
   - `internal/eval/resume_components_test.go:TestResumeComponents`

### 3. Missing Link: Gate Receipts to Next Session (`absent`, AC-002)

1. **Producer:** `cmd/sila/gate_compact.go:writeGateRunReceipt` writes compact
   gate receipts under `.sila/gate/` (and `cmd/sila/gate_receipt.go` caches
   pre-commit green skips under `.sila/gate-receipt.json`).
2. **Missing consumer:** No reader in `internal/dream/` or `internal/store/`
   reads `.sila/gate/` receipts into `BuildPrimeBriefWithOptions` or
   `RecallSolutions`.
3. **Status:** Marked `absent` in `evals/resume-components.json`. Existing test
   `cmd/sila/gate_compact_test.go:TestGateRunReceiptWritesAndCopies` proves
   receipt writing and secret redaction only; it does not prove cross-session
   learning. Attempting to score `gates` feedback in replay yields `unknown`
   (`TestResumeComponentsReject`), never `0`.

### 4. Clarification on Offline Adoption Evaluation Producer

`internal/adoption/eval.go:RunOfflineEvalWithOptions` assembles its offline
compliance rulebook and briefing in-process from `salam.SalamLoop`,
`agents.MemoryProtocolExpanded()`, and `agents.TriggerRoutingExpanded()`. It
verifies deterministic protocol compliance labels (`cmd/sila/resume_adoption_test.go`),
not live agent productivity.

## External Boundaries Outside This Checkout

- **`cloud_bridge` remote worker:** Cloudflare Worker and D1 edge ingestion live
  in sibling repository `jadmadi/sila-worker` (outside this checkout; disabled
  by default; remote runtime behavior is `unknown` from local tests).
- **`rules_and_skills` public registry:** Curated skills live in sibling
  repository `jadmadi/sila-skills` (not imported here).
- **`registry` OpenCode runtime plugins:** OpenCode sidebar/prime plugins live
  in sibling repositories `jadmadi/opencode-sila` and
  `jadmadi/opencode-sila-prime` (not imported here).
