package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jadmadi/sila/internal/daemon"
	"github.com/jadmadi/sila/internal/ingest"
	"github.com/jadmadi/sila/internal/loaders"
	"github.com/jadmadi/sila/internal/release"
	"github.com/jadmadi/sila/internal/render"
	"github.com/jadmadi/sila/internal/store"
	"github.com/jadmadi/sila/internal/version"
)

func daemonSocketFrom(args []string) string {
	for _, arg := range args {
		if strings.HasPrefix(arg, "--socket=") {
			return strings.TrimSpace(strings.TrimPrefix(arg, "--socket="))
		}
	}
	return daemon.DefaultSocketPath()
}

func daemonDBFrom(args []string, fallback string) string {
	for _, arg := range args {
		if strings.HasPrefix(arg, "--db=") {
			return strings.TrimSpace(strings.TrimPrefix(arg, "--db="))
		}
	}
	return fallback
}

// runDaemonCmd implements start, stop, and status.
func runDaemonCmd(ui render.UI, dbPath string, jsonOut, rootDryRun, rootForce bool, args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: sila daemon <start|stop|restart|status> [--foreground] [--socket=<path>] [--db=<path>]")
		os.Exit(2)
	}
	sub := args[0]
	socket := daemonSocketFrom(args)
	db := daemonDBFrom(args, dbPath)
	pidPath := filepath.Join(filepath.Dir(socket), "sila.pid")
	foreground := false
	dryRun, force := rootDryRun, rootForce
	for _, arg := range args[1:] {
		switch arg {
		case "--foreground":
			foreground = true
		case "--dry-run":
			dryRun = true
		case "--force":
			force = true
		}
	}
	switch sub {
	case "start":
		pid, err := startDaemon(ui, db, socket, pidPath, foreground, jsonOut)
		if errors.Is(err, errDaemonAlreadyRunning) {
			printDaemonRunning(ui, jsonOut)
			return
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "sila daemon: %v\n", err)
			os.Exit(1)
		}
		if jsonOut {
			emitJSON(map[string]any{"pid": pid, "socket": socket, "status": "started"})
		} else {
			fmt.Fprintf(os.Stdout, "daemon started pid=%d socket=%s\n", pid, socket)
		}
	case "stop":
		oldPID, err := stopDaemon(socket, pidPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "sila daemon: %v\n", err)
			os.Exit(1)
		}
		if oldPID == 0 {
			fmt.Fprintln(os.Stdout, "daemon not running")
		} else if jsonOut {
			emitJSON(map[string]any{"stopped": true, "pid": oldPID})
		} else {
			fmt.Fprintln(os.Stdout, "daemon stopped")
		}
	case "restart":
		if err := restartDaemon(ui, db, socket, pidPath, foreground, jsonOut, dryRun, force); err != nil {
			emitRestartError(jsonOut, "sila daemon", err)
			os.Exit(1)
		}
	case "status":
		client, err := daemon.Dial(socket, 500*time.Millisecond)
		if err != nil {
			if jsonOut {
				emitJSON(map[string]any{"running": false, "socket": socket})
			} else {
				fmt.Fprint(os.Stdout, renderDaemonStopped(ui, socket))
			}
			return
		}
		defer client.Close()
		raw, err := client.Call(context.Background(), "status", nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, "sila daemon: %v\n", err)
			os.Exit(1)
		}
		if jsonOut {
			fmt.Fprintln(os.Stdout, string(raw))
			return
		}
		view, decodeErr := decodeDaemonStatus(raw)
		if decodeErr != nil {
			fmt.Fprintf(os.Stderr, "sila daemon: %v\n", decodeErr)
			os.Exit(1)
		}
		fmt.Fprint(os.Stdout, renderDaemonStatus(ui, view))
	default:
		fmt.Fprintf(os.Stderr, "sila daemon: unknown subcommand %q\n", sub)
		os.Exit(2)
	}
}

var errDaemonAlreadyRunning = errors.New("daemon already running")

