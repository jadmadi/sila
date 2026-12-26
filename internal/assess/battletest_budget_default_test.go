//go:build !race

package assess

import "time"

const battleTestPrimeBudget = 100 * time.Millisecond
