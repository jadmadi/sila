# Opt-In Live Study Driver Runbook (`575` `resume-study-runner`)

This runbook documents the manual, owner-approved execution and blinded scoring boundary in [`internal/eval/resume_driver_test.go`](../internal/eval/resume_driver_test.go). **No user CLI command is added and no CI job connects to live model providers.**

## 1. Pre-Run Prerequisites & Private Directory (`0700`)

Create a private directory **outside** the Git repository with strict `0700` permissions (symlinks and looser modes such as `0755` fail closed):

```bash
mkdir -m 0700 -p "$HOME/.local/state/sila-resume-study"
```

Place `approval.json` (mode `0600`) inside `SILA_RESUME_DIR`. Unknown fields and trailing JSON tokens are rejected (`DisallowUnknownFields`):

```json
{
  "owner": "jadmadi",
  "expiry": "2027-01-15T00:00:00Z",
  "protocol_sha256": "<sha256 of docs/resume-protocol.md>",
  "manifest_sha256": "<sha256 of evals/resume-cases.json>",
  "candidate_sha": "41f3a91fe4cd21e998ec0fb8b2d4edb13e6fc952",
  "allowed_providers": ["grok-build", "antigravity", "opencode", "command-code"],
  "max_cost_usd": 100.0,
  "model_prices": {
    "grok-4.7": {
      "input_per_1m_usd": 2.0,
      "output_per_1m_usd": 6.0,
      "cache_read_per_1m_usd": 0.2,
      "max_call_cost_usd": 0.8
    }
  },
  "control_digests": {
    "skill_sha256": "cbd31d02a6c985695f036581f57b94d4871dcb867619eb43b649bc9b66327430",
    "start_hook_sha256": "f0ee93f35f495b9749681daeaf46885db2fb94153b12eae33341b212e12b6d7e",
    "end_hook_sha256": "78128d69daad65b2ccf8f55d43ac23a92b0e1730cb9807e9d92be9bcf003fc03"
  }
}
```

Grok Build pricing above reflects official `docs.grok.com/developers/models` standard rates (`<= 200k` prompt tokens per turn, with cached reads billed separately and a `1,000,000`-token cumulative runaway ceiling per assignment). Headless invocation verified against live `grok 2.0.25` uses `grok --no-auto-update -p <PROMPT> -m grok-4.7 --output-format streaming-json --cwd <PATH> --always-approve --session-id <ID>` so streaming `tool_call` events and cache-inclusive usage are observed. No fallback provider outside `allowed_providers` is permitted.

## 2. Isolated Credentials, Adapter Capability & Spend Boundary

- **Opt-in gate:** `TestResumeDriverLive` skips unless `SILA_RESUME_LIVE=1` is explicitly exported.
- **Adapter capability gate:** `RunResume` requires a `ResumeCapableRunner` that actively enforces both child environment isolation (`HOME`, `XDG_*`, `SILA_DB`) and cumulative token limits (`SILA_TOKEN_BUDGET`). Adapters that ignore `ExtraEnv` or omit hard token enforcement are rejected before launch.
- **Credential isolation:** Pass provider API credentials only inside the owner's private invocation shell, never in `approval.json`, `evals/`, or Git. Per-assignment scratch `HOME` / `XDG_*` directories isolate every arm; Arm D receives an OS-locked read-only seeded `SILA_DB` (`0400` file inside `0500` dir).
- **Persistent spend reservation & reconciliation:** Before every invocation, the driver persists the per-call USD reservation (`min(token_budget / 1e6 * max(input_per_1m_usd, output_per_1m_usd), max_call_cost_usd)` when `max_call_cost_usd` is set) into `reservations.json` (mode `0600`) so spend limits carry across separate invocations and interrupted runs. After every dispatched call (including provider errors and timeouts), actual measured cost (billing cached reads at `cache_read_per_1m_usd`, preserving an explicit `0.0` rate when set) — or the uncapped rate ceiling when a billable call fails without measured usage — is reconciled upward before any error return and recovered on restart from `observations.jsonl`, halting the batch if `max_cost_usd` is exceeded. If a hard crash happens mid-call before an observation is written, inspect provider billing before resuming with a fresh approval cap.
- **Protocol, manifest & control pins:** Both `run` and `score` verify `docs/resume-protocol.md`, `evals/resume-cases.json`, `evals/resume-skill.md`, `evals/resume-start.sh`, and `evals/resume-end.sh` SHA-256 digests before executing.

## 3. Two-Phase Blinded Execution & Scoring

### Phase 1 — Run & Stage Blinded Bundles (`SILA_RESUME_PHASE=run`)

Live `run` invocations load the verified `GrokBuildRunner` (`SILA_RESUME_RUNNER_BIN` or `grok` on `PATH`) and the private `assignments.json` corpus from `SILA_RESUME_DIR` into `dispatchResumeDriverLive`, failing closed if the binary, candidate commit stamp, or any private digest/permission check fails.

Outputs written inside `SILA_RESUME_DIR` (all mode `0600`, never committed to Git):
- `.claims/<hash>.claim`: Exclusive cross-process lock files (`O_CREATE|O_EXCL`) preventing concurrent or selective duplicate retries.
- `reservations.json`: Cumulative USD reservations and post-call reconciled overspend persisted per call.
- `observations.jsonl`: Append-only process telemetry keyed by `(case_id, arm)` (`process_status`, `elapsed_ms`, `redacted_tool_events`; `adjudicated: false` until blind review).
- `blinded-bundles.json`: Cryptographically random opaque `blind_id`s (preserved across resumes) shuffled independently of execution order, containing `process_status`, `elapsed_ms`, `trace_digest`, and arm-neutral `redacted_tool_events` (stripped of arm labels and Sila tool names).
- `blind-key.json`: Private 1-to-1 bijection mapping each `blind_id` back to `(case_id, arm)`.
- `run-state.json`: Records `candidate_sha` and `reserved_usd`.

### Phase 2 — Adjudicate & Score (`SILA_RESUME_PHASE=score`)

1. Named blind reviewers (`@jadmadi` and `@muayyad-alsadi`) inspect `blinded-bundles.json` (plus offline hidden-grader receipts) without viewing `blind-key.json`, and write `adjudication.json` (mode `0600`) with exactly one entry per `blind_id` (`accepted`, `first_correct_ms` or `null`, `critical`, `critical_reason`).
2. Run a **second invocation** with the **identical `candidate_sha`** (writes `score-report.json` mode `0600` and logs the verdict, reason codes, and quartet denominators):

```bash
SILA_RESUME_LIVE=1 \
SILA_RESUME_DIR="$HOME/.local/state/sila-resume-study" \
SILA_RESUME_PHASE=score \
SILA_RESUME_CANDIDATE_SHA="41f3a91fe4cd21e998ec0fb8b2d4edb13e6fc952" \
GOTOOLCHAIN=auto go test -count=1 -v -run '^TestResumeDriverLive$' ./internal/eval
```

The scorer refuses to unblind if `adjudication.json` is missing or contains duplicate `blind_id`s, if `blind-key.json` is not a strict bijection, if `candidate_sha` differs from `approval.json` or `run-state.json`, or if any protocol, manifest, or control digest changed.

## 4. Redaction, Privacy & Resumption

- Strip absolute user paths, tokens, and raw customer/repo transcripts before sharing any summary.
- Keep `SILA_RESUME_DIR` private (`0700`) and outside Git.
- Resuming a partial run skips keys already present in `observations.jsonl` without overwriting, continues in manifest order, carries prior spend reservations from `reservations.json`, and re-stages blinded bundles covering all recorded attempts.
