# Cloud assignment for the full Sila resumption program

> **Reconciled against `main` (`v1.2.8` / `b2eb900`):** 18 of the 21 planned
> resumption goals (`563`–`575`, `579`–`583`) have already landed on `main`
> across PRs `#46`, `#53`–`#66`, and `#78`–`#84`, and are archived in
> `goals/GOALS_LOG.md`. See [docs/resume-sprint.md](../docs/resume-sprint.md)
> for the live sprint status. Only the **3 live-gate goals** remain pending:
>
> - **`577` (`resume-developer-pilot`)** — `T-001` signed off in `#78`; `T-002` awaits 10 real external developers (`0/10`).
> - **`576` (`resume-paired-trial`)** — manifest refrozen in `#83`; awaits owner spend approval + live paid 4-arm runs (`0/120`).
> - **`578` (`resume-investment-decision`)** — blocked on `576` and `577` (fail-closed `inconclusive`).

Work through the remaining eligible goals in this assignment. Implement the
eligible work, collect evidence and keep going after the first goal.
You own execution and handoff. An independent reviewer owns acceptance.

The user gives Claude Code a task once. Codex continues it, changes the
plan after a failed attempt and leaves an updated handoff. OpenCode hears
only “Continue”, checks the evidence, finishes and verifies the change.
A fourth read finds no open work. Keep one binary and one local store.
The basic workflow must work without mandatory goals, gates or a service.

## Start from the assigned checkout

Use `jadmadi/sila` on GitHub. The planning branch is
`docs/resume-program`. Start a fresh implementation branch from its tip,
or use the cloud platform's assigned feature branch containing that tip.
On resumption, keep the existing implementation commits. Do not reset
the checkout, overwrite someone else's work or switch to a bare dev base.
Read [AGENTS.md](../AGENTS.md) and [the program](resume-program.md).
Run from the repository root.

```sh
git rev-parse --show-toplevel
git status -sb
git remote get-url origin
git remote get-url --push --all origin
git rev-parse HEAD
git log -1 --format='%H %s' -- goals/resume-cloud.md
```

Record the starting SHA and branch. Check the owner and project against
the cloud assignment. A proxy URL alone cannot prove the destination.
If no trusted checkout identity or goal files are available, report the
problem before editing. Never publish to an unverified destination.

Use the Go toolchain in [go.mod](../go.mod) and the checked-out CLI.
Use a fresh temporary directory outside the repository for tooling.
Keep it for this run. Use a separate isolated home and database for each
fixture except where a card explicitly requires shared state.

```sh
export SILA_GOALS_ROOT="$(git rev-parse --show-toplevel)"
run_dir="$(mktemp -d)"
export SILA_DB="$run_dir/agent.db"
export PATH="$run_dir:$PATH"
go version
CGO_ENABLED=0 go build -o "$run_dir/sila" ./cmd/sila
sila goals --no-sync --json
sila goals ready --json
sila goals readiness resume-paired-trial --json
sila goals packet resume-paired-trial T-001 --json
```

Stop the affected step on command failure. Never fall back to an unrelated
installed binary. Verify that the reported goals root is this checkout's
`goals/`. Rebuild after CLI changes. Do not import a developer's history,
sync external stores, install global hooks or change global configuration.
A local claim in a cloud clone cannot exclude another clone. Check the
assignment and existing claims before editing shared files.

## Work queue (live goals)

