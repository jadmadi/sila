# Memory and Session Integrity Inventory

- Goal: `goals/memory-session-integrity-inventory/goal.md`
- Date: 2026-11-26
- Binary: `dev+aa210607`
- Method: read-only queries against the live store, fixture stores under
  `/tmp/opencode`, no mutation of the reporter's data.
- Scope: six rows from feedback triage 496.

## Verdict

| Row | Class | One-line cause |
|---|---|---|
| fb_bridge-session-schema | design, mostly fixed | identity and the ten-tool profile are shipped; the cached status feed is not |
| fb_reconcile-memory-store | defect | no command or doctor check recomputes `file_refs_exist`; drift persists |
| fb_synchronize-sila-sync | fixed | da5982c6 protects explicit memory from pruning; sync keeps facts and tip |
| fb_persist-sila-onboard | fixed | 6a8e67e9 counts CLI and MCP memos in the directive probe |
| fb_diagnose-session-context | fixed | beaba469 keeps branch and HEAD across resume and reports drift |
| fb_guard-session | design gap | docs-only planning packages are invisible to goals and to the legacy inventory |

## Reproductions

### 1. MCP bridge adoption and schema size

Measured at HEAD:

```
$ sila mcp --print-schema | wc -c
18072
$ sila mcp --profile=full --print-schema | wc -c
106125
$ sila mcp --print-schema | python3 ... # tool count
default tools 10
```

- Identity now resolves from `clientInfo` through
  `internal/mcp/identity.go:26` `ResolveAgent(env, config, clientName)`.
- The default profile is ten tools, not the 44 tools measured in the row.
- No status feed exists; `sila adoption report` still counts statusline polls
  as tool calls. This is the remaining design item.

### 2. Memory-store drift

Read-only queries against the live store:

```
$ sqlite3 -readonly ~/.local/share/sila/sila.db \
    "select count(*) from facts where file_refs_exist=0
     and repo_files not in ('','[]');"
3546
$ ... group by project_id order by 2 desc
sila|862
sila-cli|392
etba3.app|331
lab|303
thermal-streak|226
$ sila facts verify --all
exit 0, active ledger intact
```

The chain is intact after goal 497. The file-reference flag is not: 3546 facts
point at files that moved or were deleted. There is no command to recompute it.

Root cause:

- `sila facts` exposes `verify`, `quarantine`, `show`, and `list` only
  (`cmd/sila/facts.go`). No recheck subcommand exists.
- `sila doctor` checks `Fact Hash Chain Integrity` and the FTS index, not
  `file_refs_exist` (`internal/store/doctor.go`).
- `internal/store/facts.go:318` `IsExplicitMemo` and the recall filters trust
  the stale flag, so drifted facts still count as grounded.

### 3. sync pruned grounded facts

Fixed by da5982c6 on 2026-10-31. Fixture `/tmp/opencode/510-onboard`:

```
$ sila memo "Keep the public API stable" --files=a.txt
$ sila lesson "Fixture symptom for sync survival" ...
$ sqlite3 ... select id, kind ...
fact_5611e0c9|      |Keep the public API stable
fact_c0f7654e|lesson|Lesson: Fixture symptom ...
tip cfc9895f...
$ sila sync
$ sqlite3 ... select id, kind ...
fact_5611e0c9|      |Keep the public API stable
fact_c0f7654e|lesson|Lesson: Fixture symptom ...
tip cfc9895f...
```

Both facts survive and the tip is unchanged. `IsExplicitMemo` and
`IsAuthorityBearing` in `internal/store/facts.go` now mark explicit memory as
non-prunable.

### 4. onboard check rejects a recorded memo

Fixed by 6a8e67e9 on 2026-10-31. Fixture `/tmp/opencode/510-onboard`:

```
$ sila memo "Keep the public API stable" ...
$ sila onboard check --strict
│ Recorded directives  │ pass │ 1 memos or invariants │
```

