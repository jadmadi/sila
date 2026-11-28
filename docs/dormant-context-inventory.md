# Dormant Context Inventory: 60 MCP Tools and Skills

- Goal: `goals/dormant-context-bloat-inventory/goal.md`
- Date: 2026-11-26
- Binary: `dev+aa210607`
- Method: read-only. `sila doctor --skills --json` with a 30-day audit window, plus `sila mcp --profile=... --print-schema` to map profile membership.

## Verdict

The 60 dormant rows are real registrations, but the token estimate is measured against the full 90-tool catalog. The active continuity profile serves only 10 tools, and none of them are dormant. The warning overstates the prompt cost by the 58 full-profile-only tools.

| Metric | Value |
|---|---|
| registered tools | 92 |
| active tools (30d) | 32 |
| dormant tools | 60 |
| reported waste | 11389 tokens/turn |
| sila dormant tools | 58, all full-profile-only |
| dormant tools in the continuity profile | 0 |
| external dormant servers | 2 (gopls, react-grab-mcp) |

## Census

### Sila built-in tools, 58 rows, 11145 tokens

All 58 are outside the continuity profile. They are served only by `--profile=full` or by direct CLI use.

| Tool | Tokens | Class | Recommendation |
|---|---|---|---|
| `audit_goal` | 228 | full-only | keep; scoped out of the default profile |
| `audit_goals` | 113 | full-only | keep; scoped out of the default profile |
| `audit_hygiene` | 218 | full-only | keep; scoped out of the default profile |
| `certify_goal` | 209 | full-only | keep; scoped out of the default profile |
| `check_symbol_blast_radius` | 163 | full-only | keep; scoped out of the default profile |
| `claim_handoff` | 162 | full-only | keep; scoped out of the default profile |
| `clean_caches` | 233 | full-only | keep; scoped out of the default profile |
| `cloudflare_d1_query` | 197 | full-only | keep; scoped out of the default profile |
| `cloudflare_edge_telemetry` | 149 | full-only | keep; scoped out of the default profile |
| `compare_proposals` | 166 | full-only | keep; scoped out of the default profile |
| `compile_rules` | 148 | full-only | keep; scoped out of the default profile |
| `consult_personas` | 184 | full-only | keep; scoped out of the default profile |
| `create_decision` | 285 | full-only | keep; scoped out of the default profile |
| `diagnose_system` | 110 | full-only | keep; scoped out of the default profile |
| `emit_lifecycle_event` | 323 | full-only | keep; scoped out of the default profile |
| `get_activity_digest` | 194 | full-only | keep; scoped out of the default profile |
| `get_db_stats` | 63 | full-only | keep; scoped out of the default profile |
| `get_memory` | 124 | full-only | keep; scoped out of the default profile |
| `get_operational_guidebook` | 278 | full-only | keep; scoped out of the default profile |
| `get_package_doc` | 192 | full-only | keep; scoped out of the default profile |
| `get_subagent_charter` | 207 | full-only | keep; scoped out of the default profile |
| `list_archived_memories` | 110 | full-only | keep; scoped out of the default profile |
| `list_crew` | 89 | full-only | keep; scoped out of the default profile |
| `list_decisions` | 150 | full-only | keep; scoped out of the default profile |
| `list_feedback` | 154 | full-only | keep; scoped out of the default profile |
| `list_memories` | 189 | full-only | keep; scoped out of the default profile |
| `list_projects` | 115 | full-only | keep; scoped out of the default profile |
| `list_skills` | 135 | full-only | keep; scoped out of the default profile |
| `manage_merge_slot` | 209 | full-only | keep; scoped out of the default profile |
| `memory_archive` | 301 | full-only | keep; scoped out of the default profile |
| `memory_history` | 142 | full-only | keep; scoped out of the default profile |
| `memory_restore` | 217 | full-only | keep; scoped out of the default profile |
| `pop_handoff` | 153 | full-only | keep; scoped out of the default profile |
| `record_preference` | 276 | full-only | keep; scoped out of the default profile |
| `reopen_goal` | 183 | full-only | keep; scoped out of the default profile |
| `report_goal` | 275 | full-only | keep; scoped out of the default profile |
| `request_approval` | 205 | full-only | keep; scoped out of the default profile |
| `resolve_decision` | 170 | full-only | keep; scoped out of the default profile |
| `resolve_feedback` | 155 | full-only | keep; scoped out of the default profile |
| `route_workflow` | 206 | full-only | keep; scoped out of the default profile |
| `run_gate_pipeline` | 301 | full-only | keep; scoped out of the default profile |
| `run_preflight_eval` | 290 | full-only | keep; scoped out of the default profile |
| `save_domain_learning` | 242 | full-only | keep; scoped out of the default profile |
| `search_code` | 249 | full-only | keep; scoped out of the default profile |
| `search_docs` | 177 | full-only | keep; scoped out of the default profile |
| `search_stackoverflow` | 195 | full-only | keep; scoped out of the default profile |
| `search_web_docs` | 166 | full-only | keep; scoped out of the default profile |
| `skill_load` | 211 | full-only | keep; scoped out of the default profile |
| `skill_search` | 202 | full-only | keep; scoped out of the default profile |
| `spawn_crewmate` | 197 | full-only | keep; scoped out of the default profile |
| `supersede_goal` | 163 | full-only | keep; scoped out of the default profile |
| `supervise_crew` | 149 | full-only | keep; scoped out of the default profile |
| `sync_rules` | 295 | full-only | keep; scoped out of the default profile |
| `touch_goal` | 133 | full-only | keep; scoped out of the default profile |
| `update_goal` | 444 | full-only | keep; scoped out of the default profile |
| `vacuum_database` | 95 | full-only | keep; scoped out of the default profile |
| `validate_goals` | 142 | full-only | keep; scoped out of the default profile |
| `validate_memory` | 114 | full-only | keep; scoped out of the default profile |

