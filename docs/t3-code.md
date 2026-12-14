# T3 Code

T3 Code is an open-source control plane for coding agents. It runs Claude Code,
Codex, Grok Build, OpenCode, Antigravity, Kiro, and other ACP agents on your
machine and gives them one desktop, web, and mobile surface.

Sila integrates at the control-plane layer, not as another provider. T3 passes
the Sila MCP server to every supported provider session, and Sila reads T3's
own thread store so memory survives a provider switch.

Tested against T3 Code `v0.1.13` on 2026-12-02.

## What Sila adds

- One MCP registration for every T3 provider. T3 injects `mcpServers` from
  `~/.t3/userdata/settings.json` into Claude, Codex, Grok Build, OpenCode, and
  ACP sessions.
- The continuity profile, not the full tool surface. T3 sessions get 10 Sila
  tools instead of 90, which keeps the prompt budget predictable.
- Thread-level memory. T3's thread id is the Sila session id, so a thread that
  switches from Claude to Codex keeps one memory history.
- A doctor check that reads T3's settings and thread store without writing
  either.

## Setup

Run this once on the T3 host:

```sh
sila install --tools=t3
```

The command merges one entry into `~/.t3/userdata/settings.json`:

```json
{
  "mcpServers": {
    "sila": {
      "command": "/home/user/.local/bin/sila",
      "args": ["mcp", "--profile=continuity"]
    }
  }
}
```

Every other key and MCP server is preserved. `T3CODE_HOME` overrides the
default `~/.t3` location. On builds with the environment registry, T3 reads the
file as soon as it is saved, but only new agent sessions get the server. Start
a new thread after installing.

T3 may rewrite `settings.json` when its own settings change. If
`sila doctor` reports the Sila entry missing, run `sila install --tools=t3`
again; the installer is idempotent and preserves T3's other keys and servers.

Verify the registration and the thread store:

```sh
sila doctor --json
```

On builds with the environment registry, the T3 Code check passes with a
thread and message count. On `v0.1.13` it warns about the missing registry and
still reports the store. If T3 is absent, the check passes with "T3 Code not
detected" instead of failing the machine.

## T3 version support

The environment MCP registry is in T3 Code's `main` branch and is not in the
released `v0.1.13` settings schema:

- `v0.1.13`: T3 ignores `mcpServers` in `settings.json` and drops it when it
  rewrites the file, so `sila install --tools=t3` alone does not configure
  Codex or OpenCode on a fresh install. Run `sila connect add codex` and
  `sila connect add opencode` so those providers load Sila from their own
  configs. The T3 thread loader works for every provider, including Grok.
- Newer builds with the environment registry: `sila install --tools=t3` reaches
  Claude, Codex, Grok Build, OpenCode, and ACP agents from one entry.

`sila doctor` names this limitation when it sees `v0.1.13`. Update T3 when a
release ships with the registry, then re-run `sila install --tools=t3`.

## Thread ingestion

T3 stores canonical thread history in `~/.t3/userdata/statev2.sqlite`. Sila
reads the user and final assistant messages from
`orchestration_v2_projection_messages`, skips streaming rows, and excludes
subagent threads (`lineage.relationshipToParent=subagent`), matching T3's own
message-search index.

```sh
sila ingest t3
sila recall "the decision you made in the T3 thread"
```

Each T3 thread id becomes the Sila session id. Project attribution uses the
thread worktree, then the provider session working directory, then the T3
project root. A linked worktree canonicalizes to its main repository.

If the same role and text arrive from T3 and from a harness loader, Sila keeps
one message row and records both tools in `source_tools`. You get merged
provenance, not duplicate memories. Text that a harness rewrites before storage
can hash differently; the loader passes the raw message text to keep the merge
exact.

### Provider provenance (`t3/<provider>`)

T3 records which provider ran each session and turn (`opencode`, `codex`,
`claudeAgent` normalized to `claude`, `antigravity`, `grok`, `cursor`, `pi`,
`muse`). Sila stamps each ingested message with both the umbrella `t3` label and
its provider label (for example `["t3", "t3/opencode"]` or `["t3", "t3/codex"]`):

- Existing `t3` totals (`sila sources`, `sila status`, `ToolMessageCounts`) and
  `--tool=t3` filters stay unchanged.
- Per-provider filters and stats (`sila search --tool=t3/opencode`,
  `sila stats --json`, `sila dashboard`) break down activity by the underlying
  harness, including threads that switch from Claude to Codex mid-thread.

### Canonical goals root across worktrees

T3 threads commonly run inside linked Git worktrees while memory stays
project-scoped in one SQLite store. Read-only goal surfaces (`list_goals`,
`sila goals --json`, `sila salam`, `sila prime`, and `sila dashboard`) resolve
linked worktrees back to the repository's primary checkout (or an explicit
`SILA_GOALS_ROOT` / `.sila/config.json` `"goals_root"` override) so every thread
sees the same goal counts and shared `<git-common-dir>/sila/claims` state.
`sila goals --json` reports the resolved path in `goals_root` and `project_dir`.
File-based goal mutations stay in the thread's checkout and merge through Git.

### Read-only continuity dashboard (`sila dashboard`)

T3 has no third-party sidebar plugin API today. Run Sila's read-only continuity
surface alongside T3 to view canonical goal counts by status, active claims
across worktrees, last sync age, and per-harness message counts (`t3` plus
`t3/<provider>`):

```sh
sila dashboard
sila dashboard snapshot --json
```

## Project actions

The workspace ships a `t3.json` with workspace-scoped actions for prime,
goals, doctor, a cli-scoped gate, and a settle-time `sila ingest t3`. T3 reads
the project folder's `t3.json`; nested repository files are ignored in
multi-repo projects.

T3 runs project actions at the workspace root, so `Sila gate (cli)` changes
into `cli` before running. The full gate can take 10 minutes or more. The
settle action ingests all new T3 threads rather than filtering by the workspace
root, which keeps messages attributed to the per-repository worktrees in a
multi-repo thread.

The settle action runs in the thread worktree after the thread finishes. It is
incremental and quiet on success. A failure leaves the terminal open so you can
read it.

## Provider coverage

| Surface | Supported | Notes |
| :--- | :--- | :--- |
| Claude Code | Yes | T3 injects Sila MCP; Claude also has native Sila hooks |
| Codex | Yes | T3 injects Sila MCP |
| Grok Build | Yes | T3 injects Sila MCP |
| OpenCode | Yes | T3 injects Sila MCP; OpenCode also loads its own config |
| Antigravity, Kiro, other ACP | Yes | T3 injects command and URL servers; a client without URL support gets command servers |
| Muse Code, Pi | No | T3 does not support MCP injection for these providers yet |

## Limitations

- T3 has no agent lifecycle hook API. Sila uses MCP tools, project actions,
  worktree settings, and the thread store. Do not expect a T3 `hooks` array.
- T3's SQLite schema is internal and can change without notice. The loader is
  read-only and fails open, but a future T3 release may require a loader update.
- T3's portable handoff caps history when you switch providers. Sila's memory
  is the durable layer that survives that budget.
- The loader reads the local store. A remote T3 environment needs its own Sila
  install on that host, or T3's MCP read tools with OAuth.
- The settle ingest action runs one at a time across the T3 server. It is not a
  real-time event stream.

## Verify the integration

```sh
sila install --tools=t3 --dry-run --json
sila doctor --json
sila ingest t3 --json
go test -race ./internal/loaders/... ./internal/ingest/...
```

The dry run must list only the T3 settings file, the project rules, and the Sila
skill. The doctor must report a readable thread store. The ingest must report
new records or a clean incremental pass.
