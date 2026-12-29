# Changelog

All notable changes to Sila are documented here.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Changed
- Sila Antigravity UI/UX and plain-English copywriting overhaul: split Handoffs into `This project` (default, project-scoped cleanup) and `All projects` tabs, add `Memory -> Storage & Cloud` backed by a pluggable `uiCloudProvider` adapter (Local SQLite summary + Cloudflare D1 / Sila Edge Worker settings with write-only mode `0600` token updates and live connection test), simplify the Project Board to one unified status filter bar, redesign Checks (`Gates`) into 4 plain-English check cards plus separated Repository Maintenance, replace emoji chrome with inline SVGs, and apply accessible labels, hit targets, Escape dismissal, and delayed spinners (`internal/mcp/ui_cloud.go`, `internal/mcp/ui_cloud_test.go`, `internal/mcp/ui_governance.go`, `internal/mcp/ui/goals.html`).

### Added
- Zero-install Antigravity plugin launcher and MCP Apps protocol hardening: add `plugins/sila/scripts/launch.mjs` (resolves local/`PATH` `sila` first, otherwise auto-downloads version-matched GitHub Release binaries into `${PLUGIN_DATA}/bin` with SHA-256 `checksums.txt` verification and stale-version pruning), dual-write legacy `_meta["ui/resourceUri"]` alongside `_meta.ui.resourceUri`, auto-detect `capabilities.extensions["io.modelcontextprotocol/ui"]` during MCP `initialize`, add `Bind` workspace rendezvous handshake (`ui_wait_bind` with `PLUGIN_ROOT`/`PLUGIN_DATA` guard), and add cancellable async gate job runner (`ui_start_gate_job`, `ui_gate_job_status`) with live log streaming in the Gates tab (`internal/mcp/server.go`, `internal/mcp/ui_bind.go`, `internal/mcp/ui_jobs.go`, `internal/mcp/ui_apps.go`, `plugins/sila/scripts/launch.mjs`).
- Full Antigravity plugin capability suite (`plugins/sila` and `plugins/sila-portable`): rebrand the native MCP App entrypoints to `Sila` with `hideFloatingComposer: true`, make inline receipt cards flow cleanly (`scrollable: false`), add custom `.sila` / `.silagraph` file viewer & read/write editor (`open_sila_file`, `ui://sila/file.html`), tune `mcp_config.json` with `${PLUGIN_DATA}` and `eager: true` on hot tools, preload companion skills on all 4 agents (fixing `sila-auditor` `run_command`), add `model_decision` (`rules/sila-safety.md`) and `manual` (`rules/sila-release.md`) rules, add `disable-model-invocation: true` on `/sila-standup` and `/sila-doctor`, add a read-only `agentapi` `sila-daily-brief` sidecar, upgrade Antigravity hooks (`PreToolUse` `auto_approve` on read-only `sila` queries and `force_ask` on destructive shell commands, `PostToolUse` secret redaction and in-band `[Sila Recall]` error nudges via `overwriteResult`, loop-safe `Stop` exit-0 continuation guards), and ship a validated portable Agent Plugins 1.1.0 bundle (`plugins/sila-portable/` + `sila hook portable`).
- Computed `contradicted_by` projection and `sila doctor` contradiction check (`#91`): `MemoryRecordByID`, `ListMemoryRecords`, `SearchMemoryRecords`, `sila memory show/list`, and MCP memory reads now compute reverse `contradicted_by` IDs from active authored `contradicts` relations without hiding either side from retrieval, and `sila doctor` warns when two current typed memories contradict each other (`internal/store/memory_contradictions.go`, `internal/store/memory_schema.go`, `internal/store/doctor.go`, `cmd/sila/memory.go`).

