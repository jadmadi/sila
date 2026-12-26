package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jadmadi/sila/internal/agents"
	"github.com/jadmadi/sila/internal/config"
	"github.com/jadmadi/sila/internal/daemon"
	"github.com/jadmadi/sila/internal/dream"
	"github.com/jadmadi/sila/internal/mcp"
	"github.com/jadmadi/sila/internal/release"
	"github.com/jadmadi/sila/internal/render"
	"github.com/jadmadi/sila/internal/store"
)

// ensurePrimeInstructionAlias keeps AGENTS.md and CLAUDE.md a single source of
// truth before the briefing is rendered. A link failure is reported on stderr
// and never blocks priming.
func ensurePrimeInstructionAlias(cwd string) {
	if strings.TrimSpace(cwd) == "" {
		return
	}
	action, err := agents.EnsureInstructionAlias(cwd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sila prime: instruction alias: %v\n", err)
		return
	}
	switch action {
	case "drift":
		fmt.Fprintln(os.Stderr, "sila prime: AGENTS.md and CLAUDE.md are separate regular files; run 'sila agents sync --replace' to unify them")
	case "":
	default:
		fmt.Fprintf(os.Stderr, "sila prime: linked %s\n", action)
	}
}

func openMCPStore(dbPath string) (*store.Store, error) {
	return store.Open(dbPath)
}

// runMCP starts the Model Context Protocol stdio server.
func runMCP(dbPath string, upstreams, noUpstreams bool, profile string, traceArgs bool) {
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("SILA_DAEMON")))
	if mode == "" {
		mode = "off"
	}
	if mode == "auto" || mode == "require" {
		client, dialErr := daemon.Dial(daemon.DefaultSocketPath(), 2*time.Second)
		if dialErr == nil {
			defer client.Close()
			if proxyErr := daemon.ProxyStream(context.Background(), client, os.Stdin, os.Stdout); proxyErr != nil && proxyErr != io.EOF {
				fmt.Fprintf(os.Stderr, "sila mcp: %v\n", proxyErr)
				os.Exit(1)
			}
			return
		}
		if mode == "require" {
			fmt.Fprintln(os.Stderr, "daemon unavailable")
			os.Exit(1)
		}
	}
	st, err := openMCPStore(dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sila mcp: %v\n", err)
		os.Exit(1)
	}
	defer st.Close()

	cfg, _ := config.Load("")
	if noUpstreams {
		cfg.MCPUpstreamsEnabled = false
	} else if upstreams {
		cfg.MCPUpstreamsEnabled = true
	}
	upstreamMgr := mcp.NewUpstreamManager(st, cfg)
	defer upstreamMgr.Close()

	srv := mcp.NewServer(st, os.Stdin, os.Stdout)
	srv.SetUpstreamManager(upstreamMgr)
	srv.SetTraceArgs(traceArgs || os.Getenv("SILA_MCP_TRACE_ARGS") == "1")
	if profile != "" {
		srv.SetProfile(profile)
	} else {
		srv.SetProfile(mcp.ProfileContinuity)
	}
	if err := srv.Run(); err != nil && err != io.EOF {
		fmt.Fprintf(os.Stderr, "sila mcp: %v\n", err)
		os.Exit(1)
	}
}

type primeRunOptions struct {
	Strict             bool
	Full               bool
	MaxTokensStr       string
	PressureStr        string
	IncludeMarkdown    bool
	CachePinned        bool
	AllGoals           bool
	DisableCodebaseMap bool
	CodebaseMapChars   int
	IncludeArchived    bool
	IncludeStale       bool
}

// runPrime outputs a concise session start context briefing block with optional context compression and degradation.
func runPrime(ui render.UI, dbPath, project string, jsonOut, toonOut bool, top int, budgetStr string, extraArgs ...string) {
	opts := primeRunOptions{}
	if len(extraArgs) > 0 {
		opts.MaxTokensStr = extraArgs[0]
	}
	if len(extraArgs) > 1 {
		opts.PressureStr = extraArgs[1]
	}
	runPrimeWithOptions(ui, dbPath, project, jsonOut, toonOut, top, budgetStr, opts)
}

