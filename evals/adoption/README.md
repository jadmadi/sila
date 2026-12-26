# Sila Adoption Trigger-Adherence Eval (`evals/adoption/`)

This directory contains the deterministic catalog, JSON Schema, surface map, and offline fixture recipes for `sila eval adoption`.

## Purpose & Evidence Boundaries

Existing evaluation layers measure different questions:
- `sila benchmark` scores grounded claims retrospectively from ingested transcripts.
- `evals/feature-promises` verifies that shipped CLI and MCP surfaces behave as promised.
- `evals/adoption` tests trigger-surface contracts and recorded live tool traces.

Every `sila/adoption-eval/v1` JSON report carries an explicit `evidence_kind` field, and human output prefixes the same distinction:

| `evidence_kind` | `mode` | What it measures | What remains unknown |
| :--- | :--- | :--- | :--- |
| `scripted_contract` | `offline` | `ScriptedAgent` checks the combined rulebook (`AGENTS.md` + `agents/AGENTS.latest.md`), `sila salam`/`prime`, exposed MCP tool descriptions/profile exposure, and `SKILL.md` (required only when a case's `required_surface` is `skill`; otherwise its trigger is checked only when present, so MCP cases can pass without `SKILL.md`). | **Independent agent choice** and **task success** — a 100% `scripted_contract` pass verifies wiring only, not that a live model will choose Sila or solve the task. |
| `live_observation` | `live` | Evaluates recorded tool-call traces (`tool_events` or a live harness driver) against first-tool, forbidden-tool, and ordering assertions. Empty traces resolve to `unknown`, never `pass`; a timed-out driver case resolves to `fail`, even with no recorded events. | **Task success** — a captured live tool call alone never implies completed or correct engineering work. |
| `dry_run` | `live` (`dry_run: true`) | Validates the catalog and emits the planned case matrix without launching a live session. Always reports `verdict: "unknown"`. | Both **agent choice** and **task success** remain unobserved. |

### TOON Column Mapping

`--toon` preserves the fixed column order `adoption_eval{schema,mode,total,pass,fail,unknown,verdict}` for backwards compatibility:
- `mode=offline` corresponds to `evidence_kind=scripted_contract`.
- `mode=live` corresponds to `evidence_kind=live_observation` (or `evidence_kind=dry_run` when invoked with `--dry-run`, where `verdict=unknown` and `unknown=total`).

## Files

- `schema.json`: JSON Schema (draft 2020-12) for `sila/adoption-catalog/v1` and `sila/adoption-case/v1`. Rejects unknown fields, unknown assertion types, empty prompts, duplicate case IDs, and overlap between `allowed_tools` and `forbidden_tools`.
- `cases.json`: 12 canonical trigger-adherence cases covering session start, error recall, prior research omnisearch, decision memo, bug-fix lesson, architectural case, session-end handoff, specialist skill routing, symbol blast radius, temporal activity digest, pre-commit gate, and goal status inspection.
- `surface-map.json`: Maps each case to its required CLI command, MCP tool, `SKILL.md` line, compiled `AGENTS.md` rulebook line, `sila salam`/`prime` briefing line, and MCP tool description trigger.
- `fixtures/`: Deterministic local fixture recipes referenced by `setup.fixture`.

## Running

```bash
# Offline deterministic surface & scripted-agent contract test (default, no network/model)
sila eval adoption --offline --cases=evals/adoption/cases.json --json

# Dry-run plan for live opt-in harness evaluation (unobserved; verdict=unknown)
sila eval adoption --live --harness=command-code --cases=evals/adoption/cases.json --dry-run
```
