package goals

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var nonSlugRunRE = regexp.MustCompile(`[^a-z0-9]+`)

// NormalizeSlug canonicalizes raw into Sila's lowercase kebab-case slug format
// (^[a-z0-9]+(?:-[a-z0-9]+)*$) and reports whether the normalized slug differs
// from raw.
func NormalizeSlug(raw string) (string, bool) {
	slug := cleanSlug(raw)
	return slug, raw != slug
}

// PlannedGoalFile describes one file that `sila goals create` would create,
// overwrite, or leave unchanged on disk.
type PlannedGoalFile struct {
	Path    string `json:"path"`
	Action  string `json:"action"` // "create" | "overwrite" | "keep"
	Content string `json:"content,omitempty"`
}

// CreateGoalPlan is the dry-run preview returned by PlanCreateGoal without
// mutating the filesystem.
type CreateGoalPlan struct {
	Slug           string            `json:"slug"`
	RequestedSlug  string            `json:"requested_slug,omitempty"`
	SlugNormalized bool              `json:"slug_normalized,omitempty"`
	Dir            string            `json:"dir"`
	Goal           *Goal             `json:"goal"`
	PreFlight      *PreFlightReport  `json:"preflight,omitempty"`
	Files          []PlannedGoalFile `json:"files"`
}

type goalCreateRendered struct {
	rootDir       string
	goalDir       string
	slug          string
	requestedSlug string
	normalized    bool
	title         string
	desc          string
	isIndep       bool
	isImplemented bool
	commitSha     string
	shapeVal      string
	tierVal       string
	tmplData      GoalTemplateData
	preflight     *PreFlightReport
	goalContent   string
	factsContent  string
	writeFacts    bool
	planContent   string
	writePlan     bool
	retroBytes    []byte
	files         []PlannedGoalFile
}

// PlanCreateGoal validates inputs, templates, dependencies, and collision
// rules, and renders the planned goal package files without writing to disk.
func PlanCreateGoal(params CreateGoalParams) (*CreateGoalPlan, error) {
	rendered, err := prepareGoalCreate(params)
	if err != nil {
		return nil, err
	}
	return buildCreateGoalPlan(params, rendered), nil
}

func buildCreateGoalPlan(params CreateGoalParams, r *goalCreateRendered) *CreateGoalPlan {
	tasksTotal, tasksMet := countPlannedTasks(params, r.planContent, r.goalContent)
	goalStatus := "pending"
	taskRef := ""
	if r.isImplemented {
		goalStatus = "implemented"
		taskRef = "Retrospective"
	}
	g := &Goal{
		Slug:           r.slug,
		Title:          r.title,
		Description:    r.desc,
		Status:         goalStatus,
		Commit:         r.commitSha,
		Task:           taskRef,
		Independent:    r.isIndep,
		DependsOn:      params.DependsOn,
		Sequence:       params.Sequence,
		FilesToTouch:   params.FilesToTouch,
		TasksTotal:     tasksTotal,
		TasksMet:       tasksMet,
		HasGoalMd:      true,
		HasPlanMd:      true,
		HasFactsMd:     true,
		LaunchCmd:      fmt.Sprintf("/goal goals/%s/goal.md", r.slug),
		Shape:          r.shapeVal,
		Tier:           r.tierVal,
		MemoryProtocol: r.tmplData.MemoryProtocol,
		Personas:       params.Personas,
		PreFlight:      r.preflight,
	}
	if r.normalized {
		g.RequestedSlug = r.requestedSlug
	}
	plan := &CreateGoalPlan{
		Slug:           r.slug,
		SlugNormalized: r.normalized,
		Dir:            filepath.ToSlash(filepath.Join("goals", r.slug)),
		Goal:           g,
		PreFlight:      r.preflight,
		Files:          r.files,
	}
	if r.normalized {
		plan.RequestedSlug = r.requestedSlug
	}
	return plan
}

