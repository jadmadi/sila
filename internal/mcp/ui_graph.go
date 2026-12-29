package mcp

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jadmadi/sila/internal/contract"
	"github.com/jadmadi/sila/internal/graph"
	"github.com/jadmadi/sila/internal/symbols"
	"github.com/jadmadi/sila/internal/testmatrix"
)

const maxUIGraphBytes = 256 * 1024

func (s *Server) uiGraphToolDefinitions() []Tool {
	return []Tool{
		{
			Name:        "show_blast_radius_card",
			Title:       "Sila Blast Radius Card",
			Description: "Render an inline MCP App card showing AST callers, safe-delete verdict, graph impact, targeted Go tests, and pinned symbol notes.",
			Category:    ToolCategoryRead,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"symbol":      {Type: "string", Description: "Target Go symbol name (e.g. ResolveIdentity or Store.Open)"},
					"project_dir": {Type: "string", Description: "Optional repository root directory"},
					"mode":        {Type: "string", Description: "Inspection mode: edit (default) or delete"},
				},
				Required: []string{"symbol"},
			},
			Meta: map[string]any{
				"ui": map[string]any{
					"resourceUri": uiCardResourceURI,
				},
				"ui/resourceUri": uiCardResourceURI,
			},
		},
		{
			Name:        "ui_graph_and_drift",
			Title:       "UI Graph & Fact Drift",
			Description: "App-only: inspect Knowledge Graph Doctor health, modularity, god nodes, SHA-256 fact ledger integrity, and broken file references.",
			Category:    ToolCategoryRead,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"project_dir": {Type: "string", Description: "Optional repository root directory"},
				},
			},
			Meta: appOnlyMeta(),
		},
		{
			Name:        "ui_reconcile_drift",
			Title:       "UI Reconcile Drift",
			Description: "App-only: preview (dry_run default true) or apply fact ledger quarantine/reconciliation without deleting facts.",
			Category:    ToolCategoryWrite,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"project_dir": {Type: "string", Description: "Optional repository root directory"},
					"dry_run":     {Type: "boolean", Description: "Preview without mutating SQLite (default true)"},
				},
			},
			Meta: appOnlyMeta(),
		},
	}
}

func (s *Server) handleUIGraphToolCall(req JSONRPCRequest, name string, rawArgs json.RawMessage) bool {
	switch name {
	case "show_blast_radius_card":
		s.handleShowBlastRadiusCardUI(req, rawArgs)
		return true
	case "ui_graph_and_drift":
		s.handleUIGraphAndDrift(req, rawArgs)
		return true
	case "ui_reconcile_drift":
		s.handleUIReconcileDrift(req, rawArgs)
		return true
	default:
		return false
	}
}

type uiBlastCaller struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Snippet string `json:"snippet"`
}

