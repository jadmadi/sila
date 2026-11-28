# Autonomous Implementation Waves

- Date: 2026-11-26
- Scope: all 43 pending goals, ending in the v1.1.0 ship.
- Registry: `sila goals --json` (pending 43, ready 40, blocked 3).
- Rule: one branch and one PR per wave, one commit per goal, full closed loop
  per goal.

## Wave table

| Wave | Goals | Count | Focus | Gate |
|---|---|---|---|---|
| 0 | none | 0 | preflight, baseline, cleanup | none |
| 1 | 512-515 | 4 | gate and goal-state integrity | none |
| 2 | 516-519 | 4 | heal and audit reliability | none |
| 3 | 520-522 | 3 | memory and session integrity | none |
| 4 | 523-526 | 4 | install and scaffold | none |
| 5 | 527-529 | 3 | epistemic liveness | none |
| 6 | 530-533 | 4 | context and rule budget | none |
| 7 | 465, 466, 467, 471, 472 | 5 | immediate code backlog | none |
| 8 | 469, 470, 474, 475 | 4 | graph and MCP roadmap | none |
| 9 | 464, 468, 473, 479, 1 | 5 | daemon, memory, session roadmap | none |
| 10 | 476, 478 | 2 | MCP payload chain | 476 after 475 |
| 11 | 507 | 1 | dependency refresh | none |
| 12 | 504 | 1 | legacy receipt refresh | none |
| 13 | 494, 503, 505 | 3 | release and big ship | user decisions |

## Standard executor prompt

Copy this into a fresh session, then append the wave block.

```
You are executing one wave of the Sila autonomous implementation plan.

Repository: /workspace/sila/cli
Plan: docs/autonomous-waves.md
Start: latest origin/main, clean tree, previous waves merged and verified.

Read the wave block below for the exact goals, branch name, test packages, and
acceptance bar. Then run the full closed loop for each goal in order.

Closed loop per goal:
1. sila goals claim <slug> --agent=<agent>; read goal.md, facts.md, plan.md.
2. Implement only files_to_touch. Standard library only, no new third-party
   dependencies, CGO_ENABLED=0, Go files under 1000 lines.
3. Add table tests for every AC, including the negative case.
4. Run GOCACHE="$PWD/.cache" go test -race -count=1 <packages> and
   GOCACHE="$PWD/.cache" go build ./... .
5. Rebuild with ./build.sh before certifying.
6. Write goals/<slug>/evidence.md with the command, exit code, and observed
   output for every AC, plus a grounded ## Memory Writes block.
7. Tick the plan checkboxes. Commit with a semantic prefix containing
   (goals/<slug>/goal.md).
8. Certify with sila goals certify <slug> --evidence=..., record a fresh
   handoff, then commit the receipts with the same goal attribution.
9. Confirm sila goals --json reports implemented and verified.

Wave close:
- Push one branch for the wave, open one PR, squash-merge with --delete-branch.
- Return to main, pull, run ./build.sh, restart the daemon.
- Confirm git status clean, sila facts verify exit 0, and every wave goal is
  implemented and verified.
- Report a table: slug, commit, test command and exit, verification status.

Known gate gotchas:
- Rebuild before certify or pin points bind to the wrong commit.
- Record a fresh handoff immediately before each receipt commit, or freshness
  blocks the commit.
- Update both CHANGELOG.md and internal/release/CHANGELOG.md under
  [Unreleased] for every source change.
- Register every new flag in internal/cli/registry.go or parity fails.
- Do not change exported signatures used by tests; add a wrapper instead.
- If the memory-write sentry fails, record a lesson or memo whose files
  include a staged path.
- Never push to main, never use --no-verify, never delete .sila or facts.

Cleanup after the wave:
  rm -r .cache bin dist
  delete /tmp/sila-* and /tmp/coldhome.* and /tmp/warmhome.* older than one
  day, plus /workspace/tmp/sila-test
  keep ~/.cache/go-build for gate speed
Report disk usage before and after cleanup.

Stop rule:
If a check fails twice for the same reason, stop that goal, keep the branch,
and report the exact failing command and output. Do not guess or bypass.

Finish by printing: "Wave <N> complete" and then the next wave block exactly as
written in docs/autonomous-waves.md.
```

## Wave blocks

### Wave 0: preflight