### External servers, 2 rows, 244 tokens

| Server | Tool | Tokens | Owner | Recommendation |
|---|---|---|---|---|
| `react-grab-mcp` | `*` | 122 | `/home/user/.claude.json` | prune; 100% dormant for 30 days |
| `gopls` | `*` | 122 | `/home/user/.claude.json` | keep for Go work; scope to Go repositories |

## Classification and reasons

| Class | Count | Tokens | Decision | Reason |
|---|---|---|---|---|
| Sila full-profile tools | 58 | 11145 | keep | opt-in surface; continuity and graph profiles already hide them |
| gopls | 1 | 122 | keep, scope | needed for Go symbol work; no calls because the CLI sends gopls requests directly |
| react-grab-mcp | 1 | 122 | prune | no calls in 30 days, no safety or compliance role |

The safety and compliance surfaces (gate, audit, certify, feedback) are not pruned. They are rare-use by design and already absent from the default profile.

## Root cause of the inflated warning

- `cmd/sila/doctor.go:590` `defaultSilaRegisteredTools` calls `mcp.ToolDefinitions()` and returns all 90 tools. It never consults the active profile.
- `cmd/sila/doctor.go:404` `appendSkillsDoctorCheck` passes that full list to `assess.AuditSkillBloat`, so every full-profile tool is counted as registered context.
- `internal/assess/skills.go` then marks a tool dormant when it has no call in 30 days and sums its schema bytes as wasted tokens.
- The default MCP schema is 10 tools and 18072 bytes, not 90 tools and about 106000 bytes.

## Proposed ship sub-goal

### profile-aware-skills-audit

- Shape: ship. Tier: immediate.
- Files: `cmd/sila/doctor.go`, `internal/assess/skills.go`, `internal/mcp/profiles.go`, `internal/assess/skills_test.go`.
- Interface: `defaultSilaRegisteredTools(profile string)` returns only the tools served by the selected profile. `sila doctor --skills` defaults to the continuity profile; `--all-profiles` keeps the full-catalog view. The check reports both numbers: active-profile waste and catalog waste.
- AC-001: with the continuity profile, the check counts 10 sila tools plus external servers, and reports 2 dormant and 244 tokens.
- AC-002: `--all-profiles` still reports 60 dormant and 11389 tokens.
- AC-003: the default JSON includes `profile`, `active_profile_dormant`, and `catalog_dormant`.
- AC-004: an unknown profile falls back to continuity with a warning, never to the full catalog.

### external-server-scoping

- Shape: ship. Tier: roadmap.
- Files: `cmd/sila/doctor.go`, `internal/assess/skills.go`, `docs/reference.md`.
- Interface: the skills report names the client config path for each dormant external server and prints a copy-paste remove snippet. It never edits the client config.
- AC-001: react-grab-mcp reports its config path and a remove snippet.
- AC-002: gopls reports a scope hint instead of a remove snippet.
- AC-003: no file outside the repository is written.

