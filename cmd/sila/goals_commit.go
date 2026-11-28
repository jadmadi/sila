package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/jadmadi/sila/internal/goals"
	"github.com/jadmadi/sila/internal/render"
)

type goalsCommitOptions struct {
	NoBuild      bool
	CheckTasks   bool
	EvidenceFile string
	Agent        string
	Note         string
	NoMemory     bool
	Reason       string
	SessionID    string
}

type goalsCommitResult struct {
	Slug               string `json:"slug"`
	Stage1SHA          string `json:"stage1_sha"`
	Stage1Msg          string `json:"stage1_msg"`
	Certified          bool   `json:"certified,omitempty"`
	CertificationAgent string `json:"certification_agent,omitempty"`
	VerificationStatus string `json:"verification_status,omitempty"`
	Stage2SHA          string `json:"stage2_sha,omitempty"`
	Stage2Msg          string `json:"stage2_msg,omitempty"`
	RegistrySync       bool   `json:"registry_sync"`
	Rebuilt            bool   `json:"rebuilt"`
	Success            bool   `json:"success"`
	Error              string `json:"error,omitempty"`
}

// runGoalsCommit executes the atomic two-stage goal resolution protocol:
// Stage 1: Ensures goals/README.md is unstaged, commits implementation with exact attribution.
// Optional certification: Runs CertifyGoalWithOptions when --evidence is supplied.
// Optional rebuild: Refreshes target binary so embedded commit SHA matches.
// Stage 2: Reconciles goal registry and commits receipts/goals/README.md in a separate docs(goals) commit.
func runGoalsCommit(ui render.UI, targetDir string, args []string, commitMsg string, opts goalsCommitOptions, jsonOut, toonOut bool) {
	res, err := executeGoalsCommitFull(ui, targetDir, args, commitMsg, opts)
	if err != nil {
		if jsonOut {
			emitJSON(map[string]any{"error": err.Error(), "success": false})
		} else {
			fmt.Fprintf(os.Stderr, "sila goals commit error: %v\n", err)
		}
		os.Exit(1)
	}

	if jsonOut {
		emitJSON(res)
		return
	}
	if toonOut {
		fields := [][2]string{
			{"slug", res.Slug},
			{"stage1_sha", res.Stage1SHA},
			{"stage1_msg", res.Stage1Msg},
			{"certified", fmt.Sprintf("%t", res.Certified)},
			{"certification_agent", res.CertificationAgent},
			{"verification_status", res.VerificationStatus},
			{"stage2_sha", res.Stage2SHA},
			{"registry_sync", fmt.Sprintf("%t", res.RegistrySync)},
			{"rebuilt", fmt.Sprintf("%t", res.Rebuilt)},
			{"success", fmt.Sprintf("%t", res.Success)},
		}
		fmt.Fprint(os.Stdout, render.FormatTOONObject("goals_commit", fields))
		return
	}

	fmt.Fprintf(os.Stdout, "%s Two-stage goal commit complete for %s\n", ui.Green("✔"), ui.Bold(res.Slug))
	fmt.Fprintf(os.Stdout, "  → Stage 1 (Implementation): [%s] %s\n", ui.Cyan(res.Stage1SHA), res.Stage1Msg)
	if res.Certified {
		fmt.Fprintf(os.Stdout, "  → Certification:             %s (by %s)\n", ui.Green(res.VerificationStatus), ui.Cyan(res.CertificationAgent))
	}
	if res.RegistrySync && res.Stage2SHA != "" {
		fmt.Fprintf(os.Stdout, "  → Stage 2 (Registry Sync):  [%s] %s\n", ui.Cyan(res.Stage2SHA), res.Stage2Msg)
	}
	if res.Rebuilt {
		fmt.Fprintf(os.Stdout, "  → Rebuild:                   %s\n", ui.Green("binary rebuilt and verified"))
	}
}

func executeGoalsCommit(ui render.UI, targetDir string, args []string, commitMsg string, noBuild bool) (*goalsCommitResult, error) {
	return executeGoalsCommitWithOptions(ui, targetDir, args, commitMsg, noBuild, false)
}

