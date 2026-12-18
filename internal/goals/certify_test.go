package goals

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCertifyGoal(t *testing.T) {
	dir := t.TempDir()
	goalDir := filepath.Join(dir, "goals", "verified-feature")
	_ = os.MkdirAll(goalDir, 0755)
	_ = os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte("# Goal: Verified Feature\n"), 0644)
	_ = os.WriteFile(filepath.Join(goalDir, "plan.md"), []byte("# Plan\n- [ ] Step 1\n"), 0644)
	_ = os.WriteFile(filepath.Join(goalDir, "facts.md"), []byte("# Facts\n"), 0644)

	// Create an evidence JSON file
	evFile := filepath.Join(dir, "facts-result.json")
	evContent := `{
		"facts": [
			{"id": "fact-1", "fact": "Auth validates tokens", "automatedVerification": true, "passed": true},
			{"id": "fact-2", "fact": "Rate limiter works", "automatedVerification": true, "passed": true}
		]
	}`
	_ = os.WriteFile(evFile, []byte(evContent), 0644)

	cert, err := CertifyGoal(dir, "verified-feature", evFile, "@agent", "all automated verification facts passed")
	if err != nil {
		t.Fatalf("CertifyGoal failed: %v", err)
	}
	if !cert.Verified || cert.FactsPassed != 2 || cert.FactsTotal != 2 {
		t.Fatalf("unexpected certification: %+v", cert)
	}

	res, err := ScanGoals(dir)
	if err != nil {
		t.Fatalf("ScanGoals failed: %v", err)
	}
	if len(res.Goals) != 1 || res.Goals[0].Status != "implemented" {
		t.Fatalf("expected goal status implemented via evidence certification, got %q", res.Goals[0].Status)
	}
	// The goal declares only internal files, so the certification binds the
	// goal package (goal.md, facts.md, plan.md) as its subject.
	if res.Goals[0].VerificationStatus != StateVerified {
		t.Fatalf("expected verified verification after binding the goal package, got %q", res.Goals[0].VerificationStatus)
	}
	if !res.Goals[0].Certified {
		t.Fatalf("expected goal.Certified true after content binding")
	}
	if res.Goals[0].Certification == nil {
		t.Fatalf("expected the certification record to remain readable")
	}
}

