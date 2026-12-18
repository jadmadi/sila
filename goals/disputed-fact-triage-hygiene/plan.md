# Plan: Actionable disputed-fact triage and stale conflict auto-suppression

## Execution Steps
- [ ] **Phase 1**: Separate active current-branch disputes from stale or archived-branch conflicts in DisputedFactLine and prime output,Refine conflict detection so non-overlapping scopes or already-superseded facts do not accumulate false disputes,Add sila memo conflicts --json and deterministic batch resolution (e.g. --auto-supersede-stale) with unit tests
