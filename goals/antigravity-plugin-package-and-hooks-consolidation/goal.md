# Goal: Package canonical Antigravity plugin in cli/plugins/sila/ with consolidated hooks, skills, agents, and CI gate

## Goal Description
Create the canonical, Marketplace-ready Antigravity plugin bundle inside `cli/plugins/sila/` pointing `mcp_config.json` directly at `sila mcp --ui` (retiring the temporary external `sila-ui-mcp` binary), bundling 7 skills, 4 custom agents, 2 rules, 6 native hooks, the 30-minute `sila-sync` sidecar, 512x512 logo + mascot assets, hook-deduplication support in `sila install`, and a CI validation step.

## Context
- Repository / cwd: `/mnt/Jad/github/lab/sila/cli`
- Why: Once `sila mcp --ui` embeds all MCP App views and tools (`579`..`584`), distributing the Antigravity plugin from `cli/plugins/sila/` gives one single source of truth, eliminates the standalone 4.5 MiB prototype binary, consolidates Sila's 6 Antigravity lifecycle hooks without double-firing, and prepares the plugin for `agy plugin install` and Antigravity Marketplace submission.
- Ordering note: final consolidation step after `plugin-ui-slsa-skills-and-edge-inbox` completes the native UI chain.

## Dependencies & Execution Order
- **Mode**: Dependent
- **Depends On**: plugin-ui-slsa-skills-and-edge-inbox
- **Sequence**: 585
- **Shape**: ship
- **Tier**: roadmap
- **Memory Protocol**: required

## Files to Touch
- plugins/sila/plugin.json
- plugins/sila/mcp_config.json
- plugins/sila/hooks.json
- plugins/sila/README.md
- plugins/sila/assets/logo.png
- plugins/sila/assets/mascot.png
- plugins/sila/skills/
- plugins/sila/agents/
- plugins/sila/rules/
- plugins/sila/sidecars/sila-sync/sidecar.json
- cmd/sila/install.go
- cmd/sila/install_hygiene_test.go

## Fixed Architecture & Contents
1. `plugins/sila/plugin.json`:
   - Conforms strictly to `https://antigravity.google/schemas/v1/plugin.json` (`additionalProperties: false`):
     - `name: "sila"`, `displayName: "Sila"`, `version` synced with `project.jsonc`, `description` (120-160 chars), `logo: "assets/logo.png"`, `suggestedPrompts` (3 items), `author: { "name": "Jad Madi", "url": "https://jadmadi.net" }`, `homepage: "https://github.com/jadmadi/sila"`, `repository: "https://github.com/jadmadi/sila"`, `license: "MIT"`, `keywords`.
2. `plugins/sila/mcp_config.json`:
   - Points directly to `sila` binary (`"command": "sila"`, `"args": ["mcp", "--ui"]`) under server key `"core"` (namespaced `sila_core` in Antigravity).
3. `plugins/sila/hooks.json`:
   - Bundles the 6 native Antigravity lifecycle hooks (`SessionStart`, `PreInvocation`, `PostInvocation`, `PreToolUse` with `matcher: "*"`, `PostToolUse` with `matcher: "*"`, `Stop`) running `sila hook <event> --json`.
4. `plugins/sila/skills/` (7 skills, each matching folder name):
   - `sila`, `sila-goals`, `sila-handoff`, `sila-recall`, `sila-standup`, `sila-blast-radius`, `sila-doctor`.
5. `plugins/sila/agents/` (4 agents):
   - `sila-auditor.md` (read-only Mystery Auditor), `sila-planner.md`, `sila-archaeologist.md` (read-only `flash`), `sila-skill-author.md` (grounded skill authoring + injection check).
6. `plugins/sila/rules/` (2 rules):
   - `AGENTS.md` (lean <=10-line always-on invariants) and `sila-goals.md` (`trigger: glob`, `globs: "goals/**/*.md, goals/**/work-package.json"`).
7. `plugins/sila/sidecars/sila-sync/sidecar.json`:
   - `"builtin": "schedule"`, `*/30 * * * *`, running `sila sync` (zero `agent_permissions`/`arguments` so plugin stays enabled cleanly).
8. `cmd/sila/install.go` deduplication guard:
   - Detect when `~/.gemini/config/plugins/sila/hooks.json` is installed and enabled; avoid writing a duplicate `"sila"` group to `~/.gemini/config/hooks.json` (and offer clean migration when `--tools=antigravity` runs), with unit test coverage in `cmd/sila/install_hygiene_test.go`.

## Constraints and Non-Goals
- Do NOT place `.antigravity-plugin/plugin.json` at `cli/` root (collides with `cli/agents/AGENTS.*.md`).
- Keep `plugins/sila/README.md` documenting the `sila` binary prerequisite, `https://jadmadi.net`, and `https://x.com/jadmadi`.
- Never hardcode secrets or personal absolute paths inside `plugins/sila/`.

## Example & Edge Case
- Example: `agy plugin validate --strict ./plugins/sila` -> exits `0`, prints `skills 7 · agents 4 · rules 2 · hooks 1 · mcpServers 1 · sidecars 1 · themes 0` and `✔ Validation passed`.
- Edge case most likely to fail: a user who previously ran `sila install` already has `"sila"` in `~/.gemini/config/hooks.json` AND installs the plugin -> without deduplication in `cmd/sila/install.go`, every tool call would execute `sila hook pre-tool-use` twice.

## Acceptance Criteria
- AC-001: `cd /mnt/Jad/github/lab/sila/cli && agy plugin validate --strict ./plugins/sila` exits 0 with 0 errors and 0 warnings.
- AC-002: `cd /mnt/Jad/github/lab/sila/cli && go test -race ./cmd/sila/...` exits 0 including hook-deduplication tests in `cmd/sila/install_hygiene_test.go`.
- AC-003: Negative case — `sila install --tools=antigravity` in an isolated `HOME` where `$HOME/.gemini/config/plugins/sila/hooks.json` exists does NOT create a duplicate `"sila"` hook entry in `$HOME/.gemini/config/hooks.json`.
- AC-004: All 7 `SKILL.md` files pass frontmatter `name == parent folder` and contain zero absolute host paths (`/home/jad` or `/mnt/Jad`).
- AC-005: `gofmt -l cmd internal && go vet ./... && ./build.sh --check --no-install` exits 0.

## Done Condition
1. All tasks in `plan.md` checked (`- [x]`).
2. Committed on feature branch with `(goals/antigravity-plugin-package-and-hooks-consolidation/goal.md)` under `feat:`.
3. Independently audited with `Verdict: PASS`.
4. `sila goals --json` reports `status: "implemented"`, `verification_status: "verified"`, and clean `git status`.