### Fixed
- Active-session default project resolution and mutation safety in Sila MCP Apps UI (`sila mcp --ui`): resolve the current session's active project via `ListAgentSessions` (`last_seen_at DESC`) with `ListHandoffs` fallback when global plugin entrypoints call `open_goals_board {}` outside a repo working directory, and add a 6.5s clickable Undo toast plus inline 2-step arm-and-confirm guards on irreversible UI actions (`internal/mcp/ui_project.go`, `internal/mcp/ui_apps.go`, `internal/mcp/ui_apps_test.go`, `internal/mcp/ui/goals.html`).
- Fact ledger re-sealing on `MergeProjects`: `sila projects merge` now verifies the fact hash chain inside the merge transaction and atomically re-seals affected blocks with `rebaseline_merge` provenance in `fact_incidents` when the ledger was intact pre-merge (failing closed to preserve pre-existing tampering evidence otherwise), adds `--yes` to `printLedgerNote` rebaseline guidance, and documents `sila facts rebaseline` in `sila facts --help` (`internal/store/merge_ledger.go`, `internal/store/repair.go`, `cmd/sila/projects.go`, `cmd/sila/usage_ops.go`).

## [1.2.9] - 2026-12-26

### Added
- Multi-language graph indexing (`#92`): `sila graph build`, freshness checks, build digest caching, stats, doctor coverage, and memory linking now index TypeScript, JavaScript, Python, Rust, and Ruby (`.ts`, `.tsx`, `.js`, `.jsx`, `.mjs`, `.cjs`, `.py`, `.rs`, `.rb`) symbols plus JS/TS relative `imports` edges alongside Go (`internal/symbols/multilang.go`, `internal/graph/builder.go`, `internal/graph/types.go`, `internal/graph/analyze.go`, `internal/graph/affected.go`, `internal/graph/query.go`).
- Bulk handoff lifecycle cleanup: `sila handoff list --all-projects`, `sila handoff resolve --all [--project=] [--branch=] [--stale] [--dry-run]`, and `sila handoff prune [--project=] [--branch=] [--dry-run]`, with expired pending handoffs auto-pruned as `superseded` on each daemon sync tick (`cmd/sila/handoff.go`, `cmd/sila/daemon.go`, `internal/store/handoffs.go`).

### Fixed
- Memory lifecycle, handoff, and goal-focus concurrency invariants: order `memory_lifecycle` hash-chain linkage and verification by `rowid` to prevent clock-skew and `RFC3339Nano` whole-second sorting corruption, re-verify replacement state inside `SupersedeMemory`'s transaction with full multi-edge cycle BFS, serialize `FocusGoal` per session with `acquireSessionFocusLock` and multi-binding cleanup (`SessionBoundGoals`), and guard `ResolveHandoff`/`CancelHandoff` against overwriting terminal or incompatible statuses (`internal/store/memory_lifecycle.go`, `internal/store/as_of.go`, `internal/store/handoffs.go`, `internal/goals/claim.go`, `cmd/sila/handoff.go`).
- Branch-scoped gate freshness: `sila gate` now fails only on a pending handoff recorded on the current branch instead of falling back to stale handoffs from unrelated branches (`cmd/sila/gate.go`, `internal/store/handoffs.go`).

## [1.2.8] - 2026-12-21

### Fixed
- Switch `sila upgrade` default from stale R2 mirror to GitHub Releases (`github.com/jadmadi/sila/releases`) with pinned tag metadata/checksum verification, fix ahead-of-latest output, and make `install.sh` POSIX `sh`-compatible + binary-first (`internal/version/update.go`, `install.sh`).

## [1.2.7] - 2026-12-21

### Added
- `gates -> prime` cross-session feedback & real-binary head-to-head resume benchmark: surface failing `.sila/gate/last-run.log` receipts directly in `sila prime` (`last_gate` JSON field + markdown summary, zero noise when clean, symlink-safe) and add a 5-scenario real-binary benchmark comparing `sila` vs static `HANDOFF.md` (`internal/dream/gate_signal.go`, `internal/dream/prime.go`, `internal/eval/resume_head2head_test.go`).
- 14-day outcome-gated resume sprint & evidence dossiers (`resume-focus-window`, `resume-switch-proof`, `resume-developer-pilot`, `resume-paired-trial`, `resume-investment-decision`): sprint tracker, scope charter, live 3-agent switch scorecard, frozen developer pilot consent/results guides, four-arm trial ledger, 15-component investment decision dossier (fail-closed `inconclusive` pending live gates), and SHA-256 integrity tests (`docs/resume-{sprint,window,switch-results,pilot-guide,pilot-results,trial,decision}.*`, `internal/eval/resume_evidence_docs_test.go`).

