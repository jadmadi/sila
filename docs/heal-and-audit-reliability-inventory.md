# Heal and Audit Reliability Inventory

- Goal: `goals/heal-and-audit-reliability-inventory/goal.md`
- Date: 2026-11-26
- Binary: `dev+aa210607`
- Method: sanitized git fixtures under `/tmp/opencode`, no edits to heal or
  audit code.
- Scope: six rows from feedback triage 496.

## Verdict

| Row | Class | One-line cause |
|---|---|---|
| fb_heal-sila-detect | defect | `BuildPlan` only inspects the current repo and alias pairs; a stale ancestor registration is never considered |
| fb_audit-hygiene | not reproducible | no reopen guard exists at HEAD; the audit re-runs and resolves the reopen |
| fb_audit-hygiene-session | defect (recovery gap) | re-certify cannot clear an active reopen; only a passing audit or a resolution commit can |
| fb_audit-toolchain | fixed | fd5dbde2 skips symlink destinations in `injectReadOnlyToolchainBinds`; no regression test |
| fb_heal-classified-client | defect | any `wrangler.jsonc` counts as Cloudflare, including assets-only Vite configs |
| fb_heal-sila-salam | fixed, not reproducible | f8597cc1 filters non-repo home dirs; both commands finish in 2.8s at HEAD |

## Reproductions

### 1. Heal misses a repository that moved into a subdirectory

Fixture `/tmp/opencode/509-moved`: registration `moved-parent` points at the
parent, the only git root is `child`, cwd is `child`.

```
$ sila heal --dry-run --json        # cwd = .../509-moved/child
project child
  handoff auto=False
  memo auto=False
  lesson auto=False
  provision auto=True
  restart-mcp auto=False
```

No step mentions the stale parent registration.

Root cause:

- `internal/heal/heal.go:40` `BuildPlan` resolves only `ProjectForDir(repoRoot)`
  and filters `AliasDuplicatePairs` with
  `sameDir(p.KeepPath, repoRoot) || sameDir(p.DropPath, repoRoot)`.
- An ancestor registration whose path is neither `repoRoot` nor one of the
  pair's paths is invisible, so the "exactly one git child" rule never runs.

### 2. Re-running a mystery audit on a reopened goal

Not reproducible at HEAD. In `/tmp/opencode/509-audit`:

```
$ sila goals reopen demo --reason="harness bwrap failure"
$ sila goals --json | ... pending remediation
$ sila goals audit demo --timeout=60s
✔ Goal demo passed epistemic mystery audit!
  Probes Passed:        6/6
$ sila goals --json | ... implemented implemented verified
$ cat goals/demo/reopen.json | ... "active": false, "resolved_commit": "6db8b44..."
```

No "already actively reopened" guard exists in `internal/audit` at HEAD. The
old guard string from sila 04b25045 is gone; a passing audit re-runs and
resolves the reopen through `internal/goals/reopen.go` `ResolveReopen`.

### 3. Goal stuck in remediation after a faulty audit

Reproduced, with the caveat that the stuck state is recoverable by a passing
audit. In the same fixture, before the audit:

```
$ sila goals reopen demo --reason="harness bwrap failure"
$ sila goals certify demo --evidence=goals/demo/evidence.md
✔ Goal demo certified from evidence
$ sila goals --json | ... pending remediation reopened
```

Root cause:

- `internal/goals/goals.go:1160` `ScanGoals` sets `state = StateRemediation`
  whenever `isReopened` is true and no claim exists, ignoring a newer
  certification record.
- `internal/goals/certify.go:177` `CertifyGoal` never calls `ResolveReopen`.
- `internal/goals/reopen.go:212` `ResolveReopen` is reachable only from a
  passing audit or a resolution commit. There is no operator command to
  acknowledge a harness-caused reopen when the harness itself is broken.

Re-certification not clearing the state is a deliberate gate: otherwise a
faulty auditor could be bypassed by re-certifying. The missing piece is an
explicit, reason-bearing acknowledgment.

### 4. bwrap fails on mise symlink mounts

Fixed by fd5dbde2 on 2026-11-03. In `internal/assess/bwrap.go:132`
`injectReadOnlyToolchainBinds`, `addBind` now rejects any destination whose
`Lstat` shows a symlink:

```go
if info, err := os.Lstat(dir); err != nil || info.Mode()&os.ModeSymlink != 0 {
    return
}
```

A mise `.../pnpm/latest` PATH entry is skipped instead of passed to
`--ro-bind-try`, so bwrap no longer aborts and the probe sees the real sila
error. The fix has no regression test; `internal/assess/bwrap_test.go` does
not exist.

### 5. Vite client misclassified as Cloudflare