```
Wave: 0. No goals. Do not create a branch.
Run: git fetch origin --prune; git status; GOCACHE="$PWD/.cache" go build ./...;
sila facts verify sila-cli; sila goals --json; sila daemon status; ./build.sh.
Cleanup: rm -r .cache bin dist; removed old sila temp dirs; df -h / /tmp /workspace.
Acceptance: build exit 0, facts verify exit 0, tree clean, pending 43.
Print the Wave 1 block from docs/autonomous-waves.md.
```

### Wave 1: gate and goal-state integrity

```
Wave: 1. Branch: feat/wave-1-gate-goals.
Goals: 512 goal-certify-internal-subject-binding, 513 cf-worker-sentry-stable-
scope-and-precision, 514 memory-write-gate-scope-and-signal, 515 goals-
dependent-mode-persistence.
Packages: ./internal/goals ./internal/assess ./internal/sentry ./cmd/sila
Note: 515 implements the recommended contract, refusing --dependent without a
dependency; state the choice in evidence.md.
Acceptance: four goals implemented and verified; the sentry fixture is stable
before and after a commit; a registry-only goal writes verification.json.
```

### Wave 2: heal and audit reliability

```
Wave: 2. Branch: feat/wave-2-heal-audit.
Goals: 516 heal-moved-repo-ancestor-detection, 517 heal-vite-assets-
classification, 518 reopen-acknowledge-command, 519 bwrap-toolchain-symlink-
regression.
Packages: ./internal/heal ./internal/onboard ./internal/goals ./internal/assess
./cmd/sila
Note: 518 must keep re-certification from clearing a reopen; only the explicit
reason-bearing command or a passing audit may clear it.
Acceptance: four goals implemented and verified; the Vite fixture gets Node
rules; the bwrap test fails on pre-fix code.
```

### Wave 3: memory and session integrity

```
Wave: 3. Branch: feat/wave-3-memory-session.
Goals: 520 facts-ref-recheck, 521 planning-package-registration-guard, 522
status-feed-cache-and-poller-tagging.
Packages: ./internal/store ./internal/onboard ./internal/goals ./cmd/sila
Note: 520 must never delete or rewrite claims; 521 must not rewrite the docs
source; 522 must fall back when the cache is missing.
Acceptance: three goals implemented and verified; a dry run writes nothing.
```

### Wave 4: install and scaffold

```
Wave: 4. Branch: feat/wave-4-install-scaffold.
Goals: 523 muse-mcp-agent-env, 524 go-stack-dependency-allowlist, 525 gate-
ready-target, 526 goal-header-convention-detection.
Packages: ./internal/onboard ./internal/agents ./internal/gate ./internal/goals
./cmd/sila
Note: 523 is opt-in only; 524 validates the allowlist; 525 keeps network checks
behind --network; 526 ignores managed-block headers.
Acceptance: four goals implemented and verified; --tools=all writes no muse
file.
```

### Wave 5: epistemic liveness

```
Wave: 5. Branch: feat/wave-5-liveness.
Goals: 527 durable-memory-liveness-exemption, 528 invariant-liveness-triage,
529 negative-signal-json-contract.
Packages: ./internal/store ./cmd/sila
Note: 527 must drop the current warning from 526 to 89; 529 must keep text
output byte-identical.
Acceptance: three goals implemented and verified; doctor --json exposes typed
signals.
```

### Wave 6: context and rule budget

```
Wave: 6. Branch: feat/wave-6-context-rules.
Goals: 530 profile-aware-skills-audit, 531 external-server-scoping, 532
principles-pack-stack-dedupe, 533 rule-budget-symlink-once.
Packages: ./internal/assess ./internal/mcp ./internal/agents ./internal/gate
./cmd/sila
Note: 530 defaults to the continuity profile; 532 regenerates AGENTS.md and must
leave at least 1500 bytes headroom; 533 collapses only true symlink pairs.
Acceptance: four goals implemented and verified; the Go rules appear once.
```

### Wave 7: immediate code backlog