Root cause of the old failure: the probe counted only kind `invariant` and
missed legacy memos with an empty kind. `internal/onboard/onboard.go:517` now
uses `f.IsExplicitMemo() || f.IsInvariant()`, and
`internal/onboard/memo_probe_test.go` covers CLI, MCP, approved invariant, and
candidate cases.

### 5. Codex resume lost branch context

Fixed by beaba469. Fixture `/tmp/opencode/510-session`:

```
$ sila session start --session=codex-resume-fixture --harness=codex
$ git checkout -b feat/parallel
$ sila session start --session=codex-resume-fixture --harness=codex
main@6159c58 -> feat/parallel@6159c58
```

`internal/session/identity.go:104` `ResumeContext` keeps the previous snapshot
when the commit still exists and reports drift when the branch changes. A handoff
records `branch` and `head_sha` (`internal/store/handoffs.go:38`).

### 6. Readiness cards only under docs

The goal registry cannot see docs-only planning packages:

```
$ sila goals --json    # lists only goals/<slug>/ packages
$ sila onboard         # Legacy inventory scans .brain, brain.json,
                       # root TODO.md / TASKS.md only
```

A 16-card readiness plan under `docs/` is invisible to both. The execution
inventory in the row then offered an item the plan had excluded.

Root cause:

- `internal/onboard/onboard.go:72` `probeWithGoals` probes fixed legacy
  locations, not arbitrary docs trees.
- `internal/goals/goals.go` scan only reads `goals/*/goal.md`.
- There is no deferral or exclusion surface for docs cards, so an excluded item
  cannot be marked and filtered from ready listings.

## Proposed ship sub-goals

### A. facts-ref-recheck

- Shape: ship. Tier: roadmap.
- Files: `internal/store/facts.go`, `internal/store/facts_query.go`,
  `cmd/sila/facts.go`, `cmd/sila/doctor.go`, `internal/store/facts_test.go`.
- Interface: `sila facts recheck-refs [--project=<id>] [--dry-run] [--json]`
  recomputes `file_refs_exist` and `refs_checked_at` for facts with repo files.
  Missing refs set `is_stale=1` and `stale_reason="file refs missing"`; rows
  are never deleted and the chain is untouched. A `File Reference Drift`
  doctor check reports the count and the fix command.
- AC-001: a fixture fact whose file is moved flips to 0 on recheck.
- AC-002: restoring the file and rechecking flips it back to 1.
- AC-003: `--dry-run` writes nothing.
- AC-004: `sila facts verify` stays intact across the recheck.

### B. planning-package-registration-guard

- Shape: ship. Tier: roadmap.
- Files: `internal/onboard/onboard.go`, `internal/goals/goals.go`,
  `cmd/sila/goals_create_update.go`, `internal/onboard/onboard_test.go`.
- Interface: `probeWithGoals` detects markdown files under `docs/` with three
  or more executable checkboxes and no `goals/` link, reports "unregistered
  executable plan", and prints `sila goals adopt --from=<path>`. `goals adopt`
  writes a goal package and a deferral record for excluded items; ready
  listings annotate excluded items and never offer them.
- AC-001: a docs plan with checkboxes produces the onboard warning.
- AC-002: `goals adopt` creates the package and `goals --json` lists it.
- AC-003: an excluded item is absent from the ready list and visible in
  `goals view`.
- AC-004: a docs file with no checkboxes is ignored.

### C. status-feed-cache-and-poller-tagging

- Shape: ship. Tier: roadmap.
- Files: `cmd/sila/status.go`, `internal/store/tool_calls.go`,
  `cmd/sila/adoption.go`, `internal/mcp/server.go`.
- Interface: statusline clients read a cached status file written by the daemon
  or a five-second TTL command instead of polling `goals` and `handoff`.
  Poller calls are tagged `source=statusline` and excluded from the default
  adoption report; `--include-pollers` restores the old view.
- AC-001: a poller-tagged event does not count as agent adoption by default.
- AC-002: the cached status file is at most five seconds old and is written
  atomically.
- AC-003: removing the cache falls back to a direct read without error.
