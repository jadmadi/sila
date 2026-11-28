package main

import (
	"sort"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/store"
)

func TestCommitResolverPerformance(t *testing.T) {
	repoDir, dbPath, chain := commitFixture(t)
	projectID := store.ProjectID(repoDir)
	insertSession(t, dbPath, projectID, "s-perf", chain[1])
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	base := time.Now().UTC().Add(-time.Hour)
	for i := 0; i < 100; i++ {
		receipt := store.CommitReceipt{
			CommitSHA: "fixture" + time.Duration(i).String(), ProjectID: projectID,
			SessionID: "filler", Source: "ancestry", CreatedAt: base.Add(time.Duration(i) * time.Second),
		}
		if err := st.SaveCommitReceipt(receipt); err != nil {
			t.Fatal(err)
		}
	}
	const runs = 100
	// The gate runs this package in parallel with the rest of the repository.
	// A single batch can absorb another test's CPU burst, so take the best p95
	// of three batches: a real regression keeps every batch over budget.
	const batches = 3
	var best time.Duration
	for batch := 0; batch < batches; batch++ {
		durations := make([]time.Duration, 0, runs)
		for i := 0; i < runs; i++ {
			start := time.Now()
			receipt, found, err := resolveCommitReceipt(st, projectID, repoDir)
			durations = append(durations, time.Since(start))
			if err != nil || !found || receipt.SessionID != "s-perf" {
				t.Fatalf("batch %d run %d: found=%v err=%v", batch, i, found, err)
			}
		}
		sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
		p95 := durations[int(float64(runs)*0.95)-1]
		t.Logf("batch %d resolver p95 = %s over %d runs on a 100-receipt fixture", batch, p95, runs)
		if best == 0 || p95 < best {
			best = p95
		}
	}
	if best > 15*time.Millisecond {
		t.Fatalf("resolver p95 %s exceeds 15ms in all %d batches", best, batches)
	}
}
