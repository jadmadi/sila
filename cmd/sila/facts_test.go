package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jadmadi/sila/internal/render"
	"github.com/jadmadi/sila/internal/store"
)

func TestFactsCLI_VerifyAndRebaseline(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "facts_cli.db")

	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if err := st.SaveFact(store.Fact{ID: "f_cli_1", ProjectID: "p", Claim: "Authentic claim"}); err != nil {
		t.Fatal(err)
	}

	ui := render.New(os.Stdout, true)

	// 1. Verify JSON on clean store
	out := captureStdout(t, func() {
		runFactsVerify(ui, st, "p", true, false, nil)
	})
	var audit store.ChainAuditResult
	if err := json.Unmarshal([]byte(out), &audit); err != nil {
		t.Fatalf("expected JSON audit, got: %s (err: %v)", out, err)
	}
	if !audit.Intact || audit.TotalBlocks != 1 {
		t.Fatalf("expected 1 intact block, got %+v", audit)
	}

	// 2. Tamper directly in SQLite
	if _, err := st.DB.Exec(`UPDATE facts SET claim = 'Tampered claim' WHERE id = 'f_cli_1'`); err != nil {
		t.Fatal(err)
	}

	// 3. Rebaseline with reason
	rebOut := captureStdout(t, func() {
		runFactsRebaseline(ui, st, true, "", []string{"--reason=operator approved migration", "--yes", "--allow-no-backup"})
	})
	var rebResult map[string]any
	if err := json.Unmarshal([]byte(rebOut), &rebResult); err != nil {
		t.Fatalf("expected JSON rebaseline result, got: %s (err: %v)", rebOut, err)
	}
	if rebResult["reason"] != "operator approved migration" {
		t.Errorf("expected reason 'operator approved migration', got %v", rebResult["reason"])
	}

	// 4. Human text rebaseline output contains security warning
	textOut := captureStdout(t, func() {
		runFactsRebaseline(ui, st, false, "", []string{"--reason=manual test", "--yes", "--allow-no-backup"})
	})
	if !strings.Contains(textOut, "DOES NOT recover original truth") {
		t.Errorf("expected security notice in rebaseline text output, got: %s", textOut)
	}
}

// TestFactsCLI_RootReasonFlagReachesRebaseline is the regression for the
// silently ignored --reason: the root flagset defines it (goals reopen), so
// Go's flag package consumes `sila facts rebaseline --reason=...` — the syntax
// the ledger auditor prints — before the facts subcommand sees it. The dispatch
// layer now hands the value over; without that, the ledger records the default
// reason and the operator's explanation is lost.
func TestFactsCLI_RootReasonFlagReachesRebaseline(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "facts_reason.db")

	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveFact(store.Fact{ID: "f_reason_1", ProjectID: "p", Claim: "Authentic claim"}); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	ui := render.New(os.Stdout, true)
	out := captureStdout(t, func() {
		runFacts(ui, dbPath, "", true, false, false, "authorized: project rename example-client.com->github", []string{"rebaseline", "--yes", "--allow-no-backup"})
	})
	var res map[string]any
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("expected JSON rebaseline result, got: %s (err: %v)", out, err)
	}
	if res["reason"] != "authorized: project rename example-client.com->github" {
		t.Errorf("root --reason did not reach the rebaseline, got %v", res["reason"])
	}
}

func TestFactsCLI_RecheckRefs(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "present.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(tmp, "recheck_cli.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p, err := st.EnsureProject(repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveFact(store.Fact{ID: "f_recheck", ProjectID: p.ID, Claim: "missing ref", RepoFiles: []string{"missing.txt"}, FileRefsExist: true, Confidence: "grounded"}); err != nil {
		t.Fatal(err)
	}
	ui := render.New(os.Stdout, true)

	out := captureStdout(t, func() {
		runFactsRecheckRefs(ui, st, p.ID, true, []string{"--dry-run"})
	})
	var dry store.FileRefRecheckResult
	if err := json.Unmarshal([]byte(out), &dry); err != nil {
		t.Fatalf("dry-run JSON: %v\n%s", err, out)
	}
	if !dry.DryRun || dry.Checked != 1 || dry.NewlyStale != 1 {
		t.Fatalf("dry run = %+v", dry)
	}

	out = captureStdout(t, func() {
		runFactsRecheckRefs(ui, st, p.ID, true, nil)
	})
	var applied store.FileRefRecheckResult
	if err := json.Unmarshal([]byte(out), &applied); err != nil {
		t.Fatalf("apply JSON: %v\n%s", err, out)
	}
	if applied.DryRun || applied.Missing != 1 || applied.NewlyStale != 1 {
		t.Fatalf("applied = %+v", applied)
	}
}

func TestFactsCLI_LivenessAndRetire(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "liveness.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p, err := st.EnsureProject(filepath.Join(tmp, "repo"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveFact(store.Fact{ID: "f-live", ProjectID: p.ID, Claim: "Rule: keep this", Kind: "invariant", Confidence: "invariant"}); err != nil {
		t.Fatal(err)
	}
	ui := render.New(os.Stdout, true)

	out := captureStdout(t, func() {
		runFactsLiveness(ui, st, p.ID, true, nil)
	})
	var res struct {
		Signals []store.NegativeSignal `json:"signals"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("liveness JSON: %v\n%s", err, out)
	}
	if len(res.Signals) != 1 || res.Signals[0].RuleID != "f-live" {
		t.Fatalf("liveness signals = %+v", res.Signals)
	}

	out = captureStdout(t, func() {
		runFactsRetire(ui, st, p.ID, true, "obsolete rule", []string{"f-live"})
	})
	var retired struct {
		Retired bool `json:"retired"`
	}
	if err := json.Unmarshal([]byte(out), &retired); err != nil || !retired.Retired {
		t.Fatalf("retire JSON = %s (err %v)", out, err)
	}
	fact, err := st.FactByID("f-live")
	if err != nil || fact == nil || fact.ReviewStatus != "archived" {
		t.Fatalf("fact after retire = %+v err=%v", fact, err)
	}
}
