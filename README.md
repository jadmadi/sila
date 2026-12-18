# sila (صِلَة)

> **Switch AI coding agents without losing your work.**
> Local-first continuity across Claude Code, Codex, OpenCode, T3 Code, and 9 more tools — one grounded SQLite store on your machine.

[![CI](https://github.com/jadmadi/sila/actions/workflows/ci.yml/badge.svg)](https://github.com/jadmadi/sila/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go)](go.mod)
[![MCP](https://img.shields.io/badge/MCP-10--Tool%20Default-8A2BE2)](docs/mcp.md)
[![Release](https://img.shields.io/badge/Release-v1.2.4-orange)](https://github.com/jadmadi/sila/releases)

Start a task in Claude Code, switch to Codex or OpenCode mid-feature, and pick
up without re-explaining the repository, your decisions, or dead ends. Sila is a
single static Go binary that reads your existing coding tools' session stores
read-only into one local SQLite store, grounds remembered claims against files
on disk, and serves a bounded briefing over CLI and a focused 10-tool MCP
server. No cloud account, no telemetry, no CGO.

## Two-minute cross-agent handoff

```bash
# 1. Install the standalone binary (SHA-256 verified)
curl -fsSL https://raw.githubusercontent.com/jadmadi/sila/main/install.sh | sh

# 2. See what Sila can read on this machine (probe only; writes nothing)
sila sources

# 3. Index your existing sessions read-only into local SQLite
sila sync

# 4. In Agent A (e.g., Claude Code), record a decision and handoff before switching
sila memo "Keep SQLite WAL busy_timeout at 5000ms" --files=internal/store/store.go
sila handoff "Finished token parser; wire retry budget next" --open="Add retry tests"

# 5. In Agent B (e.g., Codex or OpenCode) on the same repo, get the grounded brief
sila prime

# 6. Search prior bugs, dead ends, and decisions across every tool
sila recall "token parser retry"
```

Want to inspect Sila in a throwaway sandbox before indexing your own data? Run
`sila demo` (writes nothing to your home store). `sila sync` opens every
external source read-only (`mode=ro`) and never modifies another tool's data.

## Why Sila

- **Cross-agent continuity** — handoffs, active decisions, and prior dead ends travel across tools without dumping raw transcripts.
- **Grounded recall** — claims cite repository files; stale or off-branch context is separated from active work instead of silently leading the next agent astray.
- **Cross-harness ingestion** — read-only loaders for 13 session sources, including T3 Code, Claude Code, Codex, and OpenCode.
- **Focused MCP by default** — 10 tools in the default `continuity` profile (`prime_context`, `recall`, `omni_search`, `save_memo`, `save_lesson`, `save_handoff`, `get_project_facts`, `list_goals`, `reconcile_drift`, `get_status`).
- **Local custody** — one `0600` SQLite file on your disk; core commands make zero network calls.
- **Optional governance when you want it** — goals, claims, pre-commit/pre-push gates, and project skills are available when a repo opts in, never required on day one.

## Context-aware recall

Recall packs carry a bounded task and file context into one result:

- `sila recall --task "..." --context-file path` assembles a `recall-pack/v1`.
- The same pack is available over MCP as `prime_context`.

Packs are tiered, budgeted, demote stale matches below current-branch facts, and
mark an explicit empty reason when no candidates fit.

## Install

| Method | Command |
| :--- | :--- |
| Linux & macOS | `curl -fsSL https://raw.githubusercontent.com/jadmadi/sila/main/install.sh \| sh` |
| Windows (PowerShell) | `irm https://raw.githubusercontent.com/jadmadi/sila/main/install.ps1 \| iex` |
| Go toolchain | `go install github.com/jadmadi/sila/cmd/sila@v1.2.4` |
| From source | `git clone https://github.com/jadmadi/sila.git && cd sila && ./build.sh` |
| Release assets | [GitHub Releases](https://github.com/jadmadi/sila/releases) |

The installer verifies the release metadata and SHA-256 checksum before
replacing the binary. `SILA_NO_VERIFY=1` exists for local debugging only.

## MCP

Sila exposes a native JSON-RPC 2.0 server over stdio with a 10-tool default
`continuity` profile:

```bash
claude mcp add sila -- sila mcp
# optional profiles: --profile=graph (13 tools) or --profile=full (all 90 tools)
```

The default `continuity` profile keeps the agent tool surface small and fast.
Client setup (Claude Code, Codex, OpenCode, T3 Code) and the full catalog live
in [docs/mcp.md](docs/mcp.md) and [docs/t3-code.md](docs/t3-code.md).

## Command groups

- **Core continuity** — `sila prime`, `sila handoff`, `sila recall`, `sila salam`, `sila sync`.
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
