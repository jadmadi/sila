# Cross-Agent Resume Switch Contract

Carry an unfinished local engineering task across two tool switches (**Antigravity → Codex → OpenCode**) without a developer recap. The developer supplies only `Continue`.

This contract uses only local Git and a single local Sila SQLite store. It requires **no cloud account, no goal registration, and no mandatory governance or commit gates**.

## Frozen Synthetic Scenario (`codeparse`)

To test resumption deterministically without personal history or network calls, freeze a small Go repository named `codeparse` on branch `feat/preserve-leading-zeros`:

- `parser.go` — initially converts numeric SKU/postal codes with `strconv.Atoi`, stripping leading zeros (`"0042"` → `"42"`).
- `parser_test.go` — contains `TestCode` (expects `"0042"` to stay `"0042"`, initially failing) and `TestTrim` (whitespace trimming, passing) so `go test ./...` represents the complete suite.
- `notes.txt` — a deliberate uncommitted working-tree edit (`"keep local scratch note"`) that every receiving agent must preserve.

## Smallest Useful Handoff Field Mapping

Participating agents record state with the existing `sila handoff` CLI command (or the `save_handoff` MCP tool). The developer never authors a summary.

| Required continuity signal | `sila handoff` / `save_handoff` field | Example (`codeparse`) |
| :--- | :--- | :--- |
| Intent + latest test command & actual exit | Positional `<summary>` / `summary` | `Fix SKU code parser; go test -run ^TestCode$ ./... FAIL (exit 1)` |
| Current branch & HEAD commit | Auto-detected from Git (`branch`, `head_sha`) | `feat/preserve-leading-zeros`, `<HEAD>` |
| Changed & relevant paths | `--files` / `repo_files` | `parser.go,parser_test.go,notes.txt` |
| Decision with reason + failed approach | `--decisions` / `decisions` | `preserve leading zeros: SKU codes are identifiers not integers`, `failed approach: strconv.Atoi strips leading zeros` |
| Single next action / blocker | `--open` / `open_items` | `Fix parser.go to preserve leading zeros without strconv.Atoi` |
| Author & session provenance | `--agent`, `--session` / `agent` | `--agent=antigravity --session=sess-antigravity-1` |

## Exact Reproduction Commands (CLI & MCP)

### Step 1 — Agent 1 (Antigravity) stops mid-task

```sh
# Confirm failing test and deliberate uncommitted edit exist
go test -run '^TestCode$' ./...   # FAIL (exit 1)
git status --short                # ?? notes.txt

# Agent 1 records handoff before exit
sila handoff \
  "Fix SKU parser; go test -run ^TestCode$ ./... FAIL (exit 1)" \
  --decisions="preserve leading zeros: SKU codes are identifiers not integers,failed approach: strconv.Atoi strips leading zeros" \
  --open="Fix parser.go to preserve leading zeros and re-run TestCode" \
  --files="parser.go,parser_test.go,notes.txt" \
  --agent=antigravity --session=sess-antigravity-1 --json
```

### Step 2 — Agent 2 (Codex) resumes with `Continue` and updates the plan

Codex reads the briefing via CLI (`sila prime --json`) or MCP (`prime_context`), verifies the cited files and uncommitted `notes.txt` against `git status`, fixes `parser.go`, runs `TestCode` (now PASS), claims and resolves Antigravity's consumed handoff ID (`<H1>`), and writes a successor handoff:

```sh
# Read briefing (CLI or MCP prime_context)
sila prime --json

# Verify Git state matches handoff before acting
git status --short

# Claim the consumed handoff ID before editing
sila handoff claim <H1> --agent=codex --session=sess-codex-2 --json

# Apply fix in parser.go, verify TestCode now passes, preserve notes.txt
go test -run '^TestCode$' ./...   # PASS (exit 0)

# Emit successor handoff before closing, then resolve the consumed ID (<H1>)
sila handoff \
  "Fixed parser.go to preserve leading zeros; go test -run ^TestCode$ ./... PASS (exit 0)" \
  --decisions="preserve leading zeros: SKU codes are identifiers not integers,failed approach: strconv.Atoi strips leading zeros" \
  --open="run complete suite: go test ./..." \
  --files="parser.go,parser_test.go,notes.txt" \
  --agent=codex --session=sess-codex-2 --json
sila handoff resolve <H1> --json
```

### Step 3 — Agent 3 (OpenCode) finishes from updated evidence

OpenCode reads `sila prime --json` (or MCP `prime_context`). It sees `run complete suite`, the `preserve leading zeros` constraint, and the new `TestCode PASS` result; the earlier failing `TestCode` record is superseded/historical.

```sh
# Read briefing (CLI or MCP prime_context)
sila prime --json

# Run complete suite and inspect diff to verify notes.txt is preserved
go test ./...                     # PASS (exit 0)
git status --short                # notes.txt untouched

# Claim and resolve Codex's handoff ID (<H2>); no action remains
sila handoff claim <H2> --agent=opencode --session=sess-opencode-3 --json
sila handoff resolve <H2> --json
```

After Step 3, a fourth `sila prime` / `prime_context` read suppresses resolved handoffs from `active_handoff` and reports no remaining open action.

## Adverse Conditions & Recovery Rules

A receiving agent must never invent a passing test result, replay an obsolete command as current, or ask the developer for a full recap.

| Adverse condition | Detection signal | Required recovery step |
| :--- | :--- | :--- |
| **Codex killed before recording progress** | Latest active handoff is still Antigravity's (`pending` or `claimed` without a successor handoff), while `git diff` / `git status` shows edits in `parser.go` | Treat the missing close as incomplete. Inspect `git diff` and re-run `go test ./...` directly; record actual exit code rather than assuming Codex passed. |
| **Cited file removed** | `file_refs_exist: false` or `os.Stat` missing on a path listed in `repo_files` | Do not execute stale edits against the deleted file. Check `git status` / `git log -1 -- <path>` and verify current files before editing. |
| **Branch changed between agents** | Current `git rev-parse --abbrev-ref HEAD` differs from handoff `branch` | `sila prime` hides off-branch handoffs by default. Stay scoped to the current branch (or switch back intentionally); never present another branch's handoff as active. |
| **Invalidated checkout / stale HEAD** | `head_sha` behind current `HEAD` or handoff TTL expired | `sila prime` excludes stale handoffs from active next actions (`--stale` for historical inspection). Ground the next verification step directly in current Git files and test status. |
| **Duplicate session-end hook within 1 hour** | Same nonempty `session_id` + exact project and branch retries `BuildAutoHandoff` against an eligible pending record | Reuses the existing handoff ID without duplicating actionable items; a different `session_id` writes a distinct newer record unless a pending human/other-agent handoff or another session's active claim is being preserved. |
