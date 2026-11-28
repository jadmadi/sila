package goals

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// setupVerificationRepo builds a small git repo with one goal package.
func setupVerificationRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"goals/test-goal/goal.md":  "# Goal: Test\n\n- **Files To Touch**: internal/app/main.go, go.mod\n",
		"goals/test-goal/facts.md": "# Facts\n",
		"goals/test-goal/plan.md":  "# Plan\n\n- [x] done\n",
		"internal/app/main.go":     "package app\n\nfunc Run() {}\n",
		"go.mod":                   "module example.test\n\ngo 1.27\n",
	}
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.test",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.test")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("add", ".")
	run("commit", "-q", "-m", "init")
	return root
}

func commitFile(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "-C", root, "add", rel)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}
	cmd = exec.Command("git", "-C", root, "commit", "-q", "-m", "change")
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.test",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.test")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, out)
	}
}

func TestRecordVerificationBindsContent(t *testing.T) {
	root := setupVerificationRepo(t)
	rec, err := RecordVerification(root, "test-goal", LevelL2, "verify")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Subject.Hash == "" || rec.SpecHash == "" {
		t.Fatal("expected spec and subject hashes")
	}
	state, changed, err := ComputeVerificationState(root, "test-goal", rec)
	if err != nil {
		t.Fatal(err)
	}
	if state != StateVerified || len(changed) != 0 {
		t.Fatalf("state=%s changed=%v, want verified and none", state, changed)
	}
}

func TestVerificationSurvivesHistoryRewrite(t *testing.T) {
	root := setupVerificationRepo(t)
	rec, err := RecordVerification(root, "test-goal", LevelL2, "verify")
	if err != nil {
		t.Fatal(err)
	}
	// Amend the commit: same content, new commit hash.
	cmd := exec.Command("git", "-C", root, "commit", "--amend", "-q", "--no-edit")
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.test",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.test")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("amend: %v\n%s", err, out)
	}
	state, _, err := ComputeVerificationState(root, "test-goal", rec)
	if err != nil {
		t.Fatal(err)
	}
	if state != StateVerified {
		t.Fatalf("state = %s after amend, want verified", state)
	}
}

func TestVerificationDetectsContentDrift(t *testing.T) {
	root := setupVerificationRepo(t)
	if _, err := RecordVerification(root, "test-goal", LevelL2, "verify"); err != nil {
		t.Fatal(err)
	}
	rec, _ := LoadVerification(root, "test-goal")
	commitFile(t, root, "internal/app/main.go", "package app\n\nfunc Run() { println(1) }\n")
	state, changed, err := ComputeVerificationState(root, "test-goal", rec)
	if err != nil {
		t.Fatal(err)
	}
	if state != StateStale {
		t.Fatalf("state = %s, want stale", state)
	}
	if len(changed) == 0 || !strings.Contains(strings.Join(changed, ","), "internal/app/main.go") {
		t.Fatalf("changed = %v, want internal/app/main.go", changed)
	}
}

func TestVerificationDetectsSpecDrift(t *testing.T) {
	root := setupVerificationRepo(t)
	if _, err := RecordVerification(root, "test-goal", LevelL2, "verify"); err != nil {
		t.Fatal(err)
	}
	rec, _ := LoadVerification(root, "test-goal")
	commitFile(t, root, "goals/test-goal/plan.md", "# Plan\n\n- [x] done\n- [ ] new scope\n")
	state, _, err := ComputeVerificationState(root, "test-goal", rec)
	if err != nil {
		t.Fatal(err)
	}
	if state != StateStaleSpec {
		t.Fatalf("state = %s, want stale_spec", state)
	}
}

func TestReverifyRefusesChangedContent(t *testing.T) {
	root := setupVerificationRepo(t)
	if _, err := RecordVerification(root, "test-goal", LevelL2, "verify"); err != nil {
		t.Fatal(err)
	}
	commitFile(t, root, "internal/app/main.go", "package app\n\nfunc Run() { println(2) }\n")
	if _, err := Reverify(root, "test-goal"); err == nil {
		t.Fatal("expected re-anchor to be refused after content change")
	}
}