func countPlannedTasks(params CreateGoalParams, planContent, goalContent string) (int, int) {
	if params.WorkPackage != nil {
		return len(params.WorkPackage.Tasks), 0
	}
	tasks := parseTasksFromContent(planContent, "plan.md", 1)
	if len(tasks) == 0 {
		tasks = parseTasksFromContent(goalContent, "goal.md", 1)
	}
	if len(tasks) > 0 {
		met := 0
		for _, t := range tasks {
			if t.Completed {
				met++
			}
		}
		return len(tasks), met
	}
	if len(params.Tasks) > 0 {
		total := 0
		for _, t := range params.Tasks {
			if strings.TrimSpace(t) != "" {
				total++
			}
		}
		return total, 0
	}
	return 4, 0
}

func validatePlannedFileAction(absPath string, willWrite bool) (string, error) {
	if !willWrite {
		return "keep", nil
	}
	if fi, err := os.Stat(absPath); err == nil {
		if fi.IsDir() {
			return "", fmt.Errorf("planned file path %q is an existing directory", absPath)
		}
		return "overwrite", nil
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("stat planned file %q: %w", absPath, err)
	}
	return "create", nil
}

func prepareGoalCreate(params CreateGoalParams) (*goalCreateRendered, error) {
	if params.Slug == "" {
		return nil, fmt.Errorf("goal slug is required")
	}
	slug, normalized := NormalizeSlug(params.Slug)
	if slug == "" {
		return nil, fmt.Errorf("invalid goal slug %q: must contain alphanumeric characters and hyphens (^[a-z0-9]+(?:-[a-z0-9]+)*$)", params.Slug)
	}

	rootDir := resolveGoalsRootDir(params.RootDir)

	// Validate structured work package before any filesystem mutations.
	if params.WorkPackage != nil {
		if len(params.Tasks) > 0 {
			return nil, fmt.Errorf("cannot provide both work_package and tasks")
		}
		if len(params.Invariants) > 0 {
			return nil, fmt.Errorf("cannot provide both work_package and invariants")
		}
		if params.WorkPackage.GoalSlug != slug {
			return nil, fmt.Errorf("work package goal_slug %q does not match requested slug %q", params.WorkPackage.GoalSlug, slug)
		}
		if err := ValidateWorkPackage(params.WorkPackage); err != nil {
			return nil, fmt.Errorf("invalid work package: %w", err)
		}
		if err := validatePackagePaths(rootDir, params.WorkPackage); err != nil {
			return nil, fmt.Errorf("invalid work package paths: %w", err)
		}
	}

	if params.SpecReview != nil {
		if params.WorkPackage == nil {
			return nil, fmt.Errorf("spec_review requires a work_package")
		}
		if diags := ValidateSpecReview(params.WorkPackage, *params.SpecReview); len(diags) > 0 {
			return nil, fmt.Errorf("invalid spec_review: %s: %s", diags[0].Code, diags[0].Message)
		}
	}

	// Run epistemic pre-flight sentry.
	preflight, err := PreFlightGoalCheck(rootDir, params)
	if err != nil {
		return nil, fmt.Errorf("pre-flight check error: %w", err)
	}
	if !preflight.Valid {
		if len(preflight.Errors) > 0 {
			return nil, fmt.Errorf("pre-flight check failed: %s", strings.Join(preflight.Errors, "; "))
		}
		if params.Strict && (len(preflight.Warnings) > 0 || len(preflight.Collisions) > 0) {
			return nil, fmt.Errorf("strict pre-flight check failed: %s", strings.Join(preflight.Warnings, "; "))
		}
	}

	goalsDir := filepath.Join(rootDir, "goals")
	goalDir := filepath.Join(goalsDir, slug)

	if !params.Overwrite && fileExists(filepath.Join(goalDir, "goal.md")) {
		return nil, fmt.Errorf("goal %q already exists in goals/%s. Use --force to replace it", slug, slug)
	}

	// Validate revision constraint for work package without mutating disk.
	if params.WorkPackage != nil {
		pkgPath := filepath.Join(goalDir, "work-package.json")
		existingData, rErr := os.ReadFile(pkgPath)
		if rErr == nil {
			existingPkg, decErr := DecodeWorkPackage(existingData)
			if decErr != nil {
				return nil, fmt.Errorf("stored work-package.json is corrupt: %w", decErr)
			}
			if params.WorkPackage.Revision != existingPkg.Revision+1 {
				return nil, fmt.Errorf("revision conflict: cannot save revision %d over stored revision %d (replacement requires revision %d)",
					params.WorkPackage.Revision, existingPkg.Revision, existingPkg.Revision+1)
			}
		} else if os.IsNotExist(rErr) {
			if params.WorkPackage.Revision != 1 {
				return nil, fmt.Errorf("initial work package must have revision 1, got %d", params.WorkPackage.Revision)
			}
		} else {
			return nil, fmt.Errorf("read stored work-package.json: %w", rErr)
		}
	}

	title := params.Title
	if title == "" {
		title = slugToTitle(slug)
	}
	desc := params.Description
	if desc == "" {
		if params.WorkPackage != nil && params.WorkPackage.Purpose != "" {
			desc = params.WorkPackage.Purpose
		} else {
			desc = "Implement " + title + " according to architectural invariants and done conditions."
		}
	}

	isIndep := true
	if params.Independent != nil {
		isIndep = *params.Independent
	} else if len(params.DependsOn) > 0 {
		isIndep = false
	}

	// Validate cycle prevention using a read-only scan (safe for dry-run previews).
	if len(params.DependsOn) > 0 {
		existingAudit, scanErr := ScanGoalsReadOnly(rootDir)
		if scanErr == nil && len(existingAudit.Goals) > 0 {
			graph := BuildDependencyGraphFromSlice(existingAudit.Goals)
			if err := graph.ValidateNoCycle(slug, params.DependsOn); err != nil {
				return nil, err
			}
		}
	}

	isImplemented := strings.EqualFold(params.Status, "implemented")
	commitSha := strings.TrimSpace(params.Commit)
	if isImplemented && commitSha == "" {
		if out, err := exec.Command("git", "-C", rootDir, "rev-parse", "--short", "HEAD").Output(); err == nil {
			commitSha = strings.TrimSpace(string(out))
		}
		if commitSha == "" {
			return nil, fmt.Errorf("commit SHA is required when creating an implemented retrospective goal (--commit=<sha>)")
		}
	}

	tmplData := BuildGoalTemplateData(params, slug, title, desc, isIndep, commitSha, isImplemented)
	shapeVal := tmplData.Shape
	tierVal := tmplData.Tier

	// 1. Render goal.md
	goalTmplPath, err := FindGoalTemplate(rootDir, params.TemplateDir, "goal.md")
	if err != nil {
		return nil, fmt.Errorf("find goal template: %w", err)
	}
	if goalTmplPath == "" && !params.NoTemplateScan {
		tmplData.Custom, tmplData.HeaderLines = DetectGoalHeaderConventions(rootDir, slug)
	}
	var goalContent string
	if goalTmplPath != "" {
		rendered, err := RenderTemplateFile(goalTmplPath, tmplData)
		if err != nil {
			return nil, fmt.Errorf("render goal template %s: %w", goalTmplPath, err)
		}
		goalContent = rendered
	} else {
		goalContent = renderDefaultGoalMD(params, slug, title, desc, isIndep, shapeVal, tierVal, commitSha, isImplemented, tmplData)
	}

	// 2. Render facts.md
	factsPath := filepath.Join(goalDir, "facts.md")
	var factsContent string
	writeFacts := false
	if params.WorkPackage != nil {
		factsContent = renderWorkPackageFactsMD(title, params.WorkPackage)
		writeFacts = true
	} else if !fileExists(factsPath) || params.Overwrite {
		factsTmplPath, err := FindGoalTemplate(rootDir, params.TemplateDir, "facts.md")
		if err != nil {
			return nil, fmt.Errorf("find facts template: %w", err)
		}
		if factsTmplPath != "" {
			rendered, err := RenderTemplateFile(factsTmplPath, tmplData)
			if err != nil {
				return nil, fmt.Errorf("render facts template %s: %w", factsTmplPath, err)
			}
			factsContent = rendered
		} else {
			factsContent = renderDefaultFactsMD(params, title)
		}
		writeFacts = true
	} else {
		existingFacts, err := os.ReadFile(factsPath)
		if err != nil {
			return nil, fmt.Errorf("read existing facts.md: %w", err)
		}
		factsContent = string(existingFacts)
	}

	// 3. Render plan.md
	planPath := filepath.Join(goalDir, "plan.md")
	var planContent string
	writePlan := false
	if params.WorkPackage != nil {
		planContent = renderWorkPackagePlanMD(title, params.WorkPackage)
		writePlan = true
	} else if !fileExists(planPath) || params.Overwrite {
		planTmplPath, err := FindGoalTemplate(rootDir, params.TemplateDir, "plan.md")
		if err != nil {
			return nil, fmt.Errorf("find plan template: %w", err)
		}
		if planTmplPath != "" {
			rendered, err := RenderTemplateFile(planTmplPath, tmplData)
			if err != nil {
				return nil, fmt.Errorf("render plan template %s: %w", planTmplPath, err)
			}
			planContent = rendered
		} else {
			planContent = renderDefaultPlanMD(params, slug, title, commitSha, isImplemented)
		}
		writePlan = true
	} else if existingPlan, err := os.ReadFile(planPath); err == nil {
		planContent = string(existingPlan)
	}

	plannedFactsContent := factsContent
	plannedWriteFacts := writeFacts
	if sha := CurrentShortSHA(rootDir); sha != "" {
		merged := mergeGitPinPoints(ParseGitPinPoints(plannedFactsContent), GitPinPoints{Created: sha})
		if !merged.IsZero() {
			updated := replaceGitPinPointsSection(plannedFactsContent, renderGitPinPoints(merged))
			if updated != plannedFactsContent {
				plannedFactsContent = updated
				plannedWriteFacts = true
			}
		}
	}

	relDir := filepath.ToSlash(filepath.Join("goals", slug))
	goalAction, err := validatePlannedFileAction(filepath.Join(goalDir, "goal.md"), true)
	if err != nil {
		return nil, err
	}
	factsAction, err := validatePlannedFileAction(factsPath, plannedWriteFacts)
	if err != nil {
		return nil, err
	}
	planAction, err := validatePlannedFileAction(planPath, writePlan)
	if err != nil {
		return nil, err
	}
	files := []PlannedGoalFile{
		{
			Path:    relDir + "/goal.md",
			Action:  goalAction,
			Content: goalContent,
		},
		{
			Path:    relDir + "/facts.md",
			Action:  factsAction,
			Content: plannedFactsContent,
		},
		{
			Path:    relDir + "/plan.md",
			Action:  planAction,
			Content: planContent,
		},
	}

	if params.WorkPackage != nil {
		wpBytes, err := json.MarshalIndent(params.WorkPackage, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("marshal work-package.json: %w", err)
		}
		wpAction, err := validatePlannedFileAction(filepath.Join(goalDir, "work-package.json"), true)
		if err != nil {
			return nil, err
		}
		files = append(files, PlannedGoalFile{
			Path:    relDir + "/work-package.json",
			Action:  wpAction,
			Content: string(append(wpBytes, '\n')),
		})
	}
	if params.SpecReview != nil {
		revBytes, err := json.MarshalIndent(params.SpecReview, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("marshal spec-review.json: %w", err)
		}
		revAction, err := validatePlannedFileAction(filepath.Join(goalDir, "spec-review.json"), true)
		if err != nil {
			return nil, err
		}
		files = append(files, PlannedGoalFile{
			Path:    relDir + "/spec-review.json",
			Action:  revAction,
			Content: string(append(revBytes, '\n')),
		})
	}

	var retroBytes []byte
	if isImplemented {
		retro := RetrospectiveRecord{
			GoalSlug:   slug,
			Status:     "implemented",
			Commit:     commitSha,
			RecordedAt: time.Now().UTC(),
		}
		data, err := json.MarshalIndent(retro, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("marshal retrospective.json: %w", err)
		}
		retroBytes = data
		retroAction, err := validatePlannedFileAction(filepath.Join(goalDir, "retrospective.json"), true)
		if err != nil {
			return nil, err
		}
		files = append(files, PlannedGoalFile{
			Path:    relDir + "/retrospective.json",
			Action:  retroAction,
			Content: string(data),
		})
	}

	return &goalCreateRendered{
		rootDir:       rootDir,
		goalDir:       goalDir,
		slug:          slug,
		requestedSlug: params.Slug,
		normalized:    normalized,
		title:         title,
		desc:          desc,
		isIndep:       isIndep,
		isImplemented: isImplemented,
		commitSha:     commitSha,
		shapeVal:      shapeVal,
		tierVal:       tierVal,
		tmplData:      tmplData,
		preflight:     preflight,
		goalContent:   goalContent,
		factsContent:  factsContent,
		writeFacts:    writeFacts,
		planContent:   planContent,
		writePlan:     writePlan,
		retroBytes:    retroBytes,
		files:         files,
	}, nil
}