func TestCertifyGoalMarkdownAndSelfAudit(t *testing.T) {
	setupGoal := func(t *testing.T, slug, goalContent string, withClaim bool) string {
		t.Helper()
		dir := t.TempDir()
		goalDir := filepath.Join(dir, "goals", slug)
		if err := os.MkdirAll(goalDir, 0755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte(goalContent), 0644)
		_ = os.WriteFile(filepath.Join(goalDir, "plan.md"), []byte("# Plan\n- [x] Complete\n"), 0644)
		_ = os.WriteFile(filepath.Join(goalDir, "facts.md"), []byte("# Facts\n"), 0644)
		_ = os.WriteFile(filepath.Join(goalDir, "evidence.md"), []byte("# Evidence\n\nVerdict: PASS\n"), 0644)
		if withClaim {
			_ = os.WriteFile(filepath.Join(goalDir, "claim.json"), []byte(`{"goal_slug":"`+slug+`","agent":"claimer","claimed_at":"2026-01-01T00:00:00Z"}`), 0644)
			_ = os.WriteFile(filepath.Join(goalDir, ".claim.lock"), []byte("lock"), 0644)
		}
		return dir
	}

	prev := markdownEvidenceVerifier
	t.Cleanup(func() { SetMarkdownEvidenceVerifier(prev) })
	SetMarkdownEvidenceVerifier(func(rootDir, slug, evidencePath string, data []byte) error {
		if !strings.Contains(string(data), "Verdict: PASS") {
			return errors.New("EVIDENCE_VERDICT_REQUIRED: missing verdict declaration in markdown evidence")
		}
		return nil
	})

	t.Run("BindsCommitAndReleasesVerifiedClaim", func(t *testing.T) {
		slug := "markdown-commit-goal"
		dir := setupGoal(t, slug, "# Goal: Markdown Commit\n", true)
		git(t, dir, "init", "-q")
		git(t, dir, "config", "user.email", "test@test.com")
		git(t, dir, "config", "user.name", "Tester")
		git(t, dir, "add", ".")
		git(t, dir, "commit", "-qm", "feat: implement markdown goal (goals/"+slug+"/goal.md)")

		headOut, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
		if err != nil {
			t.Fatal(err)
		}
		head := strings.TrimSpace(string(headOut))

		cert, err := CertifyGoal(dir, slug, filepath.Join("goals", slug, "evidence.md"), "auditor", "")
		if err != nil {
			t.Fatalf("CertifyGoal markdown failed: %v", err)
		}
		if !cert.Verified || cert.EvidenceKind != "review_document" {
			t.Fatalf("unexpected certification: %+v", cert)
		}
		if cert.CommitSHA != head {
			t.Errorf("expected CommitSHA %s, got %q", head, cert.CommitSHA)
		}
		if fileExists(filepath.Join(dir, "goals", slug, "claim.json")) {
			t.Error("expected verified claim.json to be released")
		}
		if fileExists(filepath.Join(dir, "goals", slug, ".claim.lock")) {
			t.Error("expected .claim.lock to be released")
		}
	})

	t.Run("IsnadSelfAuditProhibited", func(t *testing.T) {
		slug := "markdown-isnad-self"
		dir := setupGoal(t, slug, "# Goal: Markdown Self\n\n## Chain of Custody (Isnad)\n- **Implemented By**: @producer\n", false)
		_, err := CertifyGoal(dir, slug, filepath.Join("goals", slug, "evidence.md"), "producer", "")
		if err == nil || !strings.Contains(err.Error(), "self-audit prohibited") {
			t.Fatalf("expected self-audit prohibition, got %v", err)
		}
	})

	t.Run("ClaimSelfAuditProhibited", func(t *testing.T) {
		slug := "markdown-claim-self"
		dir := setupGoal(t, slug, "# Goal: Claim Self\n", true)
		_, err := CertifyGoal(dir, slug, filepath.Join("goals", slug, "evidence.md"), "claimer", "")
		if err == nil || !strings.Contains(err.Error(), "self-audit prohibited") {
			t.Fatalf("expected claim-based self-audit prohibition, got %v", err)
		}
	})

	t.Run("VerifierRejectionPreservesState", func(t *testing.T) {
		slug := "markdown-rejected"
		dir := setupGoal(t, slug, "# Goal: Rejected\n", true)
		SetMarkdownEvidenceVerifier(func(rootDir, slug, evidencePath string, data []byte) error {
			return errors.New("EVIDENCE_AUDIT_BLOCKED: rejected by test")
		})
		_, err := CertifyGoal(dir, slug, filepath.Join("goals", slug, "evidence.md"), "auditor", "")
		if err == nil || !strings.Contains(err.Error(), "EVIDENCE_AUDIT_BLOCKED") {
			t.Fatalf("expected EVIDENCE_AUDIT_BLOCKED, got %v", err)
		}
		if fileExists(filepath.Join(dir, "goals", slug, "certification.json")) {
			t.Error("rejected evidence must not write certification.json")
		}
		if !fileExists(filepath.Join(dir, "goals", slug, "claim.json")) {
			t.Error("rejected evidence must preserve claim.json")
		}
	})
}

