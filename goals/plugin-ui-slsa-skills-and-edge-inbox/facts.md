# Facts: Add SLSA skills browser with prompt-injection sentry and opt-in Edge Mailbox inbox

## Live Source Grounding
- `internal/skills/`: `catalog.go`, `adapter.go`, `parser.go` provide atomic skill merge, canonical payload hash collision detection, apply, and rollback.
- `internal/cloud/`: `ActiveCloudFor`, `drain.go`, `digest.go`, `publish.go` implement the opt-in Cloudflare D1 edge mailbox client.
- `internal/feedback/`: local friction/issue ledger + `SubmitToEdge` anonymous hashed-project feedback submit.
- Sibling reference `../sila-skills/tools/sentry/injection.go` defines the 3 deterministic scan classes (Prompt Injection, Delimiter Evasion, Hazardous Commands).
- Sibling reference `../worker/src/mailbox/service.ts` enforces 5-minute lease tokens returning HTTP `409 Conflict` on mismatch.

## Invariants
- Zero network requests when cloud/remote catalog is not explicitly configured.
- Prompt-injection sentry fails closed before any skill write.
- All automated tests use `t.TempDir()` and `httptest.NewServer` only.

## Git Pin Points
- goal claimed: `5fcee39`
- goal first verification passed: `b37b671`
- goal last verification passed: `b37b671`
