# Plan: Deterministic UTC claim timestamps in goals/README.md (#48)

## Execution Steps
- [x] **Phase 1**: Replace relative elapsed claim durations (`ago`) and ticking `StaleReason` durations with fixed UTC timestamps (`YYYY-MM-DD HH:MMZ`) and static stale markers in `SyncReadmeWithOpts`.
- [x] **Phase 2**: Keep relative `ago` durations in terminal output (`PrintAuditTable`) only.
- [x] **Phase 3**: Add regression tests in `internal/goals/readme_claims_test.go` proving `SyncReadmeWithOpts` and `CheckReadmeSync` stay byte-identical across time.
