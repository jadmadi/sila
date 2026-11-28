package goals

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestClassifyLegacyStates(t *testing.T) {
	root := t.TempDir()
	mk := func(slug string, files map[string]string) {
		dir := filepath.Join(root, "goals", slug)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, body := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	mk("audit-only", map[string]string{"goal.md": "# Goal\n", "audit-receipt.json": "{}"})
	mk("cert-only", map[string]string{"goal.md": "# Goal\n", "certification.json": "{}"})
	mk("empty", map[string]string{"goal.md": "# Goal\n"})

	cases := map[string]string{
		"audit-only": ReconcileLegacyAudit,
		"cert-only":  ReconcileLegacyCert,
		"empty":      ReconcileUnbound,
	}
	for slug, want := range cases {
		if got := ClassifyGoalVerification(root, slug); got.State != want {
			t.Errorf("%s: state = %s, want %s", slug, got.State, want)
		}
	}
}

func TestReverifyAllRefusesUnverifiedGoals(t *testing.T) {
	root := setupVerificationRepo(t)
	other := filepath.Join(root, "goals", "other-goal")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"goal.md":  "# Goal: Other\n\n- **Files To Touch**: internal/app/other.go\n",
		"facts.md": "# Facts\n",
		"plan.md":  "# Plan\n\n- [x] done\n",
	} {
		if err := os.WriteFile(filepath.Join(other, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	commitFile(t, root, "internal/app/other.go", "package app\n\nfunc Other() {}\n")
	cmd := exec.Command("git", "-C", root, "commit", "--allow-empty", "-q", "-m",
		"feat: implement both goals (goals/test-goal/goal.md) (goals/other-goal/goal.md)")
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.test",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.test")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, out)
	}

	if _, err := RecordVerification(root, "test-goal", LevelL2, "verify"); err != nil {
		t.Fatal(err)
	}

	rep, err := ReverifyAll(root)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Total != 2 || rep.Reanchored != 1 || rep.Refused != 1 {
		t.Fatalf("report = %+v, want total 2, reanchored 1, refused 1", rep)
	}
	for _, out := range rep.Goals {
		switch out.Slug {
		case "test-goal":
			if !out.Reanchored {
				t.Errorf("test-goal should be re-anchored: %+v", out)
			}
		case "other-goal":
			if out.Reanchored || out.State != "refused" {
				t.Errorf("other-goal should be refused: %+v", out)
			}
		}
	}
}

