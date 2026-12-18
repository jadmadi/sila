package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jadmadi/sila/internal/config"
	"github.com/jadmadi/sila/internal/ingest"
	"github.com/jadmadi/sila/internal/render"
	"github.com/jadmadi/sila/internal/store"
)

type checkFactsSection struct {
	Status  string `json:"status"` // pass | warn | fail | skip
	Intact  bool   `json:"intact"`
	Chain   int    `json:"chain_entries"`
	Total   int    `json:"facts_total"`
	Missing int    `json:"missing_files"`
	Detail  string `json:"detail"`
}

type checkSyncSection struct {
	Status     string `json:"status"` // pass | warn | skipped | fail
	NewRecords int    `json:"new_records"`
	Merged     int    `json:"merged"`
	Drained    int    `json:"drained"`
	Detail     string `json:"detail"`
}

type checkReport struct {
	Clean    bool              `json:"clean"`
	Tier     string            `json:"tier"`
	ExitCode int               `json:"exit_code"`
	Gate     gateReport        `json:"gate"`
	Facts    checkFactsSection `json:"facts_verify"`
	Sync     checkSyncSection  `json:"sync"`
}

func runCheck(ui render.UI, dbPath, project string, full, noSync, strict, skipArch, requireTests, jsonOut, toonOut bool) {
	cwd, _ := os.Getwd()
	rep := executeCheck(dbPath, project, cwd, full, noSync, strict, skipArch, requireTests)
	if jsonOut {
		emitJSON(rep)
	} else if toonOut {
		fmt.Fprint(os.Stdout, render.FormatTOONObject("sila_check", [][2]string{
			{"clean", strconv.FormatBool(rep.Clean)},
			{"tier", rep.Tier},
			{"gate_checks", strconv.Itoa(len(rep.Gate.Checks))},
			{"gate_blockers", strconv.Itoa(len(rep.Gate.Blockers))},
			{"facts_status", rep.Facts.Status},
			{"facts_missing", strconv.Itoa(rep.Facts.Missing)},
			{"sync_status", rep.Sync.Status},
			{"sync_new", strconv.Itoa(rep.Sync.NewRecords)},
		}))
	} else {
		printCheckSummary(ui, rep)
	}
	if rep.ExitCode != 0 {
		os.Exit(rep.ExitCode)
	}
}

func executeCheck(dbPath, project, cwd string, full, noSync, strict, skipArch, requireTests bool) checkReport {
	resolvedDB := strings.TrimSpace(dbPath)
	if resolvedDB == "" {
		if env := strings.TrimSpace(os.Getenv("SILA_DB")); env != "" {
			resolvedDB = env
		} else {
			resolvedDB = store.DefaultDBPath()
		}
	}

	// Drain workspace fallback store and run bounded sync first so recent
	// sandboxed memory writes are visible to gate and facts verify.
	syncSec := checkBoundedSync(resolvedDB, project, cwd, full, noSync)

	var gRep gateReport
	var verdict gateVerdict
	if full {
		gRep, verdict = evaluateGateFull(cwd, skipArch, requireTests, strict)
	} else {
		gRep, verdict = evaluateGatePreCommit(cwd, skipArch, requireTests, strict)
	}

	factsSec := checkFactsVerify(resolvedDB, project, cwd, strict)

	clean := verdict.Clean && factsSec.Status != "fail" && syncSec.Status != "fail"
	exitCode := 0
	if !clean {
		exitCode = verdict.ExitCode
		if exitCode == 0 {
			exitCode = 1
		}
	}
	return checkReport{
		Clean:    clean,
		Tier:     gRep.Tier,
		ExitCode: exitCode,
		Gate:     gRep,
		Facts:    factsSec,
		Sync:     syncSec,
	}
}

