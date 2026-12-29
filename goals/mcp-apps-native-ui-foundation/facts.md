# Facts: Embed native SEP-1865 MCP Apps UI resources and core Goals board tools in sila mcp

## Live Source Grounding
- `internal/mcp/server.go:53-58`: `Tool` struct currently has `Name`, `Description`, `Category`, `InputSchema` (missing `Title` and `Meta`).
- `internal/mcp/server.go:240-260`: `handleRequest` `"tools/list"` builds `ToolDefinitions()`, appends plugin + upstream tools, then applies `FilterToolsByProfile(tools, s.profile)`.
- `internal/mcp/resources.go:1-74`: `handleResourcesList` and `handleResourcesRead` currently serve only `sila://man` and `sila://man/<topic>` with MIME `text/markdown`.
- `internal/mcp/profile_budget_test.go:8-29`: `TestContinuityProfileOrderAndBudget` asserts exact 10 tools and `len(encoded) <= 12288`.
- `internal/mcp/server_test.go:114-200`: `TestPublicToolCount` asserts `len(ToolDefinitions()) == PublicToolCount` (91) and JSON-RPC `tools/list` matches `PublicToolCount`.
- Verified HTML UI baseline exists at `/home/jad/.gemini/config/plugins/sila/ui/goals.html` (host-themed, container-query responsive, embedded 96x96 logo) and `/home/jad/.gemini/config/plugins/sila/ui/card.html`.

## Invariants
- Pure Go `CGO_ENABLED=0`; no external Go dependencies; no Node modules in `cli/`.
- Default `sila mcp` wire output is byte-identical when `--ui` / `SILA_MCP_UI=1` is off.
- In-process `internal/goals` and `internal/store` calls only (zero shell-outs to `sila`).
- Reject any slug containing `/`, `\`, or `..` before filesystem access.

## Git Pin Points
- goal claimed: `a933c14`
- goal first verification passed: `b37b671`
- goal last verification passed: `b37b671`