Fixture `/tmp/opencode/509-vite`: `package.json` with Vite and TypeScript, no
Workers dependency; `wrangler.jsonc` with only
`"assets": { "directory": "./dist" }`.

```
$ sila onboard
$ grep -n "Stack-Specific" AGENTS.md
41:## Stack-Specific Standards (Cloudflare)
43:- 1. Monorepo Isolation: isolate apps/{web,api} ...
44:- 2. D1 Query Batching: batch edge database operations ...
45:- 3. V8 Isolate CPU Limits: respect Cloudflare Worker 50ms/100ms ...
```

Root cause:

- `internal/onboard/onboard.go:225` `DetectProjectStack` sets `hasCF = true`
  when `wrangler.jsonc` or `wrangler.toml` exists, with no inspection of
  `main`, bindings, or assets-only mode.
- `internal/onboard/onboard.go:262` then selects `Primary = "cloudflare"`, and
  `internal/onboard/provision.go:656` uses that to pick the Worker rule pack.

### 6. salam and heal --dry-run stall

Not reproducible at HEAD. Measured in this repository:

```
$ time sila salam
real 0m2.849s
$ time sila heal --dry-run
real 0m2.829s
```

The row is from 2026-10-12. f8597cc1 on 2026-11-04 added non-repo home
directory filtering (`store.IsRepoOrWorkspaceDir`, `agents.FilterValidProjects`,
`discoverProjects`) and a non-git cfclean guard, so fleet assessment no longer
walks large non-repository directories. Both commands complete well inside the
5s inspection timeout at HEAD.

## Proposed ship sub-goals

### A. heal-moved-repo-ancestor-detection

- Shape: ship. Tier: roadmap.
- Files: `internal/heal/heal.go`, `cmd/sila/heal.go`,
  `internal/heal/heal_test.go`.
- Interface: `BuildPlan` adds a `moved-repo` judgment step when a registered
  path is an ancestor of `repoRoot`, is not itself a git root, and exactly one
  child directory is a git root containing `repoRoot`. The step prints the
  exact `sila projects merge <child-id> <stale-id> --force` command and the
  record counts that would move. Dry run writes nothing.
- AC-001: the fixture above produces the step with both project IDs.
- AC-002: a parent with two git children produces no automatic step, only a
  judgment note.
- AC-003: `--dry-run` leaves the store unchanged.
- AC-004: an applied merge leaves one registration and no orphaned facts.

### B. heal-vite-assets-classification

- Shape: ship. Tier: roadmap.
- Files: `internal/onboard/onboard.go`, `internal/onboard/provision.go`,
  `internal/onboard/onboard_test.go`, `internal/heal/heal_test.go`.
- Interface: `DetectProjectStack` treats wrangler as Cloudflare only when the
  config declares a Worker entry (`main`/`worker`), a storage binding
  (d1/kv/r2/queues/durable_objects), or the package depends on
  `@cloudflare/workers-types`. An assets-only config with a Vite or similar
  framework classifies as node and records the framework.
- AC-001: the Vite fixture classifies as node with framework vite.
- AC-002: a Worker config with `main` and a D1 binding still classifies as
  cloudflare.
- AC-003: an assets-only config with no framework still classifies as
  cloudflare pages.
- AC-004: generated rules name Vite and Node, not D1 or Worker CPU.

### C. reopen-acknowledge-command

- Shape: ship. Tier: roadmap.
- Files: `internal/goals/reopen.go`, `internal/goals/certify.go`,
  `internal/goals/goals.go`, `cmd/sila/goals_ops.go`,
  `internal/goals/reopen_test.go`.
- Interface: `sila goals reopen resolve <slug> --reason="<harness cause>"
  [--audit-receipt=<path>]` marks the active record inactive, records
  `ResolvedAt` and the reason, and allows the goal to re-enter the normal
  audit path. The command refuses when the active reopen is younger than the
  latest passing audit and no reason is given.
- AC-001: after `resolve`, `sila goals --json` reports implemented and
  verification status from the latest certificate.
- AC-002: re-certify alone still does not clear an active reopen.
- AC-003: a passing audit still resolves automatically.
- AC-004: the resolution note appears in `reopen.json` and `goals view`.

### D. bwrap-toolchain-symlink-regression

- Shape: ship. Tier: immediate.
- Files: `internal/assess/bwrap_test.go`.
- Interface: a table test for `injectReadOnlyToolchainBinds` covering a
  symlinked `GOMODCACHE` and a symlinked PATH entry, a real directory that
  must be bound, and the `--` insertion order.
- AC-001: symlink destinations never appear in the returned args.
- AC-002: a real toolchain directory appears as `--ro-bind-try`.
- AC-003: no `--` in the input leaves args unchanged.
