package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func restartTestEnv(t *testing.T) (string, string, string) {
	t.Helper()
	built := buildCLIForCanary(t)
	dir := t.TempDir()
	bin := filepath.Join(dir, "sila")
	data, err := os.ReadFile(built)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, data, 0o755); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(dir, "sila.sock")
	db := filepath.Join(dir, "s.db")
	t.Cleanup(func() { _, _ = daemonRun(t, bin, "daemon", "stop", "--socket="+socket) })
	return bin, socket, db
}

func startTestDaemon(t *testing.T, bin, socket, db string) int {
	t.Helper()
	if out, code := daemonRun(t, bin, "daemon", "start", "--socket="+socket, "--db="+db); code != 0 {
		t.Fatalf("start code=%d out=%s", code, out)
	}
	out, code := daemonRun(t, bin, "daemon", "status", "--socket="+socket, "--json")
	if code != 0 {
		t.Fatalf("status code=%d out=%s", code, out)
	}
	var status map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &status); err != nil {
		t.Fatalf("status json: %v\n%s", err, out)
	}
	pid, ok := status["pid"].(float64)
	if !ok || pid <= 0 {
		t.Fatalf("status = %+v", status)
	}
	return int(pid)
}

func parseRestartJSON(t *testing.T, out string) map[string]any {
	t.Helper()
	var res map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &res); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	return res
}

func TestDaemonRestartJSON(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the CLI and forks a daemon")
	}
	bin, socket, db := restartTestEnv(t)
	oldPID := startTestDaemon(t, bin, socket, db)
	out, code := daemonRun(t, bin, "daemon", "restart", "--socket="+socket, "--db="+db, "--json")
	if code != 0 {
		t.Fatalf("restart code=%d out=%s", code, out)
	}
	res := parseRestartJSON(t, out)
	if res["action"] != "restart" || int(res["old_pid"].(float64)) != oldPID {
		t.Fatalf("restart = %+v", res)
	}
	newPID := int(res["new_pid"].(float64))
	if newPID <= 0 || newPID == oldPID {
		t.Fatalf("new pid = %d, old = %d", newPID, oldPID)
	}
	statusOut, code := daemonRun(t, bin, "daemon", "status", "--socket="+socket, "--json")
	if code != 0 {
		t.Fatalf("status code=%d out=%s", code, statusOut)
	}
	var status map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(statusOut)), &status); err != nil {
		t.Fatal(err)
	}
	if int(status["pid"].(float64)) != newPID || status["socket"] != socket {
		t.Fatalf("status = %+v", status)
	}
}

func TestDaemonRestartDryRun(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the CLI and forks a daemon")
	}
	bin, socket, db := restartTestEnv(t)
	oldPID := startTestDaemon(t, bin, socket, db)
	out, code := daemonRun(t, bin, "daemon", "restart", "--socket="+socket, "--db="+db, "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("dry-run code=%d out=%s", code, out)
	}
	res := parseRestartJSON(t, out)
	if res["dry_run"] != true || res["new_pid"] != nil || int(res["old_pid"].(float64)) != oldPID {
		t.Fatalf("dry-run = %+v", res)
	}
	statusOut, _ := daemonRun(t, bin, "daemon", "status", "--socket="+socket, "--json")
	var status map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(statusOut)), &status); err != nil {
		t.Fatal(err)
	}
	if int(status["pid"].(float64)) != oldPID {
		t.Fatalf("dry-run changed the daemon pid: %+v", status)
	}
}

func TestDaemonRestartMissingStarts(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the CLI and forks a daemon")
	}
	bin, socket, db := restartTestEnv(t)
	out, code := daemonRun(t, bin, "daemon", "restart", "--socket="+socket, "--db="+db, "--json")
	if code != 0 {
		t.Fatalf("restart code=%d out=%s", code, out)
	}
	res := parseRestartJSON(t, out)
	if res["old_pid"] != nil {
		t.Fatalf("expected nil old_pid when no daemon was running: %+v", res)
	}
	if newPID, ok := res["new_pid"].(float64); !ok || newPID <= 0 {
		t.Fatalf("expected a new daemon pid: %+v", res)
	}
	statusOut, code := daemonRun(t, bin, "daemon", "status", "--socket="+socket, "--json")
	if code != 0 || !strings.Contains(statusOut, "\"pid\"") {
		t.Fatalf("status code=%d out=%s", code, statusOut)
	}
}

func TestRestartCommand(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the CLI and forks a daemon")
	}
	bin, socket, db := restartTestEnv(t)
	oldPID := startTestDaemon(t, bin, socket, db)
	out, code := daemonRun(t, bin, "restart", "--socket="+socket, "--db="+db, "--json")
	if code != 0 {
		t.Fatalf("sila restart code=%d out=%s", code, out)
	}
	res := parseRestartJSON(t, out)
	if int(res["old_pid"].(float64)) != oldPID {
		t.Fatalf("restart = %+v, old pid = %d", res, oldPID)
	}
}

