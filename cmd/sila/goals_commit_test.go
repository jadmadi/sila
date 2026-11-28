package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jadmadi/sila/internal/goals"
	"github.com/jadmadi/sila/internal/render"
)

func setupTestGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()

	// git init
	cmd := exec.Command("git", "init", "-b", "main")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v\n%s", err, string(out))
	}

	// git config user
	_ = exec.Command("git", "-C", dir, "config", "user.name", "Sila Tester").Run()
	_ = exec.Command("git", "-C", dir, "config", "user.email", "test@sila.local").Run()

	// Initial commit so HEAD is valid
	readme := filepath.Join(dir, "README.md")
	if err := os.WriteFile(readme, []byte("# Test Repo\n"), 0644); err != nil {
		t.Fatal(err)
	}
	_ = exec.Command("git", "-C", dir, "add", "README.md").Run()
	_ = exec.Command("git", "-C", dir, "commit", "-m", "chore: initial commit").Run()

	return dir
}

func createTestGoal(t *testing.T, repoDir, slug, title string) {
	t.Helper()
	goalDir := filepath.Join(repoDir, "goals", slug)
	if err := os.MkdirAll(goalDir, 0755); err != nil {
		t.Fatal(err)
	}

	goalContent := `# Goal: ` + title + `

## Goal Description
Test description for ` + slug + `.

## Dependencies & Execution Order
- **Mode**: Independent
- **Depends On**: none
- **Sequence**: 1
- **Shape**: ship
- **Tier**: roadmap

## References
- Execution Plan: plan.md

## Done Condition
1. Implemented
`
	if err := os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte(goalContent), 0644); err != nil {
		t.Fatal(err)
	}

	planContent := `# Plan: ` + title + `
- [x] Phase 1: Complete
`
	if err := os.WriteFile(filepath.Join(goalDir, "plan.md"), []byte(planContent), 0644); err != nil {
		t.Fatal(err)
	}

	// Initial goals/README.md
	goalsReadme := filepath.Join(repoDir, "goals", "README.md")
	_ = os.WriteFile(goalsReadme, []byte("# Goals\nInitial registry\n"), 0644)
	_ = exec.Command("git", "-C", repoDir, "add", "goals/").Run()
	_ = exec.Command("git", "-C", repoDir, "commit", "-m", "docs(goals): init goal registry").Run()
}

