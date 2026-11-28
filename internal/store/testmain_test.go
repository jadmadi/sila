package store

import (
	"os"
	"testing"
)

// TestMain keeps the store suite inside its runtime budget. Every test opens a
// fresh database and replays all migrations; the migration smoke A/B is covered
// by internal/andon and by production opens, so the unit suite skips it unless
// the caller explicitly asks otherwise. Set SILA_SMOKE_AB=force to keep the
// smoke validation in an individual run.
func TestMain(m *testing.M) {
	if os.Getenv("SILA_SKIP_SMOKE_AB") == "" && os.Getenv("SILA_SMOKE_AB") != "force" {
		_ = os.Setenv("SILA_SKIP_SMOKE_AB", "1")
	}
	os.Exit(m.Run())
}
