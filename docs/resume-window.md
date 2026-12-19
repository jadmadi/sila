# Resume Focus Window & Exception Charter (`563`)

- **Status:** `active` *(signed `2026-12-19`; expires `2027-01-02` UTC exclusive; exits early when `583` and `577` gates pass)*
- **Candidate build:** `v1.2.6` (`41f3a91fe4cd21e998ec0fb8b2d4edb13e6fc952`, `go1.27.5`)
- **Latest `main`:** `ec668df` (docs/test dossiers only; zero runtime CLI/MCP diff vs `v1.2.6`)
- **Duration decision:** The maintainer declined the originally proposed 60-day
  calendar freeze (`2026-12-19`) in favor of a **14-day outcome-gated window**
  (`docs/resume-sprint.md`) that expires automatically at Day 14 exclusive and
  exits early as soon as `583` and `577` gates complete.

## Maintainer Sign-Off

```text
Decision:   [x] ACCEPT (14-day outcome-gated window)   [ ] DECLINE
Owner:      @jadmadi
Day 0 UTC:  2026-12-19
Expiry UTC: 2027-01-02   (Day 14 exclusive; never silently extended)
Signature:  @jadmadi (authorized 2026-12-19T17:32Z)
```

*(Active from `2026-12-19` through `2027-01-02` UTC exclusive unless closed
early by passing `583` and `577` gates. Existing claims, tiers, hooks, aliases,
and board items remain intact.)*

## Scope Policy & Invariants

1. **Single binary & shared local store:** Keep one `sila` binary (`CGO_ENABLED=0`),
   one local SQLite store (`sila.db`), and all existing CLI/MCP/alias surfaces
   intact. Do not fork a Lite product or mandate governance for memory-only use.
2. **First milestone:** `583` (`Claude Code -> Codex -> OpenCode` across 5 real
   journeys / 10 switches with zero developer recaps).
3. **Evidence bar for proposed additions:** Any proposed new capability must
   name its producer, consumer, observed failure, and measurable outcome before
   entering scope.
4. **Deferred during the active window (until Expiry UTC or early exit):**
   - New harness adapters or plugin surfaces without an observed failure
   - New conversational aliases (existing aliases continue working unchanged;
     example AC-001: a new alias proposed during an active window is deferred
     until window expiry while existing aliases keep working)
   - New cloud/marketplace features, new MCP verb categories, and speculative
     governance expansions
5. **Always permitted (no freeze):**
   - Continuity fixes closing a verified gap across ingestion, recall, handoff,
     planning, execution, or verification
   - Urgent data-loss, security, privacy, compatibility, or release fixes
     (tracked immediately in the Exception Log below)

## Live Goal Inventory (`sila goals --no-sync --json`, `2026-12-19`)

Command verified locally on `cdbccf8`: `go run ./cmd/sila goals --no-sync --json`
(`total: 7`, `implemented: 7`, `pending: 0`).

| Seq | Slug | Board Status | Verification | Window Classification | Notes |
| :---: | :--- | :---: | :---: | :---: | :--- |
| `584` | `single-project-onboarding-sync` | `implemented` | `stale` | `maintenance` | Shipped in `v1.2.5`; receipt stale after later shared-file PRs |
| `585` | `disputed-fact-triage-hygiene` | `implemented` | `stale` | `maintenance` | Shipped in `v1.2.5`; receipt stale after later shared-file PRs |
| `586` | `recall-provenance-and-superseded-matrix` | `implemented` | `stale` | `maintenance` | Shipped in `v1.2.5`; receipt stale after later shared-file PRs |
| `587` | `deterministic-goals-readme-claims` | `implemented` | `stale` | `maintenance` | Shipped in `v1.2.5`; receipt stale after later shared-file PRs |
| `588` | `goals-verification-level-badges` | `implemented` | `stale` | `maintenance` | Shipped in `v1.2.5`; receipt stale after later shared-file PRs |
| `589` | `goals-readme-conflict-free-sync` | `implemented` | `stale` | `maintenance` | Shipped in `v1.2.5`; receipt stale after later shared-file PRs |
| `590` | `mcp-archive-goal-parity` | `implemented` | `stale` | `maintenance` | Shipped in `v1.2.5`; receipt stale after later shared-file PRs |

### Remaining Resume-Program Tracks (`origin/docs/resume-program`)

All 16 automated engineering tracks (`564`–`575`, `579`–`582`) shipped in
`v1.2.6`. The 5 remaining owner-operated tracks are classified below:

| Seq | Track | Classification | Status |
| :---: | :--- | :---: | :--- |
| `563` | `resume-focus-window` | `prerequisite` | Active (signed `2026-12-19`; expires `2027-01-02` UTC) |
| `583` | `resume-switch-proof` | `continuity` | First live milestone (`0/5` executed) |
| `577` | `resume-developer-pilot` | `continuity` | Guide frozen (`T-001`); `0/10` starts (`T-002`) |
| `576` | `resume-paired-trial` | `continuity` | Frozen runner ready; `0/120` live runs |
| `578` | `resume-investment-decision` | `continuity` | Dossier initialized (`inconclusive` until live gates land) |

## Exception Log

Urgent safety, data-loss, compatibility, or continuity fixes are tracked
immediately with owner, evidence, displaced work, and expiry (AC-002):

| Date (UTC) | Owner | Type | Evidence / Issue | Displaced Work | Expiry (UTC) |
| :--- | :--- | :--- | :--- | :--- | :--- |
| *(none logged yet)* | — | — | — | — | — |

## Review Checkpoints & Expiry Rule

- **Day 3 (`2026-12-22`):** Review `583` 3-agent journey outcomes; ship any
  continuity fixes discovered before recruiting external developers.
- **Day 11 (`2026-12-30`):** Review `577` Day-7 unprompted reuse and any
  optional `576` paired-trial slice.
- **Day 14 (`2027-01-02` exclusive):** Record `578` decision (`docs/resume-decision.md`).
  Any unmeasured gate at expiry is recorded honestly as `unknown`; the window
  expires automatically and is never silently extended.
