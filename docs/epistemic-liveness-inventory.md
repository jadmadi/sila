# Epistemic Liveness Inventory: 526 Unverified Invariants

- Goal: `goals/epistemic-liveness-inventory/goal.md`
- Date: 2026-11-26
- Binary: `dev+aa210607`
- Method: read-only. `sila doctor --json` supplied the 526 signal rows; facts
  were joined with a `mode=ro` SQLite handle. `sila dream reconcile --dry-run`
  printed "no database changes were written".

## Census

Total: 526 signals for project `sila-cli`. Detail lines parsed: 526 of 526.

| Status | Count |
|---|---|
| silenced | 525 |
| never_asserted | 1 |

| Age since last assertion | Count |
|---|---|
| 7-30 days | 292 |
| 30-90 days | 234 |

| Declaration | Count |
|---|---|
| `tier='semantic'`, manual memo (empty kind) | 289 |
| `tier='semantic'`, lesson | 88 |
| `tier='semantic'`, case | 60 |
| `kind='invariant'`, episodic | 89 |

| File reference state | Count |
|---|---|
| has repo files, refs still exist | 424 |
| has repo files, refs missing | 9 |
| no repo files, refs flag 0 | 87 |
| no repo files, refs flag 1 | 6 |

## The two cohorts

### Cohort A: 437 durable user memories forced into the semantic tier

All 437 have `session_ref='manual_memo'` and `origin_role='user'`. They are
289 memos, 88 lessons, and 60 cases that a migration promoted to
`tier='semantic'`.

- 422 have repo files that still exist on disk.
- 9 have repo files that moved or were deleted.
- 6 have no repo files.
- 436 are silenced, 1 was never asserted.
- Age range is 13.7 to 40.5 days.

Root cause:

- `internal/store/store.go:803` runs
  `UPDATE facts SET tier='semantic' WHERE kind='invariant' OR session_ref='manual_memo'`.
  Every manual memo, lesson, and case created through the legacy path became
  semantic, regardless of whether it was an architectural invariant.
- `internal/store/negatives.go:94` treats every `tier='semantic'` fact as an
  invariant requiring a recent assertion.

These records are decisions, not testable rules. Nothing should assert them,
and retiring them would destroy real memory. They should leave the liveness
census by classification.

### Cohort B: 89 genuine invariants with no assertions

All 89 are `kind='invariant'` with `tier='episodic'`.

- 87 have no repo files and no assertion ever.
- 2 have repo files that still exist.
- Only 2 of 89 have any assertion on record.
- All 89 show 40.5 days since activity, which points at a bulk import rather
  than a gradual decay.

These are the real negative drift. Each needs one of three actions:

1. Re-assert through an epistemic heartbeat when the rule still holds.
2. Convert to a test or gate assertion when the rule can be checked.
3. Retire when the claim is a conversational artifact rather than a rule.
   Examples in this cohort include first-person text such as "I'll use spawn to
   return immediately", which is not an invariant.

## Reconcile recovery estimate

`sila dream reconcile sila-cli --dry-run` reports:

```
Checked 3415 claims: 2898 re-verified, 2 newly stale, 4 recovered.
Checked 26976 assertion references: 13663 sources available.
```

Recovery for the liveness census: 0 of 526.

- `DetectNegativeSignals` reads `assertions` and `epistemic_heartbeats` only.
  Reconcile re-verifies file references and never writes an assertion.
- 424 of 526 already have valid file references, so reconcile has nothing to
  change for them.
- The 9 cohort A records with missing files could be re-grounded by reconcile,
  but they would still be silenced and still in the census.
- The 87 cohort B records have no file references at all.

Reconcile is the right tool for the 9 drifted file references and the wrong
tool for the liveness warning.

## Recommendations by cohort

| Cohort | Count | Action | Ship sub-goal |
|---|---|---|---|
| A. durable manual memory, refs valid | 422 | exempt from liveness by classification | durable-memory-liveness-exemption |
| A. durable manual memory, refs missing | 9 | re-ground refs, keep exempt | facts-ref-recheck plus exemption |
| A. durable manual memory, no refs | 6 | exempt from liveness | durable-memory-liveness-exemption |
| B. genuine invariant, no refs, never asserted | 87 | triage: assert, convert, or retire | invariant-liveness-triage |
| B. genuine invariant, refs valid | 2 | assert heartbeat | invariant-liveness-triage |

## Proposed ship sub-goals

### A. durable-memory-liveness-exemption

- Shape: ship. Tier: immediate.
- Files: `internal/store/negatives.go`, `internal/store/decay.go`,
  `internal/store/negatives_test.go`, `cmd/sila/doctor.go`.
- Interface: `DetectNegativeSignals` excludes facts with
  `origin_role='user' AND session_ref='manual_memo'` unless they carry an
  explicit `liveness='asserted'` marker. A `durable` count is reported
  separately so the 437 are visible but not warnings. The semantic tier stays
  for decay purposes.
- AC-001: a manual memo with no assertions is not a negative signal.
- AC-002: a real invariant with no assertions remains a signal.
- AC-003: the doctor warning drops from 526 to 89 on the current store.
- AC-004: the detail adds `437 durable memories exempted`.

### B. invariant-liveness-triage

- Shape: ship. Tier: roadmap.
- Files: `cmd/sila/facts.go`, `internal/store/negatives.go`,
  `internal/store/negatives_test.go`, `docs/reference.md`.
- Interface: `sila facts liveness [--project] [--json]` lists the census as
  structured rows with id, claim, age, refs, and a suggested action.
  `sila facts retire <id> --reason="..."` archives an invariant with an audit
  trail, and `sila dream assert <id> --evidence=<ref>` records an assertion.
  Bulk `--cohort=never-asserted --dry-run` previews the triage.
- AC-001: the JSON output has one row per signal and a stable schema.
- AC-002: retire archives, never deletes, and the chain stays intact.
- AC-003: assert clears the signal for that fact only.
- AC-004: a dry-run writes nothing.

### C. facts-ref-recheck

- Shape: ship. Tier: roadmap.
- Files: `internal/store/facts.go`, `cmd/sila/facts.go`,
  `cmd/sila/doctor.go`, `internal/store/facts_test.go`.
- Interface: as proposed in the memory-session inventory. Recomputes
  `file_refs_exist`, marks stale, never deletes.
- AC-001: the 9 cohort A facts with missing refs flip to 0 and can flip back.
- AC-002: `sila facts verify` stays intact.
- AC-003: `--dry-run` writes nothing.

### D. negative-signal-json-contract

- Shape: ship. Tier: immediate.
- Files: `cmd/sila/doctor.go`, `internal/store/negatives.go`,
  `cmd/sila/doctor_test.go`.
- Interface: the doctor check gains a typed `Signals []NegativeSignal` field in
  JSON instead of a newline-joined detail string. Text rendering is unchanged.
- AC-001: `sila doctor --json` exposes 526 signal objects today.
- AC-002: the text output is byte-identical to the current rendering.
- AC-003: an empty cohort emits an empty array, not null.
