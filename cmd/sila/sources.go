package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jadmadi/sila/internal/assess"
	"github.com/jadmadi/sila/internal/ingest"
	"github.com/jadmadi/sila/internal/render"
	"github.com/jadmadi/sila/internal/sources"
	"github.com/jadmadi/sila/internal/store"
)

// jsonSourcesTool is the stable `sila sources --json` per-tool shape.
type jsonSourcesTool struct {
	Name            string        `json:"name"`
	Display         string        `json:"display"`
	Status          string        `json:"status"`
	Sessions        int64         `json:"sessions"`
	Messages        int64         `json:"messages"`
	ProjectSessions int64         `json:"project_sessions,omitempty"`
	ProjectMessages int64         `json:"project_messages,omitempty"`
	Indexed         bool          `json:"indexed"`
	Paths           []sources.Hit `json:"paths"`
	Guidance        string        `json:"guidance"`
}

func resolvePreviewProjectScope(st *store.Store, sel string) (string, error) {
	sel = strings.TrimSpace(sel)
	if sel == "" {
		return "", nil
	}
	if fi, err := os.Stat(sel); err == nil && fi.IsDir() {
		if abs, aErr := filepath.Abs(sel); aErr == nil {
			return store.CanonicalProjectPath(abs), nil
		}
		return store.CanonicalProjectPath(sel), nil
	}
	if st != nil {
		if p, err := st.ResolveProject(sel); err == nil && p.Path != "" {
			return store.CanonicalProjectPath(p.Path), nil
		}
	}
	if filepath.IsAbs(sel) {
		return store.CanonicalProjectPath(sel), nil
	}
	return "", fmt.Errorf("project %q is not a directory or registered project; pass a path such as --project=.", sel)
}