### Changed
- Resume study manifest refreeze (`resume-paired-trial`): replace the 30 placeholder case digests in `evals/resume-cases.json` with the owner-approved private-corpus hashes and refresh the cascading SHA-256 pins in `docs/resume-trial.md`, `docs/resume-trial.json`, and `docs/resume-decision.json`.
- Fast CI-driven releases & 2-core test hardening: validate annotated SemVer tags and `main` ancestry in `.github/workflows/release.yml` with idempotent `gh release create`, add `--tag-only` and `--skip-tests` -> `--no-tests` passthrough in `scripts/release.sh` / `build.sh`, and harden `TestCommitResolverPerformance` and `TestStressContendingForceTakeover` on 2-vCPU hosts.

### Fixed
- Stream live `stderr` step progress and 10s heartbeats in `sila gate`, time `pre-push` checks, move `prime-canary` to `--full`, and add `CI=true` + `SILA_GATE_TEST_TIMEOUT` (`cmd/sila/gate*.go`).
- Enforce `--max-tokens` on markdown `sila prime` (pruning `Codebase Map`, preserving `Last Gate Failed`), strip runbook `#` comments, and add `--files` to `salam`/`onboard` hints.
- Add BM25-ranked FTS5 OR fallback in `SearchFactsFTS` when multi-word AND queries match zero rows (`internal/store/facts_query.go`).

## [1.2.6] - 2026-12-19

### Added
- Component producer-consumer map & controlled omission replay (`resume-component-map`, `resume-component-replay`): 15-component inventory flagging the absent gate cross-session feedback edge plus a 540-run fixture-boundary ablation and 2x2 `recall x outcome` replay harness (`evals/resume-components.json`, `docs/resume-components.md`, `docs/resume-component-results.md`, `internal/eval/resume_components_test.go`).
- Four-arm resume study protocol & offline runner (`resume-study-protocol`, `resume-study-runner`): frozen 30-case/120-assignment manifest, rubric, isolated `RunResume`/`ScoreResume`, opt-in spend-capped driver, and POSIX Arm C controls (`docs/resume-protocol.md`, `docs/resume-rubric.md`, `docs/resume-runbook.md`, `evals/resume-cases.json`, `evals/resume-skill.md`, `evals/resume-{start,end}.sh`, `internal/eval/resume_*.go`).
- Verification receipt replay & test-only shadow planner (`resume-receipt-cost`, `resume-receipt-reuse`): 7-scenario invalidation replay report and fail-closed SHA-256 shadow reuse tests (`docs/resume-receipts.md`, `docs/resume-receipts.json`, `docs/resume-shadow.md`, `internal/release/resume_replay_test.go`).
- Session-start latency benchmark (`resume-latency-baseline`): deterministic 0/25/600-goal harness and baseline report (`internal/dream/resume_latency_test.go`, `docs/resume-latency.md`).
- Cross-agent resume contract (`resume-switch-contract`): Claude → Codex → OpenCode handoff spec, round-trip tests, and automatic `EnsureProject` registration on `handoff` / `save_handoff` (`docs/resume-switch.md`, `evals/resume-switch.json`, `cmd/sila/handoff.go`, `internal/mcp/handlers_project.go`).

