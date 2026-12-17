//go:build race

package dream

import "time"

// Under -race instrumentation, pure-Go SQLite cold-cache queries take 5-10x
// longer than production; widen the fail-open guard budget so race builds
// exercise the real OOD path instead of timing out on the first term lookup.
// This stays above the worst-case sum of idfQueryTimeout across eight terms.
const oodTimeBudget = 60 * time.Second