func checkFactsVerify(dbPath, project, cwd string, strict bool) checkFactsSection {
	if _, err := os.Stat(dbPath); err != nil {
		return checkFactsSection{
			Status: "skip",
			Intact: true,
			Detail: "no knowledge store at " + dbPath,
		}
	}
	st, err := store.OpenRO(dbPath)
	if err != nil {
		return checkFactsSection{
			Status: "warn",
			Detail: "store unavailable: " + err.Error(),
		}
	}
	defer st.Close()

	projSel := strings.TrimSpace(project)
	if projSel == "" && cwd != "" {
		if p, ok, pErr := st.ProjectForDir(cwd); pErr == nil && ok {
			projSel = p.ID
		}
	}
	res, err := st.VerifyChainExplained(projSel)
	if err != nil {
		return checkFactsSection{
			Status: "fail",
			Detail: "facts verify failed: " + err.Error(),
		}
	}
	if res.Grounding == nil && cwd != "" {
		res.Grounding = st.AuditFileGrounding(projSel, cwd)
	}
	sec := checkFactsSection{
		Status: "pass",
		Intact: res.Intact,
		Chain:  res.TotalBlocks,
	}
	if res.Grounding != nil {
		if res.Grounding.ActiveFactsWithFiles > 0 || res.Grounding.ArchivedFactsWithFiles > 0 {
			sec.Total = res.Grounding.ActiveFactsWithFiles
			sec.Missing = len(res.Grounding.ActiveMissingFiles)
		} else {
			sec.Total = res.Grounding.FactsWithFiles
			sec.Missing = len(res.Grounding.MissingFiles)
		}
	}
	if !res.Intact {
		if strict {
			sec.Status = "fail"
		} else {
			sec.Status = "warn"
		}
		sec.Detail = fmt.Sprintf("hash chain has %d violation(s) across %d block(s)", len(res.Violations), res.TotalBlocks)
		return sec
	}
	if sec.Missing > 0 {
		if strict {
			sec.Status = "fail"
		} else {
			sec.Status = "warn"
		}
		sec.Detail = fmt.Sprintf("chain intact (%d blocks); %d fact(s) reference missing files", res.TotalBlocks, sec.Missing)
		return sec
	}
	sec.Detail = fmt.Sprintf("chain intact (%d blocks), %d grounded file check(s)", res.TotalBlocks, sec.Total)
	return sec
}

func checkBoundedSync(dbPath, project, cwd string, full, noSync bool) checkSyncSection {
	if noSync {
		return checkSyncSection{Status: "skipped", Detail: "skipped via --no-sync"}
	}
	if _, err := os.Stat(dbPath); err != nil {
		return checkSyncSection{Status: "skipped", Detail: "no knowledge store to sync"}
	}
	if _, active, _ := store.CheckLiveLockScoped(dbPath, project); active {
		return checkSyncSection{Status: "pass", Detail: "live sync active; skipped duplicate ingest"}
	}
	var drained, newRec, merged int
	err := withSyncLease(dbPath, func() error {
		st, err := store.Open(dbPath)
		if err != nil {
			return err
		}
		defer st.Close()

		projSel := strings.TrimSpace(project)
		if projSel == "" && cwd != "" {
			if p, ok, pErr := st.ProjectForDir(cwd); pErr == nil && ok {
				projSel = p.ID
			}
		}
		if wsDB := config.WorkspaceDBPath(cwd); wsDB != "" && filepath.Clean(wsDB) != filepath.Clean(st.Path) {
			if _, statErr := os.Stat(wsDB); statErr == nil {
				if stats, _, drainErr := st.DrainAndRemoveWorkspaceStore(wsDB); drainErr == nil {
					drained = int(stats.Total())
				}
			}
		}
		since := time.Now().UTC().Add(-24 * time.Hour)
		if full {
			since = time.Time{}
		}
		results, iErr := ingest.Run(st, ingest.Options{
			ProjectSel: projSel,
			Since:      since,
			Out:        io.Discard,
			Full:       full,
		})
		if iErr != nil {
			return iErr
		}
		for _, r := range results {
			if r.Error == nil {
				newRec += r.NewRecords
				merged += r.Merged
			}
		}
		return nil
	})
	if err != nil {
		return checkSyncSection{Status: "warn", Detail: "sync skipped: " + err.Error()}
	}
	return checkSyncSection{
		Status:     "pass",
		NewRecords: newRec,
		Merged:     merged,
		Drained:    drained,
		Detail:     fmt.Sprintf("ingested %d new, merged %d, drained %d local", newRec, merged, drained),
	}
}

func printCheckSummary(ui render.UI, rep checkReport) {
	fmt.Fprintln(os.Stdout, ui.Cyan(ui.Bold(fmt.Sprintf("sila · check (%s)", rep.Tier))))
	fmt.Fprintf(os.Stdout, "  gate:  %d check(s), %d blocker(s), %d warning(s)\n", len(rep.Gate.Checks), len(rep.Gate.Blockers), len(rep.Gate.Warnings))
	for _, b := range rep.Gate.Blockers {
		fmt.Fprintf(os.Stdout, "    %s %s: %s\n", ui.Red("✖"), ui.Bold(b.Name), b.Detail)
	}
	fmt.Fprintf(os.Stdout, "  facts: [%s] %s\n", rep.Facts.Status, rep.Facts.Detail)
	fmt.Fprintf(os.Stdout, "  sync:  [%s] %s\n", rep.Sync.Status, rep.Sync.Detail)
	if rep.Clean {
		fmt.Fprintln(os.Stdout, ui.Green("✔ check passed."))
	} else {
		fmt.Fprintln(os.Stdout, ui.Red("✖ check failed — resolve blockers above."))
	}
}