```
Wave: 7. Branch: feat/wave-7-immediate.
Goals: 465 sweep-rubbish-live-file-safety, 466 graph-analysis-node-
immutability, 467 context-resilient-hybrid-graph-recall-blending, 471 graph-
build-determinism-goal-digest, 472 restart-json-envelope-and-daemon-process.
Packages: the packages named in each goal's files_to_touch, plus ./cmd/sila.
Note: 466 and 471 are graph invariants; 472 is the daemon process envelope. Read
each package before editing; these are older goals and may need a spec check.
Acceptance: five goals implemented and verified; graph output is deterministic
across two runs.
```

### Wave 8: graph and MCP roadmap

```
Wave: 8. Branch: feat/wave-8-graph-mcp.
Goals: 469 graph-shortest-path-hop-pruning-and-edge-order, 470 mcp-graph-flags-
affected-top-and-token-budget, 474 mcp-graph-structured-tool-errors, 475 mcp-
profile-aware-output-contracts.
Packages: ./internal/graph ./internal/mcp ./cmd/sila
Note: 475 must land before 476 in wave 10; keep output contracts typed.
Acceptance: four goals implemented and verified; MCP graph errors are typed.
```

### Wave 9: daemon, memory, session roadmap

```
Wave: 9. Branch: feat/wave-9-roadmap.
Goals: 464 daemon-status-output-polish, 468 quoted-heredoc-shell-recall-gate-
order, 473 tighten-memory-writes-and-cards-clarity, 479 session-start-
unregistered-scope-honesty, 1 crew-brief-contract-and-two-round-retry-cap.
Packages: ./cmd/sila ./internal/goals ./internal/daemon ./internal/sentry
./internal/session
Note: goal 1 is old; verify it still matches the crew-brief code before editing.
Acceptance: five goals implemented and verified; session scope is honest for
unregistered directories.
```

### Wave 10: MCP payload chain

```
Wave: 10. Branch: feat/wave-10-mcp-payloads.
Goals in order: 476 mcp-inline-payload-budgets, then 478 mcp-schema-alias-
surface-trim. 478 is blocked until 476 is certified.
Packages: ./internal/mcp ./cmd/sila
Acceptance: two goals implemented and verified; 478 unblocks and stays under
the payload budget.
```

### Wave 11: dependency refresh

```
Wave: 11. Branch: feat/wave-11-deps.
Goals: 507 dependency-refresh-2026-11.
Packages: all. Run the full suite: GOCACHE="$PWD/.cache" go test -race ./...
Note: modernc sqlite is the risky bump. Run the store race suite twice and
compare results. Do not bundle code changes with the bump.
Acceptance: build, full race suite, facts verify, and gate --pre-commit pass.
```

### Wave 12: legacy receipt refresh

```
Wave: 12. Branch: feat/wave-12-receipts.
Goals: 504 legacy-stale-receipt-refresh.
Packages: ./internal/goals ./cmd/sila
Note: mechanical re-audits. Rebuild before each certification, record a fresh
handoff before each receipt commit.
Acceptance: the goal's listed receipts are refreshed, the registry shows the
expected verification status, and no fact or goal is deleted.
```

### Wave 13: release and big ship

```
Wave: 13. Branch: release/v1.1.0.
Goals: 494 release-v1-1-0-cut, 503 cloud-edge-feedback-enablement, 505 backlog-
completion-sentinel.
User gates:
- 494 needs approval of the version v1.1.0 and the tag.
- 503 needs the Cloud token and endpoint; if absent, stop 503 and continue the
  rest of the wave.
Big ship:
1. Run GOCACHE="$PWD/.cache" go test -race ./...; ./build.sh.
2. Update CHANGELOG and internal/release/CHANGELOG, project.jsonc version and
   lastEdit.
3. Run sila gate --full; fix every blocker without bypassing.
4. Tag v1.1.0 and publish value-focused release notes with contributor credit.
5. Merge the release branch, pull main, rebuild, restart the daemon.
6. Confirm 505 reports the backlog complete and sila goals --json shows zero
   pending goals other than explicit deferrals.
Acceptance: v1.1.0 is tagged and published, all goals are implemented,
superseded, or deferred, tree clean, facts verify exit 0.
```

## Running order and cleanup

- Run waves 0 to 13 in order.
- Every executor prompt cleans `.cache`, `bin`, `dist`, and stale sila temp
  dirs after the wave, then reports disk usage.
- Rebuild `bin/sila` at the start of the next wave; never keep a stale binary.
- Stop after two identical failures; keep the branch and report the command.
- Do not run two waves in one session without merging the first.