func TestImportPlannotatorPackage(t *testing.T) {
	dir := t.TempDir()
	sourceDir := filepath.Join(dir, "plannotator-output")
	_ = os.MkdirAll(sourceDir, 0755)

	interviewContent := `{
		"project": "sila",
		"title": "Plannotator Importer",
		"description": "Seamless ingestion of plannotator metadata",
		"scope": "Import facts, review, and plan",
		"non_goals": ["External daemon"]
	}`
	_ = os.WriteFile(filepath.Join(sourceDir, "interview.json"), []byte(interviewContent), 0644)

	factsContent := `[
		{"id": "f1", "fact": "Database uses SQLite", "automatedVerification": true, "passed": true, "source": "store.go"}
	]`
	_ = os.WriteFile(filepath.Join(sourceDir, "facts.meta.json"), []byte(factsContent), 0644)

	planContent := `# Plan: Plannotator Importer
- [ ] Phase 1 — Ingestion
- [ ] Phase 2 — Verification
`
	_ = os.WriteFile(filepath.Join(sourceDir, "plan.md"), []byte(planContent), 0644)

	err := ImportPlannotatorPackage(dir, "plannotator-importer", sourceDir)
	if err != nil {
		t.Fatalf("ImportPlannotatorPackage failed: %v", err)
	}

	// Verify files were generated in goals/plannotator-importer
	gDir := filepath.Join(dir, "goals", "plannotator-importer")
	if !fileExists(filepath.Join(gDir, "goal.md")) {
		t.Errorf("expected goal.md created")
	}
	if !fileExists(filepath.Join(gDir, "facts.md")) {
		t.Errorf("expected facts.md created")
	}
	if !fileExists(filepath.Join(gDir, "plan.md")) {
		t.Errorf("expected plan.md created")
	}

	res, err := ScanGoals(dir)
	if err != nil {
		t.Fatalf("ScanGoals failed: %v", err)
	}
	if len(res.Goals) != 1 {
		t.Fatalf("expected 1 goal, got %d", len(res.Goals))
	}
	if res.Goals[0].Title != "Plannotator Importer" {
		t.Errorf("expected title 'Plannotator Importer', got %q", res.Goals[0].Title)
	}
}

func TestCertifyGoal_RetainsClaimLockUntilCommitClosure(t *testing.T) {
	dir := t.TempDir()

	cmd := exec.Command("git", "init")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v, out: %s", err, string(out))
	}
	_ = exec.Command("git", "-C", dir, "config", "user.name", "Test").Run()
	_ = exec.Command("git", "-C", dir, "config", "user.email", "test@example.com").Run()

	goalDir := filepath.Join(dir, "goals", "claim-retention")
	_ = os.MkdirAll(goalDir, 0755)
	_ = os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte("# Goal: Claim Retention\n"), 0644)
	_ = os.WriteFile(filepath.Join(goalDir, "plan.md"), []byte("# Plan\n- [ ] Step 1\n"), 0644)
	_ = os.WriteFile(filepath.Join(goalDir, "facts.md"), []byte("# Facts\n"), 0644)

	_ = exec.Command("git", "-C", dir, "add", ".").Run()
	_ = exec.Command("git", "-C", dir, "commit", "-m", "chore: initial commit").Run()

	claimPath := filepath.Join(goalDir, "claim.json")
	lockPath := filepath.Join(goalDir, ".claim.lock")
	_ = os.WriteFile(claimPath, []byte(`{"agent":"@antigravity","claimed_at":"2026-10-18T12:00:00Z"}`), 0644)
	_ = os.WriteFile(lockPath, []byte("lock"), 0644)
	_ = SaveCharter(dir, &GoalCharter{GoalSlug: "claim-retention", Agent: "antigravity"})

	evFile := filepath.Join(dir, "evidence.json")
	_ = os.WriteFile(evFile, []byte(`{"facts":[{"id":"f1","passed":true}]}`), 0644)

	// Default certification before commit closure must fail closed without writing receipts
	if _, err := CertifyGoal(dir, "claim-retention", evFile, "@reviewer", "all passed"); err == nil || !strings.Contains(err.Error(), "NO_IMPLEMENTATION_COMMIT") {
		t.Fatalf("expected NO_IMPLEMENTATION_COMMIT before commit closure, got: %v", err)
	}
	if fileExists(filepath.Join(goalDir, "certification.json")) {
		t.Fatalf("expected no certification.json after NO_IMPLEMENTATION_COMMIT rejection")
	}

	// Explicit opt-in stages certification with commit_sha="pending" while retaining claim.json and charter
	cert, err := CertifyGoalWithOptions(dir, "claim-retention", evFile, "@reviewer", "all passed", CertifyOptions{AllowUncommitted: true})
	if err != nil {
		t.Fatalf("CertifyGoalWithOptions(AllowUncommitted) failed: %v", err)
	}
	if cert.CommitSHA != "pending" {
		t.Fatalf("expected CommitSHA=\"pending\" under AllowUncommitted, got %q", cert.CommitSHA)
	}
	if HasVerifiedCommitClosure(dir, "claim-retention") {
		t.Fatalf("commit_sha=\"pending\" must not satisfy HasVerifiedCommitClosure")
	}

	// Verify claim.json and charter are retained, while .claim.lock is removed
	if !fileExists(claimPath) {
		t.Errorf("expected claim.json to be retained when no closing commit exists")
	}
	if fileExists(lockPath) {
		t.Errorf("expected .claim.lock to be released")
	}
	if !fileExists(CharterPath(dir, "claim-retention")) {
		t.Errorf("expected charter to be retained when no closing commit exists")
	}

	// Now make closing commit
	_ = os.WriteFile(filepath.Join(dir, "dummy.txt"), []byte("done"), 0644)
	_ = exec.Command("git", "-C", dir, "add", ".").Run()
	_ = exec.Command("git", "-C", dir, "commit", "-m", "fix: implement claim retention [goal: claim-retention]").Run()

	if !HasVerifiedCommitClosure(dir, "claim-retention") {
		t.Fatalf("expected HasVerifiedCommitClosure to be true after commit")
	}

	// Now releaseClaimLockIfClosed should clear claim.json and charter
	releaseClaimLockIfClosed(dir, goalDir, "claim-retention")
	if fileExists(claimPath) {
		t.Errorf("expected claim.json to be removed after commit closure")
	}
	if fileExists(CharterPath(dir, "claim-retention")) {
		t.Errorf("expected charter to be removed after commit closure")
	}
}