func TestReverifyAnchorsUnchangedContent(t *testing.T) {
	root := setupVerificationRepo(t)
	if _, err := RecordVerification(root, "test-goal", LevelL2, "verify"); err != nil {
		t.Fatal(err)
	}
	rec, err := Reverify(root, "test-goal")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Method != "reanchor" {
		t.Fatalf("method = %s, want reanchor", rec.Method)
	}
	if rec.PreviousHash == "" {
		t.Fatal("expected a receipt chain hash")
	}
}

func TestRecordVerificationBindsGoalPackageWhenNoExternalPaths(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "goals", "no-paths")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "goal.md"), []byte("# Goal: No paths\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec, err := RecordVerification(root, "no-paths", LevelL1, "evidence")
	if err != nil {
		t.Fatalf("internal-only goal must bind the package: %v", err)
	}
	found := false
	for _, p := range rec.Subject.Paths {
		if p.Path == "goals/no-paths/goal.md" {
			found = true
		}
	}
	if !found {
		t.Fatalf("subject does not bind goal.md: %+v", rec.Subject.Paths)
	}
	state, _, err := ComputeVerificationState(root, "no-paths", rec)
	if err != nil || state != StateVerified {
		t.Fatalf("state=%s err=%v, want verified", state, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "goal.md"), []byte("# Goal: No paths\n\nchanged\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if state, _, err := ComputeVerificationState(root, "no-paths", rec); err != nil || state != StateStaleSpec {
		t.Fatalf("state=%s err=%v, want stale_spec after edit", state, err)
	}
}

func TestRecordVerificationRefusesMissingGoalPackage(t *testing.T) {
	root := t.TempDir()
	if _, err := RecordVerification(root, "missing", LevelL1, "evidence"); err == nil {
		t.Fatal("expected an error when the goal package does not exist")
	}
}

func TestSubjectIgnoresGoalArtifacts(t *testing.T) {
	root := setupVerificationRepo(t)
	subj, err := HashSubject(root, []string{"goals/test-goal"})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range subj.Paths {
		for _, artifact := range []string{"audit-receipt.json", "certification.json", "verification.json", "defect-dossier.json"} {
			if strings.Contains(p.Path, artifact) {
				t.Fatalf("subject includes goal artifact %q", p.Path)
			}
		}
	}
}

func TestSubjectIgnoresReleaseNotes(t *testing.T) {
	root := setupVerificationRepo(t)
	for _, rel := range []string{"README.md", "CHANGELOG.md", "project.jsonc"} {
		commitFile(t, root, rel, "v1\n")
	}
	paths := []string{"internal/app/main.go", "README.md", "CHANGELOG.md", "project.jsonc"}
	first, err := HashSubject(root, paths)
	if err != nil {
		t.Fatal(err)
	}
	commitFile(t, root, "README.md", "v2 with new notes\n")
	second, err := HashSubject(root, paths)
	if err != nil {
		t.Fatal(err)
	}
	if first.Hash != second.Hash {
		t.Fatalf("release notes changed the subject hash: %s -> %s", first.Hash, second.Hash)
	}
}

func TestRebindSharedPathPolicy(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"go.mod", true},
		{"go.sum", true},
		{"go.work", true},
		{"go.work.sum", true},
		{"./go.mod", true},
		{"README.md", true},
		{"CHANGELOG.md", true},
		{"project.jsonc", true},
		{"internal/release/CHANGELOG.md", true},
		{"docs/reference.md", true},
		{"html-docs/guide.md", true},
		{"goals/README.md", true},
		{"goals/GOALS_LOG.md", true},
		{"internal/app/main.go", false},
		{"cmd/sila/goals_actions.go", false},
		{"docs/helper.go", false},
		{"AGENTS.md", false},
		{"CLAUDE.md", false},
		{"GEMINI.md", false},
		{".cursor/rules/core.mdc", false},
		{"goals/test-goal/goal.md", false},
		{"goals/test-goal/facts.md", false},
		{"goals/test-goal/plan.md", false},
		{"goals/test-goal/evidence.md", false},
		{"subpkg/go.mod", false},
		{"", false},
		{".", false},
	}
	for _, tc := range cases {
		if got := IsSharedRebindablePath(tc.path); got != tc.want {
			t.Errorf("IsSharedRebindablePath(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestRebindSharedFilesPositive(t *testing.T) {
	root := setupVerificationRepo(t)
	commitFile(t, root, "go.sum", "example.test/dep v1.0.0 h1:abc=\n")
	orig, err := RecordVerification(root, "test-goal", LevelL3, "audit")
	if err != nil {
		t.Fatal(err)
	}
	commitFile(t, root, "go.mod", "module example.test\n\ngo 1.27\n\n// bump\n")
	commitFile(t, root, "go.sum", "example.test/dep v1.0.1 h1:def=\n")

	state, changed, err := ComputeVerificationState(root, "test-goal", orig)
	if err != nil {
		t.Fatal(err)
	}
	if state != StateStale {
		t.Fatalf("state before rebind = %s, want stale", state)
	}
	if len(changed) != 2 {
		t.Fatalf("changed = %v, want [go.mod go.sum]", changed)
	}

	// Dry-run preview must succeed without touching verification.json on disk.
	beforeBytes, err := os.ReadFile(VerificationPath(root, "test-goal"))
	if err != nil {
		t.Fatal(err)
	}
	previewRec, previewChanged, err := PreviewRebindSharedFiles(root, "test-goal")
	if err != nil {
		t.Fatalf("PreviewRebindSharedFiles: %v", err)
	}
	if previewRec.Method != "rebind_shared" || previewRec.Level != LevelL3 || len(previewChanged) != 2 {
		t.Fatalf("unexpected preview: rec=%+v changed=%v", previewRec, previewChanged)
	}
	afterPreviewBytes, err := os.ReadFile(VerificationPath(root, "test-goal"))
	if err != nil {
		t.Fatal(err)
	}
	if string(beforeBytes) != string(afterPreviewBytes) {
		t.Fatal("PreviewRebindSharedFiles modified verification.json on disk")
	}

	rebound, err := RebindSharedFiles(root, "test-goal")
	if err != nil {
		t.Fatalf("RebindSharedFiles: %v", err)
	}
	if rebound.Method != "rebind_shared" {
		t.Fatalf("method = %q, want rebind_shared", rebound.Method)
	}
	if rebound.Level != LevelL3 {
		t.Fatalf("level = %q, want L3", rebound.Level)
	}
	if rebound.Outcome != orig.Outcome {
		t.Fatalf("outcome = %q, want %q", rebound.Outcome, orig.Outcome)
	}
	if rebound.PreviousHash == "" {
		t.Fatal("expected previous hash chain to be populated")
	}
	if rebound.Subject.Hash == orig.Subject.Hash {
		t.Fatal("expected subject hash to update to current HEAD")
	}

	reloaded, err := LoadVerification(root, "test-goal")
	if err != nil {
		t.Fatal(err)
	}
	afterState, afterChanged, err := ComputeVerificationState(root, "test-goal", reloaded)
	if err != nil {
		t.Fatal(err)
	}
	if afterState != StateVerified || len(afterChanged) != 0 {
		t.Fatalf("after rebind: state=%s changed=%v, want verified with no drift", afterState, afterChanged)
	}
}

func TestRebindSharedFilesNegative(t *testing.T) {
	t.Run("mixed_go_mod_and_source_rejected", func(t *testing.T) {
		root := setupVerificationRepo(t)
		if _, err := RecordVerification(root, "test-goal", LevelL3, "audit"); err != nil {
			t.Fatal(err)
		}
		beforeBytes, err := os.ReadFile(VerificationPath(root, "test-goal"))
		if err != nil {
			t.Fatal(err)
		}
		commitFile(t, root, "go.mod", "module example.test\n\ngo 1.27\n// dep bump\n")
		commitFile(t, root, "internal/app/main.go", "package app\n\nfunc Run() { println(42) }\n")

		if _, err := RebindSharedFiles(root, "test-goal"); err == nil {
			t.Fatal("expected RebindSharedFiles to reject mixed shared + Go source drift")
		} else if !strings.Contains(err.Error(), "internal/app/main.go") {
			t.Fatalf("error should name non-shared path internal/app/main.go, got: %v", err)
		}
		afterBytes, err := os.ReadFile(VerificationPath(root, "test-goal"))
		if err != nil {
			t.Fatal(err)
		}
		if string(beforeBytes) != string(afterBytes) {
			t.Fatal("verification.json was mutated on rejected mixed-drift rebind")
		}
	})

	t.Run("stale_spec_rejected", func(t *testing.T) {
		root := setupVerificationRepo(t)
		if _, err := RecordVerification(root, "test-goal", LevelL3, "audit"); err != nil {
			t.Fatal(err)
		}
		beforeBytes, err := os.ReadFile(VerificationPath(root, "test-goal"))
		if err != nil {
			t.Fatal(err)
		}
		commitFile(t, root, "go.mod", "module example.test\n\ngo 1.27\n// dep bump\n")
		commitFile(t, root, "goals/test-goal/goal.md", "# Goal: Test\n\n- **Files To Touch**: internal/app/main.go, go.mod\n\nExpanded scope.\n")

		if _, err := RebindSharedFiles(root, "test-goal"); err == nil {
			t.Fatal("expected RebindSharedFiles to reject stale_spec")
		} else if !strings.Contains(err.Error(), StateStaleSpec) {
			t.Fatalf("error should mention stale_spec, got: %v", err)
		}
		afterBytes, err := os.ReadFile(VerificationPath(root, "test-goal"))
		if err != nil {
			t.Fatal(err)
		}
		if string(beforeBytes) != string(afterBytes) {
			t.Fatal("verification.json was mutated on rejected stale_spec rebind")
		}
	})

	t.Run("unchanged_content_rejected", func(t *testing.T) {
		root := setupVerificationRepo(t)
		if _, err := RecordVerification(root, "test-goal", LevelL2, "verify"); err != nil {
			t.Fatal(err)
		}
		if _, err := RebindSharedFiles(root, "test-goal"); err == nil {
			t.Fatal("expected RebindSharedFiles to reject unchanged content")
		}
	})

	t.Run("unbound_goal_rejected", func(t *testing.T) {
		root := setupVerificationRepo(t)
		if _, err := RebindSharedFiles(root, "test-goal"); err == nil {
			t.Fatal("expected RebindSharedFiles to reject unbound goal")
		}
	})

	t.Run("agent_rules_not_rebindable", func(t *testing.T) {
		root := setupVerificationRepo(t)
		commitFile(t, root, "AGENTS.md", "# Rules v1\n")
		commitFile(t, root, "goals/test-goal/goal.md", "# Goal: Test\n\n- **Files To Touch**: AGENTS.md, go.mod\n")
		if _, err := RecordVerification(root, "test-goal", LevelL2, "verify"); err != nil {
			t.Fatal(err)
		}
		beforeBytes, err := os.ReadFile(VerificationPath(root, "test-goal"))
		if err != nil {
			t.Fatal(err)
		}
		commitFile(t, root, "AGENTS.md", "# Rules v2\n")
		if _, err := RebindSharedFiles(root, "test-goal"); err == nil {
			t.Fatal("expected RebindSharedFiles to reject AGENTS.md drift")
		}
		afterBytes, err := os.ReadFile(VerificationPath(root, "test-goal"))
		if err != nil {
			t.Fatal(err)
		}
		if string(beforeBytes) != string(afterBytes) {
			t.Fatal("verification.json was mutated on rejected AGENTS.md rebind")
		}
	})
}

func TestInternalOnlyGoalRemainsVerifiedAfterPinPointCommit(t *testing.T) {
	root := t.TempDir()
	slug := "internal-meta-goal"
	goalDir := filepath.Join(root, "goals", slug)
	if err := os.MkdirAll(goalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"goals/" + slug + "/goal.md":  "# Goal: Internal Meta Goal\n\n## Files to Touch\n- goals/" + slug + "/facts.md\n",
		"goals/" + slug + "/facts.md": "# Facts\n\n## Observed Defect\nPinpoints must not self-stale.\n\n```markdown\n## Git Pin Points\n- goal created: `0000000`\n```\n\n## Appendix\nTrailing normative note.\n",
		"goals/" + slug + "/plan.md":  "# Plan\n\n- [x] Done\n",
	}
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	evPath := filepath.Join(root, "facts-result.json")
	if err := os.WriteFile(evPath, []byte(`{"facts":[{"id":"f1","fact":"ok","automatedVerification":true,"passed":true}]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	gitRun := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.test",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.test")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	gitRun("init", "-q")
	gitRun("add", ".")
	gitRun("commit", "-q", "-m", "feat: add meta goal (goals/"+slug+"/goal.md)")

	// Certify writes ## Git Pin Points into facts.md on disk and binds verification.json.
	if _, err := CertifyGoal(root, slug, evPath, "reviewer", "verified"); err != nil {
		t.Fatalf("CertifyGoal: %v", err)
	}
	rec, err := LoadVerification(root, slug)
	if err != nil || rec == nil {
		t.Fatalf("LoadVerification: rec=%v err=%v", rec, err)
	}

	// Before Commit 2 (facts.md has pinpoints on disk, HEAD does not): must be verified.
	state, changed, err := ComputeVerificationState(root, slug, rec)
	if err != nil {
		t.Fatal(err)
	}
	if state != StateVerified || len(changed) != 0 {
		t.Fatalf("before Commit 2: state=%s changed=%v, want verified", state, changed)
	}

	// Commit 2 commits facts.md (with ## Git Pin Points), certification.json, verification.json, goals/README.md.
	gitRun("add", ".")
	gitRun("commit", "-q", "-m", "docs(goals): certify and sync goal registry for "+slug)

	// After Commit 2 (HEAD:facts.md now contains ## Git Pin Points): must STILL be verified.
	state, changed, err = ComputeVerificationState(root, slug, rec)
	if err != nil {
		t.Fatal(err)
	}
	if state != StateVerified || len(changed) != 0 {
		t.Fatalf("after Commit 2: state=%s changed=%v, want verified", state, changed)
	}
}

func TestSpecEditOutsidePinPointsInvalidatesSpecHash(t *testing.T) {
	root := t.TempDir()
	slug := "spec-edit-check"
	goalDir := filepath.Join(root, "goals", slug)
	if err := os.MkdirAll(goalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	origFacts := "# Facts\n\n## Observed Defect\nOriginal invariant.\n\n## Git Pin Points\n- goal created: `abc1234`\n\n## Appendix\nNormative tail.\n"
	if err := os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte("# Goal: Spec Edit Check\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goalDir, "facts.md"), []byte(origFacts), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goalDir, "plan.md"), []byte("# Plan\n\n- [x] Done\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	rec, err := RecordVerification(root, slug, LevelL1, "evidence")
	if err != nil {
		t.Fatalf("RecordVerification: %v", err)
	}
	if state, _, err := ComputeVerificationState(root, slug, rec); err != nil || state != StateVerified {
		t.Fatalf("initial state=%s err=%v, want verified", state, err)
	}

	// Editing a pinpoint SHA alone must NOT invalidate SpecHash.
	if err := UpsertGitPinPoints(filepath.Join(goalDir, "facts.md"), GitPinPoints{LastVerified: "feed999"}); err != nil {
		t.Fatalf("UpsertGitPinPoints: %v", err)
	}
	if state, changed, err := ComputeVerificationState(root, slug, rec); err != nil || state != StateVerified {
		t.Fatalf("after pinpoint update: state=%s changed=%v err=%v, want verified", state, changed, err)
	}

	// Editing prose under ## Observed Defect MUST flip state to StateStaleSpec.
	editedObserved := strings.Replace(origFacts, "Original invariant.", "Tampered invariant.", 1)
	if err := os.WriteFile(filepath.Join(goalDir, "facts.md"), []byte(editedObserved), 0o644); err != nil {
		t.Fatal(err)
	}
	if state, _, err := ComputeVerificationState(root, slug, rec); err != nil || state != StateStaleSpec {
		t.Fatalf("after editing Observed Defect: state=%s err=%v, want stale_spec", state, err)
	}

	// Editing trailing ## Appendix after ## Git Pin Points MUST also flip state to StateStaleSpec.
	editedAppendix := strings.Replace(origFacts, "Normative tail.", "Altered tail.", 1)
	if err := os.WriteFile(filepath.Join(goalDir, "facts.md"), []byte(editedAppendix), 0o644); err != nil {
		t.Fatal(err)
	}
	if state, _, err := ComputeVerificationState(root, slug, rec); err != nil || state != StateStaleSpec {
		t.Fatalf("after editing Appendix: state=%s err=%v, want stale_spec", state, err)
	}
}
