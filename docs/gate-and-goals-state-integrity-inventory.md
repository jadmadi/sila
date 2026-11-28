# Gate and Goal-State Integrity Inventory

- Goal: `goals/gate-and-goals-state-integrity-inventory/goal.md`
- Date: 2026-11-26
- Binary: `dev+aa210607`
- Method: reproduce each feedback row in a throwaway git repository and store
  under `/tmp/opencode`, never editing gate or goals code.
- Scope: six rows from feedback triage 496.

## Verdict

| Row | Class | One-line cause |
|---|---|---|
| fb_diagnose-sila-goals-971 | defect | `DeclaredTouchPaths` drops `goals/` paths, so registry-only goals cannot bind a verification subject |
| fb_sentry-gate-index | defect | the sentry scans added diff lines when a diff exists and whole files when it does not, so staging flips the verdict |
| fb_sentry-gate-memory | defect | grounding requires a staged or declared file, and the diagnostic only recently learned to name the files |
| fb_observe-gate-memory | not reproducible | `memory_events` has 3369 rows; the gate never read that table, it reads facts |
| fb_persist-goals-update-643 | fixed | fixed by 04360a3b on 2026-10-25; all flag forms persist at HEAD |
| fb_persist-goals-update | defect | `--dependent` writes the mode but every scan forces `Independent=true` when there are no deps |

## Reproductions

### 1. Registry-only certify leaves verification.json absent

Fixture: `/tmp/opencode/508-repro`, goal `registry-only` with only
`goals/registry-only/README.md` declared.

```
$ sila goals certify registry-only --evidence=goals/registry-only/evidence.md
✔ Goal registry-only certified from evidence
$ ls goals/registry-only/
certification.json evidence.md goal.md plan.md README.md
$ sila goals --json | ... registry-only implemented unbound
```

A second goal shows the misleading claim warning:

```
$ sila goals claim registry-only-2 --agent=test
✔ Goal registry-only-2 in 508-repro claimed and locked for @test
  ⚠ goal declares no Files To Touch; verification cannot bind content.
```

Root cause:

- `internal/goals/verification.go:137` `DeclaredTouchPaths` skips any path with
  the `goals/` prefix.
- `internal/goals/verification.go:360` `RecordVerification` returns
  `goal %q declares no Files To Touch; cannot bind content` for an empty set.
- `internal/goals/certify.go:288` and `:511` call
  `_, _ = RecordVerification(...)`, discarding that error.
- `cmd/sila/goals_ops.go:182` prints the same "no Files To Touch" warning from
  the filtered list.

### 2. cf-worker-sentry verdict flips with staging state

Fixture: `/tmp/opencode/508-cf`, `wrangler.jsonc`, and
`src/api/auth/index.ts` containing
`throw new Error("unauthorized")` and
`verify(password, secret, 500)`.

```
$ sila gate --pre-commit --json     # clean tree, full scan
fail | [cf-secret-500-masking] src/api/auth/index.ts:6 ...
       [cf-secret-500-masking] src/api/auth/index.ts:12 ...

$ git add NOTES.md && sila gate --pre-commit --json   # innocuous staged diff
pass | clean across Cloudflare Worker auth/secret patterns
```

Both flagged lines are false positives: the throw is a helper that callers map
to 401, and `, 500` is a bcrypt cost argument.

Root cause:

- `cmd/sila/gate.go:2390` `gateCFWorkerSentry` uses `git diff --cached`, then
  `git diff HEAD`, and passes an empty diff when both are empty.
- `internal/assess/cf_sentry.go:309` `RunCFWorkerSentry` scans only added diff
  lines when a diff exists, but walks the whole workspace when it does not.
  The same content is judged by different rules before and after a commit.
- `internal/assess/cf_sentry.go:129` `reSecretThrowError` flags any
  `throw new Error("unauthorized")`, regardless of the HTTP mapping.
- `internal/assess/cf_sentry.go:125` `reSecret500Return2` accepts a bare
  `, 500` after an auth keyword, so `verify(password, secret, 500)` matches.

### 3. Memory-write sentry checks the staged set

Fixture: `/tmp/opencode/508-mem`, goal `demo` declares `src/staging.go`; one
memo references `src/other.go`.

```
# memo exists, src/staging.go staged
fail | no grounded memory write in window 48h (none of the staged files is
referenced by a memory write in the window; 1 write(s) in window referenced
src/other.go)

# src/other.go staged (memo target)
pass | 2 writes grounded (2 memo, 0 lesson, 0 case; window 48h)
```

Root cause:

- `cmd/sila/gate.go:3728` `gateMemoryWriteSentry` builds `Staged` from
  `git diff --cached --name-only`.
- `internal/sentry/memory.go:176` `CheckMemoryWrite` passes only
  `staged + goal.FilesToTouch` to the evaluator.
- `internal/sentry/memory.go:281` `factGrounded` accepts a write only when the
  claim names the slug, `ToolName` equals the active goal, `SessionRef`
  matches, or a `RepoFiles` path is in the staged/goal set. A valid memo that
  references another file and carries no session binding is rejected.
- The detail now lists up to five unmatched files, added by c448d34d, so the
  "diagnostic should say so" half of the row is fixed. The staged-scope design
  is not.

### 4. memory_events stays empty

Not reproducible at HEAD.