func runPrimeWithOptions(ui render.UI, dbPath, project string, jsonOut, toonOut bool, top int, budgetStr string, opts primeRunOptions) {
	st, storeCreated, err := openReadStore(dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sila: %v\n", err)
		os.Exit(1)
	}
	defer st.Close()

	cwd, _ := os.Getwd()
	ensurePrimeInstructionAlias(cwd)
	defer release.SyncSoakDailyIfDue(cwd, dbPath)
	defer ensureDaemonRunning(dbPath)
	maxTokensStr := opts.MaxTokensStr
	pressureStr := opts.PressureStr
	if pressureStr == "" {
		pressureStr = "auto"
	}

	budget := dream.ParseBudget(budgetStr)
	maxTokens := dream.ParseBudget(maxTokensStr)
	if budget == 0 && maxTokens > 0 && !jsonOut {
		budget = maxTokens
	}
	hardMaxTokens := maxTokens
	if !jsonOut && !toonOut {
		hardMaxTokens = 0
	}

	forcedPressure := store.WindowPressure("")
	if pressureStr != "" && strings.ToLower(pressureStr) != "auto" {
		if p, ok := store.ParsePressure(pressureStr); ok {
			forcedPressure = p
		}
	}

	goalSnap := dream.NewGoalSnapshot()
	summary, err := dream.BuildPrimeBriefWithOptions(st, dream.PrimeOptions{
		ProjectSel:         project,
		ProjectDir:         cwd,
		MaxFacts:           top,
		Budget:             budget,
		MaxTokens:          hardMaxTokens,
		IncludeMarkdown:    opts.IncludeMarkdown || (!jsonOut && !toonOut),
		AllGoals:           opts.AllGoals,
		CachePinned:        opts.CachePinned,
		ForcedPressure:     forcedPressure,
		DisableCodebaseMap: opts.DisableCodebaseMap,
		CodebaseMapChars:   opts.CodebaseMapChars,
		IncludeArchived:    opts.IncludeArchived,
		IncludeStale:       opts.IncludeStale,
		GoalSnapshot:       goalSnap,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "sila: %v\n", err)
		os.Exit(1)
	}
	summary.Initialized = !storeCreated
	if opts.Strict && !summary.Initialized {
		dream.FinalizePrimeBudget(summary, hardMaxTokens)
		if jsonOut {
			emitJSON(summary)
			os.Exit(3)
		}
		fmt.Fprintln(os.Stderr, "sila prime: no pre-existing knowledge store; strict mode requires `sila sync` first")
		os.Exit(3)
	}

	var stateBlock string
	if summary.Error == "" && (!toonOut || jsonOut) {
		stateDir := summary.ProjectDir
		if stateDir == "" {
			stateDir = cwd
		}
		stateBlock = dream.LoadStateBlockWithSnapshot(context.Background(), st, summary.ProjectID, stateDir, time.Now().UTC(), stateBlockWindow(), 1200, goalSnap)
		summary.StateBlock = stateBlock
	}
	dream.FinalizePrimeBudget(summary, hardMaxTokens)

	if summary.Error != "" {
		if jsonOut {
			emitJSON(summary)
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "sila prime: %s\n", summary.Error)
		os.Exit(1)
	}

	if jsonOut {
		emitJSON(summary)
		return
	}
	if toonOut {
		var factRows [][]string
		for _, f := range summary.TopFacts {
			desc := f.Distilled
			if desc == "" {
				desc = f.Claim
			}
			desc = trunc(strings.ReplaceAll(desc, "\n", " "), 90)
			factRows = append(factRows, []string{
				f.ID,
				fmt.Sprintf("%t", f.FileRefsExist || f.Verified),
				desc,
			})
		}
		fmt.Fprint(os.Stdout, render.FormatTOONTable("prime_facts", []string{"id", "grounded", "claim"}, factRows))
		if summary.ActiveHandoff != nil {
			var handoffFields [][2]string
			handoffFields = append(handoffFields, [2]string{"summary", summary.ActiveHandoff.Summary})
			handoffFields = append(handoffFields, [2]string{"branch", summary.ActiveHandoff.Branch})
			handoffFields = append(handoffFields, [2]string{"agent", summary.ActiveHandoff.Agent})
			handoffFields = append(handoffFields, [2]string{"open_items", strings.Join(summary.ActiveHandoff.OpenItems, "; ")})
			fmt.Fprint(os.Stdout, render.FormatTOONObject("active_handoff", handoffFields))
		}
		if summary.Shrink != nil && (summary.Shrink.Pressure != store.PressureNormal || len(summary.Shrink.SectionsPruned) > 0) {
			prunedTokens := summary.Shrink.OriginalTokens - summary.Shrink.FinalTokens
			if prunedTokens < 0 {
				prunedTokens = 0
			}
			var shrinkFields [][2]string
			shrinkFields = append(shrinkFields, [2]string{"pressure", string(summary.Shrink.Pressure)})
			shrinkFields = append(shrinkFields, [2]string{"original_tokens", fmt.Sprintf("%d", summary.Shrink.OriginalTokens)})
			shrinkFields = append(shrinkFields, [2]string{"final_tokens", fmt.Sprintf("%d", summary.Shrink.FinalTokens)})
			shrinkFields = append(shrinkFields, [2]string{"pruned_tokens", fmt.Sprintf("%d", prunedTokens)})
			if len(summary.Shrink.SectionsPruned) > 0 {
				shrinkFields = append(shrinkFields, [2]string{"sections_pruned", strings.Join(summary.Shrink.SectionsPruned, ", ")})
			}
			fmt.Fprint(os.Stdout, render.FormatTOONObject("window_pressure", shrinkFields))
		} else if summary.Compression != nil && summary.Compression.PrunedTokens > 0 {
			var compFields [][2]string
			compFields = append(compFields, [2]string{"original_tokens", fmt.Sprintf("%d", summary.Compression.OriginalTokens)})
			compFields = append(compFields, [2]string{"compressed_tokens", fmt.Sprintf("%d", summary.Compression.CompressedTokens)})
			compFields = append(compFields, [2]string{"pruned_tokens", fmt.Sprintf("%d", summary.Compression.PrunedTokens)})
			compFields = append(compFields, [2]string{"reduction_pct", fmt.Sprintf("%.1f%%", summary.Compression.SavingsRatio*100)})
			fmt.Fprint(os.Stdout, render.FormatTOONObject("context_compression", compFields))
		}
		if summary.CodebaseMap != nil && len(summary.CodebaseMap.Directories) > 0 {
			var mapRows [][]string
			for _, d := range summary.CodebaseMap.Directories {
				mapRows = append(mapRows, []string{
					d.Dir,
					strings.Join(d.Symbols, ", "),
				})
			}
			fmt.Fprint(os.Stdout, render.FormatTOONTable("codebase_map", []string{"dir", "symbols"}, mapRows))
		}
		if summary.RecallPack != nil {
			var packRows [][]string
			for _, item := range summary.RecallPack.Items {
				packRows = append(packRows, []string{item.Kind, item.ID, item.ProjectID, fmt.Sprintf("%.2f", item.Score), fmt.Sprintf("%t", item.Grounded), item.Resolution})
			}
			fmt.Fprint(os.Stdout, render.FormatTOONTable("recall_pack", []string{"kind", "id", "project", "score", "grounded", "resolution"}, packRows))
			fmt.Fprint(os.Stdout, render.FormatTOONObject("recall_pack_meta", [][2]string{
				{"ranking_version", summary.RecallPack.RankingVersion},
				{"items", fmt.Sprintf("%d", len(summary.RecallPack.Items))},
				{"tokens", fmt.Sprintf("%d", summary.RecallPack.Tokens)},
				{"omitted", fmt.Sprintf("%d", summary.RecallPack.Omitted)},
				{"empty_reason", summary.RecallPack.EmptyReason},
				{"untrusted", "true"},
			}))
		}
		fmt.Fprintf(os.Stdout, "grounding:\n  verified: %d/%d\n", summary.TotalVerified, summary.TotalClaims)
		fmt.Fprintln(os.Stdout, "help[1]: Run `sila handoff` to inspect tasks or `sila opinions` for project taste")
		return
	}

	var pressureHeader string
	if summary.Shrink != nil && (summary.Shrink.Pressure != store.PressureNormal || len(summary.Shrink.SectionsPruned) > 0 || (pressureStr != "" && strings.ToLower(pressureStr) != "auto")) {
		prunedTokens := summary.Shrink.OriginalTokens - summary.Shrink.FinalTokens
		if prunedTokens < 0 {
			prunedTokens = 0
		}
		pressureHeader = fmt.Sprintf("Pressure: %s (Original: %s, Pruned: %s -> %s)\n\n",
			summary.Shrink.Pressure,
			formatTokenCount(summary.Shrink.OriginalTokens),
			formatTokenCount(prunedTokens),
			formatTokenCount(summary.Shrink.FinalTokens),
		)
	}

	md := summary.Markdown
	if !opts.Full {
		md = stripPrimeContract(md)
	}
	if opts.CachePinned {
		md = mcp.FormatCachePinnedPrimeMarkdown(summary)
	}
	if stateBlock != "" && md != "" {
		md = stateBlock + "\n" + md
	}
	if cards, cerr := st.LatestSessionCards(context.Background(), summary.ProjectID, 3); cerr == nil && md != "" {
		md += dream.FormatSessionCards(cards, 3)
	}
	curBranch := strings.TrimSpace(summary.Git.Branch)
	if curBranch == "" {
		branchDir := summary.ProjectDir
		if branchDir == "" {
			branchDir = cwd
		}
		if fi, statErr := os.Stat(project); statErr == nil && fi.IsDir() {
			branchDir = project
		}
		curBranch = dream.DetectGitContext(branchDir).Branch
	}
	if disputedLine, derr := st.DisputedFactLineForBranch(summary.ProjectID, curBranch); derr == nil && disputedLine != "" {
		md = disputedLine + "\n\n" + md
	}

	// Surface symbol notes for modified repository files
	if modifiedFiles := getModifiedGoFiles(cwd); len(modifiedFiles) > 0 {
		var pinnedNotes []store.SymbolNote
		seenNoteIDs := make(map[string]bool)
		for _, mf := range modifiedFiles {
			if notes, err := st.GetSymbolNotesByFile(summary.ProjectID, mf); err == nil {
				for _, n := range notes {
					if !seenNoteIDs[n.ID] {
						seenNoteIDs[n.ID] = true
						pinnedNotes = append(pinnedNotes, n)
					}
				}
			}
		}
		if len(pinnedNotes) > 0 {
			var sb strings.Builder
			sb.WriteString("\n## Symbol-Pinned Invariants & Directives\n")
			for _, pn := range pinnedNotes {
				span := ""
				if pn.SpanStartLine > 0 {
					span = fmt.Sprintf(" (%s:%d-%d)", pn.FilePath, pn.SpanStartLine, pn.SpanEndLine)
				}
				sb.WriteString(fmt.Sprintf("- 📌 [%s] `%s`%s: %s\n", pn.NoteKind, pn.CanonicalID, span, pn.NoteText))
			}
			md += sb.String()
		}
	}

	// Surface negative signal warnings for unasserted or silenced architectural invariants
	if signals, err := st.DetectNegativeSignals(context.Background(), summary.ProjectID, 7*24*time.Hour); err == nil && len(signals) > 0 {
		var sb strings.Builder
		sb.WriteString("\n## ⚠ Negative Drift Alerts: Unasserted Invariants\n")
		for _, s := range signals {
			sb.WriteString(fmt.Sprintf("- ⚠ [%s] `%s` (%.1fd since last assertion): %s\n", s.Status, s.RuleID, s.DaysSinceAssertion, s.RuleText))
		}
		md += sb.String()
	}

	out := pressureHeader + render.WrapAt(md, render.TerminalWidth())
	if maxTokens > 0 {
		out = boundPrimeMarkdown(out, maxTokens)
	}
	fmt.Fprint(os.Stdout, out)
}

