# Plan: Eliminate parallel-PR merge conflicts in generated goals/README.md (#49)

## Execution Steps
- [ ] **Phase 1**: Support goals_index_mode (default-branch) in .sila/config.json so non-default branches skip mutating goals/README.md,Honor --no-sync on certify and goal mutating commands,Add sila goals sync --resolve to regenerate and stage goals/README.md past conflict markers with unit and CLI tests