func readDaemonPID(pidPath string) int {
	raw, err := os.ReadFile(pidPath)
	if err != nil {
		return 0
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
	return pid
}

func pidOrNil(pid int) any {
	if pid <= 0 {
		return nil
	}
	return pid
}

func startDaemon(ui render.UI, db, socket, pidPath string, foreground, jsonOut bool) (int, error) {
	if client, err := daemon.Dial(socket, 300*time.Millisecond); err == nil {
		_ = client.Close()
		return 0, errDaemonAlreadyRunning
	}
	if !daemon.SameOwner(pidPath) {
		return 0, fmt.Errorf("pid file belongs to another user")
	}
	if _, err := os.Stat(socket); err == nil {
		lock, lockErr := daemon.AcquireLock(pidPath)
		if lockErr == daemon.ErrLocked {
			return 0, errDaemonAlreadyRunning
		}
		if lockErr == nil {
			lock.Release()
		}
		_ = os.Remove(socket)
	}
	if foreground {
		runDaemonForeground(ui, db, socket, pidPath, jsonOut)
		return os.Getpid(), nil
	}
	exe, err := os.Executable()
	if err != nil {
		return 0, err
	}
	child := exec.Command(exe, "daemon", "start", "--foreground", "--socket="+socket, "--db="+db)
	child.Stdout = nil
	child.Stderr = nil
	daemon.Detach(child)
	if err := child.Start(); err != nil {
		return 0, err
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if client, err := daemon.Dial(socket, 200*time.Millisecond); err == nil {
			_ = client.Close()
			return child.Process.Pid, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return 0, fmt.Errorf("start timed out")
}

func stopDaemon(socket, pidPath string) (int, error) {
	oldPID := readDaemonPID(pidPath)
	client, err := daemon.Dial(socket, 500*time.Millisecond)
	if err != nil {
		_ = os.Remove(pidPath)
		return oldPID, nil
	}
	_, callErr := client.Call(context.Background(), "shutdown", nil)
	_ = client.Close()
	if callErr != nil {
		return oldPID, callErr
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := daemon.Dial(socket, 100*time.Millisecond); err != nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, err := daemon.Dial(socket, 100*time.Millisecond); err == nil {
		return oldPID, fmt.Errorf("daemon pid %d did not stop", oldPID)
	}
	_ = os.Remove(socket)
	_ = os.Remove(pidPath)
	return oldPID, nil
}

func restartDaemon(ui render.UI, db, socket, pidPath string, foreground, jsonOut, dryRun, force bool) error {
	lockPath := filepath.Join(filepath.Dir(socket), "sila.restart.lock")
	lock, err := daemon.AcquireLock(lockPath)
	if err != nil {
		return fmt.Errorf("restart lock: %w", err)
	}
	defer lock.Release()
	client, dialErr := daemon.Dial(socket, 500*time.Millisecond)
	running := dialErr == nil
	if client != nil {
		_ = client.Close()
	}
	oldPID := readDaemonPID(pidPath)
	if dryRun {
		if jsonOut {
			emitJSON(map[string]any{"action": "restart", "old_pid": pidOrNil(oldPID), "new_pid": nil, "socket": socket, "dry_run": true, "forced": false})
		} else {
			fmt.Fprintf(os.Stdout, "would restart daemon: running=%v old_pid=%d socket=%s\n", running, oldPID, socket)
		}
		return nil
	}
	if !daemon.SameOwner(pidPath) {
		return fmt.Errorf("pid file belongs to another user")
	}
	if !running {
		_ = os.Remove(socket)
		_ = os.Remove(pidPath)
	}
	forced := false
	if running {
		if _, err := stopDaemon(socket, pidPath); err != nil {
			if !force {
				return err
			}
			if err := forceStopDaemon(pidPath); err != nil {
				return err
			}
			forced = true
			_ = os.Remove(socket)
			_ = os.Remove(pidPath)
		}
	}
	newPID, err := startDaemon(ui, db, socket, pidPath, foreground, false)
	if errors.Is(err, errDaemonAlreadyRunning) {
		return fmt.Errorf("daemon is still running after restart")
	}
	if err != nil {
		return err
	}
	if jsonOut {
		emitJSON(map[string]any{"action": "restart", "old_pid": pidOrNil(oldPID), "new_pid": newPID, "socket": socket, "dry_run": false, "forced": forced})
	} else {
		fmt.Fprintf(os.Stdout, "daemon restarted old_pid=%d new_pid=%d socket=%s\n", oldPID, newPID, socket)
	}
	return nil
}

func forceStopDaemon(pidPath string) error {
	pid := readDaemonPID(pidPath)
	if pid <= 0 {
		return fmt.Errorf("no daemon pid to force stop")
	}
	if !daemon.SameOwner(pidPath) {
		return fmt.Errorf("pid file belongs to another user")
	}
	if !daemonProcess(pid) {
		return fmt.Errorf("pid %d is not a sila daemon", pid)
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	if err := proc.Signal(syscall.SIGTERM); err != nil {
		return err
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if err := proc.Signal(syscall.Signal(0)); err != nil {
			_ = os.Remove(pidPath)
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("daemon pid %d did not exit after SIGTERM", pid)
}

func daemonProcess(pid int) bool {
	args, ok := daemon.ProcessArgs(pid)
	return ok && isSilaDaemonArgs(args)
}

// isSilaDaemonArgs requires the exact daemon argv, not a loose substring.
func isSilaDaemonArgs(args []string) bool {
	if len(args) < 3 {
		return false
	}
	base := strings.TrimSuffix(filepath.Base(args[0]), ".exe")
	return base == "sila" && args[1] == "daemon" && args[2] == "start"
}

func printDaemonRunning(ui render.UI, jsonOut bool) {
	if jsonOut {
		emitJSON(map[string]any{"running": true, "status": "daemon already running"})
		return
	}
	fmt.Fprintln(os.Stdout, "daemon already running")
}

func runDaemonForeground(ui render.UI, db, socket, pidPath string, jsonOut bool) {
	lock, err := daemon.AcquireLock(pidPath)
	if err == daemon.ErrLocked {
		printDaemonRunning(ui, jsonOut)
		return
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "sila daemon: %v\n", err)
		os.Exit(1)
	}
	defer lock.Release()
	defer os.Remove(pidPath)
	if err := lock.WritePID(os.Getpid()); err != nil {
		fmt.Fprintf(os.Stderr, "sila daemon: %v\n", err)
		os.Exit(1)
	}
	st, err := openMCPStore(db)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sila daemon: %v\n", err)
		os.Exit(1)
	}
	defer st.Close()
	server := daemon.NewServerWithStore(socket, version.Version, st)
	server.AddLifecycleHandlers()
	if err := server.Listen(); err != nil {
		fmt.Fprintf(os.Stderr, "sila daemon: %v\n", err)
		os.Exit(1)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-signals
		cancel()
	}()
	go runDaemonSyncLoop(ctx, st, db, server)
	_ = server.Serve(ctx)
}

func runDaemonSyncLoop(ctx context.Context, st *store.Store, dbPath string, server *daemon.Server) {
	if os.Getenv("SILA_DAEMON_SYNC") == "0" {
		return
	}
	interval := 30 * time.Second
	if raw := strings.TrimSpace(os.Getenv("SILA_DAEMON_SYNC_INTERVAL")); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d >= 100*time.Millisecond {
			interval = d
		}
	}
	runTick := func() {
		if ctx.Err() != nil {
			return
		}
		_, _ = st.PruneExpiredHandoffs(ctx, store.HandoffBulkFilter{Now: time.Now().UTC()})
		if spooler, err := loaders.NewSpooler(loaders.DefaultSpoolDir()); err == nil {
			_, _ = spooler.Drain(st, nil)
		}
		results, err := ingest.Run(st, ingest.Options{
			Ctx:   ctx,
			Since: time.Now().UTC().Add(-6 * time.Hour),
			Out:   io.Discard,
		})
		if err != nil {
			return
		}
		var newRec, merged int64
		for _, r := range results {
			if r.Error == nil {
				newRec += int64(r.NewRecords)
				merged += int64(r.Merged)
			}
		}
		var produced int
		if newRec > 0 || merged > 0 {
			produced, _, _, _, _ = distill(st, "")
		}
		release.SyncSoakDailyIfDue("", dbPath)
		if dbPath != "" {
			if walFi, err := os.Stat(dbPath + "-wal"); err == nil && walFi.Size() > 64*1024*1024 {
				_, _ = st.DB.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
			}
		}
		server.NotifySync(newRec, produced)
	}

	initDelay := time.NewTimer(1 * time.Second)
	defer initDelay.Stop()
	select {
	case <-ctx.Done():
		return
	case <-initDelay.C:
		runTick()
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runTick()
		}
	}
}

// ensureDaemonRunning auto-starts the background daemon when operating against
// the default store outside of unit-test binaries.
func ensureDaemonRunning(dbPath string) {
	if os.Getenv("SILA_NO_AUTO_DAEMON") == "1" || strings.EqualFold(strings.TrimSpace(os.Getenv("SILA_DAEMON")), "off") {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	base := filepath.Base(exe)
	if strings.HasSuffix(base, ".test") || strings.Contains(base, "test") {
		return
	}
	defaultDB := store.DefaultDBPath()
	if dbPath != "" && filepath.Clean(dbPath) != filepath.Clean(defaultDB) {
		return
	}
	socket := daemon.DefaultSocketPath()
	if client, err := daemon.Dial(socket, 50*time.Millisecond); err == nil {
		_ = client.Close()
		return
	}
	pidPath := filepath.Join(filepath.Dir(socket), "sila.pid")
	if !daemon.SameOwner(pidPath) {
		return
	}
	child := exec.Command(exe, "daemon", "start", "--foreground", "--socket="+socket, "--db="+defaultDB)
	child.Stdout = nil
	child.Stderr = nil
	daemon.Detach(child)
	_ = child.Start()
}
