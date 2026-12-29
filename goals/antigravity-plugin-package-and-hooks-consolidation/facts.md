# Facts: Package canonical Antigravity plugin in cli/plugins/sila/ with consolidated hooks, skills, agents, and CI gate

## Live Source Grounding
- `cli/agents/` contains `AGENTS.*.md` rule templates (NOT Antigravity subagent YAML files), so the plugin MUST live in `cli/plugins/sila/` instead of `cli/` root.
- `cmd/sila/install.go` and `cmd/sila/install_hygiene_test.go` currently manage `~/.gemini/config/hooks.json` (`"sila"` group) and `~/.gemini/config/mcp_config.json`.
- Verified live prototype assets exist at `~/.gemini/config/plugins/sila/assets/logo.png` (`512x512` RGBA head icon) and `~/.gemini/config/plugins/sila/assets/mascot.png` (`864x1152` RGBA mascot).
- Official Antigravity schema `https://antigravity.google/schemas/v1/plugin.json` enforces `additionalProperties: false` on root and `author` (`name`, `email`, `url` only).

## Invariants
- Zero personal paths (`/home/jad`, `/mnt/Jad`) inside tracked `plugins/sila/` files.
- `agy plugin validate --strict ./plugins/sila` must exit 0 with zero warnings.
- `CGO_ENABLED=0` and zero new Go dependencies.

## Git Pin Points
- goal claimed: `7fa0a7b`
- goal first verification passed: `b37b671`
- goal last verification passed: `b37b671`
