# Legacy Stale Receipt Refresh

Latest frozen HEAD (Batch 16): `186b71e59f0d68d94410cfab06ad906b69f20672`
Batch 15 frozen HEAD: `5a4ec7be35d255551af9d6bf6259d001200d39d3`
Batch 14 frozen HEAD: `8c3c51a7aad437c16e122898353c67f15485eed5`
Batch 13 frozen HEAD: `a6da3777d41c08da0d3c7319f8b20ccd1971cdc2`
Batch 12 frozen HEAD: `ead5432adb4ec8b2575d8dbdc9aacf7875dd5311`
Batch 11 frozen HEAD: `6eb1ae2db2c93a51c9029247fb2140cb633b57bf`
Batch 10 frozen HEAD: `15b370a889ed4a2bf3e6a4777d0461586e27e7bb`
Batch 9 frozen HEAD: `e20bac3b36e536f8d6c39f753e828a58d80a0bd6`
Batch 8 frozen HEAD: `b74dfe034ba96c8b8d529c748788559576b93d41`
Batch 7 frozen HEAD: `ed67f9ffb3d43dcbcf4e9d80a606aa9d0248c4a9`
Batch 6 frozen HEAD: `7c1a242f7c5733a23140c91d7b3166e818ed03af`
Batch 5 frozen HEAD: `b4779d49c0cefa90d1c484f0b5eaeaf2c4e67dc0`
Batch 4 frozen HEAD: `90d66f242f42654c8ead3d8d71288c659f2f4acb`
Batch 3 frozen HEAD: `8c59ed7b1aba9574689af56738dac03375544697`
Batch 2 frozen HEAD: `4a68587869b600b098ff15de172a763be63b56f8`
Batch 1 frozen HEAD: `4b6004ec1a10d21711bfdd3adc2f1564ed0df07f`

## Summary

| Batch | HEAD | Stale | Rebound | Audited | Residual | Verified |
|---|---|---|---|---|---|---|
| 1 | `4b6004ec` | 143 | 0 | 10 | 133 | 15 |
| 2 | `4a685878` | 133 | 0 | 10 | 123 | 25 |
| 3 | `8c59ed7b` | 156 | 11 | 10 | 135 | 22 |
| 4 | `90d66f24` | 123 | 0 | 10 | 115 | 25 |
| 5 | `b4779d49` | 115 | 0 | 10 | 105 | 35 |
| 6 | `7c1a242f` | 105 | 0 | 10 | 95 | 45 |
| 7 | `ed67f9ff` | 95 | 0 | 9 | 86 | 54 |
| 8 | `b74dfe03` | 86 | 0 | 10 | 76 | 64 |
| 9 | `e20bac3b` | 76 | 0 | 10 | 66 | 74 |
| 10 | `15b370a8` | 66 | 0 | 10 | 56 | 84 |
| 11 | `6eb1ae2d` | 56 | 0 | 10 | 46 | 94 |
| 12 | `ead5432a` | 46 | 0 | 10 | 36 | 104 |
| 13 | `a6da3777` | 36 | 0 | 10 | 26 | 114 |
| 14 | `8c3c51a7` | 26 | 0 | 10 | 16 | 124 |
| 15 | `5a4ec7be` | 16 | 0 | 10 | 6 | 134 |
| 16 | `186b71e5` | 6 | 0 | 4 | 2 | 138 |

Pending goals stayed at 4 from Batch 4 onward. Two audits were escalated
(`public-release-preflight-green` in Batch 4, `session-card-capture` in Batch 7).
No goal packages were deleted.

