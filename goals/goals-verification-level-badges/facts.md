# Facts: Show L1/L2/L3 verification levels in goals index and omit fake L1 fact counts (#50)

## Architectural Invariants & Constraints
- Ground all implementations in official repository standards.
- Ensure deterministic verification before closing goal.

## File & Interface Contracts
- Relevant files:
  - `internal/goals/goals.go`
  - `internal/goals/certify.go`
  - `cmd/sila/goals_ops.go`

## Git Pin Points
- goal created: `081a7cf`
- goal first verification passed: `b7400cd`
- goal last verification passed: `766afc4`