func TestCertifyGoalScrubsAbsoluteEvidencePath(t *testing.T) {
	dir := t.TempDir()
	slug := "scrub-ev-path"
	goalDir := filepath.Join(dir, "goals", slug)
	if err := os.MkdirAll(goalDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte("# Goal: Scrub Evidence Path\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goalDir, "plan.md"), []byte("# Plan\n- [x] Done\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goalDir, "facts.md"), []byte("# Facts\n"), 0644); err != nil {
		t.Fatal(err)
	}
	absEvPath := filepath.Join(goalDir, "evidence.json")
	if err := os.WriteFile(absEvPath, []byte(`{"facts":[{"id":"f1","passed":true,"verified":true}]}`), 0644); err != nil {
		t.Fatal(err)
	}

	cert, err := CertifyGoal(dir, slug, absEvPath, "reviewer", "scrub check")
	if err != nil {
		t.Fatalf("CertifyGoal failed: %v", err)
	}
	wantRel := filepath.ToSlash(filepath.Join("goals", slug, "evidence.json"))
	if cert.EvidenceFile != wantRel {
		t.Fatalf("cert.EvidenceFile = %q, want relative %q", cert.EvidenceFile, wantRel)
	}
	if filepath.IsAbs(cert.EvidenceFile) || strings.Contains(cert.EvidenceFile, dir) {
		t.Fatalf("cert.EvidenceFile leaked absolute host path: %q", cert.EvidenceFile)
	}
}

func TestCertifyGoalRejectsSameSessionAgentSpoofing(t *testing.T) {
	dir := t.TempDir()
	slug := "session-spoof-check"
	goalDir := filepath.Join(dir, "goals", slug)
	if err := os.MkdirAll(goalDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte("# Goal: Session Spoof Check\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goalDir, "plan.md"), []byte("# Plan\n- [x] Done\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goalDir, "facts.md"), []byte("# Facts\n"), 0644); err != nil {
		t.Fatal(err)
	}
	claimJSON := `{"agent":"implementer","claimed_by":"implementer","session_id":"sess-abc","claimed_at":"2026-11-03T08:00:00Z"}`
	if err := os.WriteFile(filepath.Join(goalDir, "claim.json"), []byte(claimJSON), 0644); err != nil {
		t.Fatal(err)
	}
	evPath := filepath.Join(goalDir, "evidence.json")
	if err := os.WriteFile(evPath, []byte(`{"facts":[{"id":"f1","passed":true,"verified":true}]}`), 0644); err != nil {
		t.Fatal(err)
	}

	// 1. Same session ("sess-abc") spoofing a different --agent="reviewer" must be rejected
	_, err := CertifyGoalWithOptions(dir, slug, evPath, "reviewer", "", CertifyOptions{SessionID: "sess-abc"})
	if err == nil || !strings.Contains(err.Error(), "self-audit prohibited: session bleed detected: reviewer (reviewer) shares session (sess-abc) with producer (implementer)") {
		t.Fatalf("expected session bleed rejection when reviewer shares session with producer, got: %v", err)
	}

	// 2. Distinct reviewer session ("sess-xyz") with --agent="reviewer" must succeed
	cert, err := CertifyGoalWithOptions(dir, slug, evPath, "reviewer", "", CertifyOptions{SessionID: "sess-xyz"})
	if err != nil {
		t.Fatalf("expected distinct reviewer session to succeed, got: %v", err)
	}
	if !cert.Verified {
		t.Fatalf("expected cert.Verified=true")
	}
}

func TestCertifyGoalAttributedCommitResolution(t *testing.T) {
	prev := markdownEvidenceVerifier
	t.Cleanup(func() { SetMarkdownEvidenceVerifier(prev) })
	SetMarkdownEvidenceVerifier(func(rootDir, slug, evidencePath string, data []byte) error {
		if !strings.Contains(string(data), "Verdict: PASS") {
			return errors.New("EVIDENCE_VERDICT_REQUIRED: missing verdict")
		}
		return nil
	})

	setupRepo := func(t *testing.T, slug string) (string, string, string, string) {
		t.Helper()
		dir := t.TempDir()
		goalDir := filepath.Join(dir, "goals", slug)
		if err := os.MkdirAll(goalDir, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte("# Goal: "+slug+"\n"), 0o644)
		_ = os.WriteFile(filepath.Join(goalDir, "plan.md"), []byte("# Plan\n- [x] Done\n"), 0o644)
		_ = os.WriteFile(filepath.Join(goalDir, "facts.md"), []byte("# Facts\n"), 0o644)
		jsonEv := filepath.Join(goalDir, "evidence.json")
		_ = os.WriteFile(jsonEv, []byte(`{"facts":[{"id":"f1","passed":true,"verified":true}]}`), 0o644)
		mdEv := filepath.Join(goalDir, "evidence.md")
		_ = os.WriteFile(mdEv, []byte("# Evidence\n\nVerdict: PASS\n"), 0o644)

		git(t, dir, "init", "-q")
		git(t, dir, "config", "user.email", "test@test.com")
		git(t, dir, "config", "user.name", "Tester")
		git(t, dir, "add", ".")
		git(t, dir, "commit", "-qm", "docs(goals): register "+slug+" (goals/"+slug+"/goal.md)")
		return dir, goalDir, jsonEv, mdEv
	}

	t.Run("AllowUncommittedWritesPendingOnLegacyAndMarkdown", func(t *testing.T) {
		for _, kind := range []string{"legacy-json", "markdown"} {
			t.Run(kind, func(t *testing.T) {
				slug := "pending-" + kind
				dir, goalDir, jsonEv, mdEv := setupRepo(t, slug)
				evPath := jsonEv
				if kind == "markdown" {
					evPath = mdEv
				}

				cert, err := CertifyGoalWithOptions(dir, slug, evPath, "auditor", "staged before commit", CertifyOptions{AllowUncommitted: true})
				if err != nil {
					t.Fatalf("CertifyGoalWithOptions(AllowUncommitted) failed: %v", err)
				}
				if cert.CommitSHA != "pending" {
					t.Fatalf("CommitSHA = %q, want \"pending\"", cert.CommitSHA)
				}
				stored, err := GetActiveCertification(dir, slug)
				if err != nil || stored == nil {
					t.Fatalf("GetActiveCertification failed: %v", err)
				}
				if stored.CommitSHA != "pending" {
					t.Fatalf("stored certification.json commit_sha = %q, want \"pending\"", stored.CommitSHA)
				}
				if HasVerifiedCommitClosure(dir, slug) {
					t.Fatalf("pending certification must not satisfy HasVerifiedCommitClosure")
				}
				if !fileExists(filepath.Join(goalDir, "certification.json")) {
					t.Fatalf("expected certification.json to be written")
				}
			})
		}
	})

	t.Run("StampsAttributedCommitSHANotLaterUnrelatedHEAD", func(t *testing.T) {
		for _, kind := range []string{"legacy-json", "markdown"} {
			t.Run(kind, func(t *testing.T) {
				slug := "attributed-" + kind
				dir, _, jsonEv, mdEv := setupRepo(t, slug)

				// Land the real implementation commit attributing the goal.
				_ = os.WriteFile(filepath.Join(dir, "impl.txt"), []byte("implemented\n"), 0o644)
				git(t, dir, "add", "impl.txt")
				git(t, dir, "commit", "-qm", "feat: implement "+slug+" (goals/"+slug+"/goal.md)")
				attributedOut, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
				if err != nil {
					t.Fatal(err)
				}
				attributedSHA := strings.TrimSpace(string(attributedOut))

				// Land a later unrelated commit on HEAD so HEAD != attributedSHA.
				_ = os.WriteFile(filepath.Join(dir, "unrelated.txt"), []byte("noise\n"), 0o644)
				git(t, dir, "add", "unrelated.txt")
				git(t, dir, "commit", "-qm", "chore: unrelated follow-up")
				headOut, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
				if err != nil {
					t.Fatal(err)
				}
				unrelatedHEAD := strings.TrimSpace(string(headOut))
				if unrelatedHEAD == attributedSHA {
					t.Fatalf("test fixture invalid: unrelated HEAD equals attributed SHA")
				}

				evPath := jsonEv
				if kind == "markdown" {
					evPath = mdEv
				}
				cert, err := CertifyGoalWithOptions(dir, slug, evPath, "auditor", "verified", CertifyOptions{})
				if err != nil {
					t.Fatalf("CertifyGoalWithOptions failed: %v", err)
				}
				if cert.CommitSHA != attributedSHA {
					t.Fatalf("CommitSHA = %q, want attributed SHA %q (not unrelated HEAD %q)", cert.CommitSHA, attributedSHA, unrelatedHEAD)
				}
			})
		}
	})

	t.Run("StructuredAcceptanceCommitGuardAndAllowUncommitted", func(t *testing.T) {
		slug := "structured-commit-guard"
		dir := setupGitRepoForGoal(t)
		goalDir := filepath.Join(dir, "goals", slug)
		if err := os.MkdirAll(goalDir, 0o755); err != nil {
			t.Fatal(err)
		}
		wp := &WorkPackage{
			SchemaVersion: WorkPackageSchemaVersion,
			GoalSlug:      slug,
			Revision:      1,
			Purpose:       "Verify structured acceptance commit guard",
			Constraints:   []string{"pure-go"},
			NonGoals:      []string{"external"},
			Tasks: []TaskContract{
				{
					ID:            "T-001",
					Title:         "Task 1",
					Context:       "C1",
					Why:           "W1",
					Files:         TaskFiles{Read: []string{"README.md"}, Edit: []string{"README.md"}},
					AcceptanceIDs: []string{"AC-001"},
					Checks: []Check{
						{ID: "C-001", Executable: "go", Args: []string{"test"}, Cwd: ".", TimeoutSeconds: 30, ExpectedExitCode: 0, Scope: ScopeUnit, Capability: CapabilityLocal},
					},
					StopConditions: []string{"failure"},
					ReturnFormat:   "sila/task-result/v1",
				},
			},
			Acceptance: []AcceptanceCase{
				{ID: "AC-001", Requirement: "Req 1", Given: "ready", Action: "test", Expected: "pass", RequiredScope: ScopeUnit, Mandatory: true, CheckIDs: []string{"C-001"}},
			},
			DependencyConditions: []DependencyCondition{},
			UnresolvedDecisions:  []string{},
		}
		if err := SaveWorkPackage(dir, slug, wp); err != nil {
			t.Fatalf("SaveWorkPackage: %v", err)
		}
		_ = os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte("# Goal: "+slug+"\n"), 0o644)
		_ = os.WriteFile(filepath.Join(goalDir, "plan.md"), []byte("# Plan\n- [x] T-001\n"), 0o644)
		_ = os.WriteFile(filepath.Join(goalDir, "facts.md"), []byte("# Facts\n"), 0o644)
		git(t, dir, "add", ".")
		git(t, dir, "commit", "-qm", "docs(goals): register "+slug+" (goals/"+slug+"/goal.md)")

		specDigest, err := WorkPackageDigest(wp)
		if err != nil {
			t.Fatalf("WorkPackageDigest: %v", err)
		}
		cand, err := CaptureTaskCandidate(dir, slug)
		if err != nil {
			t.Fatalf("CaptureTaskCandidate: %v", err)
		}
		now := time.Now().UTC()
		rPath := createReceipt(t, dir, slug, "T-001", "att-001", "AC-001", OutcomePass, now, *cand, nil, specDigest)
		sel := ReceiptSelection{
			SchemaVersion:   ReceiptSelectionSchemaVersion,
			GoalSlug:        slug,
			TaskID:          "T-001",
			SpecDigest:      specDigest,
			CandidateDigest: cand.ContentDigest,
			ReceiptPaths:    []string{rPath},
		}
		rev := AcceptanceReview{
			SchemaVersion:   AcceptanceReviewSchemaVersion,
			Reviewer:        "reviewer",
			Producer:        "producer",
			CandidateDigest: cand.ContentDigest,
			SpecDigest:      specDigest,
			Disposition:     "accept",
			ReviewedAt:      now.Add(time.Minute).Format(time.RFC3339),
		}
		taskRes, err := EvaluateTaskAcceptance(dir, slug, "T-001", sel, rev)
		if err != nil || !taskRes.Accepted {
			t.Fatalf("EvaluateTaskAcceptance: %v", err)
		}
		if err := SaveTaskAcceptance(dir, slug, "T-001", taskRes, &sel, &rev); err != nil {
			t.Fatalf("SaveTaskAcceptance: %v", err)
		}

		// Without an attributed commit, structured certification must fail closed without writing receipts.
		if _, err := CertifyGoalWithOptions(dir, slug, "", "auditor", "unattributed", CertifyOptions{}); err == nil || !strings.Contains(err.Error(), "NO_IMPLEMENTATION_COMMIT:") {
			t.Fatalf("expected NO_IMPLEMENTATION_COMMIT on structured goal, got: %v", err)
		}
		if fileExists(filepath.Join(goalDir, "certification.json")) || fileExists(filepath.Join(goalDir, "verification.json")) {
			t.Fatalf("structured rejection must not write certification.json or verification.json")
		}

		// With AllowUncommitted, structured certification writes commit_sha="pending".
		cert, err := CertifyGoalWithOptions(dir, slug, "", "auditor", "staged", CertifyOptions{AllowUncommitted: true})
		if err != nil {
			t.Fatalf("structured AllowUncommitted failed: %v", err)
		}
		if cert.CommitSHA != "pending" || cert.EvidenceKind != "structured_acceptance" {
			t.Fatalf("unexpected structured pending cert: %+v", cert)
		}
	})

	t.Run("NonGitDirectorySkipsGitLookup", func(t *testing.T) {
		dir := t.TempDir()
		slug := "non-git-goal"
		goalDir := filepath.Join(dir, "goals", slug)
		if err := os.MkdirAll(goalDir, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte("# Goal: Non Git\n"), 0o644)
		_ = os.WriteFile(filepath.Join(goalDir, "plan.md"), []byte("# Plan\n- [x] Done\n"), 0o644)
		_ = os.WriteFile(filepath.Join(goalDir, "facts.md"), []byte("# Facts\n"), 0o644)
		mdEv := filepath.Join(goalDir, "evidence.md")
		_ = os.WriteFile(mdEv, []byte("# Evidence\n\nVerdict: PASS\n"), 0o644)

		cert, err := CertifyGoalWithOptions(dir, slug, mdEv, "auditor", "non-git", CertifyOptions{})
		if err != nil {
			t.Fatalf("CertifyGoalWithOptions in non-git dir failed: %v", err)
		}
		if cert.CommitSHA != "" {
			t.Fatalf("expected empty CommitSHA in non-git dir, got %q", cert.CommitSHA)
		}
	})
}

func TestCheckProducerSessionIndependence(t *testing.T) {
	dir := t.TempDir()
	slug := "preflight-independence"
	goalDir := filepath.Join(dir, "goals", slug)
	if err := os.MkdirAll(goalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte("# Goal: Preflight\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	claimJSON := `{"agent":"impl-worker","claimed_by":"impl-worker","session_id":"sess-1","claimed_at":"2026-11-03T08:00:00Z"}`
	if err := os.WriteFile(filepath.Join(goalDir, "claim.json"), []byte(claimJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := CheckProducerSessionIndependence(dir, slug, "impl-worker", "sess-2", "certify"); err == nil || !strings.Contains(err.Error(), "self-audit prohibited") {
		t.Fatalf("expected same-producer rejection, got: %v", err)
	}
	if err := CheckProducerSessionIndependence(dir, slug, "fake-reviewer", "sess-1", "certify"); err == nil || !strings.Contains(err.Error(), "self-audit prohibited") {
		t.Fatalf("expected same-session alias rejection, got: %v", err)
	}
	if err := CheckProducerSessionIndependence(dir, slug, "verifier", "sess-2", "certify"); err != nil {
		t.Fatalf("expected independent reviewer to pass, got: %v", err)
	}
	if err := CheckProducerSessionIndependence(dir, slug, "", "sess-2", "certify"); err == nil || !strings.Contains(err.Error(), "self-audit prohibited") {
		t.Fatalf("expected omitted agent rejection on goal with recorded producer, got: %v", err)
	}
}

func TestCertifyGoalRejectsOmittedOrGenericAgentAndSupportsSelfCertify(t *testing.T) {
	dir := t.TempDir()
	slug := "async-await-trivial"
	goalDir := filepath.Join(dir, "goals", slug)
	if err := os.MkdirAll(goalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte("# Goal: Async Await\n"), 0o644)
	_ = os.WriteFile(filepath.Join(goalDir, "facts.md"), []byte("# Facts\n"), 0o644)
	_ = os.WriteFile(filepath.Join(goalDir, "plan.md"), []byte("# Plan\n- [x] Done\n"), 0o644)
	_ = os.WriteFile(filepath.Join(goalDir, "claim.json"), []byte(`{"goal_slug":"async-await-trivial","claimed_by":"opencode","agent":"opencode","claimed_at":"2026-12-17T00:00:00Z"}`), 0o644)
	evFile := filepath.Join(dir, "evidence.json")
	_ = os.WriteFile(evFile, []byte(`{"facts":[{"id":"f1","passed":true}]}`), 0o644)

	for _, tc := range []struct {
		name  string
		agent string
	}{
		{name: "omitted agent", agent: ""},
		{name: "generic agent", agent: "agent"},
		{name: "generic @agent", agent: "@agent"},
		{name: "same producer", agent: "opencode"},
		{name: "same producer with @", agent: "@opencode"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := CertifyGoal(dir, slug, evFile, tc.agent, "attempt")
			if err == nil || !strings.Contains(err.Error(), "self-audit prohibited") {
				t.Fatalf("expected self-audit prohibited for %q, got: %v", tc.agent, err)
			}
			if !strings.Contains(err.Error(), "opencode") || !strings.Contains(err.Error(), "--reviewer=<name>") || !strings.Contains(err.Error(), "--self-certify") {
				t.Fatalf("expected error to name producer and next steps, got: %v", err)
			}
		})
	}

	t.Run("self-certify without reason rejected", func(t *testing.T) {
		_, err := CertifyGoalWithOptions(dir, slug, evFile, "opencode", "", CertifyOptions{SelfCertify: true})
		if err == nil || !strings.Contains(err.Error(), "--reason") {
			t.Fatalf("expected missing reason rejection, got: %v", err)
		}
	})

	t.Run("self-certify with reason records producer and metadata", func(t *testing.T) {
		cert, err := CertifyGoalWithOptions(dir, slug, evFile, "", "local solo check", CertifyOptions{
			SelfCertify:       true,
			SelfCertifyReason: "solo maintainer local check",
		})
		if err != nil {
			t.Fatalf("explicit SelfCertify failed: %v", err)
		}
		if cert.CertifiedBy != "opencode" {
			t.Errorf("CertifiedBy = %q, want opencode (never generic agent)", cert.CertifiedBy)
		}
		if !cert.SelfCertified || cert.SelfCertifyReason != "solo maintainer local check" {
			t.Errorf("expected SelfCertified=true and reason preserved, got %+v", cert)
		}
	})

	t.Run("independent reviewer succeeds cleanly", func(t *testing.T) {
		cert, err := CertifyGoal(dir, slug, evFile, "codex-reviewer", "reviewed")
		if err != nil {
			t.Fatalf("independent reviewer failed: %v", err)
		}
		if cert.CertifiedBy != "codex-reviewer" || cert.SelfCertified {
			t.Errorf("unexpected reviewer cert: %+v", cert)
		}
	})
}