The first three batches enforced the 10-goal mystery-audit session cap (AC-002). Batch 1 preferred goals with typed contracts, user-facing correctness impact, or small dependency-only drift at frozen HEAD `4b6004ec`. Batch 2 prioritized L1-only stale goals certified in the last 48 hours with shared-file drift beyond `go.mod`/`go.sum` at frozen HEAD `4a685878`. Batch 3 ran after Goals 534-542 landed (including Goal 540's one-time pinpoint-neutral `GoalSpecHash` transition, documented in `docs/migration-v1.2.md`), first rebinding 11 shared-file-only goals via `sila goals reverify --all --shared-only`, then L3-auditing 10 high-impact goals (`per-feature-soak-timers`, Goals 534-541, and `durable-memory-liveness-exemption`) at frozen HEAD `8c59ed7b`. No code changed during any batch.

Batch 4 opened `preflight-stale-receipt-refresh-v1-2` (123 goals) at frozen HEAD `90d66f24`, where `sila goals reverify --all --shared-only --dry-run` reported 0 eligible rebinds. Nine of its ten goals were L3-audited to `verified`; `public-release-preflight-green` failed its `go test -coverprofile ./cmd/... ./internal/...` deliverable probe twice on the same environment-dependent `internal/assess` bwrap test (`TestInjectReadOnlyToolchainBindsSkipsSymlinkDestinations`) and is logged under `## Escalated Failures (Stronger-Model Triage)`. The `legacy-stale-receipt-refresh` receipt re-staled right after the audit because that goal binds `docs/legacy-receipt-refresh.md`, which this ledger update rewrites; it is deliberately re-audited in Batch 16 after the final ledger edit, so Batch 4 residual stale is 115 rather than 114. Zero `.go` files changed; only goal receipts, ledgers, and docs were updated.

Batch 5 L3-audited ten `cli_surface` goals at frozen HEAD `b4779d49` with 0 shared-only rebinds and no failures, dropping the preflight offender count from 115 to 105 and lifting verified goals from 25 to 35. No code changed.

Batch 6 L3-audited the remaining ten `cli_surface` goals of this group at frozen HEAD `7c1a242f` with 0 shared-only rebinds and no failures, dropping the offender count from 105 to 95 and lifting verified goals from 35 to 45. No code changed.

Batch 7 L3-audited the last nine `cli_surface` goals plus `agents-claude-md-symlink-parity` at frozen HEAD `ed67f9ff`, dropping the offender count from 95 to 86 and lifting verified goals from 45 to 54. `session-card-capture` was escalated after its `./build.sh` deliverable probe returned exit `-1` twice inside the bwrap sandbox despite printing "Built successfully"; its receipts were reverted. No code changed.

Batch 8 L3-audited ten `source` goals at frozen HEAD `b74dfe03` with 0 shared-only rebinds and no failures, dropping the offender count from 86 to 76 and lifting verified goals from 54 to 64. No code changed.

Batch 9 L3-audited the remaining nine `source` goals plus `capture-controls` at frozen HEAD `e20bac3b` with 0 shared-only rebinds and no failures, dropping the offender count from 76 to 66 and lifting verified goals from 64 to 74. No code changed.

Batch 10 L3-audited ten `stale_spec` goals at frozen HEAD `15b370a8` with 0 shared-only rebinds and no failures, dropping the offender count from 66 to 56 and lifting verified goals from 74 to 84. No code changed.

Batch 11 L3-audited ten `stale_spec` goals at frozen HEAD `6eb1ae2d` with 0 shared-only rebinds and no failures, dropping the offender count from 56 to 46 and lifting verified goals from 84 to 94. Several goals carry full `-race` deliverable suites, so the audits ran long (about an hour in total). No code changed.

Batch 12 L3-audited the last two `stale_spec` L3 goals plus eight `stale_spec` L1 goals at frozen HEAD `ead5432a` with 0 shared-only rebinds and no failures, dropping the offender count from 46 to 36 and lifting verified goals from 94 to 104. No code changed.

Batch 13 L3-audited ten `stale_spec` L1 goals at frozen HEAD `a6da3777` with 0 shared-only rebinds and no failures, dropping the offender count from 36 to 26 and lifting verified goals from 104 to 114. No code changed.

Batch 14 L3-audited ten `stale_spec` L1 goals at frozen HEAD `8c3c51a7` with 0 shared-only rebinds and no failures, dropping the offender count from 26 to 16 and lifting verified goals from 114 to 124. The remaining offenders are the ledger-bound `legacy-stale-receipt-refresh` (deliberately deferred), two escalated sandbox probes, and Batch 15-16 slugs. No code changed.

Batch 15 L3-audited ten `stale_spec` L1 goals at frozen HEAD `5a4ec7be` with 0 shared-only rebinds and no failures, dropping the offender count from 16 to 6 and lifting verified goals from 124 to 134. Only Batch 16's three slugs, the ledger-bound goal, and the two escalated probes remain. No code changed.

Batch 16 L3-audited its three remaining `stale_spec` L1 goals at frozen HEAD `186b71e5`, dropping the offender count from 6 to 3. It then re-audited the ledger-bound `legacy-stale-receipt-refresh` **after** this ledger update so its receipt binds the final text (result recorded in `goals/preflight-stale-receipt-refresh-v1-2/evidence.md`), leaving 2 offenders: the two escalated sandbox probes. No code changed.

## Batch 16 results (`186b71e5`)

### Mystery audits (3/3 passed, plus 1 settle re-audit)

| Goal | Exit | CCDSI (probes) | Verification |
|---|---|---|---|
| status-feed-cache-and-poller-tagging | 0 | 0.83 (6/6) | verified |
| sweep-rubbish-live-file-safety | 0 | 0.83 (6/6) | verified |
| tighten-memory-writes-and-cards-clarity | 0 | 0.83 (6/6) | verified |
| legacy-stale-receipt-refresh (settle, post-ledger) | 0 | 0.83 (6/6) | verified |

## Batch 15 results (`5a4ec7be`)

### Mystery audits (10/10 passed)

| Goal | Exit | CCDSI (probes) | Verification |
|---|---|---|---|
| memory-session-integrity-inventory | 0 | 0.83 (6/6) | verified |
| muse-mcp-agent-env | 0 | 0.83 (6/6) | verified |
| planning-package-registration-guard | 0 | 0.83 (6/6) | verified |
| principles-pack-stack-dedupe | 0 | 0.83 (6/6) | verified |
| profile-aware-skills-audit | 0 | 0.83 (6/6) | verified |
| quoted-heredoc-shell-recall-gate-order | 0 | 0.83 (6/6) | verified |
| rule-budget-headroom-inventory | 0 | 0.83 (6/6) | verified |
| rule-budget-symlink-once | 0 | 0.83 (6/6) | verified |
| session-start-unregistered-scope-honesty | 0 | 0.83 (6/6) | verified |
| stale-project-registration-prune | 0 | 0.83 (6/6) | verified |

## Batch 14 results (`8c3c51a7`)

### Mystery audits (10/10 passed)

| Goal | Exit | CCDSI (probes) | Verification |
|---|---|---|---|
| graph-shortest-path-hop-pruning-and-edge-order | 0 | 0.83 (6/6) | verified |
| heal-and-audit-reliability-inventory | 0 | 0.83 (6/6) | verified |
| heal-moved-repo-ancestor-detection | 0 | 0.83 (6/6) | verified |
| heal-vite-assets-classification | 0 | 0.83 (6/6) | verified |
| install-upstream-scaffold-inventory | 0 | 0.83 (6/6) | verified |
| invariant-liveness-triage | 0 | 0.83 (6/6) | verified |
| mcp-graph-flags-affected-top-and-token-budget | 0 | 0.83 (6/6) | verified |
| mcp-graph-structured-tool-errors | 0 | 0.83 (6/6) | verified |
| mcp-inline-payload-budgets | 0 | 0.83 (6/6) | verified |
| mcp-schema-alias-surface-trim | 0 | 0.83 (6/6) | verified |

## Batch 13 results (`a6da3777`)

### Mystery audits (10/10 passed)

| Goal | Exit | CCDSI (probes) | Verification |
|---|---|---|---|
| external-server-scoping | 0 | 0.83 (6/6) | verified |
| facts-chain-quarantine-sila-cli | 0 | 0.83 (6/6) | verified |
| gate-and-goals-state-integrity-inventory | 0 | 0.83 (6/6) | verified |
| gate-blocker-isolation-and-latency | 0 | 0.83 (6/6) | verified |
| gate-ready-target | 0 | 0.83 (6/6) | verified |
| go-stack-dependency-allowlist | 0 | 0.83 (6/6) | verified |
| goal-header-convention-detection | 0 | 0.83 (6/6) | verified |
| goal-lock-fsync-elimination | 0 | 0.83 (6/6) | verified |
| goals-dependent-mode-persistence | 0 | 0.83 (6/6) | verified |
| graph-build-determinism-goal-digest | 0 | 0.83 (6/6) | verified |

## Batch 12 results (`ead5432a`)

### Mystery audits (10/10 passed)

| Goal | Exit | CCDSI (probes) | Verification |
|---|---|---|---|
| verbatim-decision-quotes-and-stop-task-leases | 0 | 0.83 (6/6) | verified |
| verified-only-recall | 0 | 0.83 (6/6) | verified |
| advisory-lock-fsync-elimination | 0 | 0.83 (6/6) | verified |
| bwrap-toolchain-symlink-regression | 0 | 0.83 (6/6) | verified |
| context-resilient-hybrid-graph-recall-blending | 0 | 0.83 (6/6) | verified |
| crew-brief-contract-and-two-round-retry-cap | 0 | 0.83 (6/6) | verified |
| daemon-status-output-polish | 0 | 0.83 (6/6) | verified |
| dependency-refresh-2026-11 | 0 | 0.75 (8/8) | verified |
| dormant-context-bloat-inventory | 0 | 0.83 (6/6) | verified |
| epistemic-liveness-inventory | 0 | 0.83 (6/6) | verified |

## Batch 11 results (`6eb1ae2d`)

### Mystery audits (10/10 passed)

| Goal | Exit | CCDSI (probes) | Verification |
|---|---|---|---|
| mcp-stale-binary-restart | 0 | 0.86 (7/7) | verified |
| memory-freshness-head-ttl | 0 | 0.86 (7/7) | verified |
| memory-write-gate-scope-and-signal | 0 | 0.83 (6/6) | verified |
| negative-signal-json-contract | 0 | 0.83 (6/6) | verified |
| prime-and-mcp-instruction-alias-parity | 0 | 0.86 (7/7) | verified |
| project-first-recall-ranking | 0 | 0.86 (7/7) | verified |
| reopen-acknowledge-command | 0 | 0.83 (6/6) | verified |
| restart-json-envelope-and-daemon-process | 0 | 0.83 (6/6) | verified |
| session-goal-binding-and-gate-hints | 0 | 0.86 (7/7) | verified |
| truncation-safe-gateway-secret-redaction | 0 | 0.83 (6/6) | verified |

## Batch 10 results (`15b370a8`)

### Mystery audits (10/10 passed)

| Goal | Exit | CCDSI (probes) | Verification |
|---|---|---|---|
| cf-worker-sentry-stable-scope-and-precision | 0 | 0.83 (6/6) | verified |
| continuity-report | 0 | 0.83 (6/6) | verified |
| facts-ref-recheck | 0 | 0.83 (6/6) | verified |
| feedback-triage-and-resolution | 0 | 0.83 (6/6) | verified |
| gate-compact-output | 0 | 0.83 (6/6) | verified |
| github-issue-closure-sweep | 0 | 0.83 (6/6) | verified |
| goal-certify-internal-subject-binding | 0 | 0.83 (6/6) | verified |
| goal-git-commit-pin-points | 0 | 0.83 (6/6) | verified |
| graph-analysis-node-immutability | 0 | 0.83 (6/6) | verified |
| mcp-profile-aware-output-contracts | 0 | 0.83 (6/6) | verified |

## Batch 9 results (`e20bac3b`)

### Mystery audits (10/10 passed)

| Goal | Exit | CCDSI (probes) | Verification |
|---|---|---|---|
| heading-aware-doc-search-snippets | 0 | 0.83 (6/6) | verified |
| opencode-flatpak-mcp-connect-and-skills-vault | 0 | 0.83 (6/6) | verified |
| progressive-disclosure-recall | 0 | 0.83 (6/6) | verified |
| query-adaptive-hybrid-recall-graph-blending | 0 | 0.83 (6/6) | verified |
| recall-query-operator-and-token-hygiene | 0 | 0.83 (6/6) | verified |
| retrieval-precision-guards | 0 | 0.83 (6/6) | verified |
| revision-safe-memory-writes | 0 | 0.83 (6/6) | verified |
| sha256-file-content-drift-reconciliation | 0 | 0.83 (6/6) | verified |
| sila-graph-mcp-tools | 0 | 0.83 (6/6) | verified |
| capture-controls | 0 | 0.83 (6/6) | verified |

## Batch 8 results (`b74dfe03`)

### Mystery audits (10/10 passed)

| Goal | Exit | CCDSI (probes) | Verification |
|---|---|---|---|
| as-of-memory-queries | 0 | 0.83 (6/6) | verified |
| epistemic-code-memory-graph-builder | 0 | 0.83 (6/6) | verified |
| epistemic-graph-communities-and-audit-report | 0 | 0.83 (6/6) | verified |
| epistemic-graph-query-path-and-blast-radius | 0 | 0.83 (6/6) | verified |
| graph-clustering-fragmentation | 0 | 0.83 (6/6) | verified |
| graph-mcp-cache-lru | 0 | 0.83 (6/6) | verified |
| graph-mcp-contract-docs | 0 | 0.83 (6/6) | verified |
| graph-mcp-output-budgets | 0 | 0.83 (6/6) | verified |
| graph-mcp-read-purity | 0 | 0.83 (6/6) | verified |
| graph-mcp-structured-errors | 0 | 0.83 (6/6) | verified |

## Batch 7 results (`ed67f9ff`)

### Mystery audits (9/10 passed, 1 escalated)

| Goal | Exit | CCDSI (probes) | Verification |
|---|---|---|---|
| pushed-continuity-state-block | 0 | 0.83 (6/6) | verified |
| quoted-heredoc-shell-recall-gate | 0 | 0.83 (6/6) | verified |
| secret-redactor-upgrade | 0 | 0.83 (6/6) | verified |
| session-card-capture | 1 | 0.78 (8/9) | escalated |
| sila-daemon-event-bus | 0 | 0.83 (6/6) | verified |
| sila-graph-cli-surface | 0 | 0.83 (6/6) | verified |
| sila-restart-command | 0 | 0.75 (8/8) | verified |
| trusted-commit-gate | 0 | 0.83 (6/6) | verified |
| workspace-store-scope-and-rubbish-cleanup | 0 | 0.83 (6/6) | verified |
| agents-claude-md-symlink-parity | 0 | 0.83 (6/6) | verified |

## Batch 6 results (`7c1a242f`)

### Mystery audits (10/10 passed)

| Goal | Exit | CCDSI (probes) | Verification |
|---|---|---|---|
| graph-mcp-agent-exposure | 0 | 0.83 (6/6) | verified |
| graph-observability | 0 | 0.83 (6/6) | verified |
| graph-path-code-only | 0 | 0.83 (6/6) | verified |
| harness-memory-mirror | 0 | 0.83 (6/6) | verified |
| hook-envelope-streaming-and-reversible-dream-merges | 0 | 0.83 (6/6) | verified |
| justfile-check-and-lint-gate-integration | 0 | 0.83 (6/6) | verified |
| mcp-surface-and-agent-identity | 0 | 0.83 (6/6) | verified |
| merge-slot-serialization | 0 | 0.83 (6/6) | verified |
| opencode-flatpak-plugin-bridge-and-path-fallback | 0 | 0.83 (6/6) | verified |
| permission-scoped-recall-and-candidate-skill-staging | 0 | 0.83 (6/6) | verified |

## Batch 5 results (`b4779d49`)

### Mystery audits (10/10 passed)

| Goal | Exit | CCDSI (probes) | Verification |
|---|---|---|---|
| cfclean-smudge-and-gate-harmony | 0 | 0.83 (6/6) | verified |
| commit-session-provenance | 0 | 0.83 (6/6) | verified |
| embedded-manual-pages | 0 | 0.83 (6/6) | verified |
| first-run-continuity-proof | 0 | 0.86 (7/7) | verified |
| goal-archiving-period-end-roll-forward | 0 | 0.83 (6/6) | verified |
| goal-claim-shared-doc-file-exemption | 0 | 0.83 (6/6) | verified |
| graph-agent-context | 0 | 0.83 (6/6) | verified |
| graph-build-safety | 0 | 0.83 (6/6) | verified |
| graph-freshness-metadata | 0 | 0.83 (6/6) | verified |
| graph-incremental-build | 0 | 0.83 (6/6) | verified |


## Batch 4 results (`90d66f24`)

### Mystery audits (9/10 passed, 1 escalated)

| Goal | Exit | CCDSI (probes) | Verification |
|---|---|---|---|
| gate-test-phase-serialization-and-timeout | 0 | 0.83 (6/6) | verified |
| gate-dependency-scope-and-goal-test-command | 0 | 0.83 (6/6) | verified |
| gate-green-receipt-and-rebase-baseline-stability | 0 | 0.83 (6/6) | verified |
| worktree-common-dir-charters-and-project-scope | 0 | 0.83 (6/6) | verified |
| gate-commit-msg-hook-memory-sentry | 0 | 0.83 (6/6) | verified |
| legacy-stale-receipt-refresh | 0 | 0.83 (6/6) | verified |
| fence-aware-goal-plan-checklists | 0 | 0.83 (6/6) | verified |
| public-release-preflight-green | 1 | 0.86 (6/7) | escalated |
| one-command-check-lifecycle | 0 | 0.86 (7/7) | verified |
| facts-verify-project-scope-and-quarantine | 0 | 0.83 (6/6) | verified |

## Batch 3 results (`8c59ed7b`)

### Mystery audits (10/10 passed)

| Goal | Exit | CCDSI (probes) | Verification |
|---|---|---|---|
| per-feature-soak-timers | 0 | 0.83 (6/6) | verified |
| worktree-common-dir-charters-and-project-scope | 0 | 0.83 (6/6) | verified |
| goals-atomic-commit-certify-and-freshness | 0 | 0.83 (6/6) | verified |
| gate-green-receipt-and-rebase-baseline-stability | 0 | 0.83 (6/6) | verified |
| gate-dependency-scope-and-goal-test-command | 0 | 0.83 (6/6) | verified |
| gate-test-phase-serialization-and-timeout | 0 | 0.83 (6/6) | verified |
| certify-require-implementation-commit | 0 | 0.83 (6/6) | verified |
| charter-strict-files-section-and-glob-reconcile | 0 | 0.83 (6/6) | verified |
| stale-reason-grouping-and-shared-file-rebind | 0 | 0.83 (6/6) | verified |
| durable-memory-liveness-exemption | 0 | 0.83 (6/6) | verified |

### Shared-only rebinds (`sila goals reverify --all --shared-only`, 11/11 passed)

- `bounded-go-interface-caller-dispatch` (`go.mod, go.sum`)
- `distiller-invariant-noise-filter` (`go.mod, go.sum`)
- `numeric-and-content-swap-dedup-guards` (`go.mod, go.sum`)
- `opencode-flatpak-xdg-store-discovery` (`go.mod, go.sum`)
- `opencode-v2-plugin-bridge` (`docs/reference.md, go.mod, go.sum`)
- `opencode2-only-plugin-bridge` (`docs/reference.md, go.mod, go.sum`)
- `outcome-labeled-turns` (`go.mod, go.sum`)
- `redaction-failure-rule-and-line-diagnostics` (`go.mod, go.sum`)
- `release-soak-integrity` (`docs/reference.md, go.mod, go.sum`)
- `skill-frontmatter-quote-safe-scalars` (`go.mod, go.sum`)
- `skill-load-subcommand-routing-fix` (`go.mod, go.sum`)

## Batch 2 results (`4a685878`)

| Goal | Exit | CCDSI (probes) | Verification |
|---|---|---|---|
| goal-certify-internal-subject-binding | 0 | 0.83 (6/6) | verified |
| reopen-acknowledge-command | 0 | 0.83 (6/6) | verified |
| mcp-profile-aware-output-contracts | 0 | 0.83 (6/6) | verified |
| graph-analysis-node-immutability | 0 | 0.83 (6/6) | verified |
| memory-write-gate-scope-and-signal | 0 | 0.83 (6/6) | verified |
| cf-worker-sentry-stable-scope-and-precision | 0 | 0.83 (6/6) | verified |
| negative-signal-json-contract | 0 | 0.83 (6/6) | verified |
| restart-json-envelope-and-daemon-process | 0 | 0.83 (6/6) | verified |
| mcp-stale-binary-restart | 0 | 0.86 (7/7) | verified |
| facts-ref-recheck | 0 | 0.83 (6/6) | verified |

## Batch 1 results (`4b6004ec`)

| Goal | CCDSI (probes) | Verification |
|---|---|---|
| recall-gate-enforcement | 0.83 (6/6) | verified |
| memory-freshness-head-ttl | 0.86 (7/7) | verified |
| project-first-recall-ranking | 0.86 (7/7) | verified |
| session-goal-binding-and-gate-hints | 0.86 (7/7) | verified |
| capture-controls | 0.83 (6/6) | verified |
| continuity-report | 0.83 (6/6) | verified |
| gate-compact-output | 0.83 (6/6) | verified |
| verified-only-recall | 0.83 (6/6) | verified |
| verbatim-decision-quotes-and-stop-task-leases | 0.83 (6/6) | verified |
| truncation-safe-gateway-secret-redaction | 0.83 (6/6) | verified |

## Residual backlog by reason (`sila goals --json` at `8c59ed7b`)

| Count | Reason class (`stale_by_reason`) |
|---|---|
| 66 | `spec` (pre-540 pinpoint hash transition) |
| 43 | `cli_surface` |
| 24 | `source` |
| 2 | `goals_engine` |
| 0 | `dependency` / `shared_surface` (all 11 cleared via `--shared-only` rebind) |

These 135 goals remain implemented with content-bound receipts that drifted on shared files or pre-540 `## Git Pin Points` hashes. They are deferred, not failed. All 3 goals with `contract.json` (`truncation-safe-gateway-secret-redaction`, `verbatim-decision-quotes-and-stop-task-leases`, and `per-feature-soak-timers`) are now L3-audited; `per-feature-soak-timers` and Goals 534-542 are verified at `8c59ed7b`. The next session should run another 10-goal batch at a new frozen HEAD.

## Full inventory

| Slug | Reason class | First changed path | Action |
|---|---|---|---|
| active-lifecycle-hook-bridge | dependency | `go.mod` | defer |
| agent-memory-import | CLI command surface | `cmd/sila/dispatch.go` | defer |
| agent-onboarding-and-salam-mcp-parity | agent rules | `AGENTS.md` | defer |
| agents-claude-md-symlink-parity | dependency | `go.mod` | defer |
| as-of-memory-queries | dependency | `go.mod` | defer |
| audit-outcome-honesty | goals engine | `cmd/sila/goals_ops.go` | defer |
| bounded-go-interface-caller-dispatch | dependency | `go.mod` | rebind_shared batch 3 |
| bwrap-toolchain-symlink-regression | dependency | `go.mod` | defer |
| capture-controls | other shared source | `go.work` | re-audited 0.83 (6/6) |
| cf-worker-sentry-stable-scope-and-precision | CLI command surface | `cmd/sila/gate.go` | re-audited batch 2: 0.83 (6/6) |
| cfclean-smudge-and-gate-harmony | CLI command surface | `cmd/sila/doctor.go` | defer |
| cli-demo-walkthrough | CLI command surface | `cmd/sila/dispatch.go` | defer |
| cmd-suite-runtime-budget | docs | `docs/reference.md` | defer |
| commit-session-provenance | dependency | `go.mod` | defer |
| content-bound-verification | goals engine | `cmd/sila/goals_cmd.go` | defer |
| context-aware-recall-pack | CLI command surface | `cmd/sila/dispatch.go` | defer |
| context-resilient-hybrid-graph-recall-blending | dependency | `go.mod` | defer |
| continuity-console | docs | `docs/reference.md` | defer |
| continuity-report | other shared source | `go.work` | re-audited 0.83 (6/6) |
| crew-brief-contract-and-two-round-retry-cap | dependency | `go.mod` | defer |
| daemon-status-output-polish | dependency | `go.mod` | defer |
| distiller-invariant-noise-filter | dependency | `go.mod` | rebind_shared batch 3 |
| dormant-context-bloat-inventory | dependency | `go.mod` | defer |
| durable-memory-liveness-exemption | CLI command surface | `cmd/sila/doctor.go` | re-audited batch 3: 0.83 (6/6) |
| embedded-manual-pages | CLI command surface | `cmd/sila/dispatch.go` | defer |
| epistemic-code-memory-graph-builder | dependency | `go.mod` | defer |
| epistemic-graph-communities-and-audit-report | dependency | `go.mod` | defer |
| epistemic-graph-query-path-and-blast-radius | dependency | `go.mod` | defer |
| epistemic-liveness-inventory | dependency | `go.mod` | defer |
| external-server-scoping | dependency | `go.mod` | defer |
| facts-chain-quarantine-sila-cli | dependency | `go.mod` | defer |
| facts-ref-recheck | CLI command surface | `cmd/sila/doctor.go` | re-audited batch 2: 0.83 (6/6) |
| facts-verify-project-scope-and-quarantine | CLI command surface | `cmd/sila/facts.go` | defer |
| feedback-triage-and-resolution | dependency | `go.mod` | defer |
| fence-aware-goal-plan-checklists | dependency | `go.mod` | defer |
| first-run-continuity-proof | CLI command surface | `cmd/sila/dispatch.go` | defer |
| gate-and-goals-state-integrity-inventory | dependency | `go.mod` | defer |
| gate-compact-output | CLI command surface | `cmd/sila/testdata/gate` | re-audited 0.83 (6/6) |
| gate-ready-target | CLI command surface | `cmd/sila/dispatch.go` | defer |
| github-issue-closure-sweep | dependency | `go.mod` | defer |
| go-stack-dependency-allowlist | docs | `docs/reference.md` | defer |
| goal-archiving-period-end-roll-forward | dependency | `go.mod` | defer |
| goal-certify-internal-subject-binding | goals engine | `cmd/sila/goals_ops.go` | re-audited batch 2: 0.83 (6/6) |
| goal-claim-shared-doc-file-exemption | goals engine | `cmd/sila/goals_ops.go` | defer |
| goal-git-commit-pin-points | goals engine | `cmd/sila/goals_create_update.go` | defer |
| goal-header-convention-detection | docs | `docs/reference.md` | defer |
| goals-dependent-mode-persistence | goals engine | `cmd/sila/goals_create_update.go` | defer |
| graph-agent-context | CLI command surface | `cmd/sila/dispatch.go` | defer |
| graph-analysis-node-immutability | dependency | `go.mod` | re-audited batch 2: 0.83 (6/6) |
| graph-build-determinism-goal-digest | dependency | `go.mod` | defer |
| graph-build-safety | CLI command surface | `cmd/sila/flags.go` | defer |
| graph-clustering-fragmentation | docs | `docs/reference.md` | defer |
| graph-freshness-metadata | CLI command surface | `cmd/sila/dispatch.go` | defer |
| graph-incremental-build | CLI command surface | `cmd/sila/graph.go` | defer |
| graph-mcp-agent-exposure | CLI command surface | `cmd/sila/install.go` | defer |
| graph-mcp-cache-lru | dependency | `go.mod` | defer |
| graph-mcp-contract-docs | docs | `docs/mcp.md` | defer |
| graph-mcp-output-budgets | docs | `docs/mcp.md` | defer |
| graph-mcp-read-purity | docs | `docs/mcp.md` | defer |
| graph-mcp-structured-errors | docs | `docs/mcp.md` | defer |
| graph-observability | CLI command surface | `cmd/sila/flags.go` | defer |
| graph-path-code-only | CLI command surface | `cmd/sila/flags.go` | defer |
| graph-shortest-path-hop-pruning-and-edge-order | dependency | `go.mod` | defer |
| harness-memory-mirror | docs | `docs/reference.md` | defer |
| heading-aware-doc-search-snippets | dependency | `go.mod` | defer |
| heal-and-audit-reliability-inventory | dependency | `go.mod` | defer |
| heal-moved-repo-ancestor-detection | dependency | `go.mod` | defer |
| heal-vite-assets-classification | dependency | `go.mod` | defer |
| hook-envelope-streaming-and-reversible-dream-merges | docs | `docs/reference.md` | defer |
| install-upstream-scaffold-inventory | dependency | `go.mod` | defer |
| invariant-liveness-triage | docs | `docs/reference.md` | defer |
| justfile-check-and-lint-gate-integration | CLI command surface | `cmd/sila/gate.go` | defer |
| mcp-graph-flags-affected-top-and-token-budget | docs | `docs/mcp.md` | defer |
| mcp-graph-structured-tool-errors | dependency | `go.mod` | defer |
| mcp-inline-payload-budgets | dependency | `go.mod` | defer |
| mcp-profile-aware-output-contracts | dependency | `go.mod` | re-audited batch 2: 0.83 (6/6) |
| mcp-schema-alias-surface-trim | dependency | `go.mod` | defer |
| mcp-stale-binary-restart | CLI command surface | `cmd/sila/dispatch.go` | re-audited batch 2: 0.86 (7/7) |
| mcp-surface-and-agent-identity | CLI command surface | `cmd/sila/install.go` | defer |
| memory-archive-restore | agent rules | `AGENTS.md` | defer |
| memory-freshness-head-ttl | other shared source | `go.work` | re-audited 0.86 (7/7) |
| memory-relevance-feedback | agent rules | `AGENTS.md` | defer |
| memory-session-integrity-inventory | dependency | `go.mod` | defer |
| memory-write-gate-scope-and-signal | CLI command surface | `cmd/sila/gate.go` | re-audited batch 2: 0.83 (6/6) |
| merge-slot-serialization | CLI command surface | `cmd/sila/flags.go` | defer |
| muse-mcp-agent-env | CLI command surface | `cmd/sila/dispatch.go` | defer |
| negative-signal-json-contract | CLI command surface | `cmd/sila/doctor.go` | re-audited batch 2: 0.83 (6/6) |
| numeric-and-content-swap-dedup-guards | dependency | `go.mod` | rebind_shared batch 3 |
| one-command-check-lifecycle | CLI command surface | `cmd/sila/dispatch.go` | defer |
| opencode-flatpak-mcp-connect-and-skills-vault | dependency | `go.mod` | defer |
| opencode-flatpak-plugin-bridge-and-path-fallback | CLI command surface | `cmd/sila/install.go` | defer |
| opencode-flatpak-xdg-store-discovery | dependency | `go.mod` | rebind_shared batch 3 |
| opencode-v2-plugin-bridge | docs | `docs/reference.md` | rebind_shared batch 3 |
| opencode2-only-plugin-bridge | docs | `docs/reference.md` | rebind_shared batch 3 |
| outcome-labeled-turns | dependency | `go.mod` | rebind_shared batch 3 |
| per-feature-soak-timers | CLI command surface | `cmd/sila/daemon.go` | re-audited batch 3: 0.83 (6/6) |
| permission-scoped-recall-and-candidate-skill-staging | CLI command surface | `cmd/sila/dispatch.go` | defer |
| planning-package-registration-guard | goals engine | `cmd/sila/goals_create_update.go` | defer |
| prime-and-mcp-instruction-alias-parity | dependency | `go.mod` | defer |
| principles-pack-stack-dedupe | dependency | `go.mod` | defer |
| profile-aware-skills-audit | dependency | `go.mod` | defer |
| progressive-disclosure-recall | dependency | `go.mod` | defer |
| project-first-recall-ranking | other shared source | `go.work` | re-audited 0.86 (7/7) |
| public-release-preflight-green | CLI command surface | `cmd/sila/gate_test.go` | defer |
| pushed-continuity-state-block | CLI command surface | `cmd/sila/agents_principles_test.go` | defer |
| query-adaptive-hybrid-recall-graph-blending | dependency | `go.mod` | defer |
| quoted-heredoc-shell-recall-gate | CLI command surface | `cmd/sila/hook_recall_gate_test.go` | defer |
| quoted-heredoc-shell-recall-gate-order | dependency | `go.mod` | defer |
| recall-gate-enforcement | CLI command surface | `cmd/sila/testdata/recall-gate` | re-audited 0.83 (6/6) |
| recall-query-operator-and-token-hygiene | dependency | `go.mod` | defer |
| redaction-failure-rule-and-line-diagnostics | dependency | `go.mod` | rebind_shared batch 3 |
| release-soak-integrity | docs | `docs/reference.md` | rebind_shared batch 3 |
| reopen-acknowledge-command | goals engine | `cmd/sila/goals_create_update.go` | re-audited batch 2: 0.83 (6/6) |
| restart-json-envelope-and-daemon-process | CLI command surface | `cmd/sila/daemon.go` | re-audited batch 2: 0.83 (6/6) |
| retrieval-precision-guards | dependency | `go.mod` | defer |
| revision-safe-memory-writes | dependency | `go.mod` | defer |
| rule-budget-headroom-inventory | dependency | `go.mod` | defer |
| rule-budget-symlink-once | dependency | `go.mod` | defer |
| secret-redactor-upgrade | CLI command surface | `cmd/sila/gate.go` | defer |
| session-card-capture | CLI command surface | `cmd/sila/prime.go` | defer |
| session-goal-binding-and-gate-hints | other shared source | `go.work` | re-audited 0.86 (7/7) |
| session-start-unregistered-scope-honesty | dependency | `go.mod` | defer |
| sha256-file-content-drift-reconciliation | dependency | `go.mod` | defer |
| sila-daemon-event-bus | CLI command surface | `cmd/sila/daemon.go` | defer |
| sila-graph-cli-surface | CLI command surface | `cmd/sila/dispatch.go` | defer |
| sila-graph-mcp-tools | agent rules | `AGENTS.md` | defer |
| sila-restart-command | CLI command surface | `cmd/sila/daemon.go` | defer |
| skill-frontmatter-quote-safe-scalars | dependency | `go.mod` | rebind_shared batch 3 |
| skill-load-subcommand-routing-fix | dependency | `go.mod` | rebind_shared batch 3 |
| soak-harness-attribution | agent rules | `AGENTS.md` | defer |
| stale-project-registration-prune | dependency | `go.mod` | defer |
| status-feed-cache-and-poller-tagging | CLI command surface | `cmd/sila/dispatch.go` | defer |
| sweep-rubbish-live-file-safety | dependency | `go.mod` | defer |
| tighten-memory-writes-and-cards-clarity | dependency | `go.mod` | defer |
| truncation-safe-gateway-secret-redaction | other shared source | `go.work` | re-audited 0.83 (6/6) |
| trusted-commit-gate | CLI command surface | `cmd/sila/flags.go` | defer |
| typed-memory-envelope | agent rules | `AGENTS.md` | defer |
| verbatim-decision-quotes-and-stop-task-leases | other shared source | `go.work` | re-audited 0.83 (6/6) |
| verification-reconciliation | CLI command surface | `cmd/sila/dispatch.go` | defer |
| verified-only-recall | other shared source | `go.work` | re-audited 0.83 (6/6) |
| vision-triage-negation-gap | docs | `docs/reference.md` | defer |
| watch-concurrency-sqlite-busy | docs | `docs/reference.md` | defer |
| workspace-store-scope-and-rubbish-cleanup | CLI command surface | `cmd/sila/doctor.go` | defer |

## Escalated Failures (Stronger-Model Triage)

Goals that fail `sila goals audit <slug> --timeout=5m` twice during `preflight-stale-receipt-refresh-v1-2` batches are logged here without modifying Go source:

| Batch | Goal | Exit | Error Summary |
| :--- | :--- | :--- | :--- |
| 4 | public-release-preflight-green | 0 (resolved) | Fixed in PR #127 (`8eca5647`, hermetic `lstat` seam in `bwrap.go`); re-audited L3 PASS `0.86 (7/7)` |
| 7 | session-card-capture | 0 (resolved) | Fixed in PR #127 (`8eca5647`, 5m `build.sh` probe timeout in `mystery.go`); re-audited L3 PASS `0.78 (9/9)` |