func executeGoalsCommitWithOptions(ui render.UI, targetDir string, args []string, commitMsg string, noBuild, checkTasks bool) (*goalsCommitResult, error) {
	return executeGoalsCommitFull(ui, targetDir, args, commitMsg, goalsCommitOptions{
		NoBuild:    noBuild,
		CheckTasks: checkTasks,
	})
}

func parseGoalsCommitInlineArgs(args []string, commitMsg string, opts goalsCommitOptions) (string, goalsCommitOptions) {
	var positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--no-build" || a == "-no-build":
			opts.NoBuild = true
		case a == "--check-tasks" || a == "-check-tasks":
			opts.CheckTasks = true
		case a == "--no-memory" || a == "-no-memory":
			opts.NoMemory = true
		case a == "--json" || a == "-json" || a == "--toon" || a == "-toon":
			// Handled at command layer; exclude from commitMsg.
		case strings.HasPrefix(a, "--evidence="):
			opts.EvidenceFile = strings.TrimPrefix(a, "--evidence=")
		case strings.HasPrefix(a, "-evidence="):
			opts.EvidenceFile = strings.TrimPrefix(a, "-evidence=")
		case (a == "--evidence" || a == "-evidence") && i+1 < len(args):
			i++
			opts.EvidenceFile = args[i]
		case strings.HasPrefix(a, "--agent="):
			opts.Agent = strings.TrimPrefix(a, "--agent=")
		case strings.HasPrefix(a, "-agent="):
			opts.Agent = strings.TrimPrefix(a, "-agent=")
		case (a == "--agent" || a == "-agent") && i+1 < len(args):
			i++
			opts.Agent = args[i]
		case strings.HasPrefix(a, "--note="):
			opts.Note = strings.TrimPrefix(a, "--note=")
		case strings.HasPrefix(a, "-note="):
			opts.Note = strings.TrimPrefix(a, "-note=")
		case (a == "--note" || a == "-note") && i+1 < len(args):
			i++
			opts.Note = args[i]
		case strings.HasPrefix(a, "--reason="):
			opts.Reason = strings.TrimPrefix(a, "--reason=")
		case strings.HasPrefix(a, "-reason="):
			opts.Reason = strings.TrimPrefix(a, "-reason=")
		case (a == "--reason" || a == "-reason") && i+1 < len(args):
			i++
			opts.Reason = args[i]
		case strings.HasPrefix(a, "--session="):
			opts.SessionID = strings.TrimPrefix(a, "--session=")
		case strings.HasPrefix(a, "-session="):
			opts.SessionID = strings.TrimPrefix(a, "-session=")
		case (a == "--session" || a == "-session") && i+1 < len(args):
			i++
			opts.SessionID = args[i]
		case strings.HasPrefix(a, "-m="):
			if commitMsg == "" {
				commitMsg = strings.TrimPrefix(a, "-m=")
			}
		case strings.HasPrefix(a, "--message="):
			if commitMsg == "" {
				commitMsg = strings.TrimPrefix(a, "--message=")
			}
		case (a == "-m" || a == "--message") && i+1 < len(args):
			i++
			if commitMsg == "" {
				commitMsg = args[i]
			}
		default:
			positional = append(positional, a)
		}
	}
	if commitMsg == "" && len(positional) > 0 {
		commitMsg = strings.Join(positional, " ")
	}
	return strings.TrimSpace(commitMsg), opts
}

func resolveCommitEvidencePath(targetDir, slug, evidenceFile string) (string, bool) {
	evPath := strings.TrimSpace(evidenceFile)
	if evPath == "" {
		return "", false
	}
	candidates := []string{evPath}
	if !filepath.IsAbs(evPath) {
		candidates = []string{
			filepath.Join(targetDir, evPath),
			filepath.Join(targetDir, "goals", slug, evPath),
		}
	}
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			return c, true
		}
	}
	return "", false
}

