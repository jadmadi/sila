# Sila 14-Day Outcome-Gated Resume Sprint

- **Candidate release:** `v1.2.6` (`41f3a91fe4cd21e998ec0fb8b2d4edb13e6fc952`, `go1.27.5`)
- **Latest `main`:** `cdbccf81b474d4ded5cbc51e8fffe75e524562c6` (release CI & 2-core test hardening only; zero runtime CLI/MCP diff vs `v1.2.6`)
- **Window:** `2026-12-19` (Day 0) to `2027-01-02` (Day 14 exclusive) — **exits early** as soon as the live gates pass
- **Owner:** `@jadmadi`

## Why 14 Days Instead of 60

AI coding harnesses ship breaking UX and protocol changes every few weeks. A
rigid 60-day calendar freeze is too slow. This sprint replaces the proposed
60-day pause with a **14-day outcome-gated window** that ends immediately once
real usage evidence lands.

## Execution Order (Dependency-Ordered)

| Order | Track | Deliverable | Gate / Exit Condition | Current Status |
| :---: | :--- | :--- | :--- | :---: |
| **1** | **`563`** Scope charter | `docs/resume-window.md` | Maintainer signs 14-day scope & exception rule | `active` (signed `2026-12-19`) |
| **2** | **`583`** Live 3-agent proof | `docs/resume-switch-results.md` + `.json` | **5 real journeys** (`Antigravity -> Codex -> OpenCode`, 10 switches, `"Continue."` only): `10/10` first actions, `5/5` accepted diffs, `0` recaps | `pass` (`5/5` executed) |
| **3** | **`577`** Developer pilot | `docs/resume-pilot-guide.md` + `docs/resume-pilot-results.md` | **T-001** consent/deletion guide signed off; **T-002** 10 eligible external devs, unaided `<=5m` start + 2 real switches + Day-7 unprompted reuse | `T-001 signed_by_owner` / `T-002 pending` (`0/10`) |
| **4** | **`576`** Paired 4-arm trial | `docs/resume-trial.md` + `.json` | Optional fast 8–12 case slice first, or full 120 runs (Arms A/B/C/D) via `docs/resume-runbook.md` after spend approval | `pending` (`0/120` executed) |
| **5** | **`578`** Investment decision | `docs/resume-decision.md` + `.json` | Synthesize `583`, `577`, `576` + shipped engineering receipts (`569`, `571`, `580`) and unfreeze roadmap | `inconclusive` (awaiting live gates) |

## Sprint Rules (Days 0–14)

- **Always allowed:** Bug fixes, handoff/recall UX improvements, data-loss/safety
  patches, harness compatibility fixes, and release hygiene uncovered during real
  `v1.2.6` sessions.
- **Paused until Day 14 (or early exit):** Speculative new subsystems (new
  harness adapters, additional MCP tool categories, cloud/marketplace expansion,
  new conversational aliases, broader governance frameworks).
- **Checkpoints:** Day 3 (`2026-12-22`: review `583`), Day 11 (`2026-12-30`:
  review `577` Day-7 follow-ups + optional `576` slice), Day 14 (`2027-01-02`:
  finalize `578` decision; sprint expires automatically with no silent extension).
