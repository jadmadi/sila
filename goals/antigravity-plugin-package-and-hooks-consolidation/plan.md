# Plan: Package canonical Antigravity plugin in cli/plugins/sila/ with consolidated hooks, skills, agents, and CI gate

## Execution Tasks
- [x] **T-001: Create `plugins/sila/` manifest (`plugin.json`), `mcp_config.json` (`sila mcp --ui`), `hooks.json` (6 native hooks), `README.md`, and `assets/{logo.png,mascot.png}`** (AC-001, AC-004).
- [x] **T-002: Populate `plugins/sila/skills/` (7 skills), `plugins/sila/agents/` (4 agents), `plugins/sila/rules/` (2 rules), and `plugins/sila/sidecars/sila-sync/sidecar.json`** (AC-001, AC-004).
- [x] **T-003: Add Antigravity plugin hook deduplication guard to `cmd/sila/install.go` and isolated-HOME tests in `cmd/sila/install_hygiene_test.go`** (AC-002, AC-003).
- [x] **T-004: Run `agy plugin validate --strict ./plugins/sila`, `go test -race ./cmd/sila/...`, and `./build.sh --check --no-install` and record evidence with `Verdict: PASS`** (AC-001, AC-002, AC-005).

## Review Boundary
- Independent audit required before certification; return `status: ready_for_review` with receipts.
