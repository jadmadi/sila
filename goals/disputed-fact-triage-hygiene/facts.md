# Facts: Actionable disputed-fact triage and stale conflict auto-suppression

## Architectural Invariants & Constraints
- Ground all implementations in official repository standards.
- Ensure deterministic verification before closing goal.

## File & Interface Contracts
- Relevant files:
  - `internal/store/facts_verify.go`
  - `internal/store/facts_filter.go`
  - `cmd/sila/prime.go`
  - `cmd/sila/memo.go`

## Git Pin Points
- goal created: `f3ab67c`
- goal first verification passed: `2c89124`
- goal last verification passed: `2c89124`
