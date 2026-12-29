# Verification Evidence: mcp-apps-native-ui-foundation

- Goal: `mcp-apps-native-ui-foundation` (seq 579)
- Repository: `/mnt/Jad/github/lab/sila/cli`
- Branch: `feat/antigravity-plugin-goals`
- Audited Commits: `45ae3da`, `35fabea` (help golden contract sync)
- Reviewer: `@verifier`

## Independent Checks Run

| Check | Command | Exit | Result |
| :--- | :--- | ---: | :--- |
| Format / Vet / Build | `gofmt -l cmd internal && go vet ./... && CGO_ENABLED=0 go build ./...` | 0 | Clean, zero diagnostics |
| MCP Race Suite | `go test -race -count=1 ./internal/mcp/...` | 0 | ok (59.9s); `TestContinuityProfileOrderAndBudget` PASS (11545B <= 12288B), `TestPublicToolCount` PASS (91), all `TestUIApps*` PASS |
| CLI Race Suite | `go test -race -count=1 ./cmd/sila/...` | 0 | ok (330.5s); `TestOutputGoldenContracts` PASS (1.94s) |

## Acceptance Criteria Audit

- AC-001: PASS (`go test -race ./internal/mcp/... ./cmd/sila/...` exits 0 with `TestContinuityProfileOrderAndBudget` and `TestPublicToolCount` passing).
- AC-002: PASS (`TestUIAppsDisabledByDefault` confirms default `sila mcp` omits `ui://` resources and UI tools and returns `-32602`).
- AC-003: PASS (`TestUIAppsEnabledWireContract` confirms both `ui://` resources with `text/html;profile=mcp-app`, HTML under 10 MiB, `aux_pane` + `global` entrypoints, and `visibility: ["app"]` helpers).
- AC-004: PASS (`TestUIAppsNegativeCasesNoDiskWrites` rejects `index: 0`, `-3`, and path-traversal slugs with `isError: true` and zero disk writes).
- AC-005: PASS (`gofmt`, `go vet ./...`, and `CGO_ENABLED=0 go build ./...` exit 0).

## Memory Writes

```json
{
  "schema": "sila/memory-writes/v1",
  "goal_slug": "mcp-apps-native-ui-foundation",
  "prime": { "ran": true },
  "recall": [{ "query": "mcp apps ui foundation", "matches": 1 }],
  "memos": [],
  "lessons": [],
  "cases": [{ "id": "fact_cab913de" }],
  "facts_verify": { "exit_code": 0 },
  "handoff": { "id": "hoff_71985951c91b" }
}
```

Verdict: PASS