func TestGoalsCommit_Success(t *testing.T) {
	repoDir := setupTestGitRepo(t)
	createTestGoal(t, repoDir, "alpha-feature", "Alpha Feature")

	// Create implementation code change
	codeFile := filepath.Join(repoDir, "alpha.go")
	if err := os.WriteFile(codeFile, []byte("package main\n\nfunc Alpha() {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "-C", repoDir, "add", "alpha.go").Run(); err != nil {
		t.Fatal(err)
	}

	ui := render.New(os.Stdout, true)
	res, err := executeGoalsCommit(ui, repoDir, []string{"commit", "alpha-feature"}, "feat(core): add alpha feature", true)
	if err != nil {
		t.Fatalf("executeGoalsCommit failed: %v", err)
	}

	if !res.Success {
		t.Errorf("expected Success=true")
	}
	if res.Slug != "alpha-feature" {
		t.Errorf("expected slug 'alpha-feature', got %q", res.Slug)
	}
	if res.Stage1SHA == "" {
		t.Errorf("expected non-empty Stage1SHA")
	}
	expectedAttribution := "(goals/alpha-feature/goal.md)"
	if !strings.Contains(res.Stage1Msg, expectedAttribution) {
		t.Errorf("expected Stage1Msg to contain %q, got %q", expectedAttribution, res.Stage1Msg)
	}
	if !res.RegistrySync {
		t.Errorf("expected RegistrySync=true")
	}
	if res.Stage2SHA == "" {
		t.Errorf("expected non-empty Stage2SHA")
	}

	// Verify git history has 2 new commits
	logCmd := exec.Command("git", "-C", repoDir, "log", "-n", "2", "--oneline")
	out, err := logCmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	logLines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(logLines) < 2 {
		t.Fatalf("expected at least 2 commit lines, got:\n%s", string(out))
	}
	// Most recent commit should be docs(goals): sync...
	if !strings.Contains(logLines[0], "docs(goals): sync goal registry after verifying alpha-feature") {
		t.Errorf("expected top commit to be docs(goals) sync, got: %s", logLines[0])
	}
	// Prior commit should be feat(core): ... (goals/alpha-feature/goal.md)
	if !strings.Contains(logLines[1], "feat(core): add alpha feature (goals/alpha-feature/goal.md)") {
		t.Errorf("expected second commit to be implementation commit, got: %s", logLines[1])
	}
}

func TestGoalsCommitUncheckedTasksGate(t *testing.T) {
	repoDir := setupTestGitRepo(t)
	createTestGoal(t, repoDir, "gate-feature", "Gate Feature")

	plan := "# Plan: Gate Feature\n\n- [ ] Phase 1: Implement feature\n- [ ] Phase 2 — Attribution Commit: Commit with (goals/gate-feature/goal.md)\n"
	if err := os.WriteFile(filepath.Join(repoDir, "goals", "gate-feature", "plan.md"), []byte(plan), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "gate.go"), []byte("package main\n\nfunc Gate() {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "-C", repoDir, "add", "gate.go", "goals/gate-feature/plan.md").Run(); err != nil {
		t.Fatal(err)
	}

	ui := render.New(os.Stdout, true)
	_, err := executeGoalsCommit(ui, repoDir, []string{"commit", "gate-feature"}, "feat(gate): add gate", true)
	if err == nil || !strings.Contains(err.Error(), "unchecked task") {
		t.Fatalf("expected unchecked-task gate failure, got %v", err)
	}

	res, err := executeGoalsCommitWithOptions(ui, repoDir, []string{"commit", "gate-feature"}, "feat(gate): add gate", true, true)
	if err != nil {
		t.Fatalf("commit with --check-tasks failed: %v", err)
	}
	if !res.Success {
		t.Fatalf("expected successful commit result: %+v", res)
	}
	planBytes, err := os.ReadFile(filepath.Join(repoDir, "goals", "gate-feature", "plan.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(planBytes), "- [x] Phase 1: Implement feature") {
		t.Errorf("expected non-attribution task auto-checked, got:\n%s", planBytes)
	}
	if !strings.Contains(string(planBytes), "- [ ] Phase 2 — Attribution Commit") {
		t.Errorf("attribution task must remain unchecked, got:\n%s", planBytes)
	}
}

func TestGoalsCommit_UnstagesReadmeIfStaged(t *testing.T) {
	repoDir := setupTestGitRepo(t)
	createTestGoal(t, repoDir, "beta-feature", "Beta Feature")

	// User modifies code and prematurely stages goals/README.md
	codeFile := filepath.Join(repoDir, "beta.go")
	_ = os.WriteFile(codeFile, []byte("package main\n\nfunc Beta() {}\n"), 0644)
	readmeFile := filepath.Join(repoDir, "goals", "README.md")
	_ = os.WriteFile(readmeFile, []byte("# Goals\nPrematurely edited\n"), 0644)

	// Stage BOTH
	_ = exec.Command("git", "-C", repoDir, "add", "beta.go", "goals/README.md").Run()

	ui := render.New(os.Stdout, true)
	res, err := executeGoalsCommit(ui, repoDir, []string{"commit", "beta-feature"}, "feat(beta): implement beta", true)
	if err != nil {
		t.Fatalf("executeGoalsCommit failed: %v", err)
	}

	if !res.Success {
		t.Errorf("expected Success=true")
	}

	// Verify Stage 1 commit ONLY touched beta.go
	diffCmd := exec.Command("git", "-C", repoDir, "diff-tree", "--no-commit-id", "--name-only", "-r", res.Stage1SHA)
	out, _ := diffCmd.Output()
	stage1Files := strings.TrimSpace(string(out))
	if strings.Contains(stage1Files, "goals/README.md") {
		t.Errorf("Stage 1 commit MUST NOT contain goals/README.md, got files:\n%s", stage1Files)
	}
	if !strings.Contains(stage1Files, "beta.go") {
		t.Errorf("Stage 1 commit missing beta.go")
	}
}

func TestGoalsCommit_NoStagedChangesError(t *testing.T) {
	repoDir := setupTestGitRepo(t)
	createTestGoal(t, repoDir, "gamma-feature", "Gamma Feature")

	ui := render.New(os.Stdout, true)
	_, err := executeGoalsCommit(ui, repoDir, []string{"commit", "gamma-feature"}, "feat: test", true)
	if err == nil {
		t.Fatalf("expected error when no changes are staged")
	}
	if !strings.Contains(err.Error(), "no staged changes to commit") {
		t.Errorf("unexpected error message: %v", err)
	}
}

func TestGoalsCommit_NonexistentGoalError(t *testing.T) {
	repoDir := setupTestGitRepo(t)

	ui := render.New(os.Stdout, true)
	_, err := executeGoalsCommit(ui, repoDir, []string{"commit", "nonexistent-slug"}, "feat: test", true)
	if err == nil {
		t.Fatalf("expected error for nonexistent goal")
	}
	if !strings.Contains(err.Error(), "goal definition not found") {
		t.Errorf("unexpected error message: %v", err)
	}
}

func createAtomicTestGoal(t *testing.T, repoDir, slug, touchFile string) {
	t.Helper()
	goalDir := filepath.Join(repoDir, "goals", slug)
	if err := os.MkdirAll(goalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	goalContent := "# Goal: " + slug + "\n\n## Goal Description\nAtomic closure fixture.\n\n## Files to Touch\n- " + touchFile + "\n\n## Done Condition\n1. Implemented\n"
	if err := os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte(goalContent), 0o644); err != nil {
		t.Fatal(err)
	}
	factsContent := "# Facts: " + slug + "\n\n## Observed\nBaseline fact.\n\n## Appendix\nKeep appendix.\n"
	if err := os.WriteFile(filepath.Join(goalDir, "facts.md"), []byte(factsContent), 0o644); err != nil {
		t.Fatal(err)
	}
	planContent := "# Plan: " + slug + "\n\n- [x] Phase 1: Complete\n"
	if err := os.WriteFile(filepath.Join(goalDir, "plan.md"), []byte(planContent), 0o644); err != nil {
		t.Fatal(err)
	}
	goalsReadme := filepath.Join(repoDir, "goals", "README.md")
	if err := os.WriteFile(goalsReadme, []byte("# Goals\nInitial registry\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = exec.Command("git", "-C", repoDir, "add", "goals/").Run()
	_ = exec.Command("git", "-C", repoDir, "commit", "-m", "docs(goals): register "+slug).Run()
}

func TestGoalsCommit_AtomicCertifyAndStage2Closure(t *testing.T) {
	t.Setenv("SILA_SESSION_ID", "")
	repoDir := setupTestGitRepo(t)
	slug := "demo"
	createAtomicTestGoal(t, repoDir, slug, "demo.go")

	// Stage implementation file and valid markdown evidence.
	if err := os.WriteFile(filepath.Join(repoDir, "demo.go"), []byte("package main\n\nfunc Demo() int { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	evRel := filepath.ToSlash(filepath.Join("goals", slug, "evidence.md"))
	evBody := "# Evidence: demo\n\nVerified demo.go cleanly.\n\nVerdict: PASS\n"
	if err := os.WriteFile(filepath.Join(repoDir, filepath.FromSlash(evRel)), []byte(evBody), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "-C", repoDir, "add", "demo.go", evRel).Run(); err != nil {
		t.Fatal(err)
	}

	ui := render.New(os.Stdout, true)
	args := []string{
		"commit", slug,
		"--evidence=" + evRel,
		"--agent=verifier",
		"--note=atomic closure verified",
		"--session=sess-verifier",
		"--no-build",
	}
	res, err := executeGoalsCommitFull(ui, repoDir, args, "feat: implement demo", goalsCommitOptions{})
	if err != nil {
		t.Fatalf("executeGoalsCommitFull failed: %v", err)
	}
	if !res.Success || !res.Certified || !res.RegistrySync {
		t.Fatalf("expected Success=true, Certified=true, RegistrySync=true; got %+v", res)
	}
	if res.CertificationAgent != "verifier" {
		t.Fatalf("CertificationAgent = %q, want verifier", res.CertificationAgent)
	}
	if res.VerificationStatus != goals.StateVerified {
		t.Fatalf("VerificationStatus = %q, want %q", res.VerificationStatus, goals.StateVerified)
	}
	if !strings.Contains(res.Stage1Msg, "feat: implement demo (goals/demo/goal.md)") {
		t.Fatalf("unexpected Stage1Msg: %q", res.Stage1Msg)
	}
	if strings.Contains(res.Stage1Msg, "--evidence") || strings.Contains(res.Stage1Msg, "--agent") {
		t.Fatalf("inline flags leaked into Stage1Msg: %q", res.Stage1Msg)
	}
	if res.Stage2Msg != "docs(goals): certify and sync goal registry for demo" {
		t.Fatalf("Stage2Msg = %q, want certify and sync subject", res.Stage2Msg)
	}

	// Verify certification.json binds to the full 40-char Stage 1 SHA.
	fullStage1Out, err := exec.Command("git", "-C", repoDir, "rev-parse", res.Stage1SHA).Output()
	if err != nil {
		t.Fatalf("rev-parse stage1: %v", err)
	}
	fullStage1SHA := strings.TrimSpace(string(fullStage1Out))

	cert, err := goals.GetActiveCertification(repoDir, slug)
	if err != nil || cert == nil {
		t.Fatalf("GetActiveCertification: cert=%v err=%v", cert, err)
	}
	if !cert.Verified || cert.CommitSHA != fullStage1SHA {
		t.Fatalf("cert.Verified=%v cert.CommitSHA=%q, want full Stage 1 SHA %q", cert.Verified, cert.CommitSHA, fullStage1SHA)
	}

	// Verify verification.json is StateVerified after Stage 2 commits facts.md pinpoints.
	rec, err := goals.LoadVerification(repoDir, slug)
	if err != nil || rec == nil {
		t.Fatalf("LoadVerification: rec=%v err=%v", rec, err)
	}
	state, changed, err := goals.ComputeVerificationState(repoDir, slug, rec)
	if err != nil {
		t.Fatal(err)
	}
	if state != goals.StateVerified || len(changed) != 0 {
		t.Fatalf("ComputeVerificationState = (%q, %v), want verified with no drift", state, changed)
	}

	// Stage 2 commit must contain receipts and synced registry; working tree must be clean.
	stage2FilesOut, err := exec.Command("git", "-C", repoDir, "diff-tree", "--no-commit-id", "--name-only", "-r", res.Stage2SHA).Output()
	if err != nil {
		t.Fatal(err)
	}
	stage2Files := string(stage2FilesOut)
	for _, want := range []string{
		"goals/README.md",
		"goals/demo/certification.json",
		"goals/demo/verification.json",
		"goals/demo/facts.md",
	} {
		if !strings.Contains(stage2Files, want) {
			t.Errorf("Stage 2 commit missing %q; files:\n%s", want, stage2Files)
		}
	}

	statusOut, err := exec.Command("git", "-C", repoDir, "status", "--porcelain").Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(statusOut)) != "" {
		t.Fatalf("expected clean git status after atomic closure, got:\n%s", string(statusOut))
	}
}

func TestGoalsCommit_RejectsSelfAuditAndInvalidEvidence(t *testing.T) {
	t.Setenv("SILA_SESSION_ID", "")
	ui := render.New(os.Stdout, true)

	setupClaimedRepo := func(t *testing.T, slug string, withValidEvidence bool) (string, string, string) {
		t.Helper()
		repoDir := setupTestGitRepo(t)
		createAtomicTestGoal(t, repoDir, slug, "impl.go")
		goalDir := filepath.Join(repoDir, "goals", slug)
		claimJSON := `{"goal_slug":"` + slug + `","agent":"impl-worker","claimed_by":"impl-worker","session_id":"sess-1","claimed_at":"2026-11-03T08:00:00Z"}`
		if err := os.WriteFile(filepath.Join(goalDir, "claim.json"), []byte(claimJSON), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repoDir, "impl.go"), []byte("package main\n\nfunc Impl() {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		evRel := filepath.ToSlash(filepath.Join("goals", slug, "evidence.md"))
		if withValidEvidence {
			if err := os.WriteFile(filepath.Join(repoDir, filepath.FromSlash(evRel)), []byte("# Evidence\n\nVerdict: PASS\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			_ = exec.Command("git", "-C", repoDir, "add", "impl.go", evRel).Run()
		} else {
			if err := os.WriteFile(filepath.Join(repoDir, filepath.FromSlash(evRel)), []byte("# Evidence\n\nNo verdict line here.\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			_ = exec.Command("git", "-C", repoDir, "add", "impl.go", evRel).Run()
		}
		headOut, _ := exec.Command("git", "-C", repoDir, "rev-parse", "HEAD").Output()
		return repoDir, evRel, strings.TrimSpace(string(headOut))
	}

	t.Run("same_producer_agent_rejected_before_stage1", func(t *testing.T) {
		repoDir, evRel, headBefore := setupClaimedRepo(t, "self-prod", true)
		_, err := executeGoalsCommitFull(ui, repoDir, []string{"commit", "self-prod"}, "feat: impl", goalsCommitOptions{
			NoBuild:      true,
			EvidenceFile: evRel,
			Agent:        "impl-worker",
			SessionID:    "sess-other",
		})
		if err == nil || !strings.Contains(err.Error(), "self-audit prohibited") {
			t.Fatalf("expected self-audit prohibited, got: %v", err)
		}
		headAfterOut, _ := exec.Command("git", "-C", repoDir, "rev-parse", "HEAD").Output()
		if strings.TrimSpace(string(headAfterOut)) != headBefore {
			t.Fatalf("preflight self-audit rejection must not create Stage 1 commit")
		}
		if _, err := os.Stat(filepath.Join(repoDir, "goals", "self-prod", "certification.json")); err == nil {
			t.Fatal("must not write certification.json on self-audit rejection")
		}
		if _, err := os.Stat(filepath.Join(repoDir, "goals", "self-prod", "verification.json")); err == nil {
			t.Fatal("must not write verification.json on self-audit rejection")
		}
	})

	t.Run("same_session_alias_spoofing_rejected_before_stage1", func(t *testing.T) {
		repoDir, evRel, headBefore := setupClaimedRepo(t, "self-sess", true)
		_, err := executeGoalsCommitFull(ui, repoDir, []string{"commit", "self-sess"}, "feat: impl", goalsCommitOptions{
			NoBuild:      true,
			EvidenceFile: evRel,
			Agent:        "fake-reviewer",
			SessionID:    "sess-1",
		})
		if err == nil || !strings.Contains(err.Error(), "self-audit prohibited") {
			t.Fatalf("expected session-bleed self-audit prohibited, got: %v", err)
		}
		headAfterOut, _ := exec.Command("git", "-C", repoDir, "rev-parse", "HEAD").Output()
		if strings.TrimSpace(string(headAfterOut)) != headBefore {
			t.Fatalf("preflight session-bleed rejection must not create Stage 1 commit")
		}
		if _, err := os.Stat(filepath.Join(repoDir, "goals", "self-sess", "certification.json")); err == nil {
			t.Fatal("must not write certification.json on session-bleed rejection")
		}
		if _, err := os.Stat(filepath.Join(repoDir, "goals", "self-sess", "verification.json")); err == nil {
			t.Fatal("must not write verification.json on session-bleed rejection")
		}
	})

	t.Run("missing_evidence_file_rejected_before_stage1", func(t *testing.T) {
		repoDir, _, headBefore := setupClaimedRepo(t, "missing-ev", true)
		_, err := executeGoalsCommitFull(ui, repoDir, []string{"commit", "missing-ev"}, "feat: impl", goalsCommitOptions{
			NoBuild:      true,
			EvidenceFile: "goals/missing-ev/does-not-exist.md",
			Agent:        "verifier",
			SessionID:    "sess-2",
		})
		if err == nil || !strings.Contains(err.Error(), "evidence file not found") {
			t.Fatalf("expected evidence file not found error, got: %v", err)
		}
		headAfterOut, _ := exec.Command("git", "-C", repoDir, "rev-parse", "HEAD").Output()
		if strings.TrimSpace(string(headAfterOut)) != headBefore {
			t.Fatalf("missing evidence file must fail fast before Stage 1 commit")
		}
		if _, err := os.Stat(filepath.Join(repoDir, "goals", "missing-ev", "certification.json")); err == nil {
			t.Fatal("must not write certification.json on missing evidence")
		}
		if _, err := os.Stat(filepath.Join(repoDir, "goals", "missing-ev", "verification.json")); err == nil {
			t.Fatal("must not write verification.json on missing evidence")
		}
	})

	t.Run("invalid_markdown_evidence_fails_without_receipts_or_stage2", func(t *testing.T) {
		repoDir, evRel, _ := setupClaimedRepo(t, "bad-ev", false)
		_, err := executeGoalsCommitFull(ui, repoDir, []string{"commit", "bad-ev"}, "feat: impl", goalsCommitOptions{
			NoBuild:      true,
			EvidenceFile: evRel,
			Agent:        "verifier",
			SessionID:    "sess-2",
		})
		if err == nil || !strings.Contains(err.Error(), "certification failed") {
			t.Fatalf("expected certification failure on invalid evidence, got: %v", err)
		}
		if _, err := os.Stat(filepath.Join(repoDir, "goals", "bad-ev", "certification.json")); err == nil {
			t.Fatal("must not write certification.json on invalid evidence")
		}
		if _, err := os.Stat(filepath.Join(repoDir, "goals", "bad-ev", "verification.json")); err == nil {
			t.Fatal("must not write verification.json on invalid evidence")
		}
	})
}
