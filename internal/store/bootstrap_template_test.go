package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
)

func dumpSchemaObjects(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.Query(`SELECT type, name, COALESCE(sql, '') FROM sqlite_master WHERE name NOT LIKE 'sqlite_%' ORDER BY type, name`)
	if err != nil {
		t.Fatalf("query sqlite_master: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var typ, name, ddl string
		if err := rows.Scan(&typ, &name, &ddl); err != nil {
			t.Fatalf("scan sqlite_master: %v", err)
		}
		out = append(out, typ+"|"+name+"|"+ddl)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate sqlite_master: %v", err)
	}
	return out
}

func TestBootstrapSingleTxAndTemplateParity(t *testing.T) {
	dir := t.TempDir()

	// 1. Fresh DB with full Smoke A/B validation and template disabled.
	t.Setenv("SILA_SKIP_SMOKE_AB", "")
	t.Setenv("SILA_NO_DB_TEMPLATE", "1")
	directPath := filepath.Join(dir, "direct.db")
	direct, err := Open(directPath)
	if err != nil {
		t.Fatalf("Open(direct) with Smoke A/B failed: %v", err)
	}
	defer direct.Close()

	if err := direct.QuickCheck(); err != nil {
		t.Fatalf("direct QuickCheck failed: %v", err)
	}
	var directVer int
	if err := direct.DB.QueryRow("PRAGMA user_version").Scan(&directVer); err != nil {
		t.Fatal(err)
	}
	if directVer != CurrentSchemaVersion() {
		t.Fatalf("direct user_version = %d, want %d", directVer, CurrentSchemaVersion())
	}

	// 2. Fresh DBs with in-process template enabled (open two so the second is
	// guaranteed to hit the cached template path regardless of prior tests).
	t.Setenv("SILA_NO_DB_TEMPLATE", "")
	first, err := Open(filepath.Join(dir, "first.db"))
	if err != nil {
		t.Fatalf("Open(first) failed: %v", err)
	}
	_ = first.Close()

	seededPath := filepath.Join(dir, "seeded.db")
	seeded, err := Open(seededPath)
	if err != nil {
		t.Fatalf("Open(seeded) failed: %v", err)
	}
	defer seeded.Close()

	if err := seeded.QuickCheck(); err != nil {
		t.Fatalf("seeded QuickCheck failed: %v", err)
	}
	var seededVer int
	if err := seeded.DB.QueryRow("PRAGMA user_version").Scan(&seededVer); err != nil {
		t.Fatal(err)
	}
	if seededVer != CurrentSchemaVersion() {
		t.Fatalf("seeded user_version = %d, want %d", seededVer, CurrentSchemaVersion())
	}

	wantSchema := dumpSchemaObjects(t, direct.DB)
	gotSchema := dumpSchemaObjects(t, seeded.DB)
	if len(wantSchema) != len(gotSchema) {
		t.Fatalf("schema object count mismatch: seeded=%d direct=%d", len(gotSchema), len(wantSchema))
	}
	for i := range wantSchema {
		if wantSchema[i] != gotSchema[i] {
			t.Fatalf("schema object[%d] mismatch:\nwant: %s\ngot:  %s", i, wantSchema[i], gotSchema[i])
		}
	}

	// 3. Reopening a populated DB must never overwrite existing rows.
	if _, err := seeded.InsertMemo("proj-keep", "preserve existing data", "test", "", nil); err != nil {
		t.Fatalf("InsertMemo: %v", err)
	}
	if err := seeded.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(seededPath)
	if err != nil {
		t.Fatalf("reopen seeded DB: %v", err)
	}
	defer reopened.Close()
	var count int
	if err := reopened.DB.QueryRow(`SELECT COUNT(*) FROM facts WHERE project_id = 'proj-keep'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected 1 preserved fact after reopen, got %d", count)
	}
}

func TestBootstrapIncrementalUpgradeWithSmokeAB(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "upgrade.db")

	// Start with a fresh migrated DB, rewind user_version by 1, and reopen with
	// Smoke A/B enabled so the incremental (currentVersion > 0) path is tested.
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	prev := CurrentSchemaVersion() - 1
	if prev < 1 {
		t.Skip("schema has fewer than 2 versions")
	}
	if _, err := st.DB.Exec(fmt.Sprintf("PRAGMA user_version = %d", prev)); err != nil {
		_ = st.Close()
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	t.Setenv("SILA_SKIP_SMOKE_AB", "")
	upgraded, err := Open(path)
	if err != nil {
		t.Fatalf("incremental Smoke A/B upgrade failed: %v", err)
	}
	defer upgraded.Close()

	var ver int
	if err := upgraded.DB.QueryRow("PRAGMA user_version").Scan(&ver); err != nil {
		t.Fatal(err)
	}
	if ver != CurrentSchemaVersion() {
		t.Fatalf("upgraded user_version = %d, want %d", ver, CurrentSchemaVersion())
	}
	if err := upgraded.QuickCheck(); err != nil {
		t.Fatalf("upgraded QuickCheck failed: %v", err)
	}
}

func TestBootstrapTemplateConcurrentOpen(t *testing.T) {
	dir := t.TempDir()
	const workers = 8
	var wg sync.WaitGroup
	errCh := make(chan error, workers)

	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			p := filepath.Join(dir, fmt.Sprintf("concurrent-%d.db", idx))
			st, err := Open(p)
			if err != nil {
				errCh <- fmt.Errorf("worker %d Open: %w", idx, err)
				return
			}
			defer st.Close()
			if err := st.QuickCheck(); err != nil {
				errCh <- fmt.Errorf("worker %d QuickCheck: %w", idx, err)
				return
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}
}
