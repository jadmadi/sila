# Facts: Eliminate parallel-PR merge conflicts in generated goals/README.md (#49)

## Architectural Invariants & Constraints
- Ground all implementations in official repository standards.
- Ensure deterministic verification before closing goal.

## File & Interface Contracts
- Relevant files:
  - `internal/goals/readme_policy.go`
  - `internal/goals/goals.go`
  - `cmd/sila/goals_render.go`
  - `cmd/sila/goals_ops.go`
  - `cmd/sila/goals_actions.go`
  - `cmd/sila/goals_create_update.go`

## Git Pin Points
- goal created: `081a7cf`
- goal first verification passed: `b7400cd`
- goal last verification passed: `b7400cd`