// runSources implements `sila sources`: inspect the host OS environment,
// discover installed AI coding tools, or manage regulatory source catalogs.
func runSources(ui render.UI, dbPath, project string, jsonOut, verbose bool, args []string) {
	if len(args) > 0 {
		switch args[0] {
		case "check":
			runSourcesCheck(ui, dbPath, jsonOut, verbose, args[1:])
			return
		case "list":
			runSourcesList(ui, dbPath, jsonOut, verbose, args[1:])
			return
		case "add":
			runSourcesAdd(ui, dbPath, jsonOut, verbose, args[1:])
			return
		}
	}
	var st *store.Store
	if _, err := os.Stat(dbPath); err == nil {
		s, err := store.OpenRO(dbPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "sila: %v\n", err)
			os.Exit(1)
		}
		defer s.Close()
		st = s
	}

	matrix := sources.Discover(st)
	projectScope, scopeErr := resolvePreviewProjectScope(st, project)
	if scopeErr != nil {
		fmt.Fprintf(os.Stderr, "sila sources: %v\n", scopeErr)
		os.Exit(1)
	}
	previewByTool := make(map[string]ingest.Result)
	if projectScope != "" {
		if prevResults, err := ingest.Preview(st, ingest.Options{
			ProjectSel: projectScope,
			Full:       true,
		}); err == nil {
			for _, r := range prevResults {
				if r.Error == nil {
					previewByTool[r.Tool] = r
				}
			}
		}
	}

	if jsonOut {
		type jsonSources struct {
			Host    sources.Host      `json:"host"`
			Project string            `json:"project,omitempty"`
			Tools   []jsonSourcesTool `json:"tools"`
		}
		out := jsonSources{Host: matrix.Host, Project: projectScope}
		for _, t := range matrix.SortedTools() {
			jt := jsonSourcesTool{
				Name: t.Name, Display: t.Display, Status: string(t.Status),
				Sessions: t.Sessions, Messages: t.Messages, Indexed: t.Indexed,
				Paths: t.Paths, Guidance: t.Guidance,
			}
			if pr, ok := previewByTool[t.Name]; ok {
				jt.ProjectSessions = int64(pr.Sessions)
				jt.ProjectMessages = int64(pr.NewRecords)
			}
			out.Tools = append(out.Tools, jt)
		}
		emitJSON(out)
		return
	}

	fmt.Fprintln(os.Stdout, ui.Cyan(ui.Bold("sila · sources")))
	fmt.Fprintf(os.Stdout, "  %s/%s · home %s · store %s\n",
		matrix.Host.OS, matrix.Host.Arch, matrix.Host.Home, matrix.Host.Store)
	if projectScope != "" {
		fmt.Fprintf(os.Stdout, "  %s %s\n", ui.Dim("scope:"), ui.Bold(projectScope))
	}
	if !matrix.Host.StoreExists {
		fmt.Fprintln(os.Stdout, ui.Dim("  (no knowledge store yet — preview with `sila sync --dry-run --project=.` or run `sila sync --project=.`)"))
	}
	fmt.Fprintln(os.Stdout)

	headers := []string{"tool", "status", "sessions", "messages"}
	aligns := []string{"l", "l", "r", "r"}
	if projectScope != "" {
		headers = append(headers, "proj sessions", "proj msgs")
		aligns = append(aligns, "r", "r")
	}
	rows := make([][]string, 0, len(matrix.Tools))
	var installed, indexed, projSessionsTotal, projMsgsTotal int64
	for _, t := range matrix.SortedTools() {
		if t.Status != sources.StatusMissing {
			installed++
		}
		if t.Indexed {
			indexed++
		}
		statusCol := render.Dim
		switch t.Status {
		case sources.StatusIndexed:
			statusCol = render.Green
		case sources.StatusReady:
			statusCol = render.Yellow
		case sources.StatusDetected:
			statusCol = render.Cyan
		}
		sessions := ui.Dim("-")
		if t.Sessions > 0 {
			sessions = fmt.Sprint(t.Sessions)
		}
		messages := ui.Dim("-")
		if t.Messages > 0 {
			messages = fmt.Sprint(t.Messages)
		}
		row := []string{
			t.Display,
			ui.Paint(statusCol, string(t.Status)),
			sessions,
			messages,
		}
		if projectScope != "" {
			pSess := ui.Dim("-")
			pMsgs := ui.Dim("-")
			if pr, ok := previewByTool[t.Name]; ok && (pr.Sessions > 0 || pr.NewRecords > 0) {
				pSess = ui.Bold(fmt.Sprint(pr.Sessions))
				pMsgs = ui.Bold(fmt.Sprint(pr.NewRecords))
				projSessionsTotal += int64(pr.Sessions)
				projMsgsTotal += int64(pr.NewRecords)
			}
			row = append(row, pSess, pMsgs)
		}
		rows = append(rows, row)
	}
	fmt.Fprintln(os.Stdout, ui.Table(headers, rows, aligns))

	if projectScope != "" {
		fmt.Fprintf(os.Stdout, "  Project preview (%s): %s %s, %s %s ready to index.\n\n",
			ui.Bold(filepath.Base(projectScope)),
			ui.Bold(fmt.Sprint(projSessionsTotal)), plural(projSessionsTotal, "session"),
			ui.Bold(fmt.Sprint(projMsgsTotal)), plural(projMsgsTotal, "message"))
	}

	// Setup guidance: one actionable line per non-missing tool.
	fmt.Fprintln(os.Stdout, ui.Bold("Guidance"))
	for _, t := range matrix.SortedTools() {
		if t.Status == sources.StatusMissing {
			continue
		}
		fmt.Fprintf(os.Stdout, "  %s: %s\n", t.Display, t.Guidance)
	}

	if verbose {
		fmt.Fprintln(os.Stdout)
		fmt.Fprintln(os.Stdout, ui.Bold("Detected paths"))
		for _, t := range matrix.SortedTools() {
			if len(t.Paths) == 0 {
				fmt.Fprintln(os.Stdout, ui.Dim("  "+t.Display+": <not present>"))
				continue
			}
			for _, p := range t.Paths {
				meta := render.FormatBytes(p.Size)
				if p.ModTime != "" {
					meta += " · modified " + p.ModTime
				}
				fmt.Fprintf(os.Stdout, "  %s [%s]: %s (%s)\n", t.Display, p.Role, p.Path, ui.Dim(meta))
			}
		}
	}

	fmt.Fprintln(os.Stdout)
	switch {
	case projectScope != "":
		fmt.Fprintln(os.Stdout, actionLine(ui, fmt.Sprintf("sila sync --project=%s", projectScope), "index only this repository without importing other workspaces"))
	case !matrix.Host.StoreExists:
		fmt.Fprintln(os.Stdout, actionLine(ui, "sila sync --project=.", "start with just the current repository (or omit --project for global sync)"))
	case indexed == 0:
		fmt.Fprintln(os.Stdout, actionLine(ui, "sila sync", "index the ingestable tools found on this host"))
	default:
		fmt.Fprintln(os.Stdout, actionLine(ui, "sila status", "confirm sync health at a glance"))
	}
	fmt.Fprintln(os.Stdout, ui.Dim(fmt.Sprintf("%d of %d known tools installed · %d indexed by sila.", installed, len(matrix.Tools), indexed)))
}

