package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/jadmadi/sila/internal/render"
	"github.com/jadmadi/sila/internal/store"
)

func TestReconcileDefaultsToActiveProjectUnlessGlobal(t *testing.T) {
	tmp := t.TempDir()
	projADir := filepath.Join(tmp, "proj-a")
	projBDir := filepath.Join(tmp, "proj-b")
	unregisteredDir := filepath.Join(tmp, "unregistered")
	for _, d := range []string{projADir, projBDir, unregisteredDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(projADir, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projBDir, "b.go"), []byte("package b\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(filepath.Join(tmp, "reconcile.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	pA, err := st.EnsureProject(projADir)
	if err != nil {
		t.Fatal(err)
	}
	pB, err := st.EnsureProject(projBDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertMemoWithProvenanceAndVisibility(pA.ID, "claim in A", "agent", projADir, []string{"a.go"}, "", store.VisibilityProject, store.Provenance{}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertMemoWithProvenanceAndVisibility(pB.ID, "claim in B", "agent", projBDir, []string{"b.go"}, "", store.VisibilityProject, store.Provenance{}); err != nil {
		t.Fatal(err)
	}

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(origWD)
		reconcileGlobalMode = false
	})

	if err := os.Chdir(projADir); err != nil {
		t.Fatal(err)
	}
	reconcileGlobalMode = false
	ui := render.New(os.Stdout, true)

	// 1. Default in registered project A checks only project A (1 claim).
	outLocal := captureStdout(t, func() {
		runReconcile(ui, st, "", true, false, true, false)
	})
	var resLocal map[string]any
	if err := json.Unmarshal([]byte(outLocal), &resLocal); err != nil {
		t.Fatalf("unmarshal local reconcile JSON: %v\n%s", err, outLocal)
	}
	if got := int(resLocal["total_checked"].(float64)); got != 1 {
		t.Fatalf("expected project-scoped reconcile to check 1 claim, got %d (%v)", got, resLocal)
	}

	// 2. --global in registered project A checks both projects (2 claims).
	reconcileGlobalMode = true
	outGlobal := captureStdout(t, func() {
		runReconcile(ui, st, "", true, false, true, false)
	})
	var resGlobal map[string]any
	if err := json.Unmarshal([]byte(outGlobal), &resGlobal); err != nil {
		t.Fatalf("unmarshal global reconcile JSON: %v\n%s", err, outGlobal)
	}
	if got := int(resGlobal["total_checked"].(float64)); got != 2 {
		t.Fatalf("expected --global reconcile to check 2 claims, got %d (%v)", got, resGlobal)
	}

	// 3. Unregistered directory falls back to all projects (2 claims).
	reconcileGlobalMode = false
	if err := os.Chdir(unregisteredDir); err != nil {
		t.Fatal(err)
	}
	outUnreg := captureStdout(t, func() {
		runReconcile(ui, st, "", true, false, true, false)
	})
	var resUnreg map[string]any
	if err := json.Unmarshal([]byte(outUnreg), &resUnreg); err != nil {
		t.Fatalf("unmarshal unregistered reconcile JSON: %v\n%s", err, outUnreg)
	}
	if got := int(resUnreg["total_checked"].(float64)); got != 2 {
		t.Fatalf("expected unregistered cwd reconcile to check 2 claims, got %d (%v)", got, resUnreg)
	}
}
