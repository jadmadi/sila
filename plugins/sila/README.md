# Sila Plugin for Google Antigravity

![Sila Mascot](./assets/mascot.png)

Full local-first continuity suite for [Sila](https://github.com/jadmadi/sila) inside Google Antigravity, powered natively by `sila mcp --ui` (`sila_core`).

## Prerequisite

Install the `sila` CLI binary on your machine:

```bash
curl -fsSL https://raw.githubusercontent.com/jadmadi/sila/main/install.sh | sh
```

## Included components

- Native MCP App Command Center (`sila mcp --ui`, `aux_pane` + `global`):
  - Goals tab: live task checklists, Claim/Release/Note/Create/Archive actions, dependency flow graph, Certification & Audit receipt viewer (L0-L4) with 31-persona squad recommender, background chat launch (`target: new`), and All-Projects Portfolio view.
  - Handoffs tab: bounded open handoffs across all projects, Approval Desk (one-click Approve/Reject), Decision Log (`D#`) & MADR ADRs, 13-harness activity matrix, and opt-in Cloudflare D1 Edge Inbox.
  - Memory tab: active recall + omni-search with thumbs-up/down relevance feedback, quick Memo/Lesson capture, 24h reversible archive/restore, redacted Claude/Codex/Grok import, Knowledge Graph Doctor, SHA-256 Fact Drift explorer, and topbar Privacy Pause toggle.
  - Gates tab: Pre-Commit, Scoped (`-race`), Scar Tissue, Report Card, Rule Drift & Skill Bloat, repo-only safe cache clean, read-only Fleet & Upstream MCP toggles, and local SLSA Skills browser with prompt-injection sentry.
- Inline chat receipt cards: `show_recall_card`, `show_blast_radius_card`, `show_gate_card`, and `show_handoff_card`.
- Bundled lifecycle hooks (`hooks.json`): 6 native Antigravity events (`SessionStart`, `PreInvocation`, `PostInvocation`, `PreToolUse`, `PostToolUse`, `Stop`) running `sila hook <event> --json`.
- Bundled agents (4): `sila-auditor` (read-only Mystery Auditor), `sila-planner`, `sila-archaeologist` (read-only `flash`), and `sila-skill-author`.
- Bundled skills (7): `/sila`, `/sila-goals`, `/sila-handoff`, `/sila-recall`, `/sila-standup`, `/sila-blast-radius`, `/sila-doctor`.
- Bundled rules (2): lean `rules/AGENTS.md` plus glob-scoped `rules/sila-goals.md` (`goals/**/*.md, goals/**/work-package.json`).
- Bundled sidecar: `sila-sync` scheduled every 30 minutes to keep local `sila.db` fresh across all 13 harnesses.

## Author

- Jad Madi: https://jadmadi.net
- X: https://x.com/jadmadi
- Repository: https://github.com/jadmadi/sila