func renderDefaultGoalMD(params CreateGoalParams, slug, title, desc string, isIndep bool, shapeVal, tierVal, commitSha string, isImplemented bool, tmplData GoalTemplateData) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("# Goal: %s\n\n", title))
	for _, line := range tmplData.HeaderLines {
		b.WriteString(line + "\n")
	}
	if len(tmplData.HeaderLines) > 0 {
		b.WriteString("\n")
	}
	b.WriteString("## Goal Description\n")
	b.WriteString(desc + "\n\n")

	b.WriteString("## Dependencies & Execution Order\n")
	if isIndep {
		b.WriteString("- **Mode**: Independent (disjoint, parallelizable)\n")
	} else {
		b.WriteString("- **Mode**: Dependent (requires prerequisite goals)\n")
	}
	if len(params.DependsOn) > 0 {
		b.WriteString(fmt.Sprintf("- **Depends On**: %s\n", strings.Join(params.DependsOn, ", ")))
	} else {
		b.WriteString("- **Depends On**: none\n")
	}
	if params.Sequence > 0 {
		b.WriteString(fmt.Sprintf("- **Sequence**: %d\n", params.Sequence))
	} else {
		b.WriteString("- **Sequence**: -\n")
	}
	b.WriteString(fmt.Sprintf("- **Shape**: %s\n", shapeVal))
	b.WriteString(fmt.Sprintf("- **Tier**: %s\n", tierVal))
	b.WriteString(fmt.Sprintf("- **Memory Protocol**: %s\n", tmplData.MemoryProtocol))
	if len(params.Personas) > 0 {
		b.WriteString(fmt.Sprintf("- **Personas**: %s\n", strings.Join(params.Personas, ", ")))
	}
	if isImplemented {
		b.WriteString("- **Status**: implemented\n")
		b.WriteString(fmt.Sprintf("- **Commit**: %s\n", commitSha))
	}
	b.WriteString("\n")

	if len(params.FilesToTouch) > 0 {
		b.WriteString("## Files to Touch\n")
		for _, f := range params.FilesToTouch {
			b.WriteString(fmt.Sprintf("- %s\n", NormalizeGoalPath(f)))
		}
		b.WriteString("\n")
	}

	b.WriteString("## References\n")
	if params.WorkPackage != nil {
		b.WriteString(fmt.Sprintf("- **Execution Contract**: [`goals/%s/work-package.json`](work-package.json)\n", slug))
	}
	b.WriteString(fmt.Sprintf("- **Shared Understanding & Fact Sheet**: [`goals/%s/facts.md`](facts.md)\n", slug))
	b.WriteString(fmt.Sprintf("- **Execution Plan**: [`goals/%s/plan.md`](plan.md)\n\n", slug))

	if tmplData.MemoryProtocol == "required" {
		b.WriteString("## Memory Plan\n")
		b.WriteString("- **Prime**: run `sila prime` (CLI) or `prime_context` (MCP) at task start and record the briefing timestamp.\n")
		b.WriteString("- **Recall**: run `sila recall \"<symptom or design question>\"` before implementation; record each query and match count.\n")
		b.WriteString("- **Writes**: record at least one `memo`, `lesson`, or `case` grounded to a file in this goal; use a `case` when the goal introduces a reusable mechanism.\n")
		b.WriteString("- **Facts**: run `sila facts verify` before certification and record the exit code and violation delta.\n")
		b.WriteString("- **Handoff**: run `sila handoff \"<summary>\" --open=\"...\"` at session end and record the handoff ID.\n")
		b.WriteString("- **Evidence**: embed a `sila/memory-writes/v1` block under `## Memory Writes`, per `memory-protocol-goal-contract`.\n\n")
	}

	b.WriteString("## Cleanup After Implementation\n")
	b.WriteString("- **Workspace artifacts**: delete build and cache output created by this goal (`dist/`, `bin/`, `sila`, `.cache/`, coverage and profile dumps, `*.test`) before certification; these are gitignored and must not outlive the work.\n")
	b.WriteString("- **Temp state**: remove goal-specific temp stores, fixtures, worktrees, and home/XDG sandboxes; no wildcard deletes, remove only what this goal created.\n")
	b.WriteString("- **Verify**: `sila clean --repo --dry-run` reports nothing attributable to this goal, and `git status` stays clean.\n\n")

	b.WriteString("## Done Condition\n")
	b.WriteString("1. All tasks in `plan.md` are checked (`- [x]`); unchecked tasks block the `implemented` transition.\n")
	b.WriteString(fmt.Sprintf("2. Implementation is committed with `(goals/%s/goal.md)` or `[goal: %s]` attribution under a `feat:`, `fix:`, `refactor:`, `perf:`, or `chore:` prefix.\n", slug, slug))
	b.WriteString(fmt.Sprintf("3. Goal is certified (`goals/%s/certification.json` with `verified: true` or a signed `audit-receipt.json`) and any markdown evidence contains an explicit standalone `Verdict: PASS` declaration.\n", slug))
	b.WriteString("4. `sila goals --json` reports `status: \"implemented\"`, `verification_status: \"verified\"`, and `unverified_count: 0` for delivered goals, with a clean `git status`.\n")
	return b.String()
}