func dirHasGoFiles(root string) bool {
	if strings.TrimSpace(root) == "" {
		return false
	}
	fi, err := os.Stat(root)
	if err != nil || !fi.IsDir() {
		return false
	}
	found := false
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || found {
			return filepath.SkipDir
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "vendor" || name == "node_modules" || name == "rm" || name == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), ".go") {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

func readLineSnippet(repoRoot, relOrAbs string, line int) string {
	if line <= 0 || strings.TrimSpace(relOrAbs) == "" {
		return ""
	}
	full := relOrAbs
	if !filepath.IsAbs(full) && repoRoot != "" {
		full = filepath.Join(repoRoot, full)
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return ""
	}
	lines := strings.Split(string(data), "\n")
	if line > len(lines) {
		return ""
	}
	return truncateUIString(strings.TrimSpace(lines[line-1]), 140)
}

func selectSymbolTests(repoRoot, symbol string, limit int) ([]string, string) {
	cg, err := testmatrix.BuildTestCallGraph(repoRoot)
	if err != nil || cg == nil {
		return []string{}, ""
	}
	baseSym := symbol
	if idx := strings.LastIndex(baseSym, "::"); idx >= 0 {
		baseSym = baseSym[idx+2:]
	}
	shortSym := baseSym
	if idx := strings.LastIndex(shortSym, "."); idx >= 0 {
		shortSym = shortSym[idx+1:]
	}

	seen := map[string]bool{}
	var targets []testmatrix.TestTarget
	for symKey, list := range cg.SymbolToTests {
		if symKey == symbol || symKey == baseSym || symKey == shortSym || strings.HasSuffix(symKey, "."+shortSym) {
			for _, tt := range list {
				k := tt.Package + "::" + tt.TestFunction
				if seen[k] {
					continue
				}
				seen[k] = true
				targets = append(targets, tt)
			}
		}
	}
	// Also include changed-symbol selector hits if any exist in a git repo.
	if sel, selErr := testmatrix.SelectTargetedTests(repoRoot); selErr == nil && sel != nil && len(targets) == 0 {
		for _, tt := range sel.TestsToRun {
			k := tt.Package + "::" + tt.TestFunction
			if seen[k] {
				continue
			}
			seen[k] = true
			targets = append(targets, tt)
		}
	}
	sort.Slice(targets, func(i, j int) bool {
		if targets[i].Package != targets[j].Package {
			return targets[i].Package < targets[j].Package
		}
		return targets[i].TestFunction < targets[j].TestFunction
	})
	if len(targets) > limit {
		targets = targets[:limit]
	}
	names := make([]string, 0, len(targets))
	for _, tt := range targets {
		names = append(names, fmt.Sprintf("%s (%s)", tt.TestFunction, tt.Package))
	}
	cmd := ""
	if len(targets) > 0 {
		cmd = testmatrix.BuildGoTestCommand(targets)
	}
	return names, cmd
}

func (s *Server) handleShowBlastRadiusCardUI(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		Symbol     string `json:"symbol"`
		ProjectDir string `json:"project_dir"`
		Mode       string `json:"mode"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	symbol := strings.TrimSpace(args.Symbol)
	if symbol == "" {
		s.sendUIToolError(req.ID, map[string]any{"error": "symbol is required"}, "symbol is required")
		return
	}
	mode := strings.ToLower(strings.TrimSpace(args.Mode))
	if mode == "" {
		mode = "edit"
	}
	if mode != "edit" && mode != "delete" {
		msg := fmt.Sprintf("invalid mode %q: expected edit or delete", args.Mode)
		s.sendUIToolError(req.ID, map[string]any{"error": msg}, msg)
		return
	}

	projectID, dir := s.resolveUIMemoryProject(args.ProjectDir)
	if strings.TrimSpace(args.ProjectDir) != "" {
		dir = strings.TrimSpace(args.ProjectDir)
	}

	callers := []uiBlastCaller{}
	affectedNodes := []string{}
	targetedTests := []string{}
	symbolNotes := []string{}
	testCmd := ""
	declFile := ""
	safeToDelete := true
	note := ""
	recommendation := ""

	// Collect symbol notes even for non-Go projects when store has them.
	if s.store != nil {
		if notes, nErr := s.store.ListSymbolNotes(projectID, symbol); nErr == nil {
			for i, n := range notes {
				if i >= 10 {
					break
				}
				symbolNotes = append(symbolNotes, fmt.Sprintf("[%s] %s", n.NoteKind, truncateUIString(n.NoteText, 200)))
			}
		}
	}

	if !dirHasGoFiles(dir) {
		note = "no Go AST matches"
		recommendation = "Directory has no Go source files; AST blast radius is empty."
		payload := map[string]any{
			"card_type":      "blast_radius",
			"symbol":         symbol,
			"mode":           mode,
			"project_dir":    dir,
			"decl_file":      declFile,
			"safe_to_delete": true,
			"callers":        callers,
			"affected_nodes": affectedNodes,
			"targeted_tests": targetedTests,
			"test_command":   testCmd,
			"symbol_notes":   symbolNotes,
			"note":           note,
			"recommendation": recommendation,
		}
		s.sendUIToolResult(req.ID, payload, fmt.Sprintf("Blast radius for %s: no Go AST matches.", symbol))
		return
	}

	// AST callers and contract check
	if mode == "delete" {
		sd, err := contract.VerifySafeDelete(dir, symbol)
		if err == nil && sd != nil {
			declFile = sd.File
			safeToDelete = sd.InboundReferences == 0
			recommendation = sd.Recommendation
			if declFile == "" && sd.InboundReferences == 0 {
				note = "no Go AST matches"
			}
			for i, cs := range sd.Callers {
				if i >= 30 {
					break
				}
				snip := readLineSnippet(dir, cs.File, cs.Line)
				if snip == "" {
					snip = cs.Caller
				}
				callers = append(callers, uiBlastCaller{
					File:    cs.File,
					Line:    cs.Line,
					Snippet: snip,
				})
			}
		}
	} else {
		ec, _ := contract.EditCheck(dir, symbol, nil)
		if ec != nil {
			declFile = ec.File
			recommendation = ec.Detail
		}
		if declFile == "" {
			if found, locErr := contract.LocateSymbolDeclFile(dir, symbol); locErr == nil {
				declFile = found
			}
		}
		foundCallers, cErr := symbols.FindCallers(dir, symbol)
		if cErr == nil {
			safeToDelete = len(foundCallers) == 0
			for i, cs := range foundCallers {
				if i >= 30 {
					break
				}
				snip := readLineSnippet(dir, cs.File, cs.Line)
				if snip == "" {
					snip = cs.Caller
				}
				callers = append(callers, uiBlastCaller{
					File:    cs.File,
					Line:    cs.Line,
					Snippet: snip,
				})
			}
		}
		if declFile == "" && len(callers) == 0 {
			note = "no Go AST matches"
		}
	}

	// Knowledge Graph reverse reachability (best-effort)
	if g, gErr := s.loadGraphForTool(dir, false); gErr == nil && g != nil {
		if br, brErr := graph.AffectedBy(g, symbol, 3); brErr == nil && br != nil {
			for i, imp := range br.Impacted {
				if i >= 30 {
					break
				}
				label := imp.Label
				if label == "" {
					label = imp.ID
				}
				affectedNodes = append(affectedNodes, fmt.Sprintf("%s (%s, d=%d)", label, imp.Relation, imp.Depth))
			}
		}
	}

	// Targeted tests
	targetedTests, testCmd = selectSymbolTests(dir, symbol, 25)

	payload := capUIGraphPayload(map[string]any{
		"card_type":      "blast_radius",
		"symbol":         symbol,
		"mode":           mode,
		"project_dir":    dir,
		"decl_file":      declFile,
		"safe_to_delete": safeToDelete,
		"callers":        callers,
		"affected_nodes": affectedNodes,
		"targeted_tests": targetedTests,
		"test_command":   testCmd,
		"symbol_notes":   symbolNotes,
		"note":           note,
		"recommendation": recommendation,
	})
	verdict := "safe to delete"
	if !safeToDelete {
		verdict = fmt.Sprintf("%d caller(s) affected", len(callers))
	}
	summary := fmt.Sprintf("Blast radius for %s (%s): %s, %d impacted graph node(s), %d targeted test(s).",
		symbol, mode, verdict, len(affectedNodes), len(targetedTests))
	s.sendUIToolResult(req.ID, payload, summary)
}

func capUIGraphPayload(payload map[string]any) map[string]any {
	raw, err := json.Marshal(payload)
	if err != nil || len(raw) <= maxUIGraphBytes {
		return payload
	}
	if nodes, ok := payload["affected_nodes"].([]string); ok && len(nodes) > 10 {
		payload["affected_nodes"] = nodes[:10]
		payload["truncated"] = true
	}
	if callers, ok := payload["callers"].([]uiBlastCaller); ok && len(callers) > 15 {
		payload["callers"] = callers[:15]
		payload["truncated"] = true
	}
	return payload
}

func (s *Server) handleUIGraphAndDrift(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		ProjectDir string `json:"project_dir"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	projectID, dir := s.resolveUIMemoryProject(args.ProjectDir)

	type uiGodNode struct {
		ID     string `json:"id"`
		Label  string `json:"label"`
		Kind   string `json:"kind"`
		Degree int    `json:"degree"`
	}
	type uiBridge struct {
		Source   string  `json:"source"`
		Target   string  `json:"target"`
		Relation string  `json:"relation"`
		Score    float64 `json:"score"`
	}
	godNodes := []uiGodNode{}
	bridges := []uiBridge{}
	communityCount := 0
	modularityQ := 0.0
	doctorStatus := "missing"
	doctorChecks := []graph.DoctorCheck{}

	if dir != "" {
		graphPath := filepath.Join(dir, ".sila", "graph.json")
		g, _ := s.loadGraphForTool(dir, false)
		doc := graph.GraphDoctor(g, dir, graphPath)
		doctorStatus = doc.Status
		if doc.Checks != nil {
			doctorChecks = doc.Checks
		}
		if g != nil {
			report := graph.AnalyzeGraph(g)
			if report != nil {
				communityCount = len(report.Communities)
				modularityQ = report.ModularityQ
				for i, gn := range report.GodNodes {
					if i >= 10 {
						break
					}
					godNodes = append(godNodes, uiGodNode{
						ID:     gn.ID,
						Label:  gn.Label,
						Kind:   gn.Kind,
						Degree: gn.Degree,
					})
				}
				for i, sc := range report.SurprisingConnections {
					if i >= 10 {
						break
					}
					bridges = append(bridges, uiBridge{
						Source:   sc.Source,
						Target:   sc.Target,
						Relation: sc.Relation,
						Score:    sc.Score,
					})
				}
			}
		}
	}

	chainValid := true
	totalBlocks := 0
	verifiedBlocks := 0
	legacyBlocks := 0
	violationsCount := 0
	brokenRefs := []string{}
	totalDrifted := 0
	factsWithFiles := 0
	groundedFacts := 0

	if s.store != nil {
		if chain, err := s.store.VerifyChainExplained(projectID); err == nil && chain != nil {
			chainValid = chain.Intact
			totalBlocks = chain.TotalBlocks
			verifiedBlocks = chain.VerifiedBlocks
			legacyBlocks = chain.LegacyBlocks
			violationsCount = len(chain.Violations)
		}
		if fg := s.store.AuditFileGrounding(projectID, dir); fg != nil {
			factsWithFiles = fg.FactsWithFiles
			groundedFacts = fg.GroundedFacts
			totalDrifted = fg.StaleFacts
			missing := fg.ActiveMissingFiles
			if len(missing) == 0 {
				missing = fg.MissingFiles
			}
			if len(missing) > totalDrifted {
				totalDrifted = len(missing)
			}
			for i, m := range missing {
				if i >= 30 {
					break
				}
				brokenRefs = append(brokenRefs, m)
			}
		}
	}

	payload := map[string]any{
		"project_id":  projectID,
		"project_dir": dir,
		"graph": map[string]any{
			"doctor_status":      doctorStatus,
			"doctor_checks":      doctorChecks,
			"community_count":    communityCount,
			"modularity_q":       modularityQ,
			"god_nodes":          godNodes,
			"surprising_bridges": bridges,
		},
		"drift": map[string]any{
			"chain_valid":      chainValid,
			"total_blocks":     totalBlocks,
			"verified_blocks":  verifiedBlocks,
			"legacy_blocks":    legacyBlocks,
			"violations_count": violationsCount,
			"facts_with_files": factsWithFiles,
			"grounded_facts":   groundedFacts,
			"broken_file_refs": brokenRefs,
			"total_drifted":    totalDrifted,
		},
		"chain_valid":      chainValid,
		"broken_file_refs": brokenRefs,
		"total_drifted":    totalDrifted,
	}
	summary := fmt.Sprintf("Graph & Drift (%s): graph=%s (%d communities, Q=%.3f), chain_valid=%v (%d/%d blocks), %d drifted file ref(s).",
		projectID, doctorStatus, communityCount, modularityQ, chainValid, verifiedBlocks, totalBlocks, totalDrifted)
	s.sendUIToolResult(req.ID, payload, summary)
}

func (s *Server) handleUIReconcileDrift(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		ProjectDir string `json:"project_dir"`
		DryRun     *bool  `json:"dry_run"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	// Default dry_run to true when omitted to prevent accidental mutations.
	dryRun := true
	if args.DryRun != nil {
		dryRun = *args.DryRun
	}
	if s.store == nil {
		s.sendUIToolError(req.ID, map[string]any{"error": "store unavailable"}, "store unavailable")
		return
	}
	projectID, dir := s.resolveUIMemoryProject(args.ProjectDir)

	qReport, err := s.store.QuarantineCorruptFacts(projectID, dryRun)
	if err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}
	fg := s.store.AuditFileGrounding(projectID, dir)
	missing := []string{}
	staleCount := 0
	if fg != nil {
		staleCount = fg.StaleFacts
		src := fg.ActiveMissingFiles
		if len(src) == 0 {
			src = fg.MissingFiles
		}
		for i, f := range src {
			if i >= 30 {
				break
			}
			missing = append(missing, f)
		}
	}
	mode := "preview"
	if !dryRun {
		mode = "applied"
	}
	payload := map[string]any{
		"project_id":        projectID,
		"dry_run":           dryRun,
		"mode":              mode,
		"quarantined_count": qReport.QuarantinedCount,
		"quarantined_ids":   qReport.QuarantinedIDs,
		"resealed_blocks":   qReport.ResealedBlocks,
		"stale_facts":       staleCount,
		"broken_file_refs":  missing,
	}
	summary := fmt.Sprintf("Drift reconcile (%s, %s): %d quarantined, %d resealed, %d stale file-grounded fact(s).",
		projectID, mode, qReport.QuarantinedCount, qReport.ResealedBlocks, staleCount)
	s.sendUIToolResult(req.ID, payload, summary)
}
