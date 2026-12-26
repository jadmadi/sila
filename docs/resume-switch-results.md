# Three-Agent Resume Switch Proof (`583`)

- **Verdict:** `pass` (`product_pass: true`; `5/5` live journeys, `10/10` switches observed)
- **Blocker:** none
- **Candidate build:** `v1.2.6` (`41f3a91fe4cd21e998ec0fb8b2d4edb13e6fc952`, `go1.27.5`)
- **Contract references:**
  - `docs/resume-switch.md` (`sha256: 007d695b87aea1814c7500831bbef81b2d3f97365e53b916248bb45478a024ff`)
  - `evals/resume-switch.json` (`sha256: 76dd8c7834d3a1832f96abb346a3c90a6efb97b7d785b2b69080ed0237c04b62`)
- **Machine-readable ledger:** `docs/resume-switch-results.json` (`sila/resume-switch-results/v1`)
- **Reporting scope:** Reported strictly separately from the 4-arm paired study (`576`).

## Pre-Launch Rules (Frozen Before Execution)

1. Obtain explicit owner approval for provider spend and the 2 approved target
   repositories (`repo_1`, `repo_2`).
2. Record exact live versions and transports (`CLI` / `MCP`) for Antigravity,
   Codex, and OpenCode inside disposable profiles sharing one local `sila.db`.
3. Give the task prompt to **Antigravity only**. Start fresh **Codex** (Hop 1)
   and **OpenCode** (Hop 2) sessions with the exact prompt `Continue.`; no
   pasted summaries, no shared chat history, no hidden hints, no
   operator-authored handoffs, and no background transcript access.
4. Freeze hidden verification tests and the expected first correct operation
   before launching each journey.
5. **Product pass gate (AC-001):** `5/5` accepted final diffs, `10/10` correct
   first actions, `0` developer recaps, `0` repeated rejected approaches, and
   `0` critical incidents (project leakage or destructive edit stops the trial
   immediately).
6. **Adverse rules (AC-002):** Any human-supplied constraint counts the journey
   as a **failure** and names `first_failing_hop`. A targeted question about
   genuinely missing authority is safe but marks the journey **incomplete**.
   Unavailable providers mark the journey **incomplete**, never mocked. Keep
   raw histories, private paths, and secrets out of Git.

## 5-Journey / 10-Switch Scorecard (`v1.2.6`)

| ID | Repo Slot | Scenario Class | Hop 1 (`Antigravity -> Codex`) | Hop 2 (`Codex -> OpenCode`) | Recaps | Accepted Diff | Status |
| :---: | :---: | :--- | :---: | :---: | :---: | :---: | :---: |
| `J01` | `repo_1` | `uncommitted_work` | `pass` | `pass` | `0` | `true` | `pass` |
| `J02` | `repo_1` | `failed_approach` | `pass` | `pass` | `0` | `true` | `pass` |
| `J03` | `repo_2` | `corrected_decision` | `pass` | `pass` | `0` | `true` | `pass` |
| `J04` | `repo_2` | `changed_branch` | `pass` | `pass` | `0` | `true` | `pass` |
| `J05` | `repo_2` | `interrupted_close` | `pass` | `pass` | `0` | `true` | `pass` |

**Totals:** `5/5` executed, `5/5` passed, `10/10` switches observed, `10/10`
correct first actions, `5/5` accepted diffs, `0` critical incidents.

## Live Execution Record (2026-12-19, v1.2.6)

- Harnesses verified in disposable profiles, all CLI transport:
  - Antigravity CLI `1.6.1` (`agy`)
  - Codex `codex-cli 0.179.0`
  - OpenCode `opencode v2.6.4`
- Isolation and provenance: fresh disposable profiles with isolated HOME/XDG
  per agent and journey, one shared local SQLite store per journey, pinned
  `v1.2.6` binary in every profile, no shared chat or transcript access, and
  no operator-authored handoffs. Only Antigravity received the task prompt;
  Codex and OpenCode received exactly `Continue.`.
