package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/jadmadi/sila/internal/render"
)

// runRestartCmd restarts the local daemon through its Unix socket and pid
// file. It never signals processes by name.
func runRestartCmd(ui render.UI, dbPath string, jsonOut, rootDryRun, rootForce bool, args []string) {
	socket := daemonSocketFrom(args)
	db := daemonDBFrom(args, dbPath)
	pidPath := filepath.Join(filepath.Dir(socket), "sila.pid")
	dryRun, force := rootDryRun, rootForce
	for _, arg := range args {
		switch arg {
		case "--dry-run":
			dryRun = true
		case "--force":
			force = true
		}
	}
	if err := restartDaemon(ui, db, socket, pidPath, false, jsonOut, dryRun, force); err != nil {
		emitRestartError(jsonOut, "sila restart", err)
		os.Exit(1)
	}
}

// emitRestartError keeps --json machine-readable on failure.
func emitRestartError(jsonOut bool, prefix string, err error) {
	if jsonOut {
		emitJSON(map[string]any{"action": "restart", "ok": false, "error": err.Error()})
		return
	}
	fmt.Fprintf(os.Stderr, "%s: %v\n", prefix, err)
}
