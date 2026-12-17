//go:build !race

package store

import "time"

// idfQueryTimeout bounds one document-frequency lookup on production builds.
const idfQueryTimeout = 20 * time.Millisecond
