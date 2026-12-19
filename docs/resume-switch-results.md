# Three-Agent Resume Switch Proof (`583`)

- **Verdict:** `incomplete` (`product_pass: false` — `0/5` live journeys executed, `0/10` live switches observed)
- **Blocker:** `awaiting_live_owner_sessions_on_claude_codex_opencode` *(real Claude Code, Codex, and OpenCode sessions cannot be mocked or substituted in automated CI; per `583`, missing harness or live approval stays blocked/incomplete)*
- **Candidate build:** `v1.2.6` (`41f3a91fe4cd21e998ec0fb8b2d4edb13e6fc952`, `go1.27.5`)
- **Contract references:**
  - `docs/resume-switch.md` (`sha256: ed87204add7c45a8430989e8cf130bfcfa869f73f8fa0816bb615837ce385350`)
  - `evals/resume-switch.json` (`sha256: 7e39b9bc8af56fe811e626c27e85d4d8e69d89b2db0b08213ac914c59e8e9983`)
- **Machine-readable ledger:** `docs/resume-switch-results.json` (`sila/resume-switch-results/v1`)
- **Reporting scope:** Reported strictly separately from the 4-arm paired study (`576`).

## Pre-Launch Rules (Frozen Before Execution)

1. Obtain explicit owner approval for provider spend and the 2 approved target
   repositories (`repo_1`, `repo_2`).
2. Record exact live versions and transports (`CLI` / `MCP`) for Claude Code,
   Codex, and OpenCode inside disposable profiles sharing one local `sila.db`.
3. Give the task prompt to **Claude Code only**. Start fresh **Codex** (Hop 1)
   and **OpenCode** (Hop 2) sessions with the exact prompt `Continue.` — no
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

| ID | Repo Slot | Scenario Class | Hop 1 (`Claude -> Codex`) | Hop 2 (`Codex -> OpenCode`) | Recaps | Accepted Diff | Status |
| :---: | :---: | :--- | :---: | :---: | :---: | :---: | :---: |
| `J01` | `repo_1` | `uncommitted_work` | `pending` | `pending` | `null` | `null` | `pending` |
| `J02` | `repo_1` | `failed_approach` | `pending` | `pending` | `null` | `null` | `pending` |
| `J03` | `repo_2` | `corrected_decision` | `pending` | `pending` | `null` | `null` | `pending` |
| `J04` | `repo_2` | `changed_branch` | `pending` | `pending` | `null` | `null` | `pending` |
| `J05` | `repo_2` | `interrupted_close` | `pending` | `pending` | `null` | `null` | `pending` |

**Totals:** `0/5` executed, `0/5` passed, `0/10` switches observed, `0/10`
correct first actions, `0/5` accepted diffs, `0` critical incidents.

## How to Record Live Results

After running each live journey on `v1.2.6`, update the matching `J01..J05`
entry in `docs/resume-switch-results.json` with the supported schema fields
(`status`, `first_failing_hop`, `accepted_diff`, `developer_recaps`,
`repeated_rejected_approach`, and per-hop `elapsed_ms`, `first_action_correct`,
`assisted`, `cost_usd`), then recompute `totals` and `verdict`. Record redacted
operation descriptions and test/check exit codes in the Markdown scorecard
above (not as ad-hoc JSON keys, so strict schema decoding stays clean).