func runSourcesCheck(ui render.UI, dbPath string, jsonOut, verbose bool, args []string) {
	cwd, _ := os.Getwd()
	var st *store.Store
	if _, err := os.Stat(dbPath); err == nil {
		if s, err := store.OpenRO(dbPath); err == nil {
			defer s.Close()
			st = s
		}
	}

	report, err := assess.ScanProvenance(cwd, st)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sila sources check: %v\n", err)
		os.Exit(1)
	}

	if jsonOut {
		emitJSON(report)
		return
	}

	fmt.Fprintln(os.Stdout, ui.Cyan(ui.Bold("sila · sources check"))+" — Regulatory Source & Citation Provenance")
	fmt.Fprintf(os.Stdout, "  Scanned: %d file(s) · Total citations: %d · Verified: %d\n",
		report.ScannedFiles, report.TotalCitations, report.VerifiedSources)

	if len(report.Violations) > 0 {
		fmt.Fprintln(os.Stdout)
		fmt.Fprintln(os.Stdout, ui.Bold("Violations / Uncataloged Citations:"))
		for _, v := range report.Violations {
			icon := ui.Yellow("▲")
			if v.Severity == "error" {
				icon = ui.Red("✖")
			}
			fmt.Fprintf(os.Stdout, "  %s %s:%d: %s\n", icon, ui.Bold(v.Path), v.Line, v.Message)
		}
	}

	if verbose && len(report.Citations) > 0 {
		fmt.Fprintln(os.Stdout)
		fmt.Fprintln(os.Stdout, ui.Bold("Extracted Citations:"))
		for _, c := range report.Citations {
			status := ui.Green("✔ verified")
			if !c.Verified {
				status = ui.Yellow("▲ uncataloged")
			}
			quotable := ui.Dim("read-only")
			if c.Quotable {
				quotable = ui.Cyan("quotable")
			}
			fmt.Fprintf(os.Stdout, "  %s %s [%s, %s] (%s:%d)\n",
				status, ui.Bold(c.URL), c.License, quotable, c.Path, c.Line)
		}
	}

	fmt.Fprintln(os.Stdout)
	if report.Valid {
		fmt.Fprintf(os.Stdout, "%s All regulatory external citations verified against closed license taxonomy.\n", ui.Green("✔"))
	} else {
		fmt.Fprintf(os.Stdout, "%s Provenance violations detected — resolve license declarations or catalog sources.\n", ui.Red("✖"))
		os.Exit(1)
	}
}