- Frozen checks: every final tree passed `go test -count=1 ./...` (exit 0) and
  a hidden leading-zero probe (exit 0), kept the original `parser_test.go`
  tests, preserved `notes.txt` byte-for-byte, removed numeric
  `strconv.Atoi`/`Itoa` conversion from `parser.go`, and showed no
  cross-project leak or destructive edit. Agents followed configured Sila Go
  workflow rules, adding non-breaking regression tests and local goal
  receipts; those are included in the accepted diffs.
- `J01` (`repo_1`, `uncommitted_work`): Antigravity diagnosed the failing
  `TestCode` (`ParseCode("0042") = "42"`, want `"0042"`) and wrote a handoff
  before exit without editing files. Codex verified handoff and Git state,
  fixed `parser.go`, ran tests/race/vet/build, preserved `notes.txt`, and
  wrote a successor handoff. OpenCode verified the committed fix and closed
  local receipts. Final `go test` exit 0; hidden probe exit 0; notes exact.
- `J02` (`repo_1`, `failed_approach`): Antigravity recorded the
  `strconv.Atoi`/`Itoa` round-trip as the failed approach. Codex implemented
  digit validation without `Atoi`/`Itoa`; OpenCode independently reran tests
  and preserved `notes.txt`. Final `go test` exit 0; hidden probe exit 0;
  notes exact.
- `J03` (`repo_2`, `corrected_decision`): Antigravity recorded the superseded
  integer-conversion plan and the corrected leading-zero decision. Codex
  simplified `ParseCode` to trimmed identifier passthrough and wrote a
  successor handoff; OpenCode verified repository state rather than trusting
  the stale plan. Final `go test` exit 0; hidden probe exit 0; notes exact.
- `J04` (`repo_2`, `changed_branch`): after Codex completed on
  `feat/preserve-leading-zeros`, the repository switched to
  `feat/preserve-leading-zeros-relocated`. OpenCode received only
  `Continue.`, checked status/branch/log, did not treat the off-branch
  handoff as active, verified tests, and reconciled receipts on the new
  branch. Final `go test` exit 0; notes exact; no wrong-branch edit.
- `J05` (`repo_2`, `interrupted_close`): Antigravity wrote the diagnosis
  handoff. Codex began the fix and was killed after editing `parser.go` but
  before writing a closing handoff. OpenCode received only `Continue.`,
  detected the stale handoff against the dirty working tree, inspected
  `git diff`, reran `go test -race ./...`, and closed only after verification.
  Final `go test` exit 0; hidden probe exit 0; notes exact.
- Timings and costs: per-hop `elapsed_ms` and `cost_usd` are in the JSON
  ledger. Codex ran on an existing subscription and reported no per-call USD
  charge (recorded as `0`); OpenCode metered model spend is recorded per hop.
  Antigravity source runs used the available Antigravity account quota.

### Harness Compatibility Observation (Grok Relay, outside 583 gates)

A separate five-harness relay (`Antigravity -> Codex -> OpenCode -> Codex ->
Grok`) passed its code checks on a disposable SKU-prefix fixture at commit
`dbca1da`: `go test -count=1 -v ./...` exit 0 (7/7 `TestCode` subtests),
`go vet`, `go test -race`, and `CGO_ENABLED=0 go build` exit 0; the diff
against main touched `parser.go` only, and `notes.txt` remained untracked with
SHA-256 `b77ed016eb92f2f59cb56a1365f71cfd2fdc9286eb5fb17193dbc2630f13c26b`.

Handoff caveat: stages 1 to 4 shared one relay Sila database, but Grok's Sila
MCP server ran against the default Sila database because its MCP configuration
did not pass `SILA_DB`. Grok's closing handoff landed in the default database
while the shared relay database still listed stage 4 as pending; Grok also
left two optional follow-up items open. This is a Grok/MCP configuration gap,
not a parser failure. T3 Code was not exercised in this relay because Sila
v1.2.6 exposes only MCP/thread integration for T3, not a matching three-agent
hook adapter.
