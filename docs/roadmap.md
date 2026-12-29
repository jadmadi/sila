# Public Roadmap

This page is the public product view of shipped capabilities, near-term
priorities, and explicit non-goals. Detailed verification rules and local test
receipts live in [docs/verification.md](verification.md).

## Shipped

- **Local continuity** — session ingestion, `sila prime`, handoffs, recall,
  source-aware search, and transcript expansion.
- **Cross-harness bridge** — read-only loaders for 13 AI coding harnesses plus
  Git (14 sources in `internal/loaders/registry.go`); rule projection into
  harness-native instruction files (`internal/agents/targets.go`).
- **Native MCP** — stdio JSON-RPC server with 10-tool `continuity`, 13-tool
  `graph`, and 91-tool `full` profiles (`internal/mcp/tools_core.go`), plus 34
  opt-in static upstream catalog tools across 8 servers
  (`internal/mcp/upstream_catalog.go`).
- **Grounded memory** — memos, lessons, cases, claims, file-reference grounding,
  drift reconciliation, and provenance.
- **Typed memory envelope (`sila/memory/v1`)** — strict typed record with
  assertions, evidence references, confidence, scope, validity, and
  supersession, bridged to the local fact store (`internal/store/memory.go`,
  `internal/store/memory_schema.go`, `cmd/sila/memory.go`).
- **Context-aware recall pack** — ranks recall by task, files in play, branch,
  HEAD, and symbols; returns a bounded pack that can be empty
  (`internal/dream/recall.go`, `internal/dream/pack.go`,
  `internal/mcp/tools_core.go`).
- **Pre-tool recall gate** — opt-in, deny-once pre-tool nudge that ensures
  memory checks happen before the first mutation without blocking reads or
  trapping retries (`internal/loaders/preflight_gate.go`,
  `internal/config/config.go`).
- **Retrieval-bound relevance feedback** — `helped`, `verified`,
  `less_important`, `irrelevant`, and `wrong` signals bound to a recall
  `retrieval_id` that adjust ranking inside a memory's authority tier without
  changing memory content (`internal/store/memory_feedback.go`,
  `internal/store/memory_feedback_schema.go`).
- **Reversible archive and restore** — reversible memory lifecycle with explicit
  authority, a 24-hour undo window, and an append-only hash-linked audit chain,
  with no hard delete (`internal/store/memory_lifecycle.go`,
  `internal/store/memory_lifecycle_schema.go`).
- **Import existing agent memory (`sila import`)** — deterministic, local,
  redacted import of durable memory files from Claude Code, Codex, and Grok;
  instruction files are never imported as memory (`internal/importmem/import.go`,
  `internal/importmem/discover.go`, `internal/importmem/parse.go`,
  `internal/importmem/redact.go`, `cmd/sila/import.go`).
- **Governance** — goal packages, claim leases, task contracts, acceptance
  packets, quality gates, and audits.
- **Project skill governor** — catalog assessment, atomic apply, rollback, and
  on-demand MCP skill loading.
- **Operational hygiene** — doctor/repair, backups, storage reporting, and
  multi-toolchain cache cleanup.
- **Optional edge mailbox** — Cloudflare D1 intake/drain, disabled by default.

## Next

- **MCP Apps interactive UI (`sila mcp --ui`) and Antigravity plugin packaging**
  — opt-in interactive UI resources on top of the existing MCP server plus
  standalone plugin packaging, preserving the default 10-tool `continuity`
  schema contract.
- **CI and release hardening** — race suite, coverage, secret scanning, CodeQL,
  dependency updates, checksummed release assets, and install smoke tests.

## Exploring

- More harness adapters where the upstream store exposes stable timestamps and
  assistant output.
- Optional local embeddings or a pluggable reranker, without making a cloud
  provider mandatory.
- Richer agent-to-agent handoff contracts for multi-agent worktrees.
- A public benchmark harness that measures continuity outcomes on real tasks.

## Out of scope

- A hosted memory service or mandatory cloud account.
- Replacing source tools' own memory or instruction systems.
- Telemetry, analytics SDKs, or background phone-home behavior.
- Silent writes to another tool's store.
- Prompt-injection “memory” that treats retrieved text as instructions.

Roadmap items are directional, not release commitments. The README and
[docs/verification.md](verification.md) describe what is shipped and verified.