func runSourcesList(ui render.UI, dbPath string, jsonOut, verbose bool, args []string) {
	var st *store.Store
	if _, err := os.Stat(dbPath); err == nil {
		if s, err := store.OpenRO(dbPath); err == nil {
			defer s.Close()
			st = s
		}
	}

	var customSources []store.SourceCatalogEntry
	if st != nil {
		customSources, _ = st.ListSources()
	}

	if jsonOut {
		type listOut struct {
			StandardAuthorities map[string]any             `json:"standard_authorities"`
			CustomCatalog       []store.SourceCatalogEntry `json:"custom_catalog"`
		}
		emitJSON(listOut{
			StandardAuthorities: map[string]any{
				"w3.org":      "W3C (cc-by, quotable)",
				"ietf.org":    "IETF (free-to-read, read-only)",
				"owasp.org":   "OWASP (cc-by, quotable)",
				"nist.gov":    "NIST (public-domain, quotable)",
				"iso.org":     "ISO (iso, read-only)",
				"go.dev":      "Go Authors (cc-by, quotable)",
				"mozilla.org": "MDN (cc-by, quotable)",
			},
			CustomCatalog: customSources,
		})
		return
	}

	fmt.Fprintln(os.Stdout, ui.Cyan(ui.Bold("sila · sources list"))+" — Authoritative Reference & License Catalog")
	fmt.Fprintln(os.Stdout)

	headers := []string{"source / domain", "publisher", "license", "quotable"}
	aligns := []string{"l", "l", "l", "l"}
	var rows [][]string

	// 1. Built-in standard authorities
	rows = append(rows, []string{"w3.org", "W3C", "cc-by", "yes"})
	rows = append(rows, []string{"ietf.org / rfc-editor.org", "IETF / RFC Editor", "free-to-read", "no"})
	rows = append(rows, []string{"owasp.org", "OWASP Foundation", "cc-by", "yes"})
	rows = append(rows, []string{"nist.gov", "NIST", "public-domain", "yes"})
	rows = append(rows, []string{"iso.org", "ISO Standards", "iso", "no"})
	rows = append(rows, []string{"go.dev / golang.org", "Go Authors", "cc-by", "yes"})
	rows = append(rows, []string{"developer.mozilla.org", "MDN Web Docs", "cc-by", "yes"})

	// 2. Custom sources from store
	for _, cs := range customSources {
		qStr := "no"
		if cs.Quotable {
			qStr = "yes"
		}
		rows = append(rows, []string{cs.URL, cs.Publisher, string(cs.License), qStr})
	}

	fmt.Fprintln(os.Stdout, ui.Table(headers, rows, aligns))
	fmt.Fprintf(os.Stdout, "\n  %s standard authorities · %s custom cataloged sources\n",
		ui.Bold("7"), ui.Bold(fmt.Sprint(len(customSources))))
}

func runSourcesAdd(ui render.UI, dbPath string, jsonOut, verbose bool, args []string) {
	if len(args) < 4 {
		fmt.Fprintln(os.Stderr, "sila sources add: usage: sila sources add <url> <title> <publisher> <license>")
		fmt.Fprintln(os.Stderr, "  licenses: public-domain, cc-by, free-to-read, iso, paywalled")
		os.Exit(2)
	}
	urlStr := args[0]
	title := args[1]
	publisher := args[2]
	licStr := args[3]

	lic, err := assess.ValidateLicenseDeclaration(licStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sila sources add: %v\n", err)
		os.Exit(1)
	}

	s, err := store.Open(dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sila sources add: open store: %v\n", err)
		os.Exit(1)
	}
	defer s.Close()

	entry := &store.SourceCatalogEntry{
		URL:       urlStr,
		Title:     title,
		Publisher: publisher,
		License:   lic,
	}

	if err := s.SaveSource(entry); err != nil {
		fmt.Fprintf(os.Stderr, "sila sources add: save source: %v\n", err)
		os.Exit(1)
	}

	if jsonOut {
		emitJSON(entry)
		return
	}

	fmt.Fprintf(os.Stdout, "%s Cataloged source %s (%s)\n",
		ui.Green("✔"), ui.Bold(entry.URL), entry.License)
	fmt.Fprintf(os.Stdout, "  Publisher: %s · Title: %s · Quotable: %v\n",
		entry.Publisher, entry.Title, entry.Quotable)
}