### Changed
- Adoption eval evidence labels (`resume-adoption-labels`): add `evidence_kind` (`scripted_contract`, `live_observation`, `dry_run`) to JSON and human output while preserving schema/TOON columns (`internal/adoption/eval.go`, `cmd/sila/adoption.go`, `evals/adoption/README.md`).
- Progressive-discovery quickstart (`resume-first-five-minutes`): open `README.md` with `"Switch coding agents without losing your place."`, route `sila sources` → simulated `sila demo` → separate `sila connect demo` before optional `sila sync`, and add clean-`HOME`/`XDG` tests (`README.md`, `cmd/sila/resume_quickstart_test.go`).
- Single-scan `GoalSnapshot` & `O(N)` goal audit (`resume-single-scan`): share one request-local snapshot across `prime` and `prime_context`, finalize budgets with `StateBlock`, and hoist `ClaimsDir` + `*InDir` readers (600-goal CLI p95: ~4.4s/8.4s → 493ms warm / 871ms fresh; `internal/dream/`, `internal/goals/`, `cmd/sila/prime.go`, `internal/mcp/handlers_project.go`).
- Parallel sharded CI pipeline: fan out `-race` jobs (`test-lint`, `test-goals`, `test-store`, 3-way `test-cmd`, 3-way `test-packages`), cross-compile macOS/Windows on Linux (`CGO_ENABLED=0`), and skip duplicate PR tests in `build preflight` (`.github/workflows/ci.yml`, `build.sh`, `tools/citargets/`).

### Fixed
- Allow numeric `--max-tokens` on `sila prime` without CCLI false positives while keeping secret-like values rejected and redacted (`internal/ccli/secrets.go`).
- Convergent serialized prime token budget (`resume-bounded-payload`): 8-pass budget convergence with UTF-8-safe truncation matching `SerializedTotalTokens` (`internal/dream/prime.go`, `internal/dream/resume_budget_test.go`).
- Ancestor-safe lineage root fixtures (`resume-root-fixtures`): initialize sibling repos with `git init -b main` and verify owner-only lineage isolation (`internal/store/assertions_test.go`, `internal/store/resume_roots_test.go`).
- Multi-switch handoff freshness (`resume-switch-freshness`) and `no-project` scope isolation: session-scoped `BuildAutoHandoff` retries, unique IDs, and uncollapsed `$HOME/sila/no-project` (`internal/dream/autohandoff.go`, `internal/ingest/ingest.go`).

## [1.2.5] - 2026-12-18

### Added
- Recall provenance & superseded-decision matrix: emit `current_branch`, `current_head`, `other_branch`, and `historical` match reasons, render `*(why: ...)*` in `prime` recall packs, exclude archived/superseded facts from default reads, and separate historical context from active next actions (`internal/dream/`, `internal/store/memory_lifecycle.go`, `cmd/sila/recall.go`).
- Disputed-fact triage: suppress stale/other-branch disputes in `prime`, refine branch/claim conflict checks, and add `sila memo conflicts [--all] [--auto-supersede-stale] [--dry-run] [--json]` (`internal/store/facts_dispute.go`, `cmd/sila/memo.go`, `cmd/sila/prime.go`).
- `archive_goal` MCP tool (`#40`): expose `archive_goal` (`slugs`/`slug`, `dry_run`, `force`, `project`) for goal-lifecycle parity, bumping `PublicToolCount` to `91` while keeping the 10-tool `continuity` profile unchanged (`internal/mcp/`, `docs/mcp.md`).
- Conflict-free `goals/README.md` sync (`#49`): support `goals_index_mode` (`default-branch`|`never`|`always`) in `.sila/config.json`, `--no-sync` on `certify`, and `sila goals sync --resolve` (`internal/goals/readme_policy.go`, `cmd/sila/goals_*.go`).
- Project-scoped sync preview & onboarding: add per-project preview counts to `sila sources`/`sila sync --dry-run --project=<dir>` (working before `sila.db` exists) and strict canonical path/subdir filtering (`cmd/sila/sources.go`, `cmd/sila/sync.go`, `internal/ingest/ingest.go`).

### Changed
- Verification level badges (`#50`): expose `verification_level` (`L1`/`L2`/`L3`), render `reviewed 📜 (L1)` / `verified ✅ (L2)` / `audited 🛡️ (L3)` in `goals/README.md` and terminal output, hint `--auto-run`, and omit L1 fact counts (`internal/goals/`, `cmd/sila/goals_ops.go`).
- Faster store bootstrap & golden harness: atomic schema bootstrap + in-process snapshot cache, parallel `outputaudit` groups, and preserved `GOCACHE` (`internal/store/`, `tools/outputaudit/`, `cmd/sila/testmain_test.go`).

