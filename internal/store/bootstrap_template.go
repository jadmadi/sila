package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
)

var (
	freshOpenCount      atomic.Int64
	schemaTemplateOnce  sync.Once
	schemaTemplateBytes []byte
	schemaTemplateErr   error
)

// maybeSeedFreshDB seeds a brand-new, non-existent SQLite database file from an
// in-process verified schema snapshot once the process has opened more than one
// fresh store. Single-store CLI runs bypass the cache completely (paying only
// one single-transaction bootstrap), while multi-store processes and test suites
// avoid replaying all migrations on every fresh database.
//
// Seeding is strictly best-effort and atomic via os.Link: existing files and
// concurrent openers are never clobbered, and any error falls back to normal
// migration in openDirect. Set SILA_NO_DB_TEMPLATE=1 to disable.
func maybeSeedFreshDB(path string) {
	if os.Getenv("SILA_NO_DB_TEMPLATE") == "1" {
		return
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		return
	}
	// Avoid building an extra temp template for single-shot CLI invocations.
	if freshOpenCount.Add(1) == 1 {
		return
	}
	data, err := getSchemaTemplateBytes()
	if err != nil || len(data) == 0 {
		return
	}
	_ = writeTemplateAtomically(path, data)
}

func getSchemaTemplateBytes() ([]byte, error) {
	schemaTemplateOnce.Do(func() {
		schemaTemplateBytes, schemaTemplateErr = buildSchemaTemplateBytes()
	})
	return schemaTemplateBytes, schemaTemplateErr
}

func buildSchemaTemplateBytes() ([]byte, error) {
	tmpDir, err := os.MkdirTemp("", "sila-schema-template-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	tmplPath := filepath.Join(tmpDir, "template.db")
	dsn := fmt.Sprintf("file:%s?_txlock=immediate&_pragma=busy_timeout(%d)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)", tmplPath, BusyTimeoutMS)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, _ = db.Exec(fmt.Sprintf("PRAGMA busy_timeout=%d", BusyTimeoutMS))
	_, _ = db.Exec("PRAGMA foreign_keys = ON")

	if err := migrate(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	if _, err := db.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		_ = db.Close()
		return nil, err
	}
	// Switch to DELETE journal mode before reading so the cached bytes form a
	// clean, self-contained single-file SQLite snapshot with no WAL sidecars.
	if _, err := db.Exec("PRAGMA journal_mode = DELETE"); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := db.Close(); err != nil {
		return nil, err
	}
	return os.ReadFile(tmplPath)
}

func writeTemplateAtomically(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmpFile, err := os.CreateTemp(dir, ".sila-seed-*")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	defer func() { _ = os.Remove(tmpPath) }()

	if err := tmpFile.Chmod(0o600); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	// os.Link fails with EEXIST if path appeared concurrently, never overwriting.
	return os.Link(tmpPath, path)
}