func TestSelectStaleAuditCandidatesIsBoundedAndResumable(t *testing.T) {
	root := setupVerificationRepo(t)
	legacy := filepath.Join(root, "goals", "legacy-goal")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"goal.md":            "# Goal: Legacy\n\n- **Files To Touch**: internal/app/legacy.go\n",
		"facts.md":           "# Facts\n",
		"plan.md":            "# Plan\n\n- [x] done\n",
		"audit-receipt.json": "{}",
	} {
		if err := os.WriteFile(filepath.Join(legacy, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	commitFile(t, root, "internal/app/legacy.go", "package app\n\nfunc Legacy() {}\n")
	cmd := exec.Command("git", "-C", root, "commit", "--allow-empty", "-q", "-m",
		"feat: add legacy goal (goals/legacy-goal/goal.md) (goals/test-goal/goal.md)")
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.test",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.test")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, out)
	}

	if _, err := RecordVerification(root, "test-goal", LevelL2, "verify"); err != nil {
		t.Fatal(err)
	}
	commitFile(t, root, "internal/app/main.go", "package app\n\nfunc Run() { println(7) }\n")

	first, err := SelectStaleAuditCandidates(root, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 1 || first[0].Slug != "test-goal" || first[0].State != StateStale {
		t.Fatalf("first batch = %+v, want the single changed goal", first)
	}
	unbounded, err := SelectStaleAuditCandidates(root, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(unbounded) != 2 {
		t.Fatalf("batch = %+v, want changed goal plus legacy audit", unbounded)
	}

	if _, err := RecordAuditOutcome(root, "test-goal", AuditStateInconclusive, "harness could not run"); err != nil {
		t.Fatal(err)
	}
	resumed, err := SelectStaleAuditCandidates(root, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(resumed) != 1 || resumed[0].Slug != "legacy-goal" {
		t.Fatalf("resumed batch = %+v, want only the untouched legacy goal", resumed)
	}
	if _, err := RecordAuditOutcome(root, "legacy-goal", AuditStatePassed, ""); err != nil {
		t.Fatal(err)
	}
	done, err := SelectStaleAuditCandidates(root, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(done) != 0 {
		t.Fatalf("batch = %+v, want an empty queue", done)
	}
}

func TestClassifyContentStates(t *testing.T) {
	root := setupVerificationRepo(t)
	if _, err := RecordVerification(root, "test-goal", LevelL2, "verify"); err != nil {
		t.Fatal(err)
	}
	if got := ClassifyGoalVerification(root, "test-goal"); got.State != StateVerified {
		t.Fatalf("state = %s, want verified", got.State)
	}

	commitFile(t, root, "internal/app/main.go", "package app\n\nfunc Run() { println(9) }\n")
	if got := ClassifyGoalVerification(root, "test-goal"); got.State != StateStale {
		t.Fatalf("state = %s, want stale", got.State)
	}

	commitFile(t, root, "goals/test-goal/plan.md", "# Plan\n\n- [x] done\n- [ ] extra\n")
	if got := ClassifyGoalVerification(root, "test-goal"); got.State != StateStaleSpec {
		t.Fatalf("state = %s, want stale_spec", got.State)
	}
}

func TestRequireFilesToTouch(t *testing.T) {
	if err := RequireFilesToTouch("with-files", []string{"internal/app/main.go"}); err != nil {
		t.Fatalf("declared files should pass: %v", err)
	}
	err := RequireFilesToTouch("no-files", nil)
	if err == nil {
		t.Fatal("expected the authoring guard to reject a goal without Files To Touch")
	}
	if !strings.Contains(err.Error(), "Files To Touch") || !strings.Contains(err.Error(), "--files") {
		t.Fatalf("error should name Files To Touch and the flag: %v", err)
	}
}

func TestDefaultContractTestPaths(t *testing.T) {
	root := setupVerificationRepo(t)
	commitFile(t, root, "internal/app/main_test.go", "package app\n\nimport \"testing\"\n\nfunc TestRun(t *testing.T) {}\n")

	paths, err := DefaultContractTestPaths(root, "test-goal")
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 0 {
		t.Fatalf("main.go is not a test path, got %v", paths)
	}

	goalPath := filepath.Join(root, "goals", "test-goal", "goal.md")
	if err := os.WriteFile(goalPath, []byte("# Goal: Test\n\n- **Files To Touch**: internal/app, go.mod\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	paths, err = DefaultContractTestPaths(root, "test-goal")
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 1 || paths[0] != "internal/app" {
		t.Fatalf("expected the test-bearing directory, got %v", paths)
	}
}

func TestContractBindsCommandAndTests(t *testing.T) {
	root := setupVerificationRepo(t)
	testPath := filepath.Join(root, "internal", "app", "main_test.go")
	if err := os.WriteFile(testPath, []byte("package app\n\nimport \"testing\"\n\nfunc TestRun(t *testing.T) {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	contract, err := CreateVerificationContract(root, "go test ./internal/app/", 0, 0, 0, []string{"internal/app/main_test.go"})
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveContract(root, "test-goal", contract); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadContract(root, "test-goal")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Command != contract.Command || loaded.ContractHash != contract.ContractHash {
		t.Fatalf("loaded contract drifted: %+v", loaded)
	}
	if err := VerifyContractIntegrity(root, loaded); err != nil {
		t.Fatalf("fresh contract should verify: %v", err)
	}
	if err := os.WriteFile(testPath, []byte("package app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifyContractIntegrity(root, loaded); err == nil {
		t.Fatal("expected tamper detection after the bound test changed")
	}
}

func TestDeclaredTouchPathsReadsSectionForm(t *testing.T) {
	root := setupVerificationRepo(t)
	goalPath := filepath.Join(root, "goals", "test-goal", "goal.md")
	body := "# Goal: Test\n\n## Files to Touch\n- internal/app/main.go\n- internal/app/extra.go\n"
	if err := os.WriteFile(goalPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	paths, err := DeclaredTouchPaths(root, "test-goal")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"internal/app/extra.go", "internal/app/main.go"}
	if len(paths) != len(want) || paths[0] != want[0] || paths[1] != want[1] {
		t.Fatalf("paths = %v, want %v", paths, want)
	}
}

func TestStaleByReasonClassification(t *testing.T) {
	cases := []struct {
		name  string
		paths []string
		want  string
	}{
		{"empty_spec", nil, "spec"},
		{"go_mod_only", []string{"go.mod"}, "dependency"},
		{"dep_manifests", []string{"go.mod", "go.sum", "go.work", "go.work.sum"}, "dependency"},
		{"docs_ref", []string{"docs/reference.md"}, "docs"},
		{"docs_and_changelog", []string{"docs/guide.md", "CHANGELOG.md", "internal/release/CHANGELOG.md"}, "docs"},
		{"agent_rules_root", []string{"AGENTS.md", "CLAUDE.md", "GEMINI.md"}, "agent_rules"},
		{"agent_rules_cursor", []string{".cursor/rules/go.mdc"}, "agent_rules"},
		{"shared_mix_dep_docs", []string{"go.mod", "docs/reference.md"}, "shared_surface"},
		{"shared_mix_all", []string{"go.sum", "docs/reference.md", "AGENTS.md"}, "shared_surface"},
		{"cli_surface_only", []string{"cmd/sila/goals_actions.go"}, "cli_surface"},
		{"cli_surface_with_dep", []string{"go.mod", "cmd/sila/goals_render.go"}, "cli_surface"},
		{"goals_engine_only", []string{"internal/goals/verification.go"}, "goals_engine"},
		{"goals_engine_with_dep", []string{"go.mod", "internal/goals/goals.go"}, "goals_engine"},
		{"other_source", []string{"internal/store/store.go"}, "source"},
		{"mixed_dep_and_source", []string{"go.mod", "internal/foo/bar.go"}, "source"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClassifyStaleReason(tc.paths); got != tc.want {
				t.Errorf("ClassifyStaleReason(%v) = %q, want %q", tc.paths, got, tc.want)
			}
		})
	}
}

func TestStaleByReasonAuditInvariant(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGit := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.test",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.test")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	// Base repo files
	write("go.mod", "module example.test\n\ngo 1.27\n")
	write("docs/reference.md", "# Ref v1\n")
	write("AGENTS.md", "# Agents v1\n")
	write("cmd/sila/main.go", "package main\n")
	write("internal/goals/sample.go", "package goals\n")
	write("internal/foo/bar.go", "package foo\n")
	write("internal/ok/ok.go", "package ok\n")

	type goalSpec struct {
		slug  string
		files string
	}
	specs := []goalSpec{
		{"g-dep", "internal/ok/ok.go"},
		{"g-docs", "docs/reference.md"},
		{"g-agent", "AGENTS.md"},
		{"g-shared", "docs/reference.md, AGENTS.md"},
		{"g-cli", "cmd/sila/main.go"},
		{"g-engine", "internal/goals/sample.go"},
		{"g-source", "internal/foo/bar.go"},
		{"g-spec", "internal/ok/ok.go"},
	}
	var refs []string
	for _, s := range specs {
		write("goals/"+s.slug+"/goal.md", "# Goal: "+s.slug+"\n\n- **Files To Touch**: "+s.files+"\n")
		write("goals/"+s.slug+"/facts.md", "# Facts\n")
		write("goals/"+s.slug+"/plan.md", "# Plan\n\n- [x] done\n")
		refs = append(refs, "(goals/"+s.slug+"/goal.md)")
	}
	runGit("init", "-q")
	runGit("add", ".")
	runGit("commit", "-q", "-m", "feat: ship goals "+strings.Join(refs, " "))

	// Bind all goals cleanly at initial HEAD.
	for _, s := range specs {
		if _, err := RecordVerification(root, s.slug, LevelL3, "audit"); err != nil {
			t.Fatalf("record %s: %v", s.slug, err)
		}
	}
	// Drift specific files to populate distinct reason buckets.
	commitFile(t, root, "docs/reference.md", "# Ref v2\n")
	commitFile(t, root, "AGENTS.md", "# Agents v2\n")
	commitFile(t, root, "cmd/sila/main.go", "package main\n// changed\n")
	commitFile(t, root, "internal/goals/sample.go", "package goals\n// changed\n")
	commitFile(t, root, "internal/foo/bar.go", "package foo\n// changed\n")
	// Spec drift on g-spec.
	commitFile(t, root, "goals/g-spec/plan.md", "# Plan\n\n- [x] done\n- [x] amended\n")
	// Re-bind g-docs, g-agent, g-shared, g-cli, g-engine, g-source? No — keep g-dep
	// drifting ONLY on go.mod by bumping go.mod AFTER re-recording g-docs..g-source?
	// Even cleaner: g-dep drifts on go.mod ONLY if we record g-docs/g-agent/etc after go.mod!
	// Let's re-record g-docs..g-source BEFORE their drifts? Wait: go.mod hasn't changed yet!
	// So right now: g-docs=docs, g-agent=agent_rules, g-shared=shared_surface,
	// g-cli=cli_surface, g-engine=goals_engine, g-source=source, g-spec=spec, g-dep=verified!
	// Now also add a second goal g-dep-only whose go.mod drifts? If we bump go.mod,
	// g-docs would become shared_surface! So test g-dep separately or check all buckets.
	// Wait: let's check both! First verify the 7 buckets before go.mod bump:
	res, err := ScanGoals(root)
	if err != nil {
		t.Fatal(err)
	}
	wantReasons := map[string]string{
		"g-dep":    "",
		"g-docs":   "docs",
		"g-agent":  "agent_rules",
		"g-shared": "shared_surface",
		"g-cli":    "cli_surface",
		"g-engine": "goals_engine",
		"g-source": "source",
		"g-spec":   "spec",
	}
	for _, g := range res.Goals {
		if want, ok := wantReasons[g.Slug]; ok && g.StaleReason != want {
			t.Errorf("%s: StaleReason = %q, want %q (status=%s)", g.Slug, g.StaleReason, want, g.VerificationStatus)
		}
	}
	sum := 0
	for _, n := range res.StaleByReason {
		sum += n
	}
	if res.StaleCount != 7 || sum != res.StaleCount {
		t.Fatalf("stale_count=%d sum(stale_by_reason)=%d map=%v", res.StaleCount, sum, res.StaleByReason)
	}

	// Now bump go.mod so g-dep transitions to dependency stale_reason and invariant still holds.
	commitFile(t, root, "go.mod", "module example.test\n\ngo 1.27\n// bump\n")
	res2, err := ScanGoals(root)
	if err != nil {
		t.Fatal(err)
	}
	sum2 := 0
	for _, n := range res2.StaleByReason {
		sum2 += n
	}
	if res2.StaleCount != 8 || sum2 != res2.StaleCount {
		t.Fatalf("after go.mod bump: stale_count=%d sum=%d map=%v", res2.StaleCount, sum2, res2.StaleByReason)
	}
	if res2.StaleByReason["dependency"] != 1 {
		t.Fatalf("expected dependency=1, got %v", res2.StaleByReason)
	}

	// Verify JSON payload includes stale_by_reason and per-goal stale_reason.
	raw, err := json.Marshal(res2)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"stale_by_reason"`) || !strings.Contains(string(raw), `"stale_reason":"dependency"`) {
		t.Fatalf("JSON missing stale_by_reason or stale_reason: %s", raw)
	}

	// FilterByTier must preserve the invariant.
	filtered := res2.FilterByTier("roadmap")
	fSum := 0
	for _, n := range filtered.StaleByReason {
		fSum += n
	}
	if filtered.StaleCount != fSum || fSum != 8 {
		t.Fatalf("FilterByTier broken: stale_count=%d sum=%d map=%v", filtered.StaleCount, fSum, filtered.StaleByReason)
	}
}

func TestRebindSharedFilesAll(t *testing.T) {
	root := setupVerificationRepo(t)
	mkGoal := func(slug, files string) {
		dir := filepath.Join(root, "goals", slug)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, body := range map[string]string{
			"goal.md":  "# Goal: " + slug + "\n\n- **Files To Touch**: " + files + "\n",
			"facts.md": "# Facts\n",
			"plan.md":  "# Plan\n\n- [x] done\n",
		} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	mkGoal("source-drift", "internal/app/other.go")
	mkGoal("spec-drift", "internal/app/spec.go")
	mkGoal("unbound-goal", "internal/app/unbound.go")
	commitFile(t, root, "internal/app/other.go", "package app\n\nfunc Other() {}\n")
	commitFile(t, root, "internal/app/spec.go", "package app\n\nfunc Spec() {}\n")
	commitFile(t, root, "internal/app/unbound.go", "package app\n\nfunc Unbound() {}\n")
	cmd := exec.Command("git", "-C", root, "add", "goals")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}
	cmd = exec.Command("git", "-C", root, "commit", "-q", "-m",
		"feat: implement goals (goals/test-goal/goal.md) (goals/source-drift/goal.md) (goals/spec-drift/goal.md) (goals/unbound-goal/goal.md)")
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.test",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.test")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, out)
	}

	for _, slug := range []string{"test-goal", "source-drift", "spec-drift"} {
		if _, err := RecordVerification(root, slug, LevelL3, "audit"); err != nil {
			t.Fatal(err)
		}
	}

	// Drift go.mod for all, plus source for source-drift and spec for spec-drift.
	commitFile(t, root, "go.mod", "module example.test\n\ngo 1.27\n// shared bump\n")
	commitFile(t, root, "internal/app/other.go", "package app\n\nfunc Other() { println(1) }\n")
	commitFile(t, root, "goals/spec-drift/plan.md", "# Plan\n\n- [x] done\n- [x] edited\n")

	// Dry-run reports 1 would_rebind and mutates nothing.
	beforeTestGoal, _ := os.ReadFile(VerificationPath(root, "test-goal"))
	beforeSource, _ := os.ReadFile(VerificationPath(root, "source-drift"))
	beforeSpec, _ := os.ReadFile(VerificationPath(root, "spec-drift"))

	dryRep, err := RebindSharedFilesAllDryRun(root)
	if err != nil {
		t.Fatalf("RebindSharedFilesAllDryRun: %v", err)
	}
	if dryRep.Total != 4 || dryRep.Reanchored != 1 || dryRep.Refused != 3 {
		t.Fatalf("dry-run report = %+v, want total 4, reanchored(would_rebind) 1, refused 3", dryRep)
	}
	if got, _ := os.ReadFile(VerificationPath(root, "test-goal")); string(got) != string(beforeTestGoal) {
		t.Fatal("dry-run mutated test-goal verification.json")
	}

	// Real pass rebinds ONLY test-goal and leaves source-drift/spec-drift untouched.
	rep, err := RebindSharedFilesAll(root)
	if err != nil {
		t.Fatalf("RebindSharedFilesAll: %v", err)
	}
	if rep.Total != 4 || rep.Reanchored != 1 || rep.Refused != 3 {
		t.Fatalf("report = %+v, want total 4, reanchored 1, refused 3", rep)
	}
	if got, _ := os.ReadFile(VerificationPath(root, "source-drift")); string(got) != string(beforeSource) {
		t.Fatal("source-drift verification.json must not be modified")
	}
	if got, _ := os.ReadFile(VerificationPath(root, "spec-drift")); string(got) != string(beforeSpec) {
		t.Fatal("spec-drift verification.json must not be modified")
	}
	rec, err := LoadVerification(root, "test-goal")
	if err != nil || rec == nil || rec.Method != "rebind_shared" || rec.Level != LevelL3 {
		t.Fatalf("test-goal not cleanly rebound: rec=%+v err=%v", rec, err)
	}
	state, _, err := ComputeVerificationState(root, "test-goal", rec)
	if err != nil || state != StateVerified {
		t.Fatalf("test-goal state=%s err=%v, want verified", state, err)
	}
}