### Fixed
- Deterministic `goals/README.md` claims (`#48`): render fixed UTC timestamps (`YYYY-MM-DD HH:MMZ`) and static stale markers in `goals/README.md`, keeping relative `ago` in terminal output (`internal/goals/goals.go`).
- `FindGoalsRoot` source-directory guard: ignore source/build trees (`internal/`, `pkg/`, `src/`, etc.) so `sila goals create` never writes into code packages (`internal/goals/goals.go`).

## [1.2.4] - 2026-12-18

### Added
- `goals create` preview & sub-verb help (`#37`, `#39`): add `--dry-run` planning (`--json`), `sila goals create|certify --help`, and explicit `--reviewer` / `--self-certify --reason` flags (`internal/goals/create_plan.go`, `cmd/sila/usage_goals_sub.go`, `cmd/sila/goals_ops.go`).

### Fixed
- Pre-commit gate timings & caching (`#44`): record real millisecond `duration_ms` and `slowest_checks` on every gate check/receipt/compact summary, move `prime-canary` out of `--pre-commit` (stays in `--full`/pre-push), cache `just check`/`just lint` via green receipts (skipping docs-only/no-source diffs), exclude `.sila/gate/` logs from tree hashes, and refresh README/help (`cmd/sila/gate.go`, `cmd/sila/gate_compact.go`, `cmd/sila/gate_receipt.go`, `README.md`).
- Stale context & readiness parity (`#43`): hide stale/off-branch handoffs from `sila prime` and session briefs by default (`--stale` to inspect), add a fresh-workspace hint, unify `prime` readiness with `goals.ReadyCount` (skip >24h cards), use heartbeat liveness for CLI/session claims, separate active vs. archived refs in `sila facts verify` (`--verbose` lists paths), and demote stale hits in `sila recall` (`internal/dream/`, `internal/goals/claim.go`, `internal/store/facts_integrity.go`, `cmd/sila/facts.go`).
- Goal create/certify guards (`#37`, `#38`, `#42`): document `--files`/`--touch` in help, report normalized slugs (`requested_slug`/`slug_normalized`), and enforce producer independence when `--agent` is omitted/generic (`internal/goals/`, `cmd/sila/usage_ops.go`).
- CI race flake: tag IDF timeout for `-race` builds (20ms prod, 5s race) and raise race `EvaluateOOD` budget to 60s (`internal/store/idf.go`, `internal/dream/ood_budget_race.go`).

## [1.2.3] - 2026-12-14