func collectDirtyStage2Paths(targetDir, slug string) []string {
	candidates := []string{
		"goals/README.md",
		filepath.ToSlash(filepath.Join("goals", slug, "certification.json")),
		filepath.ToSlash(filepath.Join("goals", slug, "verification.json")),
		filepath.ToSlash(filepath.Join("goals", slug, "facts.md")),
		filepath.ToSlash(filepath.Join("goals", slug, "baseline.json")),
	}
	var existing []string
	for _, p := range candidates {
		if fi, err := os.Stat(filepath.Join(targetDir, filepath.FromSlash(p))); err == nil && !fi.IsDir() {
			existing = append(existing, p)
		}
	}
	if len(existing) == 0 {
		return nil
	}
	gitArgs := append([]string{"-C", targetDir, "status", "--porcelain", "-z", "--"}, existing...)
	out, err := exec.Command("git", gitArgs...).Output()
	if err != nil || len(out) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(existing))
	var dirty []string
	for _, entry := range bytes.Split(out, []byte{0}) {
		if len(entry) <= 3 {
			continue
		}
		p := filepath.ToSlash(strings.TrimSpace(string(entry[3:])))
		if p == "" {
			continue
		}
		if _, ok := seen[p]; !ok {
			seen[p] = struct{}{}
			dirty = append(dirty, p)
		}
	}
	return dirty
}

