package store

import (
	"path/filepath"
	"testing"
)

func quarantineFixture(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "quarantine.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	facts := []Fact{
		{ID: "rewaq-1", ProjectID: "rewaq", Claim: "rewaq one", Kind: "code_claim"},
		{ID: "rewaq-2", ProjectID: "rewaq", Claim: "rewaq two", Kind: "code_claim"},
		{ID: "rewaq-3", ProjectID: "rewaq", Claim: "rewaq three", Kind: "code_claim"},
		{ID: "etba3-1", ProjectID: "etba3.app", Claim: "etba3 one", Kind: "code_claim"},
	}
	for _, f := range facts {
		if err := st.UpsertFact(f); err != nil {
			t.Fatalf("upsert %s: %v", f.ID, err)
		}
	}
	return st
}

func TestVerifyChainProjectIsolation(t *testing.T) {
	st := quarantineFixture(t)

	res, err := st.VerifyChain("")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Intact {
		t.Fatalf("fresh chain is not intact: %+v", res.Violations)
	}

	if _, err := st.DB.Exec(`UPDATE facts SET claim='tampered rewaq claim' WHERE id='rewaq-2'`); err != nil {
		t.Fatal(err)
	}

	res, err = st.VerifyChain("etba3.app")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Intact {
		t.Fatalf("in-scope etba3 chain must stay intact: %+v", res.Violations)
	}
	if res.TotalBlocks != 1 {
		t.Fatalf("etba3 TotalBlocks = %d, want 1", res.TotalBlocks)
	}
	if res.ProjectScope != "etba3.app" {
		t.Fatalf("ProjectScope = %q, want etba3.app", res.ProjectScope)
	}
	if res.OutOfScopeViolations == 0 {
		t.Fatal("expected out-of-scope corruption to be reported")
	}

	res, err = st.VerifyChain("")
	if err != nil {
		t.Fatal(err)
	}
	if res.Intact {
		t.Fatal("global chain must fail after tampering")
	}
}

func TestQuarantineCorruptFacts(t *testing.T) {
	st := quarantineFixture(t)
	if _, err := st.DB.Exec(`UPDATE facts SET claim='tampered rewaq claim' WHERE id='rewaq-2'`); err != nil {
		t.Fatal(err)
	}

	dry, err := st.QuarantineCorruptFacts("rewaq", true)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if !dry.DryRun || dry.QuarantinedCount != 1 || dry.QuarantinedIDs[0] != "rewaq-2" {
		t.Fatalf("dry report = %+v", dry)
	}
	if dry.ResealedBlocks == 0 {
		t.Fatal("dry run should report the blocks it would re-seal")
	}
	var status string
	if err := st.DB.QueryRow(`SELECT review_status FROM facts WHERE id='rewaq-2'`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status == "quarantined" {
		t.Fatal("dry run mutated review_status")
	}

	rep, err := st.QuarantineCorruptFacts("rewaq", false)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if rep.QuarantinedCount != 1 || rep.NewTipHash == "" {
		t.Fatalf("report = %+v", rep)
	}
	if err := st.DB.QueryRow(`SELECT review_status FROM facts WHERE id='rewaq-2'`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "quarantined" {
		t.Fatalf("review_status = %q, want quarantined", status)
	}
	var incidents int
	if err := st.DB.QueryRow(`SELECT count(*) FROM fact_incidents WHERE fact_id='rewaq-2' AND incident_type='quarantine'`).Scan(&incidents); err != nil {
		t.Fatal(err)
	}
	if incidents != 1 {
		t.Fatalf("quarantine incidents = %d, want 1", incidents)
	}
	var remaining int
	if err := st.DB.QueryRow(`SELECT count(*) FROM facts WHERE id='rewaq-2'`).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 1 {
		t.Fatal("quarantine deleted the fact row")
	}

	res, err := st.VerifyChain("")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Intact || len(res.Violations) != 0 {
		t.Fatalf("global chain not re-sealed: %+v", res.Violations)
	}
}

func TestQuarantineCorruptFactsRequiresProject(t *testing.T) {
	st := quarantineFixture(t)
	before := countFacts(t, st)
	if _, err := st.QuarantineCorruptFacts("", false); err == nil {
		t.Fatal("quarantine without a project must fail")
	}
	if after := countFacts(t, st); after != before {
		t.Fatalf("rejected quarantine mutated facts: %d -> %d", before, after)
	}
}

func countFacts(t *testing.T, st *Store) int {
	t.Helper()
	var n int
	if err := st.DB.QueryRow(`SELECT count(*) FROM facts`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