func renderWorkPackageFactsMD(title string, wp *WorkPackage) string {
	var fb strings.Builder
	fb.WriteString(fmt.Sprintf("# Facts: %s\n\n", title))
	fb.WriteString("## Purpose & Architectural Intent\n")
	fb.WriteString(wp.Purpose + "\n\n")
	if len(wp.Constraints) > 0 {
		fb.WriteString("## Architectural Invariants & Constraints\n")
		for _, c := range wp.Constraints {
			fb.WriteString(fmt.Sprintf("- %s\n", c))
		}
		fb.WriteString("\n")
	}
	if len(wp.NonGoals) > 0 {
		fb.WriteString("## Non-Goals\n")
		for _, ng := range wp.NonGoals {
			fb.WriteString(fmt.Sprintf("- %s\n", ng))
		}
		fb.WriteString("\n")
	}
	return fb.String()
}

func renderDefaultFactsMD(params CreateGoalParams, title string) string {
	var fb strings.Builder
	fb.WriteString(fmt.Sprintf("# Facts: %s\n\n", title))
	fb.WriteString("## Architectural Invariants & Constraints\n")
	if len(params.Invariants) > 0 {
		for _, inv := range params.Invariants {
			inv = strings.TrimSpace(inv)
			if inv == "" {
				continue
			}
			if !strings.HasPrefix(inv, "- ") && !strings.HasPrefix(inv, "* ") {
				inv = "- " + inv
			}
			fb.WriteString(inv + "\n")
		}
	} else {
		fb.WriteString("- Ground all implementations in official repository standards.\n")
		fb.WriteString("- Ensure deterministic verification before closing goal.\n")
	}
	fb.WriteString("\n## File & Interface Contracts\n")
	if len(params.FilesToTouch) > 0 {
		fb.WriteString("- Relevant files:\n")
		for _, f := range params.FilesToTouch {
			fb.WriteString(fmt.Sprintf("  - `%s`\n", NormalizeGoalPath(f)))
		}
	} else {
		fb.WriteString("- Relevant files: (to be documented during planning)\n")
	}
	return fb.String()
}