```
$ sqlite3 -readonly ~/.local/share/sila/sila.db \
    "select source, count(*) from memory_events group by source;"
cli|2511
hook|782
mcp|76
```

The first row is 2026-10-22, from dbbe87bc (memory-adoption-observability).
More importantly, the gate never reads this table:

- `internal/sentry/memorywrite.go:40` `EvaluateMemoryWrites` calls
  `ListFactsByKind` for memo, lesson, case, and operational_learning.
- `internal/sentry/memory.go` has no `memory_events` reference.

The row linked the adoption ledger to the gate verdict. The likely cause of the
reported failure was the staged-file scoping in row 3, or an older binary whose
store predates dbbe87bc. The only ship action left is documentation.

### 5. goals update --depends-on does not persist

Fixed by 04360a3b on 2026-10-25: `hasExplicitDeps` now also accepts the root
form and a non-empty flag value, and `deps := []string{}` makes clearing
explicit. Verified at HEAD in `/tmp/opencode/508-repro`:

| Form | Readback |
|---|---|
| `update dep-c --depends-on=dep-b` | `- **Depends On**: dep-b` |
| `update --depends-on=dep-b dep-c` | `- **Depends On**: dep-b` |
| `update dep-c --depends-on "dep-a,dep-b"` | `- **Depends On**: dep-a, dep-b` |
| `depend dep-c set dep-a` | `- **Depends On**: dep-a` |

### 6. goals update --dependent does not persist

Live defect, but only in the read path.

```
$ sila goals update dep-e --dependent --no-sync
  Dependencies: none
$ grep Mode goals/dep-e/goal.md
- **Mode**: Dependent (requires prerequisite goals)
$ sila goals view dep-e --json | ... "independent": true
```

Root cause:

- `internal/goals/goals.go:667` parses `Mode: Dependent` correctly into
  `independent=false`.
- `internal/goals/goals.go:1469` in `ScanGoals` then overwrites it:
  `if len(g.DependsOn) == 0 { g.Independent = true }`.
- Every read surface that uses the scan result (`goals --json`, `view`, README)
  reports independent even though the file says dependent.

`goals update --dependent` itself writes the mode, so the row's "does not
persist" is a read-back contract mismatch, not a lost write.

## Proposed ship sub-goals

### A. goal-certify-internal-subject-binding

- Shape: ship. Tier: immediate.
- Files: `internal/goals/verification.go`, `internal/goals/certify.go`,
  `cmd/sila/goals_ops.go`, `internal/goals/verification_test.go`.
- Interface: `DeclaredTouchPaths` returns goal-internal paths separately.
  `RecordVerification` binds `goals/<slug>/goal.md`, `facts.md`, and `plan.md`
  when the declared set is internal-only. The claim warning says "declares only
  internal goal paths" instead of "no Files To Touch".
- AC-001: a registry-only fixture certifies and writes `verification.json`;
  `sila goals --json` reports verified.
- AC-002: editing `goal.md` after certification flips the state to stale.
- AC-003: claim output distinguishes internal-only from empty.

### B. cf-worker-sentry-stable-scope-and-precision

- Shape: ship. Tier: immediate.
- Files: `cmd/sila/gate.go`, `internal/assess/cf_sentry.go`,
  `internal/assess/cf_sentry_test.go`.
- Interface: `RunCFWorkerSentry` takes the changed path list and scans whole
  files for those paths. It never falls back to a full walk for a clean tree;
  it returns skip with "no changed Worker source" instead. Detectors require an
  explicit `status: 500` or `HTTPException(500)` signal, and do not flag a bare
  `, 500` argument or a plain `throw new Error("unauthorized")`.
- AC-001: the same fixture returns the same verdict before and after the
  commit.
- AC-002: `verify(password, secret, 500)` and
  `throw new Error("unauthorized")` are clean.
- AC-003: `new HTTPException(500)` and `return c.text("Unauthorized", 500)`
  still fail.

### C. memory-write-gate-scope-and-signal

- Shape: ship. Tier: immediate.
- Files: `internal/sentry/memory.go`, `internal/sentry/memorywrite.go`,
  `cmd/sila/gate.go`, `internal/sentry/memory_test.go`, `docs/reference.md`.
- Interface: grounding accepts a fact whose `SessionRef` belongs to the current
  session or whose `GoalSlug`/`ToolName` matches the goal, in addition to file
  overlap. The failure detail separates "writes exist but reference other
  files" from "no writes in window" and names the file to stage or declare.
- AC-001: a memo recorded in the same session passes without a staged file.
- AC-002: a memo referencing another project's file still fails.
- AC-003: the diagnostic lists the write's files and the accepted alternatives.
- AC-004: `docs/reference.md` states that `memory_events` is adoption
  telemetry, not the gate source.

### D. goals-dependent-mode-persistence

- Shape: ship. Tier: roadmap.
- Files: `internal/goals/goals.go`, `cmd/sila/goals_create_update.go`,
  `internal/goals/goals_test.go`.
- Interface: choose one contract. Recommended: `--dependent` with no
  dependency and no existing deps exits 2 with "dependent mode needs at least
  one dependency; use --depends-on or --independent". Alternative: ScanGoals
  honors an explicit Mode line even when DependsOn is empty.
- AC-001: the chosen contract is covered by a table test.
- AC-002: write and readback agree for dependent and independent goals.
- AC-003: a goal with unmet deps stays blocked.