Each name below expands to `goals/resume-NAME/`. Task numbers expand to
`T-001`, `T-002` and so on inside that goal. Run each row left to right.
The [execution map](resume-program.md#execution-map) links every active card.
The order breaks ties between ready goals. Only the listed dependencies,
task contracts, review requirements and required inputs gate execution.
Skip a blocked row and scan the rest.

| ID  | Name                | Tasks | Prior live goals | Gate |
| --- | ------------------- | ----- | ---------------- | ---- |
| 577 | developer-pilot     | 1 2   | none (573, 564 shipped) | `T-001` signed off; `T-002` awaits 10 external developers (`0/10`) |
| 576 | paired-trial        | 1     | none (575, 564, 567, 566, 570 shipped) | Manifest refrozen; awaits spend approval + 120 live runs (`0/120`) |
| 578 | investment-decision | 1     | 576 577 (563, 569, 571, 580, 583 shipped) | Blocked on 576 and 577 (fail-closed `inconclusive`) |

### Historical reference (shipped & archived)

The 18 engineering and offline-evidence goals below have already landed on
`main` and are archived in [GOALS_LOG.md](GOALS_LOG.md) and tracked in
[docs/resume-sprint.md](../docs/resume-sprint.md). Do not dispatch them as
open queue items.

| ID  | Name               | Tasks   | Prior goals          | Status   |
| --- | ------------------ | ------- | -------------------- | -------- |
| 581 | switch-freshness   | 1       | none                 | archived |
| 568 | latency-baseline   | 1       | none                 | archived |
| 566 | root-fixtures      | 1       | none                 | archived |
| 564 | trust-next         | 1 2     | none                 | archived |
| 582 | switch-contract    | 1 2     | 581 564              | archived |
| 565 | ready-parity       | 1 2     | 564                  | archived |
| 567 | bounded-payload    | 1       | none                 | archived |
| 569 | single-scan        | 1 2     | 568 565 567 564      | archived |
| 573 | first-five-minutes | 1       | none                 | archived |
| 570 | adoption-labels    | 1       | none                 | archived |
| 579 | component-map      | 1       | none                 | archived |
| 580 | component-replay   | 1       | 579 568              | archived |
| 571 | receipt-cost       | 1       | none                 | archived |
| 572 | receipt-reuse      | 1       | 571                  | archived |
| 574 | study-protocol     | 1 2     | none                 | archived |
| 575 | study-runner       | 1 2 3 4 | 574                  | archived |
| 563 | focus-window       | 1       | none                 | archived |
| 583 | switch-proof       | 1       | 582                  | archived |

## Execute one card at a time

1. Read the goal's `goal.md`, `facts.md`, `plan.md`, `work-package.json`, `spec-review.json` and the current card in `tasks/`. Read the named source files. Check the goal dependencies and task `depends_on` against the queue. The package and cards define scope and acceptance. Report disagreements before editing the affected code.
2. Repeat the board, readiness and packet commands with the actual slug and task ID. Check predecessor evidence on the current candidate. A ready packet, planner review, commit or status label alone cannot unlock work. Use the [claim workflow](README.md) with your own agent identity. Respect existing claims and file conflicts.
3. Inspect the actual behavior before editing. Pin each failure to a named case. For regression work add the specified tests first and record the failing observation. If upstream already meets a case, show the evidence, retain useful coverage and avoid redundant changes. Never manufacture a failure.
4. Limit each task to its listed edit and create paths. Keep the public interfaces, privacy boundaries and compatibility rules. Use synthetic data and offline checks. No new dependencies or unrelated refactors. Serialize changes to shared files. Recheck interfaces after every predecessor. Route required release notes and mirrored changelog changes through a separately scoped integration change before PR submission.
5. Run every named case and additional command from the card. Include negative cases, exact exits and observable results. Check named tests actually ran. For manual work, record a dated verdict against each criterion. File presence proves only that the file exists. Follow the [repository checks](../AGENTS.md#required-local-checks) on the integrated candidate before PR submission.
6. Keep reviewable commits with goal and task identity. Follow the repository's goal-reference convention for completed goal work. Avoid premature status changes from partial commits. Preserve failed observations. Return a `sila/task-result/v1` result per card with the actual candidate and evidence. Never edit acceptance records to unblock yourself.
7. Request independent review through the assigned review process. Record the reviewer's identity and revision. A planner self-review covers the specification only. Apply targeted corrections and repeat affected checks. Recompute eligibility after every task, review or change of candidate. Continue independent work while reviews are pending.

## Preserve the important distinctions

- 581 must distinguish a duplicate close from a second session with identical text at the same commit. The retry keeps its ID. The new session becomes latest on its branch. Protect human handoffs, ownership and other branches.
- 568 captures the baseline before optimization. Keep the SHA, fixture sizes, environment and raw observations comparable. 566 isolates repository discovery from ancestor markers. Use fresh roots for both.
- 564, 565 and 567 overlap upstream work at `947781f`. Preserve card expiry, stale filtering, read-only scans, the existing audit count and budget pruning. Check memo fallback, missing provenance, ready slug membership and final serialized bytes. Compare actual outputs across consumers. The original snapshots at `38f719a` are historical.
- 582 must exercise both transport directions with fresh processes. Check the failed approach, changed decision, dirty files, next action and final closure. Include interrupted sessions, stale records and wrong branches. Stop unsafe actions when evidence is missing. Isolated clients establish transport behavior only.
- 569 shares a snapshot within one request. Keep errors and cancellation visible. 573 distinguishes a built-in demo from an actual connection. 570 keeps scripted, simulated and observed results separate.
- 579 and 580 trace producers and consumers before measuring omissions. Preserve production safeguards. 571 measures verification costs. 572 stays in shadow mode. Never reuse a failed result or weaken a release check.

## Decisions and live work

Check for missing inputs at the start and report them together. Continue
other work. This assignment authorizes no spending, recruitment, external
messages, publication of study data or changes to release policy.

- 563 requires a signed, dated maintainer decision. Keep the 60-day pause proposed until then. A decline is a valid decision. Do not delay independent engineering for the calendar.
- 574 needs five approved repositories and six real cases per repository. Freeze cases, scoring and exclusions before outcomes. Without these inputs, report the missing approvals. Do not substitute fake cases to unlock 575.
- 575 builds the offline runner, scorer, opt-in driver and portable control in order. Keep provider calls disabled. Compare repository alone, Markdown, skill plus hooks, and the same triggers with Sila. Keep the portable control independent of Sila.
- 577 can prepare the pilot guide once its prerequisites clear. Hold participant activity for consent, recruitment authority and a real observation window. Never simulate seven-day reuse.
- 583 is the first live product milestone once authorized. Require five real three-agent journeys, ten correct first actions, five accepted changes and zero developer recaps. A wrong-branch edit or leaked context stops the trial.
- 576 requires the frozen protocol, approved access, explicit cost ceiling and blinded review for 120 continuations. Do not initiate provider traffic on the strength of this prompt.
- 578 waits for all seven inputs. Bind conclusions to measured revisions, include failures and uncertainty, and distinguish controlled results from voluntary use. Never fill gaps with projections.

## Resume and return

After each card, update the cloud task handoff outside the tracked source
tree. Carry it into the next session with the implementation branch.
Keep the ledger free of private data. On restart compare the actual Git
state, receipts, claims and current board before choosing the next card.

For each task record goal slug, task ID, status, base and candidate SHAs,
changed paths, acceptance IDs, commands, exits, expected and observed
results, evidence locations, reviewer, blockers and next safe action.
Use the repository schema for machine results. Keep program notes separate.

After two repeated failures of the same approach, preserve the evidence
and return that issue to the planner. For a missing decision, stale
contract, unavailable tool, denied permission or file conflict, identify
the smallest change needed to resume. Block only affected work and its
dependents. Never bypass a gate or wait idle for a human.

Finish when every row has a disposition and no eligible work remains,
or checkpoint before the cloud session limit. Leave the implementation
on the assigned feature branch. Use the platform's authorized delivery
flow. Never merge, tag, release or push to a protected branch.

Return the branch and SHA, a summary for all 21 goals, per-task receipts,
remaining risks, pending independent reviews and owner decisions. Separate
accepted work, ready_for_review, blocked work and work still queued.
Name the next eligible task or the exact event that will unblock it.