// boundPrimeMarkdown enforces an explicit --max-tokens ceiling on rendered
// markdown output, preferring clean line boundaries, UTF-8 rune boundaries,
// and preserving any concise Last Gate Failed warning that would otherwise be clipped.
func boundPrimeMarkdown(out string, maxTokens int) string {
	if maxTokens <= 0 || store.EstimateTokens(len(out)) <= maxTokens {
		return out
	}
	suffix := "\n…\n"
	gateWarning := extractGateWarningSnippet(out)
	maxBytes := maxTokens * 4
	if maxBytes <= len(suffix) {
		return out[:0]
	}
	if gateWarning != "" && !strings.Contains(out[:min(len(out), maxBytes-len(suffix))], "**Last Gate Failed**") {
		candidateSuffix := "\n…\n\n" + gateWarning + "\n"
		if len(candidateSuffix)+32 < maxBytes {
			suffix = candidateSuffix
		}
	}
	cut := maxBytes - len(suffix)
	if cut > len(out) {
		cut = len(out)
	}
	for cut > 0 && !utf8.RuneStart(out[cut]) {
		cut--
	}
	if nl := strings.LastIndexByte(out[:cut], '\n'); nl > cut/2 {
		cut = nl
	}
	trimmed := strings.TrimRight(out[:cut], " \t\n") + suffix
	for len(trimmed) > 0 && store.EstimateTokens(len(trimmed)) > maxTokens {
		cut--
		for cut > 0 && !utf8.RuneStart(out[cut]) {
			cut--
		}
		if cut <= 0 {
			return ""
		}
		trimmed = strings.TrimRight(out[:cut], " \t\n") + suffix
	}
	return trimmed
}

