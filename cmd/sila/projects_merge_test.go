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

func TestProjectsMergeDryRunCLI(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "merge_cli.db")

	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	keep, err := st.EnsureProject(filepath.Join(tmp, "keep"))
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	drop, err := st.EnsureProject(filepath.Join(tmp, "drop"))
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	if _, _, err := st.WriteRun("", "opencode", "1", []store.LoadMessage{{
		ProjectID:   drop.ID,
		ContentHash: "merge-cli-msg",
		TS:          "2026-09-20T08:00:00Z",
		Role:        "assistant",
		Content:     "dropped project data",
		Tool:        "opencode",
	}}); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	ui := render.New(os.Stdout, true)
	out := captureStdout(t, func() {
		runProjects(ui, dbPath, false, true, true, false, []string{"merge", keep.ID, drop.ID})
	})

	var res struct {
		DryRun   bool   `json:"dry_run"`
		Keep     string `json:"keep"`
		Drop     string `json:"drop"`
		Messages int    `json:"messages"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("merge dry-run output is not JSON: %q: %v", out, err)
	}
	if !res.DryRun || res.Keep != keep.ID || res.Drop != drop.ID {
		t.Fatalf("payload = %+v, want dry run of %s into %s", res, drop.ID, keep.ID)
	}
	if res.Messages != 1 {
		t.Fatalf("messages = %d, want 1", res.Messages)
	}
}

func TestProjectsMergeCLIResealsCleanLedgerAndReportsJSON(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "merge_ledger_cli.db")

	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	keep, err := st.EnsureProject(filepath.Join(tmp, "keep"))
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	drop, err := st.EnsureProject(filepath.Join(tmp, "drop"))
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	if _, err := st.InsertMemo(drop.ID, "memo moving on merge", "agent", "", nil); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	ui := render.New(os.Stdout, true)
	out := captureStdout(t, func() {
		runProjects(ui, dbPath, true, false, true, false, []string{"merge", keep.ID, drop.ID})
	})

	var res struct {
		Merged        bool   `json:"merged"`
		Keep          string `json:"keep"`
		Drop          string `json:"drop"`
		HashedFacts   int    `json:"hashed_facts"`
		LedgerChecked bool   `json:"ledger_checked"`
		LedgerIntact  bool   `json:"ledger_intact"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("merge JSON: %v\n%s", err, out)
	}
	if !res.Merged || res.HashedFacts != 1 || !res.LedgerChecked || !res.LedgerIntact {
		t.Fatalf("unexpected merge payload: %+v", res)
	}
}

func TestProjectsMergeEmptyDropStillChecksGlobalLedger(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "merge_empty_drop.db")

	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	keep, err := st.EnsureProject(filepath.Join(tmp, "keep"))
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	drop, err := st.EnsureProject(filepath.Join(tmp, "drop"))
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	tampered, err := st.InsertMemo(keep.ID, "keep memo", "agent", "", nil)
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	if _, err := st.DB.Exec(`UPDATE facts SET claim = 'tampered keep memo' WHERE id = ?`, tampered.ID); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	ui := render.New(os.Stdout, true)
	out := captureStdout(t, func() {
		runProjects(ui, dbPath, true, false, true, false, []string{"merge", keep.ID, drop.ID})
	})

	var res struct {
		Merged        bool `json:"merged"`
		HashedFacts   int  `json:"hashed_facts"`
		LedgerChecked bool `json:"ledger_checked"`
		LedgerIntact  bool `json:"ledger_intact"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("merge JSON: %v\n%s", err, out)
	}
	if !res.Merged || res.HashedFacts != 0 || !res.LedgerChecked || res.LedgerIntact {
		t.Fatalf("expected global audit to report ledger_intact=false for empty drop, got %+v", res)
	}
}

func TestPrintLedgerNoteIncludesNonDefaultDBFlag(t *testing.T) {
	customDB := filepath.Join(t.TempDir(), "custom store.db")
	ui := render.New(os.Stdout, true)
	out := captureStdout(t, func() {
		printLedgerNote(ui, customDB, 2, "old-proj", "new-proj")
	})
	if !strings.Contains(out, "--db='"+customDB+"'") {
		t.Fatalf("expected shell-quoted --db flag in rename note, got:\n%s", out)
	}
	if !strings.Contains(out, "--yes") {
		t.Fatalf("expected --yes in rebaseline command, got:\n%s", out)
	}

	// Even when SILA_DB matches DefaultDBPath(), --db must still be emitted.
	t.Setenv("SILA_DB", customDB)
	envOut := captureStdout(t, func() {
		printLedgerNote(ui, customDB, 1, "old-proj", "new-proj")
	})
	if !strings.Contains(envOut, "--db='"+customDB+"'") {
		t.Fatalf("expected --db flag when selected via SILA_DB, got:\n%s", envOut)
	}
}
