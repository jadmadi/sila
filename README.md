# sila (صِلَة)

> **Switch coding agents without losing your place.**
> Local-first continuity across Claude Code, Codex, OpenCode, T3 Code, and 9 more tools — one grounded SQLite store on your machine.

[![CI](https://github.com/jadmadi/sila/actions/workflows/ci.yml/badge.svg)](https://github.com/jadmadi/sila/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go)](go.mod)
[![MCP](https://img.shields.io/badge/MCP-10--Tool%20Default-8A2BE2)](docs/mcp.md)
[![Release](https://img.shields.io/badge/Release-v1.2.8-orange)](https://github.com/jadmadi/sila/releases)

Start a task in Claude Code, switch to Codex or OpenCode mid-feature, and pick
up without re-explaining the repository, your decisions, or dead ends. Sila is a
single static Go binary with no cloud account, no telemetry, and no CGO.

**Where history lives and what Sila reads:** Your continuity store is a single
`0600` SQLite database on your own machine (`~/.local/share/sila/sila.db`, or
`$XDG_DATA_HOME/sila/sila.db`). Nothing is indexed until you ask: `sila sources`
only probes what tools exist on disk, `sila demo` runs against an offline
throwaway fixture, and opt-in `sila sync` opens external tool session stores
strictly read-only (`mode=ro`) without modifying another tool's data.

## Quickstart

See verifiable continuity before consenting to index any personal logs:

```bash
# 1. Install the standalone binary (SHA-256 verified)
curl -fsSL https://raw.githubusercontent.com/jadmadi/sila/main/install.sh | sh

# 2. Inspect what Sila can read on this machine (probe only; writes nothing)
sila sources

# 3. Run the built-in offline fixture walkthrough (writes nothing to your home store)
sila demo
```

### Simulated fixture example (`sila demo`)

> **Simulated fixture output:** `sila demo` builds an isolated temporary
> repository (`atlas-web`) to demonstrate the flow offline. It does **not**
> connect to a live coding harness, read personal logs, or claim observed
> productivity gains on your codebase.

From that simulated `atlas-web` fixture, a reader can inspect one concrete
decision, its cited source file, and the next action without adopting the rest
of the workflow:

- **Decision / lesson:** `Key every payment write on (order_id, provider_event_id)` (composite idempotency key)
- **Cited source:** `src/payments/checkout.go` (grounded alongside `docs/deploy.md`)
- **Next action (handoff from `@devin`):** `Payment idempotency patch merged to staging; refund...` (Goal `"Idempotent Payment Webhooks"`)

### Reuse one real decision across two coding agents

Once you want continuity in a real repository, keep the built-in `sila demo`
fixture separate from `sila connect demo`. Unlike `sila demo`, `sila connect demo`
opens your real local SQLite store for the current repository and requires a
recorded handoff:

- **Before a handoff exists:** `sila connect demo` exits with code **3**
  (`no handoff yet: run sila handoff "<summary>" first`) instead of fabricating
  a live connection.
- **After recording a handoff:** Agent A writes the decision and open item, and
  Agent B (or `sila connect demo` / `sila prime` / MCP `prime_context`) picks it
  up directly from the local store:

```bash
# In your initialized Git repository (Agent A):
sila handoff "Use the local adapter" --open="Run adapter tests"

# Preview the exact prime_context payload the next harness will receive (exits 0):
sila connect demo

# In Agent B on the same repository, load the bounded briefing:
sila prime
```

Optional durable memory writes follow the same grounded pattern:

```bash
sila memo "Keep SQLite WAL busy_timeout at 5000ms" --files=internal/store/store.go
sila recall "SQLite WAL busy_timeout"
```

### Empty state, opt-in ingestion scope, and recovery

- **Empty state:** On a clean machine with no installed harnesses and no prior
  store, `sila sources` reports `0 indexed by sila`, `sila connect list` lists
  unconfigured harnesses as `unavailable` without creating config files, and
  `sila connect demo` exits `3` until you save a handoff.
- **Opt-in ingestion scope:** Preview before indexing with
  `sila sync --dry-run --project=.`, scope ingestion to just the current
  repository with `sila sync --project=.`, or opt into indexing all detected
  local sources with `sila sync`. External session stores are always opened
  read-only (`mode=ro`).
- **Recovery:** Run `sila connect verify <harness>` to check MCP wiring (it
  exits non-zero with the exact `sila connect add <harness>` command when
  unconfigured), `sila doctor` to inspect store health, and
  `sila handoff "<summary>"` when a repository has no active handoff yet.

## Why Sila

- **Cross-agent continuity** — handoffs, active decisions, and prior dead ends travel across tools without dumping raw transcripts.
- **Grounded recall** — claims cite repository files; stale or off-branch context is separated from active work instead of silently leading the next agent astray.
- **Cross-harness ingestion** — read-only loaders for 13 session sources, including T3 Code, Claude Code, Codex, and OpenCode.
- **Focused MCP by default** — 10 tools in the default `continuity` profile (`prime_context`, `recall`, `omni_search`, `save_memo`, `save_lesson`, `save_handoff`, `get_project_facts`, `list_goals`, `reconcile_drift`, `get_status`).
- **Local custody** — one `0600` SQLite file on your disk; core commands make zero network calls.
- **Progressive discovery** — start with handoff and recall; adopt optional governance only if and when a repository needs it.

## Install

| Method | Command |
| :--- | :--- |
| Linux & macOS | `curl -fsSL https://raw.githubusercontent.com/jadmadi/sila/main/install.sh \| sh` |
| Windows (PowerShell) | `irm https://raw.githubusercontent.com/jadmadi/sila/main/install.ps1 \| iex` |
| Go toolchain | `go install github.com/jadmadi/sila/cmd/sila@v1.2.8` |
| From source | `git clone https://github.com/jadmadi/sila.git && cd sila && ./build.sh` |
| Release assets | [GitHub Releases](https://github.com/jadmadi/sila/releases) |

The installer verifies the release metadata and SHA-256 checksum before
replacing the binary. `SILA_NO_VERIFY=1` exists for local debugging only.

## MCP

Sila exposes a native JSON-RPC 2.0 server over stdio with a 10-tool default
`continuity` profile:

```bash
claude mcp add sila -- sila mcp
# or register supported harnesses via: sila connect add codex | opencode | cursor | zed
# optional profiles: --profile=graph (13 tools) or --profile=full (all 91 tools)
```

The default `continuity` profile keeps the agent tool surface small and fast.
Client setup (Claude Code, Codex, OpenCode, T3 Code) and the full catalog live
in [docs/mcp.md](docs/mcp.md) and [docs/t3-code.md](docs/t3-code.md).

## Optional next steps (after continuity works)

None of the following are required on day one, and running the quickstart
installs no hooks and modifies no repository files. When a repository opts in
(and in managed repositories with existing safeguards, those safeguards remain
preserved):

- **Evidence & claim grounding:** `sila facts verify` checks whether cited files still exist and flags stale claims.
- **Structured goals:** `sila goals` tracks multi-step work packages and ready dependencies without requiring an external tracker.
- **Collaborative ownership:** `sila goals claim <slug>` coordinates active work across parallel agents and worktrees.
- **Opt-in quality gates:** `sila gate` (and opt-in `--pre-commit` / `--pre-push` hooks) enforces local verification checks only when explicitly enabled.

## Context-aware recall

Recall packs carry a bounded task and file context into one result:

- `sila recall --task "..." --context-file path` assembles a `recall-pack/v1`.
- The same pack is available over MCP as `prime_context`.

Packs are tiered, budgeted, demote stale matches below current-branch facts, and
mark an explicit empty reason when no candidates fit.

## Command groups

- **Core continuity** — `sila sources`, `sila demo`, `sila handoff`, `sila prime`, `sila recall`, `sila connect`, `sila sync`, `sila salam`. Handoff cleanup is built in: `sila handoff list --all-projects`, `sila handoff resolve --all`, and `sila handoff prune`.
- **Memory** — `sila memo`, `sila lesson`, `sila case`, `sila facts verify`, `sila search`.
- **Optional governance** — `sila goals`, `sila gate` (opt-in pre-commit/pre-push checks), `sila audit`.
- **Rules & skills** — `sila agents sync`, `sila skill assess|preview|apply|remove`, `sila install`.
- **Hygiene & optional edge** — `sila doctor`, `sila backup`, `sila clean`, `sila restart`, `sila cloud`.

The complete command reference is [docs/reference.md](docs/reference.md).

## Two ways to run Sila

Sila supports two first-class syntaxes backed by the same execution contracts,
JSON envelopes, exit codes, and stream discipline (catalog version `1.0.0`):

1. **Canonical syntax** — `sila <command> [subcommand] [flags]`. Stable for
   scripts, CI, hooks, and agent tool calls. Canonical commands always win
   (`canonical-first`).
2. **Conversational phrase syntax** — `sila <phrase...>` or
   `sila do "<phrase>"`. Deterministic grammar-lowered phrases with zero LLM
   calls.

### Choosing a syntax

| Syntax | Recommended use |
| :--- | :--- |
| `sila memo "<directive>"` | Scripts, hooks, CI, documentation |
| `sila save memo "<directive>"` | Interactive convenience |
| `sila do "sync rules"` | Explicit phrase when the first word overlaps a command |
| `sila ccli explain <phrase...>` | Inspect token classes, tier, safety, canonical argv |

Disable auto-rewrite per command with `--no-ccli`, globally with
`SILA_CCLI=off`, or for specific leading verbs with
`SILA_CCLI_DENYLIST="save,drop"`.

## Supported session sources

Sila ingests 13 sources read-only and detects additional tools without indexing them:

| Ingested | Detected only |
| :--- | :--- |
| T3 Code, Claude Code, Codex, OpenCode, MiMoCode, Devin, Command Code, Codewhale, Antigravity, ZCode, Muse, Zed, Git | Cursor, Grok CLI, Droid |

Session formats are reverse-engineered and can change without notice. Run
`sila sources` for the live status on your machine, and see
[docs/harness-capability-matrix.md](docs/harness-capability-matrix.md) for
lifecycle hooks and trust rules.

## Verification and limits

Sila separates implementation from verification. The local suite is the release
gate; hosted model quality, live harness behavior, and production-scale
performance are not claimed unless separately measured.

- [Verification status](docs/verification.md)
- [Cross-agent resume contract](docs/resume-switch.md)
- [Session-start latency baseline](docs/resume-latency.md)
- [Public roadmap](docs/roadmap.md)
- [Architecture and settled decisions](docs/architecture.md)
- [Data sovereignty covenant](docs/covenant.md)

## Security and privacy

- Source tool databases are opened read-only (`mode=ro`).
- The store is a `0600` SQLite file you own.
- Core commands make no network request.
- Optional assistance and web commands require explicit configuration/consent.
- Report vulnerabilities privately via [SECURITY.md](SECURITY.md).

Read the full [privacy and security boundaries](docs/covenant.md).

## Documentation

| Document | Purpose |
| :--- | :--- |
| [docs/reference.md](docs/reference.md) | Command and feature reference |
| [docs/mcp.md](docs/mcp.md) | MCP client setup and tool catalog |
| [docs/resume-switch.md](docs/resume-switch.md) | Minimal cross-agent handoff contract |
| [docs/resume-latency.md](docs/resume-latency.md) | Repeatable local start latency benchmark |
| [docs/architecture.md](docs/architecture.md) | Architecture and decisions |
| [docs/verification.md](docs/verification.md) | What is and is not verified |
| [docs/roadmap.md](docs/roadmap.md) | Public roadmap |
| [docs/harness-capability-matrix.md](docs/harness-capability-matrix.md) | Harness support matrix |
| [CONTRIBUTING.md](CONTRIBUTING.md) | Development and review workflow |
| [SUPPORT.md](SUPPORT.md) | Where to ask for help |

## Contributing

Contributions are welcome. Start with [CONTRIBUTING.md](CONTRIBUTING.md), run
`go test -race ./...`, and read [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md).
Security reports should follow [SECURITY.md](SECURITY.md), not public issues.

## License

MIT License — Copyright (c) 2026 Jad Madi. See [LICENSE](LICENSE).

Conceived and built by [Jad Madi](https://github.com/jadmadi).

- Blog: [jadmadi.net](https://jadmadi.net)
- X: [@jadmadi](https://x.com/jadmadi)
- Support: [paypal.me/madise](https://paypal.me/madise)