func extractGateWarningSnippet(out string) string {
	idx := strings.Index(out, "**Last Gate Failed**")
	if idx < 0 {
		return ""
	}
	rest := out[idx:]
	if end := strings.Index(rest, "\n\n"); end >= 0 {
		rest = rest[:end]
	}
	lines := strings.Split(strings.TrimSpace(rest), "\n")
	if len(lines) > 2 {
		lines = lines[:2]
	}
	return strings.Join(lines, "\n")
}

// stripPrimeContract removes the repeated nine-verb contract from the default
// briefing; `sila prime --full` keeps it.
func stripPrimeContract(md string) string {
	const startMarker = "**Working Contract (9-Verb Memory Loop)**:"
	const endMarker = "_Note: If `sila` CLI is not in `$PATH`"
	start := strings.Index(md, startMarker)
	if start < 0 {
		return md
	}
	rel := strings.Index(md[start:], endMarker)
	if rel < 0 {
		return md
	}
	end := start + rel
	if nl := strings.Index(md[end:], "\n"); nl >= 0 {
		end += nl + 1
	} else {
		end = len(md)
	}
	return md[:start] + md[end:]
}

func getModifiedGoFiles(cwd string) []string {
	cmd := exec.Command("git", "status", "--porcelain")
	cmd.Dir = cwd
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	var files []string
	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		line := scanner.Text()
		if len(line) < 3 {
			continue
		}
		path := strings.TrimSpace(line[2:])
		if idx := strings.Index(path, "->"); idx != -1 {
			path = strings.TrimSpace(path[idx+2:])
		}
		path = strings.Trim(path, "\"")
		if strings.HasSuffix(path, ".go") {
			files = append(files, path)
		}
	}
	return files
}
