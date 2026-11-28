//go:build !windows

package skills

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAcquireLockMetadataAndRelease(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".skills.json.lock")

	lock, err := AcquireLock(path, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var info LockInfo
	if err := json.Unmarshal(data, &info); err != nil {
		t.Fatalf("lock metadata is not readable without a durable flush: %v", err)
	}
	if info.Token != lock.Token || info.PID != os.Getpid() {
		t.Fatalf("metadata = %+v, want token %s pid %d", info, lock.Token, os.Getpid())
	}

	if _, err := AcquireLock(path, 30*time.Millisecond); !errors.Is(err, ErrLockTimeout) {
		t.Fatalf("second acquire = %v, want ErrLockTimeout", err)
	}
	if err := lock.Unlock(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("lock file still exists after unlock: %v", err)
	}

	next, err := AcquireLock(path, time.Second)
	if err != nil {
		t.Fatalf("reacquire after unlock: %v", err)
	}
	if err := next.Unlock(); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkAcquireLock(b *testing.B) {
	dir := b.TempDir()
	path := filepath.Join(dir, ".skills.json.lock")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		lock, err := AcquireLock(path, time.Second)
		if err != nil {
			b.Fatal(err)
		}
		if err := lock.Unlock(); err != nil {
			b.Fatal(err)
		}
	}
}
