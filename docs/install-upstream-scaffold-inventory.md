# Install, Upstream, and Scaffold Inventory

- Goal: `goals/install-upstream-scaffold-inventory/goal.md`
- Date: 2026-11-26
- Binary: `dev+aa210607`
- Method: dry-run installs and scaffold fixtures under `/tmp/opencode`, no
  writes to the reporter's projects, no Cloudflare tokens.
- Scope: five rows from feedback triage 496.

## Verdict

| Row | Class | One-line cause |
|---|---|---|
| fb_diagnose-sila-install | defect (gap) | muse is trust-excluded from auto hooks, and no path writes its MCP entry or `SILA_AGENT` |
| fb_crystallize-generated-stack | defect | `StackRules("go")` hardcodes zero third-party dependencies with no allowlist |
| fb_diagnose-execute-search | not a Sila defect | the upstream error is classified; the row's cause is Cloudflare zone/API permission |
| fb_448a587ae93d10d4 | partially fixed | repo templates exist at `.sila/templates/goals/`; header conventions are not auto-detected |
| fb_828cce1c856a4ddc | idea, not implemented | `sila gate ready --target=...` does not exist |

## Reproductions

### 1. muse excluded from install and SILA_AGENT

Fixture `/tmp/opencode/511-install`, with `~/.muse` present and a temp HOME:

```
$ HOME=... sila install --tools=all --dry-run --json
plan entries 4, muse entries 0, muse notes 0
```

Root cause:

- `cmd/sila/install.go:594` `detectedUserHookHarnesses` intentionally lists
  only non-trust harnesses, so muse, codex, and codewhale are never
  auto-detected.
- `internal/onboard/provision.go:823` `MCPProvisionPlan` covers cursor,
  Antigravity, Zed, and Codex only. No entry targets
  `~/.config/muse/settings.json` or sets `SILA_AGENT=muse`.
- `internal/harness/registry/registry.go:390` registers muse with
  `TrustRequired: true`, so the exclusion is deliberate; the missing opt-in
  MCP write is the gap.

### 2. Generated Go stack demands zero dependencies

Fixture `/tmp/opencode/511-go`:

```
$ sila install
$ grep -n "zero third-party" AGENTS.md
43:- 1. Code Review & Hygiene: maintain pure Go standard library with zero
    third-party dependencies, Pure-Go CGO-Free Portability ...
```

Root cause:

- `internal/agents/principles.go:148` `StackRules("go")` returns a fixed
  string. No config, allowlist, or repository input is consulted.
- `internal/agents/compiler.go:238` and `:300` write the block verbatim into
  every managed AGENTS.md, so a repository that vendors go-fuse or flatbuffers
  gets a rule it must violate.

### 3. cf_execute and cf_search return Upstream error

Not reproducible here without the reporter's Cloudflare account. The error
surface at HEAD already distinguishes causes:

- `internal/mcp/upstream_errors.go:13` defines `upstream_disabled`,
  `upstream_unconfigured`, `upstream_unreachable`, `upstream_timeout`,
  `upstream_tool_error`, and `upstream_protocol_error`.
- `UpstreamErrorData` carries `upstream`, `state` (manager, configured,
  server_enabled, on_demand, toggled, running), `message`, `remediation`, and
  `upstream_code`.
- `internal/mcp/upstream_errors.go:201` formats
  `Upstream error (<target>): <message> - <remediation>`.

The row says the upstream was enabled/configured/running and the zone setting
had to be done in the Cloudflare dashboard. That points at a Cloudflare API
permission or zone setting, not a Sila transport bug. Classification: external
cause; the remaining Sila work is a diagnostic hint, not a fix.

### 4. Scaffold header conventions

Repo templates are supported. With `.sila/templates/goals/goal.md`:

```
# Goal: {{.Title}}

Last touch base: {{.Date}}

## Files to Touch
{{range .FilesToTouch}}- {{.}}
{{end}}
```

