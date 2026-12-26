# Resume Start Latency Baseline & Single-Scan Verification

This document records the repeatable local benchmark protocol, baseline measurements, root-cause profile, and post-optimization measurements for session-start priming (`sila prime --json` and MCP `prime_context`).

## Environment & Pinning

| Field | Value |
| :--- | :--- |
| **Base revision** | `499fe16` (`main` prior to single-scan optimization) |
| **Go toolchain** | `go version go1.27.5 linux/amd64` (`CGO_ENABLED=0`) |
| **Host OS / Kernel** | `Linux 6.18.65 x86_64` |
| **CPU** | 2 cores (`Intel(R) Xeon(R) CPU @ 2.30GHz`) |
| **Filesystem** | `overlay` (isolated scratch temp directory) |
| **Fixture shape** | Isolated Git repo, 10 deterministic commits (frozen `2026-06-01T12:xx:00Z`), 500 facts (memos + lessons), 3 session cards, 50 handoffs (49 resolved + 1 open at HEAD on `feat/resume-bench`), 0 / 25 / 600 goals (`1/3` implemented, `~1/5` pending-blocked, remainder pending-ready). |
| **Percentile method** | Nearest-rank (`rank = ceil((p / 100) * N)`, 1-indexed): for 30 values `1..30 ms`, `p50 = 15 ms` and `p95 = 29 ms`. |
| **Failure handling** | Failed, timed-out, malformed-JSON, wrong-project, or missing-goal samples keep their actual elapsed time, increment `fails`, and withhold pass; slow samples are never dropped or zero-substituted. |

### Measurement Distinctions

- **Fresh process vs. cold disk:** CLI `fresh` runs spawn a brand-new `sila` process per invocation on an isolated repository/store (capturing Go runtime startup, SQLite open, Git inspection, goal scanning, and JSON emission), while the host OS page cache remains warm across invocations (non-privileged containers cannot drop kernel page caches).
- **Whole-process vs. component timings:** Component timings (`BenchmarkResumeStart` / `TestResumeLatency`) measure `BuildPrimeBriefWithOptions` (`summary`) and `LoadStateBlock*` (`block`) in-process over an already-open `*store.Store`, excluding OS process launch and binary load overhead. Whole-process CLI timings measure end-to-end wall-clock execution of `sila prime --json --max-tokens=3000`.

## Root-Cause Profile (Baseline)

Profiling `BuildPrimeBriefWithOptions` + `LoadStateBlock` on the 600-goal fixture at `499fe16` exposed three compounding costs:

1. **Duplicate goal scan per start:** Both `BuildPrimeBriefWithOptions` (`internal/dream/prime.go`) and `LoadStateBlock` (`internal/dream/state_block.go`) independently called `goals.ScanGoalsReadOnly`, doubling goal-scan cost on every CLI `prime` and MCP `prime_context` call when session cards were present (`~4.26s` summary + `~4.15s` block = `~8.42s` combined).
2. **Per-goal `git rev-parse --git-common-dir` subprocess fork:** Inside `scanGoals`, `LoadEffectiveClaimReadOnly` called `SharedClaimPath` -> `ClaimsDir` -> `ResolveSharedSilaStateDir`, spawning `git rev-parse --git-common-dir` **600 times per scan** (1,200 forks across both builders).
3. **`O(N^2)` directory re-validation inside `scanGoals`:** Each per-goal helper (`GetActiveReopen`, `GetActiveCertification`, `GetActiveAuditReceipt`, `GetActiveSupersede`, `GetActiveRetrospective`, `LoadVerification`, and `loadEffectiveClaim`) re-called `resolveGoalsRootDir` -> `isValidGoalsDir` -> `os.ReadDir(goals/)` + `slices.SortFunc`, performing 4,200 full sorted directory listings of `goals/` per scan (`91.6%` of remaining CPU time and `389 MB` of allocations).

## Optimization Applied (`569` `resume-single-scan`)

- Added a request-local `dream.GoalSnapshot` keyed by normalized resolved goals root (never stored in package globals), shared explicitly between `BuildPrimeBriefWithOptions` and `LoadStateBlockWithSnapshot` across both `cmd/sila/prime.go` and `internal/mcp/handlers_project.go`, plus `dream.FinalizePrimeBudget` so `SerializedTotalTokens` accounts for attached `StateBlock`.
- Hoisted `ClaimsDir(rootDir)` once per `scanGoals` call and added `*InDir` helpers in `internal/goals` so `scanGoals` reads per-goal metadata files directly from the already-resolved goal directory.
- Exempted the numeric `--max-tokens` budget flag name from `ccli.IsSensitiveKeyName` so `sila prime --json --max-tokens=...` is not falsely rejected as a credential flag.

## Component Timings (In-Process, Monotonic Clock)

### Baseline (`499fe16`, `TestResumeLatency`, n=5 per scale)

| Scale | Summary p50 | Summary p95 | Block p50 | Block p95 | Combined p50 | Combined p95 | Fails |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `goals_0` | `39.75 ms` | `68.53 ms` | `3.60 ms` | `4.50 ms` | `43.78 ms` | `71.67 ms` | `0/5` |
| `goals_25` | `131.26 ms` | `134.05 ms` | `95.35 ms` | `96.16 ms` | `226.74 ms` | `230.16 ms` | `0/5` |
| `goals_600` | `4258.35 ms` | `5276.22 ms` | `4148.98 ms` | `4158.17 ms` | `8416.28 ms` | `9425.34 ms` | `0/5` |

### Post-Optimization (`BenchmarkResumeStart`, `-benchtime=30x -count=3 -benchmem`)

Command:

```bash
GOTOOLCHAIN=auto go test -run '^$' -bench '^BenchmarkResumeStart$' -benchtime=30x -count=3 -benchmem ./internal/dream
```

