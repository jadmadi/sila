# Sila Plugin for Google Antigravity

![Sila Mascot](./assets/mascot.png)

Cross-Harness Continuity Engine for [Sila](https://github.com/jadmadi/sila) inside Google Antigravity, powered natively by `sila mcp --ui` (`sila_core`).

## Zero-install bootstrap

The plugin bundles `scripts/launch.mjs` running on Antigravity's built-in `node`:
it uses your local `sila` binary on `PATH` when present, or automatically downloads
the version-matched GitHub Release binary into `${PLUGIN_DATA}/bin` with SHA-256
verification against `checksums.txt` across macOS, Linux, and Windows.

To also install the `sila` CLI directly in your shell:

```bash
curl -fsSL https://raw.githubusercontent.com/jadmadi/sila/main/install.sh | sh
```

## Included components

- Native MCP App (`sila mcp --ui`, titled `Sila` in side pane and left sidebar, with `hideFloatingComposer: true` and `tabKey: "resourceUri"`):
  - Goals tab: live task checklists, active-session auto-detection, safe Undo toast and 2-step confirms, dependency flow graph, Certification & Audit receipt viewer (L0-L4) with 31-persona squad recommender, background chat launch (`target: new`), and All-Projects Portfolio view.
  - Handoffs tab: bounded open handoffs across all projects, Approval Desk (one-click Approve/Reject), Decision Log (`D#`) & MADR ADRs, 13-harness activity matrix, and opt-in Cloudflare D1 Edge Inbox.
  - Memory tab: active recall + omni-search with relevance feedback, quick Memo/Lesson capture, 24h reversible archive/restore, redacted Claude/Codex/Grok import, Knowledge Graph Doctor, SHA-256 Fact Drift explorer, and topbar Privacy Pause toggle.
  - Gates tab: Pre-Commit, Scoped (`-race`), Scar Tissue, Report Card, Rule Drift & Skill Bloat, repo-only safe cache clean, Fleet & Upstream MCP toggles, and local SLSA Skills browser with prompt-injection sentry.
- Custom file viewer & editor (`open_sila_file`, `ui://sila/file.html`): opens `.sila` and `.silagraph` files in a host-themed visual inspector and read/write JSON editor (`com.google.antigravity/resources/write`).
- Inline chat receipt cards (`ui://sila/card.html`, `scrollable: false`): `show_recall_card`, `show_blast_radius_card`, `show_gate_card`, and `show_handoff_card`.
- Tuned MCP config (`mcp_config.json`): zero-install `scripts/launch.mjs`, `${PLUGIN_DATA}` wiring, 300s timeout, `eager: true` on 4 hot tools (`prime_context`, `recall`, `open_goals_board`, `show_blast_radius_card`), legacy `_meta["ui/resourceUri"]` compatibility, automatic `io.modelcontextprotocol/ui` capability detection, live `Bind` workspace handshake (`ui_wait_bind`), and cancellable async gate jobs (`ui_start_gate_job` / `ui_gate_job_status`).
- Smart lifecycle hooks (`hooks.json`): 6 native Antigravity events (`SessionStart`, `PreInvocation`, `PostInvocation`, `PreToolUse`, `PostToolUse`, `Stop`) with `auto_approve` on safe read-only `sila` queries, `force_ask` on destructive shell commands, `PostToolUse` secret redaction and in-band `[Sila Recall]` error nudges via `overwriteResult`, and loop-safe `Stop` continuation guards.
- Bundled agents (4) with preloaded companion skills: `sila-auditor` (Mystery Auditor with sandboxed `run_command`), `sila-planner`, `sila-archaeologist` (read-only `flash`), and `sila-skill-author`.
- Bundled skills (7): `/sila`, `/sila-goals`, `/sila-handoff`, `/sila-recall`, `/sila-standup` (`disable-model-invocation: true`), `/sila-blast-radius`, `/sila-doctor` (`disable-model-invocation: true`), plus `skills/sila/references/hook-matrix.md`.
- Bundled rules (4) covering all Antigravity trigger modes: `rules/AGENTS.md` (`always_on`), `rules/sila-goals.md` (`glob`), `rules/sila-safety.md` (`model_decision`), and `rules/sila-release.md` (`manual`, invoke with `@sila-release`).
- Bundled sidecars (2): `sila-sync` (30m 13-harness session sync) and `sila-daily-brief` (weekday 9am `agentapi` read-only standup & drift brief that auto-detects active projects from `sila.db` with scoped read-only `agent_permissions`).
- Portable bundle: see sibling `plugins/sila-portable/` for the Agent Plugins 1.1.0 distribution (`mcp.json`, `com.google.antigravity/mcp_config.json` overlay, and portable `hooks.json`).

## Remote Agents & Mobile (Cloudflare Edge MCP)

To use Sila in Antigravity Remote Agents or Antigravity Mobile (where local stdio binaries do not exist), connect your deployed `sila-edge-bridge` Cloudflare Worker (`https://<your-worker>/mcp`) as a remote Streamable HTTP MCP server with automatic OAuth 2.1 DCR/PKCE.

## Author

- Jad Madi (X): https://x.com/jadmadi
- Repository: https://github.com/jadmadi/sila