func renderWorkPackagePlanMD(title string, wp *WorkPackage) string {
	var pb strings.Builder
	pb.WriteString(fmt.Sprintf("# Plan: %s\n\n", title))
	pb.WriteString("## Execution tasks\n")
	for _, t := range wp.Tasks {
		casesStr := strings.Join(t.AcceptanceIDs, ", ")
		if casesStr != "" {
			pb.WriteString(fmt.Sprintf("- [ ] **%s: %s** ([task contract](tasks/%s.md); %s).\n", t.ID, t.Title, t.ID, casesStr))
		} else {
			pb.WriteString(fmt.Sprintf("- [ ] **%s: %s**.\n", t.ID, t.Title))
		}
	}
	return pb.String()
}

func renderDefaultPlanMD(params CreateGoalParams, slug, title, commitSha string, isImplemented bool) string {
	var pb strings.Builder
	pb.WriteString(fmt.Sprintf("# Plan: %s\n\n", title))
	pb.WriteString("## Execution Steps\n")
	box := "- [ ]"
	if isImplemented {
		box = "- [x]"
	}
	if len(params.Tasks) > 0 {
		for i, task := range params.Tasks {
			task = strings.TrimSpace(task)
			if task == "" {
				continue
			}
			if strings.HasPrefix(task, "- [ ]") || strings.HasPrefix(task, "* [ ]") {
				pb.WriteString(box + task[5:] + "\n")
			} else if strings.HasPrefix(task, "- [x]") || strings.HasPrefix(task, "- [X]") ||
				strings.HasPrefix(task, "* [x]") || strings.HasPrefix(task, "* [X]") {
				pb.WriteString(task + "\n")
			} else {
				if strings.HasPrefix(task, "- ") || strings.HasPrefix(task, "* ") {
					task = strings.TrimSpace(task[2:])
				}
				lower := strings.ToLower(task)
				if strings.HasPrefix(lower, "phase ") || strings.HasPrefix(lower, "**phase") ||
					strings.HasPrefix(lower, "step ") || strings.HasPrefix(lower, "**step") {
					pb.WriteString(fmt.Sprintf("%s %s\n", box, task))
				} else {
					pb.WriteString(fmt.Sprintf("%s **Phase %d**: %s\n", box, i+1, task))
				}
			}
		}
	} else {
		isScout := strings.EqualFold(strings.TrimSpace(params.Shape), "scout")
		if isImplemented {
			if isScout {
				pb.WriteString("- [x] **Phase 1 — Discovery & Reconnaissance**: Investigate target systems, constraints, and dependencies.\n")
				pb.WriteString("- [x] **Phase 2 — Analysis & Evidence Gathering**: Collect empirical facts, benchmark outputs, and audit findings.\n")
				pb.WriteString("- [x] **Phase 3 — Documentation & Synthesis**: Synthesize findings into actionable specs, guides, or reports.\n")
				pb.WriteString(fmt.Sprintf("- [x] **Phase 4 — Attribution Commit**: Completed in commit %s.\n", commitSha))
			} else {
				pb.WriteString("- [x] **Phase 1 — Contracts & Schemas**: Define models, data structures, and signatures.\n")
				pb.WriteString("- [x] **Phase 2 — Core Implementation**: Implement business logic, routes, and error handling.\n")
				pb.WriteString("- [x] **Phase 3 — Verification & Tests**: Write unit tests and run end-to-end verification.\n")
				pb.WriteString(fmt.Sprintf("- [x] **Phase 4 — Attribution Commit**: Completed in commit %s.\n", commitSha))
			}
		} else {
			if isScout {
				pb.WriteString("- [ ] **Phase 1 — Discovery & Reconnaissance**: Investigate target systems, constraints, and dependencies.\n")
				pb.WriteString("- [ ] **Phase 2 — Analysis & Evidence Gathering**: Collect empirical facts, benchmark outputs, and audit findings.\n")
				pb.WriteString("- [ ] **Phase 3 — Documentation & Evidence**: Synthesize findings into actionable specs, guides, or reports; any markdown evidence file (e.g. `goals/" + slug + "/evidence.md`) MUST include an explicit standalone `Verdict: PASS` declaration (or `## Verdict` followed by `PASS`) to satisfy `EVIDENCE_VERDICT_REQUIRED`.\n")
				pb.WriteString("- [ ] **Phase 4 — Attribution & Registry Closure**: (1) check all completed tasks in `goals/" + slug + "/plan.md`; (2) commit with `(goals/" + slug + "/goal.md)` or `[goal: " + slug + "]` using a `feat:`, `fix:`, `refactor:`, `perf:`, or `chore:` subject (docs/test commits are ignored); (3) certify via `sila goals certify " + slug + " --reviewer=<independent-name> --evidence=goals/" + slug + "/evidence.md` (with `Verdict: PASS`, or explicit `--self-certify --reason=\"...\"` for solo opt-in) or `sila goals audit " + slug + "`; (4) reconcile via `sila goals` and commit the updated `goals/README.md` and certification receipts; verify `sila goals --json` reports `unverified_count: 0` for delivered goals.\n")
			} else {
				pb.WriteString("- [ ] **Phase 1 — Contracts & Schemas**: Define models, data structures, and signatures.\n")
				pb.WriteString("- [ ] **Phase 2 — Core Implementation**: Implement business logic, routes, and error handling.\n")
				pb.WriteString("- [ ] **Phase 3 — Verification & Evidence**: Write unit tests, run end-to-end verification, and write markdown evidence with an explicit standalone `Verdict: PASS` declaration (or `## Verdict` followed by `PASS`) to satisfy `EVIDENCE_VERDICT_REQUIRED`.\n")
				pb.WriteString("- [ ] **Phase 4 — Attribution & Registry Closure**: (1) check all completed tasks in `goals/" + slug + "/plan.md`; (2) commit with `(goals/" + slug + "/goal.md)` or `[goal: " + slug + "]` using a `feat:`, `fix:`, `refactor:`, `perf:`, or `chore:` subject (docs/test commits are ignored); (3) certify via `sila goals certify " + slug + " --reviewer=<independent-name> --evidence=goals/" + slug + "/evidence.md` (with `Verdict: PASS`, or explicit `--self-certify --reason=\"...\"` for solo opt-in) or `sila goals audit " + slug + "`; (4) reconcile via `sila goals` and commit the updated `goals/README.md` and certification receipts; verify `sila goals --json` reports `unverified_count: 0` for delivered goals.\n")
			}
		}
	}
	return pb.String()
}