| Scale | Run 1 (`ms/op`) | Run 2 (`ms/op`) | Run 3 (`ms/op`) | Summary (`ms/op`) | Block (`ms/op`) | Alloc (`B/op`) | Allocs/op | Speedup vs Baseline |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `goals_0` | `39.29` | `38.97` | `39.73` | `36.41` | `2.46` | `6,558,033` | `51,431` | `1.1x` |
| `goals_25` | `54.13` | `53.06` | `52.69` | `50.29` | `2.34` | `7,360,995` | `57,334` | `4.3x` |
| `goals_600` | `391.39` | `394.53` | `393.89` | `389.53` | `3.08` | `68,639,175` | `853,368` | `21.4x` |

## Whole-Process CLI Timings (`sila prime --json --max-tokens=3000`)

Build command (external scratch directory):

```bash
SCRATCH=$(mktemp -d)
GOTOOLCHAIN=auto go build -o "$SCRATCH/sila" ./cmd/sila
```

### Baseline CLI (`499fe16`, single scan without session cards)

| Scale | Samples | p50 | p95 | Max Child RSS | Fails |
| :--- | ---: | ---: | ---: | ---: | ---: |
| `goals_0` | `10` | `77.58 ms` | `207.74 ms` | `35,036 KB` | `0/10` |
| `goals_25` | `10` | `173.96 ms` | `312.17 ms` | `36,536 KB` | `0/10` |
| `goals_600` | `3` | `4279.93 ms` | `4407.01 ms` | `40,644 KB` | `0/3` |

### Post-Optimization CLI (30 Fresh + 30 Warm Invocations per Scale)

| Scale | Fresh p50 (n=30) | Fresh p95 (n=30) | Warm p50 (n=30) | Warm p95 (n=30) | Max Child RSS | Fails | Target Status |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: | :--- |
| `goals_0` | `75.75 ms` | `92.37 ms` | `76.24 ms` | `83.40 ms` | `35,492 KB` | `0/60` | Pass |
| `goals_25` | `93.88 ms` | `102.36 ms` | `91.90 ms` | `97.22 ms` | `35,876 KB` | `0/60` | Pass (`-47%` vs baseline; `<= +10%` limit) |
| `goals_600` | `475.89 ms` | `870.98 ms` | `471.49 ms` | `492.64 ms` | `39,684 KB` | `0/60` | Pass (warm `<= 1500 ms`, fresh `<= 3000 ms`) |

### Raw Per-Run CLI Samples (ms, Post-Optimization)

- **`goals_0` fresh (30):** `211.24, 78.85, 75.97, 74.86, 75.75, 76.81, 73.4, 76.39, 74.06, 73.61, 73.69, 74.69, 74.69, 82.8, 92.37, 72.86, 79.22, 75.65, 75.75, 75.7, 77.6, 75.75, 79.78, 71.71, 76.21, 71.87, 78.24, 75.49, 79.63, 72.08`
- **`goals_0` warm (30):** `75.36, 73.11, 75.04, 78.6, 76.24, 79.85, 75.91, 76.65, 77.89, 83.5, 74.97, 73.91, 75.6, 77.79, 72.78, 76.6, 75.84, 77.21, 76.64, 77.42, 78.95, 79.72, 72.57, 73.24, 78.02, 74.83, 74.1, 78.69, 83.4, 75.86`
- **`goals_25` fresh (30):** `232.96, 95.78, 95.13, 91.64, 92.82, 90.78, 90.6, 94.14, 92.08, 95.65, 97.0, 100.43, 94.02, 97.5, 102.36, 93.88, 94.04, 92.34, 92.36, 93.47, 96.48, 91.49, 94.11, 95.06, 89.69, 98.5, 91.85, 88.85, 87.64, 90.37`
- **`goals_25` warm (30):** `89.67, 91.44, 94.58, 86.54, 92.38, 89.95, 90.71, 92.84, 89.18, 89.12, 97.22, 89.29, 88.51, 92.14, 90.92, 95.35, 91.48, 95.18, 92.93, 92.21, 91.9, 87.24, 94.03, 87.69, 92.1, 91.96, 89.12, 97.06, 94.47, 100.21`
- **`goals_600` fresh (30):** `683.44, 456.45, 473.66, 461.98, 461.53, 912.19, 870.98, 763.25, 802.61, 703.62, 490.46, 480.06, 495.74, 466.43, 458.27, 469.41, 443.68, 475.89, 461.74, 481.29, 469.81, 460.68, 480.81, 486.52, 510.51, 475.53, 485.05, 496.16, 468.14, 455.39`
- **`goals_600` warm (30):** `458.8, 469.34, 467.94, 479.12, 482.46, 482.81, 461.18, 475.52, 471.49, 478.19, 492.64, 464.04, 459.38, 459.68, 479.59, 470.04, 476.28, 464.52, 476.27, 482.25, 471.91, 470.94, 470.17, 466.24, 503.16, 482.73, 471.86, 482.14, 455.21, 464.69`

## Verification Commands

```bash
GOTOOLCHAIN=auto go test -count=1 -v -run '^TestResumeLatency$' ./internal/dream
GOTOOLCHAIN=auto go test -count=1 -v -run '^TestResumeLatencyReject$' ./internal/dream
GOTOOLCHAIN=auto go test -race -count=1 -v -run '^TestResumeSnapshot' ./internal/dream
GOTOOLCHAIN=auto go test -race -count=1 -v -run '^TestResumeMCPStart$' ./internal/mcp
GOTOOLCHAIN=auto go test -race -count=1 -v -run '^(TestResumeStart|TestResumeStartReject)$' ./cmd/sila
```
