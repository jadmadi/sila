package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"

	"github.com/jadmadi/sila/internal/onboard"
	"github.com/jadmadi/sila/internal/store"
)

// appendT3DoctorCheck reports the T3 Code control-plane integration without
// failing a machine that has never installed T3. It reads the environment
// settings and the thread store read-only; it never writes either.
func appendT3DoctorCheck(rep *store.DoctorReport) {
	if rep == nil {
		return
	}
	home := onboard.T3Home()
	settingsPath := onboard.T3SettingsPath()
	if home == "" || settingsPath == "" {
		rep.AddCheck("Integration", "T3 Code", store.StatusPass,
			"T3 Code not detected; no T3 integration configured.", "", "")
		rep.Finalize()
		return
	}
	dbPath := filepath.Join(home, "userdata", "statev2.sqlite")
	settingsExists := fileExistsPath(settingsPath)
	dbExists := fileExistsPath(dbPath)
	if !settingsExists && !dbExists {
		rep.AddCheck("Integration", "T3 Code", store.StatusPass,
			"T3 Code not detected; no T3 integration configured.",
			fmt.Sprintf("looked for %s", settingsPath), "")
		rep.Finalize()
		return
	}

	registered := false
	command := ""
	var settingsErr error
	if settingsExists {
		data, err := os.ReadFile(settingsPath)
		if err != nil {
			settingsErr = err
		} else {
			var cfg map[string]any
			if err := json.Unmarshal(data, &cfg); err != nil {
				settingsErr = err
			} else if servers, ok := cfg["mcpServers"].(map[string]any); ok {
				if entry, ok := servers["sila"].(map[string]any); ok {
					registered = true
					command, _ = entry["command"].(string)
				}
			}
		}
	}

	threads, messages, storeErr := t3StoreCounts(dbPath)
	version := t3ServerVersion(home)
	switch {
	case settingsErr != nil:
		rep.AddCheck("Integration", "T3 Code", store.StatusWarn,
			"T3 Code settings cannot be parsed, so Sila cannot confirm its MCP registration.",
			settingsErr.Error(), "Fix the JSON in "+settingsPath+", then run `sila install --tools=t3`.")
	case t3EnvMCPUnsupported(version):
		rep.AddCheck("Integration", "T3 Code", store.StatusWarn,
			fmt.Sprintf("T3 Code %s does not support the environment MCP registry, so Sila is not injected into every provider session.", version),
			fmt.Sprintf("%s · %s", settingsPath, dbPath),
			"Use the per-harness Sila MCP configs (OpenCode, Codex) or update T3 Code. The T3 thread loader still ingests every provider.")
	case !registered:
		rep.AddCheck("Integration", "T3 Code", store.StatusWarn,
			"T3 Code is installed but Sila is not in its environment MCP registry.",
			settingsPath, "Run `sila install --tools=t3` to register the Sila MCP server for every T3 provider.")
	case command != "" && !t3CommandAvailable(command):
		rep.AddCheck("Integration", "T3 Code", store.StatusWarn,
			"Sila is registered in T3 Code, but its MCP command is not executable.",
			command, "Run `sila install --tools=t3` to point T3 at the installed Sila binary.")
	case storeErr != nil:
		rep.AddCheck("Integration", "T3 Code", store.StatusWarn,
			"Sila is registered in T3 Code, but the thread store is not readable by the T3 loader.",
			storeErr.Error(), "Open T3 Code once so it creates userdata/statev2.sqlite, then re-run `sila doctor`.")
	case !dbExists:
		rep.AddCheck("Integration", "T3 Code", store.StatusPass,
			"Sila MCP is registered in T3 Code; no thread store exists yet.",
			settingsPath, "")
	default:
		rep.AddCheck("Integration", "T3 Code", store.StatusPass,
			fmt.Sprintf("Sila MCP is registered in T3 Code; %d threads and %d messages are readable.", threads, messages),
			fmt.Sprintf("%s · %s", settingsPath, dbPath), "")
	}
	rep.Finalize()
}

// t3ServerVersion reads the running server version without starting T3.
func t3ServerVersion(home string) string {
	data, err := os.ReadFile(filepath.Join(home, "userdata", "server-runtime.json"))
	if err != nil {
		return ""
	}
	var runtime struct {
		ServerVersion string `json:"serverVersion"`
	}
	if json.Unmarshal(data, &runtime) != nil {
		return ""
	}
	return strings.TrimSpace(runtime.ServerVersion)
}

// t3EnvMCPUnsupported reports the released T3 build that predates the
// environment MCP registry. Replace this branch when the next release ships.
func t3EnvMCPUnsupported(version string) bool {
	return version == "0.1.13"
}

// t3CommandAvailable reports whether the configured MCP command can run.
func t3CommandAvailable(command string) bool {
	command = strings.TrimSpace(command)
	if command == "" {
		return false
	}
	if strings.ContainsRune(command, os.PathSeparator) {
		fi, err := os.Stat(command)
		return err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0
	}
	_, err := exec.LookPath(command)
	return err == nil
}

// t3StoreCounts opens the T3 thread store read-only and verifies the three
// tables the loader depends on. A missing or future schema returns an error so
// doctor can name the unsupported store instead of pretending it is empty.
func t3StoreCounts(path string) (threads, messages int64, err error) {
	if !fileExistsPath(path) {
		return 0, 0, fmt.Errorf("thread store not found at %s", path)
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return 0, 0, err
	}
	defer db.Close()
	_, _ = db.Exec("PRAGMA busy_timeout=5000")

	var tables int
	err = db.QueryRow(`SELECT COUNT(*) FROM sqlite_master
		WHERE type='table' AND name IN (
			'projection_projects',
			'orchestration_v2_projection_threads',
			'orchestration_v2_projection_messages')`).Scan(&tables)
	if err != nil {
		return 0, 0, err
	}
	if tables < 3 {
		return 0, 0, fmt.Errorf("thread store schema is not recognized (found %d/3 T3 tables)", tables)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM orchestration_v2_projection_threads WHERE deleted_at IS NULL`).Scan(&threads); err != nil {
		return 0, 0, err
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM orchestration_v2_projection_messages WHERE streaming = 0`).Scan(&messages); err != nil {
		return 0, 0, err
	}
	return threads, messages, nil
}