```
$ sila goals create templated --files=a.txt
$ head -5 goals/templated/goal.md
# Goal: Templated

Last touch base: 2026-11-26

## Files to Touch
```

The gap: the template must be authored by hand. Sila does not detect a
convention such as "Last touch base: YYYY-MM-DD" from existing goals and does
not generate the template. `internal/goals/templates.go:41` provides only
`lower`, `upper`, `trim`, and `join`; the legacy path
`.sila/templates/goal.md` is also read (the first fixture failed there with
`function "slug" not defined`), which is confusing.

### 5. Package registry and awesome-list gate

```
$ sila gate ready --target=awesome-go
sila gate: unknown subcommand "ready" (expected check, pre-commit, full,
install, pipeline, run-remote, scar-tissue, doc-coverage, report-card,
coverage, smoke, or constants)
```

Not implemented. `cmd/sila/gate.go` dispatches the listed subcommands only.

## Proposed ship sub-goals

### A. muse-mcp-agent-env

- Shape: ship. Tier: roadmap.
- Files: `internal/onboard/provision.go`, `cmd/sila/install.go`,
  `internal/onboard/provision_test.go`.
- Interface: `MCPProvisionPlan` adds muse when `--tools=muse` is explicit or
  the user passes `--trust-hooks`; it merges `mcpServers.sila` into
  `~/.config/muse/settings.json` with `SILA_AGENT=muse` and never writes the
  file on `--tools=all` alone. The dry-run plan names the exact path and env.
- AC-001: `--tools=muse --dry-run` lists the muse MCP file and env.
- AC-002: `--tools=all` still lists no muse write.
- AC-003: an existing foreign key in the muse file is preserved.
- AC-004: a refused trust prompt leaves the file untouched.

### B. go-stack-dependency-allowlist

- Shape: ship. Tier: roadmap.
- Files: `internal/agents/principles.go`, `internal/agents/compiler.go`,
  `internal/agents/compiler_test.go`, `docs/reference.md`.
- Interface: `StackRules` reads `.sila/stack.json`
  (`{"go":{"dependency_allowlist":["go-fuse","flatbuffers"]}}`) and renders
  "standard library first; allowlisted third-party dependencies: ...". With no
  file the current rule stands.
- AC-001: an allowlisted repository gets a rule naming its dependencies.
- AC-002: a repository without the file gets the current zero-dependency rule.
- AC-003: the allowlist is validated and unknown keys are rejected.

### C. gate-ready-target

- Shape: ship. Tier: roadmap.
- Files: `cmd/sila/gate.go`, `internal/gate/ready.go`,
  `internal/gate/ready_test.go`, `docs/reference.md`.
- Interface: `sila gate ready --target=awesome-go|pkg [--repo=<path>]
  [--json]` checks a SemVer tag on the latest commit, a detected license file,
  a CI workflow, a public origin, a clean linter run, and optionally a
  pkg.go.dev index query behind `--network`. It prints pass/fail rows and a
  copy-paste submission snippet.
- AC-001: a fixture repository missing a tag or license fails those rows.
- AC-002: a complete fixture passes all offline rows.
- AC-003: `--network` is required for the pkg.go.dev check.
- AC-004: `--json` emits one stable schema.

### D. goal-header-convention-detection

- Shape: ship. Tier: nice-to-have.
- Files: `internal/goals/templates.go`, `cmd/sila/goals_create_update.go`,
  `cmd/sila/goals_create_template_test.go`, `docs/reference.md`.
- Interface: when no `.sila/templates/goals/goal.md` exists, `goals create`
  scans up to five existing goal.md files for a repeated non-managed header
  line matching `^[A-Z][\w ]+: ` and offers it as `{{.Custom.<key>}}` in a
  generated template. `--no-template-scan` disables the scan.
- AC-001: two goals sharing `Last touch base:` produce a template with that
  field filled from `{{.Date}}`.
- AC-002: a repository with no repeated header uses the default template.
- AC-003: existing templates take precedence over detection.
