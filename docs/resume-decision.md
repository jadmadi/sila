# Sila Resume Program Investment Decision (`578` `resume-investment-decision`)

- **Verdict:** **`inconclusive`** (fail-closed: live gate `583` passed `5/5` journeys, while `577` and `576` remain incomplete at `0` runs; offline engineering checks and replays are **never** promoted into a product verdict)
- **Candidate release:** `v1.2.6` (`41f3a91fe4cd21e998ec0fb8b2d4edb13e6fc952`, `go1.27.5`)
- **Latest `main`:** `cdbccf81b474d4ded5cbc51e8fffe75e524562c6` (PR #63 CI/release workflow and 2-core test tolerance changes only; zero runtime CLI, MCP, or engine diff vs `v1.2.6`)
- **Machine-readable ledger:** [`docs/resume-decision.json`](resume-decision.json) (`sila/resume-decision/v1`)
- **Owner:** `@jadmadi` | **Sprint checkpoints:** `2026-12-22`, `2026-12-30`, `2027-01-02` (auto-expires; exits early once live gates pass)

## 1. Live Gate Readiness (Why Verdict Is `inconclusive`)

| Gate | Track | Artifact | Observed | Required | Blocks Verdict |
| :---: | :--- | :--- | :---: | :---: | :---: |
| `563` | 14-day scope charter | [`docs/resume-window.md`](resume-window.md) | `active` (`2026-12-19` to `2027-01-02`) | Signed charter | No (governance) |
| `583` | Live 3-agent switch proof | [`docs/resume-switch-results.json`](resume-switch-results.json) | `5 / 5` journeys (`pass`) | `5 / 5` journeys (`10/10` switches) | **Yes** |
| `577` | External developer pilot | [`docs/resume-pilot-results.md`](resume-pilot-results.md) | `0 / 10` starts | `10` eligible unaided starts + Day-7 reuse | **Yes** |
| `576` | Paired four-arm trial | [`docs/resume-trial.json`](resume-trial.json) | `0 / 120` runs | `120` runs (`30` quartets) | **Yes** |

## 2. Evidence Summary by Dimension

| Dimension | Shipped Offline / Local Engineering Evidence | Live Product Evidence |
| :--- | :--- | :--- |
| **Correctness** | `30/30` audited-view determinism, `0/540` cross-project leakage, `+1.00` `recall x outcome` 2x2 interaction ([`docs/resume-component-results.md`](resume-component-results.md)). | `583` pass (`5/5` journeys, `10/10` switches); `576` unknown |
| **Latency (p95)** | `569` single-scan `GoalSnapshot` reduced 600-goal CLI p95 from ~4.4s/8.4s to **`493ms` warm / `871ms` fresh** ([`docs/resume-latency.md`](resume-latency.md)); omitting `goals` on non-goal tasks saves ~10ms p50 and `1,272-1,273` bytes. | `583` per-hop timings recorded (`10` switches); `576` unknown |
| **Time, Tokens & Repeated Work** | Not measurable offline without live coding agents. | `583`: `0` developer recaps, `0` repeated rejected approaches; `576` unknown |
| **Retention** | Not measurable offline. | `unknown` (pending `577` Day-7 unprompted reuse) |
| **Governance & Receipt Cost** | `571`/`572` shadow replay reduced 7-scenario corpus verification from `21 -> 5` commands (`-76.19%`, `>= 30%` gate) and `8,403.9ms -> 2,531.2ms` (`-69.88%` warm wall) with `0` discrepancies ([`docs/resume-receipts.md`](resume-receipts.md), [`docs/resume-shadow.md`](resume-shadow.md)). Live `main` currently reports `7/7` local goals `stale` after shared-file PRs. | Shadow-only; **receipt reuse activation stays a separate safety decision**. |

### Explicit `D vs C` Check & Architectural Defaults

- **`D vs C` (`Sila` vs `portable skill + POSIX hooks`):** **`unknown`** (threshold: `>= 10.0%` median paired time savings and `D.accepted >= C.accepted` in `576`). Sila does not claim superiority over a portable skill + hooks workflow until `576` is measured.
- **Architectural defaults retained:** Single pure-Go binary (`CGO_ENABLED=0`) and local-first SQLite store (`~/.local/share/sila/sila.db`) remain the unconditional default.

## 3. Component Disposition Matrix (All 15 Mapped Capabilities)

Derived from [`evals/resume-components.json`](../evals/resume-components.json) and [`docs/resume-component-results.md`](resume-component-results.md). Preliminary dispositions are frozen until live evidence from `583`, `577`, and `576` updates this ledger:

| # | Component | Role | Edge Status | Disposition | Summary Rationale & Evidence Limit |
| :---: | :--- | :--- | :---: | :---: | :--- |
| 1 | `ingestion` | core | `exercised` | **`retain`** | Read-only project-scoped ingestion (`0/540` leakage); `583` passed 5/5 journeys on `v1.2.6`, while external harness drift and retention remain unmeasured (`577`/`576`). |
| 2 | `shared_store` | core | `exercised` | **`retain`** | Single local SQLite custody across harnesses; external trust needs `577`. |
| 3 | `lineage` | core | `exercised` | **`retain`** | Excludes superseded facts (`+1,025` leaked bytes when omitted in `580`); `583` recorded 5/5 journeys, while blinded `576` avoidance remains unmeasured. |
| 4 | `recall` | core | `exercised` | **`retain`** | `+1.00` `recall x outcome` interaction in `580`; live `D vs C` lift still `unknown` until `576`. |
| 5 | `handoffs` | core | `exercised` | **`retain`** | Branch/HEAD-anchored handoffs suppress stale next actions; `583` passed 5/5 journeys and 10/10 switches on `v1.2.6`, while `577`/`576` retention and lift remain pending. |
| 6 | `rules_and_skills` | optional | `exercised` | **`optional`** | Opt-in rule audit and lesson-fused skill search; external demand unmeasured. |
| 7 | `goals` | optional | `exercised` | **`optional`** | `0` delta when omitted on non-goal tasks; keep strictly opt-in for day-one users (`7/7` stale receipts on `main`). |
| 8 | `ownership` | optional | `exercised` | **`optional`** | Shared flock prevents multi-worktree goal collisions; opt-in only. |
| 9 | `gates` | optional | **`absent`** | **`investigate`** | Cross-session feedback edge is **absent** (`.sila/gate/` has zero `dream`/`store` readers); keep opt-in and investigate post-sprint. |
| 10 | `evaluations` | optional | `exercised` | **`optional`** | Offline compliance labels fixed (`570`); live study runner (`575`) ready but unexecuted. |
| 11 | `cli` | delivery | `exercised` | **`retain`** | Primary single-binary interface; unaided `<= 5m` onboarding needs `577`. |
| 12 | `mcp` | delivery | `exercised` | **`retain`** | Default continuity profile avoids exposing all 91 tools; freeze new MCP tool categories during sprint. |
| 13 | `conversational_aliases` | delivery | `exercised` | **`simplify`** | Deterministic fallback works, but carries maintenance surface without proven handoff lift; freeze expansion and reassess after `577`. |
| 14 | `registry` | delivery | `exercised` | **`retain`** | Deterministic harness wiring preserving foreign hooks; pause new adapters and harden Antigravity / Codex / OpenCode first. |
| 15 | `cloud_bridge` | optional | `exercised` | **`optional`** | Disabled by default behind consent + redaction; remote `sila-worker` consumer outside checkout; freeze expansion. |

## 4. Strongest Contrary Evidence

1. **Historical structure regression (`goal-contract-pilot`):** Adding execution contracts reduced accepted tasks (`3/6` vs `5/6`), introduced escaped defects (`3` vs `0`), and increased median time (`1.61x`) despite using fewer tokens (`83%`) — already stopped.
2. **Absent `gates` feedback loop (`579`/`580`):** Gate receipts are written locally but never read by `internal/dream/` or `internal/store/`.
3. **Receipt churn on shared files:** Live `main` currently shows `7/7` local goals `stale` after shared-file PRs.
4. **Remaining live gaps:** `583` (`5/5`, pass) is recorded on `v1.2.6`, but `577` (`0/10` external developer starts) and `576` (`0/120` blinded runs) remain unexecuted; live provider/harness drift and retention stay unproven.

## 5. Single Bounded Next Action

**Close the remaining live gates:** record `577` external developer starts (guide T-001 frozen) and an approved `576` paired-trial slice or full run; `583` is recorded as `pass` (`docs/resume-switch-results.json`) and awaits Day 3 review (`2026-12-22`).
