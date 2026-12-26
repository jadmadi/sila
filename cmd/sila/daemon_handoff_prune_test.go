package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/daemon"
	"github.com/jadmadi/sila/internal/store"
)

func TestDaemonSyncTickPrunesExpiredHandoffs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("SILA_DAEMON_SYNC", "1")
	t.Setenv("SILA_DAEMON_SYNC_INTERVAL", "100ms")

	dbPath := filepath.Join(t.TempDir(), "daemon-prune.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	project, err := st.EnsureProject(filepath.Join(home, "repo"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.InsertHandoff(store.Handoff{
		ID:        "hoff_daemon_expired",
		ProjectID: project.ID,
		Agent:     "agent",
		Branch:    "main",
		Summary:   "expired pending handoff",
		CreatedAt: time.Now().UTC().Add(-48 * time.Hour).Format(time.RFC3339),
		Status:    string(store.HandoffPending),
	}); err != nil {
		t.Fatal(err)
	}

	srv := daemon.NewServerWithStore(filepath.Join(t.TempDir(), "daemon.sock"), "test", st)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runDaemonSyncLoop(ctx, st, dbPath, srv)
	}()

	deadline := time.Now().Add(6 * time.Second)
	for {
		h, err := st.GetHandoff(context.Background(), "hoff_daemon_expired")
		if err != nil {
			cancel()
			<-done
			t.Fatal(err)
		}
		if h.Status == string(store.HandoffSuperseded) {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			<-done
			t.Fatalf("daemon sync tick did not prune expired handoff; status=%q", h.Status)
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	<-done
}
