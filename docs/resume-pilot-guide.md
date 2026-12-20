# Developer Progressive-Onboarding Pilot Guide (`577` T-001)

- **Status:** `signed_by_owner` *(signed off `2026-12-20` by `@jadmadi`; outreach and recruitment for `577` are authorized under the frozen rules below)*
- **Candidate build:** `v1.2.6` (`41f3a91fe4cd21e998ec0fb8b2d4edb13e6fc952`, `go1.27.5`)
- **Quickstart baseline:** `README.md` (`## Quickstart`)
- **Results ledger:** `docs/resume-pilot-results.md` (`577` T-002)

## 1. Screening & Recruitment Policy

- **Outreach gate:** Cleared by maintainer sign-off (`@jadmadi`, `2026-12-20`);
  outreach is authorized using the approved invitation and screening rules below.
- **Eligibility:** Developers who already use **at least two AI coding agents
  weekly** (for example Antigravity, Codex, OpenCode, Grok Build, Command Code,
  Cursor, or Zed).
- **Exclusions:** Sila maintainers and study authors are excluded.
- **Target cohort:** 5–10 consenting developers (full protocol target: `10`,
  assigned anonymous IDs `P01..P10`).

### Approved Invitation *(Signed Off `2026-12-20` by `@jadmadi`)*

> I'm testing a local-first tool (`sila v1.2.6`) that lets you switch coding
> agents mid-task without re-explaining your repo or dead ends. If you already
> use 2+ coding agents weekly, would you spend 20 minutes trying an unaided
> install + two agent switches on a disposable repo, plus one short check-in
> 7 days later? No screen recording, no telemetry, and we never touch or ingest
> your private work history. You can stop or withdraw at any time and any notes
> are deleted on request (and within 14 days of follow-up automatically).

## 2. Consent, Privacy & Deletion Procedure (AC-001 / AC-002)

1. **Explicit informed consent:** Collect written consent before starting the
   session. Keep the participant contact key (`P01..P10 -> contact`) in a
   **separate private encrypted/0600 file outside Git**, only when the
   participant consents to the single Day-7 follow-up.
2. **Strict data minimization:** Record only anonymous fields in
   `docs/resume-pilot-results.md`:
   - `participant_id` (`P01..P10`)
   - `install_ok` / `install_failure_reason` (recorded separately from task clock)
   - `first_explanation_sec` (`<= 300s` target) and `hint_count`
   - `switching_direction` (e.g., `antigravity -> codex -> opencode`)
   - `two_switch_success` (`true`/`false`), `failure_category`, `optional_uptake`
   - `day7_voluntary_repeat` (`yes`/`no`/`missing`/`withdrawn`)
3. **Zero surveillance:** No screen capture, no keystroke logging, no telemetry,
   and **never ingest private developer histories or logs**. If a participant
   offers private logs, decline and use the disposable approved repo only.
4. **Withdrawal & deletion (AC-002):** If a participant declines consent or
   requests withdrawal at any time, stop observation immediately, delete all
   raw session notes and their contact key entry immediately, exclude them from
   successes, and report only the anonymous missing/withdrawn count.
5. **Automatic retention cap:** Delete all raw observation notes and the
   separate contact key within **14 days** of the final Day-7 follow-up (or
   sooner on request).

## 3. Frozen Session Protocol (`v1.2.6`)

Freeze the candidate binary (`v1.2.6`), disposable approved repository, task
script, and stopwatch rules before Session 1:

1. **Install step (separate clock):** Participant installs the pinned
   `sila v1.2.6` binary from the
   [v1.2.6 GitHub Release](https://github.com/jadmadi/sila/releases/tag/v1.2.6)
   (with `checksums.txt` verification, or `go install github.com/jadmadi/sila/cmd/sila@v1.2.6`)
   instead of the floating `@latest` Quickstart installer, and confirms
   `sila version` reports `v1.2.6` before starting the session clock. Record
   any installation failure separately; do not conflate installer friction with
   continuity comprehension.
2. **Minute 0–5 unaided comprehension check:** Start the clock after binary
   installation. Without coaching or hints, ask the participant to recover the
   prior decision and safe next action on the disposable repo within **300
   seconds** (`5` minutes). A pre-canned demo does not count.
3. **Two consecutive real switches:** Observe two real switches across **three
   fresh agent sessions** on the disposable repo without requiring goals,
   gates, cloud services, or a second installation. Count as a handoff success
   **only** if both switches succeed without a human recap.
4. **Optional capability discovery (post-exercise only):** After the unaided
   exercise finishes, ask:
   - Did you look for or choose any optional capability (`goals`, `gates`,
     `skills`, `mcp`)?
   - What triggered discovery?
   - Did any unwanted policy or prompt block your work?
   Record optional uptake separately from core handoff success.
5. **Day-7 single follow-up:** Send **one** approved check-in 7 days after the
   session asking whether they used Sila voluntarily on their own work (without
   being prompted). Never count silence or a requested repeat as success.

## 4. Safety Stop Rule

Stop the pilot immediately if any privacy harm, unintended private-log
ingestion, or destructive repository action occurs; preserve redacted incident
notes only.
