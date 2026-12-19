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
  "manifest_sha256": "<sha256 of evals/resume-cases.json>",
  "candidate_sha": "<git rev-parse HEAD>",
  "allowed_providers": ["claude", "codex"],
  "max_cost_usd": 25.0,
  "model_prices": {
    "model-id": {
      "input_per_1m_usd": 3.0,
      "output_per_1m_usd": 15.0
    }
  },
  "control_digests": {
    "skill_sha256": "cbd31d02a6c985695f036581f57b94d4871dcb867619eb43b649bc9b66327430",
    "start_hook_sha256": "f0ee93f35f495b9749681daeaf46885db2fb94153b12eae33341b212e12b6d7e",
    "end_hook_sha256": "78128d69daad65b2ccf8f55d43ac23a92b0e1730cb9807e9d92be9bcf003fc03"
  }
}
```

## 2. Isolated Credentials & Hard Spend Boundary

- **Opt-in gate:** `TestResumeDriverLive` skips unless `SILA_RESUME_LIVE=1` is explicitly exported.
- **Credential isolation:** Pass provider API credentials only inside the owner's private invocation shell, never in `approval.json`, `evals/`, or Git. Per-assignment scratch `HOME` / `XDG_*` directories isolate every arm from user stores, global rules, and prior conversations.
- **Worst-case reservation:** Before every invocation, the driver computes worst-case call cost (`token_budget / 1e6 * max(input_per_1m_usd, output_per_1m_usd)`) and adds it to `reserved_usd`. If `reserved_usd + next > max_cost_usd`, execution halts **before** calling the provider.
- **Control digest pin:** Before any live or scored run, the driver verifies the on-disk SHA-256 digests of `evals/resume-skill.md`, `evals/resume-start.sh`, and `evals/resume-end.sh`. Any drift blocks execution.

## 3. Two-Phase Blinded Execution & Scoring

### Phase 1 — Run & Stage Blinded Bundles (`SILA_RESUME_PHASE=run`)

```bash
SILA_RESUME_LIVE=1 \
SILA_RESUME_DIR="$HOME/.local/state/sila-resume-study" \
SILA_RESUME_PHASE=run \
SILA_RESUME_CANDIDATE_SHA="$(git rev-parse HEAD)" \
SILA_RESUME_PROVIDER="claude" \
GOTOOLCHAIN=auto go test -count=1 -v -run '^TestResumeDriverLive$' ./internal/eval
```

Outputs written inside `SILA_RESUME_DIR` (all mode `0600`, never committed to Git):
- `observations.jsonl`: Append-only ledger keyed by `(case_id, arm)`. Duplicate keys are rejected before execution so interrupted runs resume cleanly without overwriting completed rows.
- `blinded-bundles.json`: Arm-stripped review bundles (`blind_id`, `case_id`, `trace_digest`, `status`) handed to the blind adjudicator.
- `blind-key.json`: Private mapping from `blind_id` back to `(case_id, arm)` kept sealed until adjudication completes.
- `run-state.json`: Records `candidate_sha` and `reserved_usd`.

### Phase 2 — Adjudicate & Score (`SILA_RESUME_PHASE=score`)

1. A blind reviewer inspects `blinded-bundles.json` (plus redacted traces) and writes `adjudication.json` (mode `0600`) with `blind_id`, `accepted`, `first_correct_ms`, `critical`, and `critical_reason`.
2. Run a **second invocation** with the **identical `candidate_sha`**:

```bash
SILA_RESUME_LIVE=1 \
SILA_RESUME_DIR="$HOME/.local/state/sila-resume-study" \
SILA_RESUME_PHASE=score \
SILA_RESUME_CANDIDATE_SHA="$(git rev-parse HEAD)" \
GOTOOLCHAIN=auto go test -count=1 -v -run '^TestResumeDriverLive$' ./internal/eval
```

The scorer refuses to unblind if `adjudication.json` is missing, if `candidate_sha` differs from `approval.json` or `run-state.json`, or if any control digest changed.

## 4. Redaction, Privacy & Resumption

- Strip absolute user paths, tokens, and raw customer/repo transcripts before sharing any summary.
- Keep `SILA_RESUME_DIR` private (`0700`) and outside Git.
- On interruption or spend-cap stop, preserve `observations.jsonl` untouched (append-only, zero overwrites) and do not selectively retry failed/unknown rows.