func executeGoalsCommitFull(ui render.UI, targetDir string, args []string, commitMsg string, opts goalsCommitOptions) (*goalsCommitResult, error) {
	if len(args) < 2 {
		return nil, fmt.Errorf("missing goal slug\nUsage: sila goals commit <slug> -m \"<commit-message>\" [--evidence=<file>] [--agent=<name>] [--note=\"...\"] [--no-build]")
	}
	slug := args[1]

	if len(args) > 2 {
		commitMsg, opts = parseGoalsCommitInlineArgs(args[2:], commitMsg, opts)
	}
	commitMsg = strings.TrimSpace(commitMsg)
	if commitMsg == "" {
		return nil, fmt.Errorf("commit message required (-m \"<message>\")\nUsage: sila goals commit %s -m \"feat: implement %s\"", slug, slug)
	}
	if strings.TrimSpace(opts.SessionID) == "" {
		opts.SessionID = strings.TrimSpace(os.Getenv("SILA_SESSION_ID"))
	}

	if targetDir == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		targetDir = cwd
	}

	// 1. Verify inside git repo
	gitCheck := exec.Command("git", "-C", targetDir, "rev-parse", "--is-inside-work-tree")
	if out, err := gitCheck.CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "true" {
		return nil, fmt.Errorf("target directory is not a git repository: %s", targetDir)
	}

	// 2. Verify goal definition exists
	goalPath := filepath.Join(targetDir, "goals", slug, "goal.md")
	if _, err := os.Stat(goalPath); err != nil {
		return nil, fmt.Errorf("goal definition not found: %s", goalPath)
	}

	// 2b. Preflight evidence existence and producer/session independence before Stage 1
	opts.EvidenceFile = strings.TrimSpace(opts.EvidenceFile)
	if opts.EvidenceFile != "" {
		if _, ok := resolveCommitEvidencePath(targetDir, slug, opts.EvidenceFile); !ok {
			return nil, fmt.Errorf("evidence file not found: %s", opts.EvidenceFile)
		}
		if err := goals.CheckProducerSessionIndependence(targetDir, slug, opts.Agent, opts.SessionID, "certify"); err != nil {
			return nil, err
		}
	}

	// 3. Preflight: Check staged files
	stagedCmd := exec.Command("git", "-C", targetDir, "diff", "--cached", "--name-only")
	stagedOut, err := stagedCmd.Output()
	if err != nil {
		return nil, fmt.Errorf("failed to inspect staged git changes: %v", err)
	}

	certRel := filepath.ToSlash(filepath.Join("goals", slug, "certification.json"))
	verRel := filepath.ToSlash(filepath.Join("goals", slug, "verification.json"))
	stagedFiles := strings.Split(strings.TrimSpace(string(stagedOut)), "\n")
	hasStagedChanges := false
	readmeStaged := false
	var unstagePaths []string
	for _, f := range stagedFiles {
		clean := filepath.ToSlash(strings.TrimSpace(f))
		if clean == "" {
			continue
		}
		hasStagedChanges = true
		if clean == "goals/README.md" {
			readmeStaged = true
			unstagePaths = append(unstagePaths, clean)
		} else if opts.EvidenceFile != "" && (clean == certRel || clean == verRel) {
			unstagePaths = append(unstagePaths, clean)
		}
	}

	// 4. Preflight invariant: Unstage goals/README.md (and Stage 2 receipts when certifying)
	if len(unstagePaths) > 0 {
		unstageArgs := append([]string{"-C", targetDir, "restore", "--staged", "--"}, unstagePaths...)
		if err := exec.Command("git", unstageArgs...).Run(); err != nil {
			return nil, fmt.Errorf("failed to unstage stage 2 artifacts for stage 1: %v", err)
		}
		if readmeStaged {
			fmt.Fprintf(os.Stdout, "%s Unstaged goals/README.md (reserved for Stage 2 registry sync)\n", ui.Yellow("ℹ"))
		}

		// Re-check staged files after unstaging Stage 2 artifacts
		stagedCmd2 := exec.Command("git", "-C", targetDir, "diff", "--cached", "--name-only")
		stagedOut2, _ := stagedCmd2.Output()
		if len(strings.TrimSpace(string(stagedOut2))) == 0 {
			return nil, fmt.Errorf("no implementation files staged for stage 1 commit. Stage code files first (e.g. git add <files>)")
		}
	} else if !hasStagedChanges {
		return nil, fmt.Errorf("no staged changes to commit. Stage implementation files first with 'git add <files>'")
	}

	// 4b. Enforce non-attribution plan checkboxes before Stage 1.
	unchecked, err := goals.CountUncheckedNonAttributionTasks(targetDir, slug)
	if err != nil {
		return nil, fmt.Errorf("inspect plan tasks: %w", err)
	}
	if unchecked > 0 {
		if !opts.CheckTasks {
			return nil, fmt.Errorf("goal %q has %d unchecked task(s) in goals/%s/plan.md; complete them or pass --check-tasks to auto-check non-attribution tasks", slug, unchecked, slug)
		}
		updated, err := goals.CheckAllNonAttributionTasks(targetDir, slug)
		if err != nil {
			return nil, fmt.Errorf("auto-check plan tasks: %w", err)
		}
		if updated > 0 {
			if err := exec.Command("git", "-C", targetDir, "add", filepath.Join("goals", slug, "plan.md")).Run(); err != nil {
				return nil, fmt.Errorf("stage updated plan.md: %w", err)
			}
		}
		remaining, err := goals.CountUncheckedNonAttributionTasks(targetDir, slug)
		if err != nil {
			return nil, err
		}
		if remaining > 0 {
			return nil, fmt.Errorf("goal %q still has %d unchecked non-attribution task(s) after --check-tasks", slug, remaining)
		}
	}

	// 5. Format Stage 1 commit message with exact attribution
	attribution := fmt.Sprintf("(goals/%s/goal.md)", slug)
	bracketAttr := fmt.Sprintf("[goal: %s]", slug)
	if !strings.Contains(commitMsg, attribution) && !strings.Contains(commitMsg, bracketAttr) {
		commitMsg = commitMsg + " " + attribution
	}

	// 6. Execute Stage 1 commit
	commitCmd := exec.Command("git", "-C", targetDir, "commit", "-m", commitMsg)
	commitCmd.Env = append(os.Environ(), "SILA_ACTIVE_GOAL="+slug)
	if out, err := commitCmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("stage 1 implementation commit failed:\n%s", strings.TrimSpace(string(out)))
	}

	// Read Stage 1 commit SHA
	shaCmd := exec.Command("git", "-C", targetDir, "rev-parse", "--short", "HEAD")
	shaOut, err := shaCmd.Output()
	if err != nil {
		return nil, fmt.Errorf("failed to retrieve stage 1 commit SHA: %v", err)
	}
	stage1SHA := strings.TrimSpace(string(shaOut))
	goals.RecordGitPinPoint(targetDir, slug, goals.GitPinPoints{Committed: stage1SHA})

	result := &goalsCommitResult{
		Slug:      slug,
		Stage1SHA: stage1SHA,
		Stage1Msg: commitMsg,
		Success:   true,
	}

	// 6b. Optional Certification Step (binds certification.json and verification.json to Stage 1)
	if opts.EvidenceFile != "" {
		cert, err := goals.CertifyGoalWithOptions(targetDir, slug, opts.EvidenceFile, opts.Agent, opts.Note, goals.CertifyOptions{
			NoMemory:  opts.NoMemory,
			Reason:    opts.Reason,
			SessionID: opts.SessionID,
		})
		if err != nil {
			return nil, fmt.Errorf("stage 1 committed (%s) but certification failed: %w", stage1SHA, err)
		}
		result.Certified = cert != nil && cert.Verified
		if cert != nil {
			result.CertificationAgent = cert.CertifiedBy
		}
		result.VerificationStatus = goals.StateVerified
	}

	// 7. Optional Rebuild Step (Phase 4)
	buildScript := filepath.Join(targetDir, "build.sh")
	if !opts.NoBuild {
		if fi, err := os.Stat(buildScript); err == nil && !fi.IsDir() {
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			bCmd := exec.CommandContext(ctx, "./build.sh")
			bCmd.Dir = targetDir
			if bOut, err := bCmd.CombinedOutput(); err == nil {
				result.Rebuilt = true
			} else {
				fmt.Fprintf(os.Stderr, "warning: ./build.sh rebuild returned: %v\n%s\n", err, strings.TrimSpace(string(bOut)))
			}
		}
	}

	// 8. Stage 2: Reconcile Goal Registry & Commit Receipts/goals/README.md (Phase 5)
	_ = goals.RemoveCharter(targetDir, slug)
	if res, err := goals.ScanGoals(targetDir); err == nil {
		_, _ = goals.ClearClosedClaims(targetDir, res)
		_ = goals.SyncReadme(targetDir, res)
	}

	if dirtyPaths := collectDirtyStage2Paths(targetDir, slug); len(dirtyPaths) > 0 {
		stage2Msg := fmt.Sprintf("docs(goals): sync goal registry after verifying %s", slug)
		if result.Certified {
			stage2Msg = fmt.Sprintf("docs(goals): certify and sync goal registry for %s", slug)
		}
		addArgs := append([]string{"-C", targetDir, "add", "--"}, dirtyPaths...)
		if outAdd, err := exec.Command("git", addArgs...).CombinedOutput(); err != nil && result.Certified {
			return nil, fmt.Errorf("stage 1 committed (%s) and certified, but staging stage 2 artifacts failed:\n%s", stage1SHA, strings.TrimSpace(string(outAdd)))
		}

		c2Cmd := exec.Command("git", "-C", targetDir, "commit", "-m", stage2Msg)
		c2Cmd.Env = append(os.Environ(), "SILA_ACTIVE_GOAL="+slug)
		if out2, err := c2Cmd.CombinedOutput(); err == nil {
			sha2Cmd := exec.Command("git", "-C", targetDir, "rev-parse", "--short", "HEAD")
			if sha2Out, err := sha2Cmd.Output(); err == nil {
				result.Stage2SHA = strings.TrimSpace(string(sha2Out))
				result.Stage2Msg = stage2Msg
				result.RegistrySync = true

				// Post-stage 2 rebuild if build script exists
				if !opts.NoBuild && result.Rebuilt {
					ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
					defer cancel()
					b2Cmd := exec.CommandContext(ctx, "./build.sh")
					b2Cmd.Dir = targetDir
					_ = b2Cmd.Run()
				}
			}
		} else if result.Certified {
			return nil, fmt.Errorf("stage 1 committed (%s) and certified, but stage 2 commit failed:\n%s", stage1SHA, strings.TrimSpace(string(out2)))
		} else {
			fmt.Fprintf(os.Stderr, "warning: stage 2 registry commit returned: %v\n%s\n", err, strings.TrimSpace(string(out2)))
		}
	}

	return result, nil
}
