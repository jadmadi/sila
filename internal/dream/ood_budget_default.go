//go:build !race

package dream

import "time"

const oodTimeBudget = 10 * time.Millisecond