### Added
- Universal T3 Code continuity (#28): resolve read-only goal surfaces (`list_goals`, `sila goals --json`, `salam`, `prime`, `stats`, `dashboard`) from linked Git worktrees to the repository's primary checkout (or `SILA_GOALS_ROOT` / `.sila/config.json` `goals_root`) and report `goals_root` in `sila goals --json`; record per-provider T3 provenance (`t3/<provider>`, e.g. `t3/opencode`, `t3/codex`, `t3/claude`) alongside `t3` without altering `t3` totals or `--tool=t3` filters; and add the read-only `sila dashboard` continuity view (`internal/goals/canonical_root.go`, `internal/loaders/t3.go`, `internal/store/toolcounts.go`, `internal/dashboard/`, `cmd/sila/dashboard.go`, `docs/t3-code.md`).
- T3 Code integration: add `sila install --tools=t3` MCP provisioning, `sila ingest t3` thread-store ingestion, `sila doctor` T3 diagnostics, and setup documentation (`docs/t3-code.md`, `internal/loaders/t3.go`, `cmd/sila/doctor_t3.go`).
- Goal cleanup contract: `sila goals create` emits a `## Cleanup After Implementation` section naming the workspace artifacts, temp state, and `sila clean --repo --dry-run` check a goal must leave behind, and `sila goals validate` reports `CLEANUP_PLAN_MISSING` for pending goals without it (`internal/goals/goals.go`, `internal/goals/validate.go`).
- Release preflight version guard: `release check` now fails when either README or either manifest disagrees with the release being prepared. It covers the changelog badge, the public release badge, "Sila vX.Y.Z" prose, `go install ...@vX.Y.Z` pins, and both `project.jsonc` versions (`internal/release/preflight.go`).

### Changed
- 2-tier verification model: default bare `sila gate` and `sila gate check` to scoped verification (active goal contract or `go build ./...` + `go test -race` on touched packages, keeping `sila gate --full` for whole-repo audits), scope `./build.sh --check` to Go Report Card + full test compilation (`go test -run='^$' ./...`) + directly touched packages (reserving full-repo coverage sweeps for `--full` / `--release-artifact` and `main` CI pushes), add `--direct` and `--include-dirty` modes to `tools/citargets` for fast PR CI, and align `AGENTS.md`, `CONTRIBUTING.md`, and Go stack rules (`cmd/sila/gate.go`, `cmd/sila/gate_prepush.go`, `build.sh`, `tools/citargets/`, `.github/workflows/ci.yml`, `internal/agents/principles.go`).
- Advisory soak watch and faster PR CI: keep the 3-day dogfood soak (`sila soak`, `sila release status`, `sila release preflight`, `sila release check`) as a non-blocking advisory watch rather than a release blocker, add blast-radius Go package selection (`tools/citargets`) with full test-binary compilation on pull requests, and raise `DefaultLockAcquisitionTimeout` to `5s` so `build.sh --check` runs in parallel without `.charters.flock` contention flakes (`internal/release/`, `cmd/sila/release.go`, `internal/goals/claim.go`, `tools/citargets/`, `.github/workflows/ci.yml`, `build.sh`).
- Canonical public-first workflow: declare `github.com/jadmadi/sila` the single canonical repository (`AGENTS.md`, `CONTRIBUTING.md`), resolve `sila release status` and soak baselines directly from the repository's own release tags without a sibling `../public-export` checkout, and make `sila release export` a backwards-compatible deprecation no-op (`internal/release/soak.go`, `internal/release/status.go`, `cmd/sila/release.go`).
- Dependency and CI workflow refresh: upgrade Go toolchain to `1.27.5` (fixing stdlib advisories GO-2026-7051, GO-2026-7049, and GO-2026-7038), upgrade `modernc.org/sqlite` v1.63.0 -> v1.64.0, and bump GitHub Actions workflows (`actions/checkout@v7`, `actions/setup-go@v7`, `gitleaks/gitleaks-action@v3`, `github/codeql-action@v4`, `actions/attest-build-provenance@v4`) with `-p=1` race serialization (`go.mod`, `go.sum`, `.github/workflows/`).

### Fixed
- CI race flakes: raise the `EvaluateOOD` budget under `-race` build tags so cold-cache SQLite queries on 2-core CI runners do not trip the 10ms production fail-open budget, and serialize CI race packages with `-p=1` (`internal/dream/ood.go`, `internal/dream/ood_budget_default.go`, `internal/dream/ood_budget_race.go`, `.github/workflows/ci.yml`).
- README truth: the changelog badge, the executive-summary version, the SCQA answer line, and the harness list now match the shipped release. The badge and summary claimed v0.17.0, the answer named a `44-tool` continuity profile, and the harness list named eight tools that have no loader (README.md).

## [1.2.2] - 2026-11-29

### Changed
- Dependency refresh: `modernc.org/sqlite` v1.62.0 → v1.63.0, `modernc.org/libc` v1.80.1 → v1.82.14, and `modernc.org/memory` v1.12.1 → v1.13.1 via `go get -u ./...` and `go mod tidy`; dependabot PR #9 is superseded by this source-of-truth bump (`go.mod`, `go.sum`).

## [1.2.1] - 2026-11-29

### Fixed
- Release preflight serialization: run `./build.sh --check` and the public Release workflow with `go test -p=1` so `internal/goals` flock stress tests do not starve on 2-core CI runners (`build.sh`, `.github/workflows/release.yml`).
- Linked-worktree test hermeticity: `TestIngestExportDirectory` stores and queries export documents through the ID returned by `EnsureProject`, and `TestBuildGlobalBrief` anchors its fixture at the main worktree, fixing pre-push `go test` failures inside disposable `.git/sila-worktrees` (`internal/ingest/doc_formats_test.go`, `internal/salam/salam_test.go`).

## [1.2.0] - 2026-11-28

### Upgrade Notes
- Upgrading from `v1.0.2`: restart the daemon (`sila daemon restart`), run `sila hook install && sila gate install`, and preview `sila goals reverify --all --shared-only --dry-run` (see `docs/migration-v1.2.md` and `docs/releases/v1.2.0.md`).

### Added
- Diff-scoped `sila gate pre-push`, `commit-msg` memory sentry, linked-worktree `<git-common-dir>/sila` charters and locks, atomic `sila goals commit --evidence`, `stale_by_reason` + `sila goals reverify --shared-only`, `sila check`, memory freshness (migration 55), project-first `recall`/`reconcile`, six-field agent briefs, two-round reviewer cap, justfile gate checks, goal archiving, and Cloudflare MCP companion servers.
- Safe daemon restart: `sila daemon restart` and `sila restart` stop the local daemon, wait for exit, and start a new one on the same socket and store, with `--json`, `--dry-run`, and a verified-PID `--force`.
- Context-aware recall packs: `sila recall --task` and `--context-file` assemble a bounded `recall-pack/v1`; `prime_context` carries the same pack over MCP.

### Changed
- The public release preflight uses `./build.sh --check --public`; the private-only goal-receipt tests are excluded and documented in `docs/release-preflight.md`.

### Fixed
- Stripped `GIT_INDEX_FILE`/`GIT_DIR` from child gate test environments, isolated `TestRunPreflightEvalMCPTool`, made `bwrap_test.go` hermetic inside `/tmp` sandboxes, raised `build.sh` deliverable probe timeout to 5m, and added `(mtime, size)` loader stat caching plus 64 MiB WAL truncation.

## [1.0.3-preflight-test] - 2026-11-13

### Changed
- Preflight verification tag. No runtime changes.

## [1.0.2] - 2026-11-12

### Fixed
- `sila changelog` now shows released sections instead of Unreleased. The private changelog was cut for v1.0.0 and v1.0.1, the `# Changelog` header was restored, and the embedded changelog copy was synchronized. No runtime changes.

## [1.0.1] - 2026-11-12

### Changed

- Release preflight tests now use hermetic fixtures and generic project names,
  so the public release pipeline does not depend on private host data.
- The public `v1.0.0` changelog section is included on main. No runtime changes.

## [1.0.0] - 2026-11-12

### Added

- Thirteen graph audit features: default MCP graph exposure, read purity,
  freshness metadata, output budgets, structured path errors, multi-graph
  caching, code-only paths, bounded builds, fragmented-community merging,
  graph stats and doctor, contract docs, bounded agent context, and a
  content-addressed build cache.
- Graph CLI and MCP surfaces: `sila graph stats`, `sila graph doctor`,
  `sila graph slice`, `query_graph` file seeds, and a bounded
  `prime_context` graph section.

### Fixed

- Sandboxed fallback stores are scoped to their owning repository and never
  start daemons or global soak checks.
- Non-repository directories no longer receive `.sila/state`.
- The workspace drain is a schema-complete `ATTACH DATABASE` merge; drained
  stores are removed under a non-blocking flock, and `sila doctor --repair`
  sweeps stray stores, sidecars, dead locks, and stale canaries.
- Assertion IDs use a 128-bit hash, preventing rare collisions that aborted a
  global sync.
- The daemon doctor builds on Windows.
- Security: `github.com/klauspost/compress` v1.20.2 for GO-2026-6865 and Go
  1.27.4 for the net/http fix GO-2026-6859. `govulncheck ./...` reports no
  vulnerabilities.

## [0.18.2] - 2026-11-03

### Fixed

- Honor explicit `ForcePrompt` in the `sila salam` assistance handshake even
  when `CI` is set, so non-interactive test harnesses can exercise the prompt.
- Fetch annotated tags in CI and release workflows so `build.sh
  --release-artifact` can resolve the release identity.
- Build release assets with Go 1.27.2 to clear standard-library vulnerability
  findings.

## [0.18.1] - 2026-11-03

### Fixed

- Use an inert synthetic Slack fixture in the MCP redaction test so the
  release preflight passes without resembling a live token. No runtime change.

## [0.18.0] - 2026-11-03

### Added

- First public source snapshot of Sila: one Pure-Go binary, local SQLite
  (WAL + FTS5), and a native Model Context Protocol server.
- Cross-harness continuity across Claude Code, Codex, OpenCode, MiMoCode,
  Devin, Command Code, Codewhale, Antigravity, ZCode, Muse, Zed, and Git.
- Continuity profile for MCP (`--profile=continuity`, 36 tools) alongside the
  full administrative surface (`--profile=full`, 76 tools).
- Grounded memory primitives: memos, lessons, cases, handoffs, claims, and
  source-aware search expansion.
- Goal lifecycle, claim leases, task contracts, acceptance packets, quality
  gates, and goal audits.
- Project skill governor with deterministic catalog reduction, atomic apply,
  and on-demand MCP skill retrieval.
- Universal multi-toolchain clean engine for Go, Rust/Cargo, pnpm, aube, npm,
  uv/pip, Bun, Zig, and mise caches.
- Optional Cloudflare D1 edge mailbox for asynchronous task intake.
- Public CI, security scanning, issue/PR templates, and a clean-snapshot
  release workflow.

### Changed

- Public documentation now separates implemented behavior from verified
  behavior. The README no longer promotes blanket “100% verified” claims.
- Installer prefers GitHub Releases; the vanity/R2 endpoint remains an optional
  mirror.
- Public repository excludes the private goals/evidence archive and commercial
  strategy material. A curated roadmap replaces the internal registry.

### Fixed

- Same-basename repository isolation: unregistered repositories can no longer
  inherit another project's memory through basename fallback.
- Covenant audit now fails closed when the store path is missing, empty, or
  unreadable instead of certifying a nonexistent database.
- Installer checksum verification fails closed when metadata or checksums are
  missing.

### Security

- Source tool databases remain read-only (`mode=ro`); core commands make no
  network request.
- Local secret scrubbing covers tokens, private keys, home paths, and
  credential-bearing arguments before optional egress.
- Release artifacts are checksummed and can be attested by the public release
  workflow.

## [0.17.5] - 2026-10-29


### Changed

- Final private-history release before the public snapshot. Added global
`sila salam` fleet orientation, heal/onboard fixes, hook dialect parity, and
session-resume context integrity.

## [0.17.0] - 2026-10-24


### Changed

- Introduced the dual-syntax Conversational CLI, the lean MCP continuity profile,
typed goal task contracts, recursive harness evaluation, and the interactive
documentation suite.

## [0.16.0] - 2026-10-20


### Changed

- Added the project skill governor, first-contact bootstrap, and harness hook
lifecycle improvements.

## [0.15.0] - 2026-10-19


### Changed

- Expanded the MCP surface, goal reconciliation, and cross-project activity
digests.

## [0.14.0] - 2026-10-13


### Changed

- Introduced the local web cockpit, workspace identity resolution, and multi-agent
standup views.

## [0.13.0] - 2026-10-13


### Changed

- Added universal clean, storage reporting, and doctor/repair improvements.

## [0.12.0] - 2026-10-06


### Changed

- Added recursive contrastive evaluation, harness2 ingestion, and semantic
assistance boundaries.

Earlier release history is intentionally not republished here. The public
release history starts at `v0.18.0`; the private development archive retains the
full pre-public ledger.
