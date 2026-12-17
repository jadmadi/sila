//go:build race

package store

import "time"

// Under -race instrumentation, pure-Go SQLite queries run 5-10x slower; widen
// the guard timeout so cold-cache lookups in race test suites do not time out
// and poison fail-open callers such as EvaluateOOD.
const idfQueryTimeout = 5 * time.Second