func TestRestartDoesNotKillMCPServers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process argv test is Unix-only")
	}
	if testing.Short() {
		t.Skip("builds the CLI and forks a daemon")
	}
	bin, socket, db := restartTestEnv(t)
	startTestDaemon(t, bin, socket, db)
	var pids []int
	for i := 0; i < 2; i++ {
		cmd := exec.Command("bash", "-c", "exec -a 'sila mcp' sleep 60")
		if err := cmd.Start(); err != nil {
			t.Fatalf("spawn fake MCP: %v", err)
		}
		pids = append(pids, cmd.Process.Pid)
		t.Cleanup(func() { _ = cmd.Process.Kill() })
	}
	for _, pid := range pids {
		if err := syscall.Kill(pid, 0); err != nil {
			t.Fatalf("fake MCP pid %d not alive before restart: %v", pid, err)
		}
	}
	out, code := daemonRun(t, bin, "daemon", "restart", "--socket="+socket, "--db="+db, "--json")
	if code != 0 {
		t.Fatalf("restart code=%d out=%s", code, out)
	}
	for _, pid := range pids {
		if err := syscall.Kill(pid, 0); err != nil {
			t.Fatalf("restart killed fake MCP pid %d: %v", pid, err)
		}
	}
}

func TestRestartSourceHasNoPkill(t *testing.T) {
	for _, name := range []string{"daemon.go", "restart.go"} {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		body := string(raw)
		for _, banned := range []string{"pkill", "killall"} {
			if strings.Contains(body, banned) {
				t.Errorf("%s contains banned process-name kill %q", name, banned)
			}
		}
	}
}

func TestDaemonRestartStaleSocket(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the CLI and forks a daemon")
	}
	bin, socket, db := restartTestEnv(t)
	pidPath := filepath.Join(filepath.Dir(socket), "sila.pid")
	if err := os.WriteFile(pidPath, []byte("999999"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(socket, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	out, code := daemonRun(t, bin, "daemon", "restart", "--socket="+socket, "--db="+db, "--json")
	if code != 0 {
		t.Fatalf("restart over stale state code=%d out=%s", code, out)
	}
	res := parseRestartJSON(t, out)
	if newPID, ok := res["new_pid"].(float64); !ok || newPID <= 0 {
		t.Fatalf("stale restart did not start a daemon: %+v", res)
	}
	if statusOut, code := daemonRun(t, bin, "daemon", "status", "--socket="+socket, "--json"); code != 0 || !strings.Contains(statusOut, "\"pid\"") {
		t.Fatalf("status after stale restart code=%d out=%s", code, statusOut)
	}
}

func TestDaemonRestartForeignOwner(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("requires root to chown the pid file to another user")
	}
	if testing.Short() {
		t.Skip("builds the CLI and forks a daemon")
	}
	bin, socket, db := restartTestEnv(t)
	pidPath := filepath.Join(filepath.Dir(socket), "sila.pid")
	if err := os.WriteFile(pidPath, []byte("999999"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(pidPath, 1, 1); err != nil {
		t.Fatal(err)
	}
	out, code := daemonRun(t, bin, "daemon", "restart", "--socket="+socket, "--db="+db, "--json")
	if code == 0 {
		t.Fatalf("restart accepted a foreign pid file: %s", out)
	}
	if !strings.Contains(out, "another user") {
		t.Fatalf("unexpected refusal: %s", out)
	}
}

func TestDaemonRestartForceOnlyVerifiedPID(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("/proc command-line verification is Linux-only")
	}
	if testing.Short() {
		t.Skip("builds the CLI and forks a daemon")
	}
	bin, socket, db := restartTestEnv(t)
	startTestDaemon(t, bin, socket, db)
	decoy := exec.Command("bash", "-c", "exec -a 'sila mcp' sleep 60")
	if err := decoy.Start(); err != nil {
		t.Fatalf("spawn decoy: %v", err)
	}
	t.Cleanup(func() { _ = decoy.Process.Kill() })
	pidPath := filepath.Join(filepath.Dir(socket), "sila.pid")
	if err := forceStopDaemon(pidPath); err != nil {
		t.Fatalf("force stop daemon: %v", err)
	}
	if err := syscall.Kill(decoy.Process.Pid, 0); err != nil {
		t.Fatalf("verified force killed the decoy: %v", err)
	}
	if err := os.WriteFile(pidPath, []byte(strconv.Itoa(decoy.Process.Pid)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := forceStopDaemon(pidPath); err == nil {
		t.Fatal("force stop accepted a non-daemon pid")
	}
	if err := syscall.Kill(decoy.Process.Pid, 0); err != nil {
		t.Fatalf("force stop killed a non-daemon pid: %v", err)
	}
}

func TestIsSilaDaemonArgs(t *testing.T) {
	cases := []struct {
		args []string
		want bool
	}{
		{[]string{"/home/u/.local/bin/sila", "daemon", "start"}, true},
		{[]string{"sila.exe", "daemon", "start", "--foreground"}, true},
		{[]string{"/usr/bin/sila", "daemon", "status"}, false},
		{[]string{"/usr/bin/other", "daemon", "start"}, false},
		{[]string{"/usr/bin/sila", "daemon"}, false},
		{[]string{"/usr/bin/sila", "mcp", "daemon", "start"}, false},
	}
	for _, tc := range cases {
		if got := isSilaDaemonArgs(tc.args); got != tc.want {
			t.Fatalf("isSilaDaemonArgs(%v) = %v, want %v", tc.args, got, tc.want)
		}
	}
}

func TestEmitRestartErrorJSON(t *testing.T) {
	out := captureStdout(t, func() {
		emitRestartError(true, "sila restart", errors.New("socket missing"))
	})
	var payload map[string]any
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("restart error is not JSON: %v\n%s", err, out)
	}
	if payload["ok"] != false || payload["error"] != "socket missing" {
		t.Fatalf("payload = %+v", payload)
	}
}
