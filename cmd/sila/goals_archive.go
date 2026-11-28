package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jadmadi/sila/internal/goals"
)

// handleArchive rolls completed goals into goals/GOALS_LOG.md and removes their
// directories. It never commits; the caller decides when to stage and commit.
func (gc *goalsContext) handleArchive(targetDir string, args []string) {
	ui := gc.ui
	jsonOut := gc.jsonOut
	dryRun := gc.dryRun
	force := gc.force
	var slugs []string
	for _, a := range args[1:] {
		switch {
		case a == "--dry-run" || a == "-n" || a == "-dry-run":
			dryRun = true
		case a == "--force" || a == "-force":
			force = true
		case a == "--json" || a == "-json":
			jsonOut = true
		case strings.HasPrefix(a, "-"):
			// Ignore unrelated global flags.
		default:
			slugs = append(slugs, a)
		}
	}
	if len(slugs) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: sila goals archive <slug...> [--dry-run] [--force] [--json]")
		os.Exit(2)
	}
	if targetDir == "" {
		targetDir, _ = goals.ResolveProjectDir(gc.st, "")
	}
	entries, err := goals.ArchiveGoalsWithOptions(targetDir, slugs, dryRun, goals.ArchiveOptions{Force: force})
	if err != nil {
		if jsonOut {
			emitJSON(map[string]any{"error": err.Error(), "archived": false})
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "sila goals archive: %v\n", err)
		os.Exit(1)
	}
	if jsonOut {
		emitJSON(map[string]any{"dry_run": dryRun, "count": len(entries), "archived": entries})
		if !dryRun {
			syncArchiveReadme(targetDir)
		}
		return
	}
	if dryRun {
		fmt.Fprintf(os.Stdout, "%s archive dry run: %d goal(s)\n", ui.Cyan("·"), len(entries))
	} else {
		fmt.Fprintf(os.Stdout, "%s archived %d goal(s) into %s\n", ui.Green("✔"), len(entries), filepath.ToSlash(filepath.Join("goals", "GOALS_LOG.md")))
	}
	for _, e := range entries {
		fmt.Fprintf(os.Stdout, "  %-42s in %s %s, verify %s %s, out %s %s\n",
			e.Slug, e.DateIn, e.HexIn, e.DateVerify, e.HexVerify, e.DateOut, e.HexOut)
	}
	if !dryRun {
		fmt.Fprintln(os.Stdout, ui.Dim("  Review and commit goals/GOALS_LOG.md with the removed directories."))
		syncArchiveReadme(targetDir)
	}
}

func syncArchiveReadme(targetDir string) {
	if audit, err := goals.ScanGoals(targetDir); err == nil {
		_ = goals.SyncReadme(targetDir, audit)
	}
}
