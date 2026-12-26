//go:build race

package assess

import "time"

// Race detector instrumentation adds ~5-10x CPU overhead on shared CI runners.
const battleTestPrimeBudget = 1 * time.Second
