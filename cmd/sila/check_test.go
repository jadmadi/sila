package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jadmadi/sila/internal/render"
	"github.com/jadmadi/sila/internal/store"
)

func TestExecuteCheckNoSyncAndFactsVerify(t *testing.T) {
	repo := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "test@test.com"},
		{"config", "user.name", "Tester"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if err := cmd.Run(); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# Test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "README.md"}, {"commit", "-qm", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if err := cmd.Run(); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}

	dbPath := filepath.Join(t.TempDir(), "check.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.EnsureProject(repo)
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	if _, err := st.InsertMemo(p.ID, "grounded check fixture", "codex", repo, []string{"README.md"}); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()
	t.Setenv("SILA_DB", dbPath)

	origWD, _ := os.Getwd()
	if err := os.Chdir(repo); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	rep := executeCheck(dbPath, p.ID, repo, false, true, false, false, false)
	if !rep.Clean || rep.ExitCode != 0 {
		t.Fatalf("expected clean check report, got %+v (blockers=%+v)", rep, rep.Gate.Blockers)
	}
	if rep.Facts.Status != "pass" || rep.Facts.Missing != 0 {
		t.Fatalf("expected facts pass with 0 missing, got %+v", rep.Facts)
	}
	if rep.Sync.Status != "skipped" {
		t.Fatalf("expected --no-sync to skip sync, got %+v", rep.Sync)
	}

	ui := render.New(os.Stdout, true)
	jsonOut := captureStdout(t, func() {
		runCheck(ui, dbPath, p.ID, false, true, false, false, false, true, false)
	})
	if !strings.Contains(jsonOut, `"facts_verify"`) || !strings.Contains(jsonOut, `"clean": true`) {
		t.Fatalf("unexpected check JSON:\n%s", jsonOut)
	}

	// Removing the referenced file warns by default and fails under --strict.
	if err := os.Remove(filepath.Join(repo, "README.md")); err != nil {
		t.Fatal(err)
	}
	warnRep := executeCheck(dbPath, p.ID, repo, false, true, false, false, false)
	if !warnRep.Clean || warnRep.Facts.Status != "warn" {
		t.Fatalf("expected non-strict missing file to warn cleanly, got %+v", warnRep)
	}
	strictRep := executeCheck(dbPath, p.ID, repo, false, true, true, false, false)
	if strictRep.Clean || strictRep.ExitCode == 0 || strictRep.Facts.Status != "fail" {
		t.Fatalf("expected --strict missing file to fail check, got %+v", strictRep)
	}
}
