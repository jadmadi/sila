# Changelog

All notable changes to Sila are documented here.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- Recall provenance rationale & superseded-decision matrix: emit `current_branch`, `current_head`, `other_branch:<branch>`, and `historical` match reasons in `RecallSolutions` and `ApplyRecallContext`, render concise `*(why: ...)*` inclusion rationale in `sila prime` Context Recall Packs, exclude archived/`supersedes_id`-superseded facts from default reads via `NonCurrentMemoryFactIDs`, separate historical/stale recall hits and completed goals from active next actions, and add a regression matrix for branch switches, completed/archived goals, and superseded decisions (`internal/dream/recall.go`, `internal/dream/pack.go`, `internal/dream/prime.go`, `internal/store/memory_lifecycle.go`, `cmd/sila/recall.go`).
- Disputed-fact triage & stale conflict suppression: separate active current-branch disputes from stale, expired, orphaned, or other-branch conflicts in `DisputedFactLineForBranch` and `sila prime` / `prime_context`, refine `FindMemoConflictForBranch` to skip stale, superseded, off-branch, and identical corroborating claims, and add `sila memo conflicts [--all] [--auto-supersede-stale] [--dry-run] [--json]` (`internal/store/facts_dispute.go`, `cmd/sila/memo.go`, `cmd/sila/prime.go`, `internal/mcp/handlers_project.go`).
- `archive_goal` MCP tool (`#40`): expose `archive_goal` (`slugs`/`slug`, `dry_run`, `force`, `project`) in the MCP `collab` surface for full goal-lifecycle parity alongside `list_goals`, `create_goal`, `claim_goal`, `report_goal`, `update_goal`, `certify_goal`, and `supersede_goal`, bumping `PublicToolCount` from 90 to 91 while keeping the default 10-tool `continuity` profile unchanged (`internal/mcp/tools_ops.go`, `internal/mcp/tools_core.go`, `internal/mcp/handlers_goals.go`, `docs/mcp.md`, `README.md`).
- Conflict-free `goals/README.md` sync (`#49`): support `goals_index_mode` (`default-branch` | `never` | `always`) and `goals_index_branch` in `.sila/config.json` so parallel feature branches skip mutating `goals/README.md`, honor `--no-sync` on `sila goals certify`, and add `sila goals sync --resolve` to regenerate and stage `goals/README.md` past Git conflict markers (`internal/goals/readme_policy.go`, `internal/goals/goals.go`, `internal/goals/certify.go`, `cmd/sila/goals_cmd.go`, `cmd/sila/goals_ops.go`, `cmd/sila/goals_render.go`).
- Project-scoped sync preview & onboarding: add per-project session/message preview counts to `sila sources --project=<dir>` and `sila sync --dry-run --project=<dir>` (working read-only before `sila.db` exists), enforce strict canonical path/subdirectory filtering in `internal/ingest` (dropping unscoped sessions and avoiding basename collisions), and verify single-project two-agent handoff end-to-end (`cmd/sila/sources.go`, `cmd/sila/sync.go`, `cmd/sila/dispatch.go`, `internal/ingest/ingest.go`, `docs/reference.md`).

### Changed
- Goal verification level visibility (`#50`): expose `verification_level` (`L1`/`L2`/`L3`) in `sila goals --json`, display distinct badges (`reviewed 📜 (L1)`, `verified ✅ (L2)`, `audited 🛡️ (L3)`) in `goals/README.md` and terminal output, print a post-L1 hint pointing to `sila goals certify <slug> --auto-run`, and omit hardcoded `facts_passed`/`facts_total` on `review_document` certifications (`internal/goals/goals.go`, `internal/goals/certify.go`, `cmd/sila/goals_ops.go`).
- Faster store bootstrap & golden audit harness: apply fresh v0 schema bootstrap in one atomic `SmokeSandbox` transaction (removing duplicate `InvariantQuickCheck` passes), cache an atomic in-process schema snapshot for multi-store opens, execute isolated `tools/outputaudit` surface groups concurrently, and preserve `GOCACHE`/`GOMODCACHE` in `cmd/sila` `TestMain` (`internal/store/store.go`, `internal/store/bootstrap_template.go`, `tools/outputaudit/`, `cmd/sila/testmain_test.go`, `cmd/sila/output_golden_test.go`).

### Fixed
- Deterministic `goals/README.md` claim timestamps (`#48`): render fixed UTC timestamps (`YYYY-MM-DD HH:MMZ`) and static stale markers in generated `goals/README.md` so identical goal state always produces byte-identical markdown and `CheckReadmeSync` never drifts as minutes pass, keeping relative `ago` durations for terminal output (`internal/goals/goals.go`, `internal/goals/readme_claims_test.go`).
- `FindGoalsRoot` source-directory guard: ignore language source/build trees (`internal/`, `pkg/`, `src/`, etc.) and `goals/` directories containing source files or package manifests so `sila goals create` never writes into code packages like `internal/goals/` (`internal/goals/goals.go`, `internal/goals/find_root_test.go`).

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
