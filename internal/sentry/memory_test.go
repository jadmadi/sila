package sentry

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/store"
)

func TestParseAttribution(t *testing.T) {
	cases := []struct {
		subject   string
		slug      string
		closure   bool
		docsOnly  bool
		ambiguous bool
	}{
		{"feat: add x (goals/demo/goal.md)", "demo", true, false, false},
		{"fix(scope): add x [goal: demo]", "demo", true, false, false},
		{"feat!: breaking (goals/demo/goal.md)", "demo", true, false, false},
		{"docs: note (goals/demo/goal.md)", "demo", false, true, false},
		{"test: note [goal: demo]", "demo", false, true, false},
		{"chore(goals): register demo", "", false, true, false},
		{"feat: two (goals/a/goal.md) [goal: b]", "", true, false, true},
		{"chore: release", "", true, false, false},
		{"feat: body trailer\n\n[goal: demo]\n", "demo", true, false, false},
		{"# leading comment (goals/other/goal.md)\nfix(gate): ok (goals/demo/goal.md)\n# ------------------------ >8 ------------------------\ndiff --git a/goals/README.md b/goals/README.md\n+(goals/third/goal.md)\n", "demo", true, false, false},
	}
	for _, tc := range cases {
		slug, closure, docs, ambiguous := ParseAttribution(tc.subject)
		if slug != tc.slug || closure != tc.closure || docs != tc.docsOnly || ambiguous != tc.ambiguous {
			t.Fatalf("%q = (%q,%v,%v,%v), want (%q,%v,%v,%v)", tc.subject, slug, closure, docs, ambiguous, tc.slug, tc.closure, tc.docsOnly, tc.ambiguous)
		}
	}
}

func writeMemoryGoal(t *testing.T, repo, slug string) {
	t.Helper()
	dir := filepath.Join(repo, "goals", slug)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "# Goal: " + slug + "\n\n## Files to Touch\n- demo.go\n"
	if err := os.WriteFile(filepath.Join(dir, "goal.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "facts.md"), []byte("# Facts\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plan.md"), []byte("# Plan\n\n- [x] demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCheckMemoryWriteSkipPaths(t *testing.T) {
	repo := t.TempDir()
	res := CheckMemoryWrite(MemoryWriteOptions{RepoRoot: repo, Subject: "feat: x (goals/demo/goal.md)"})
	if res.Status != "skip" || !strings.Contains(res.Detail, "no goals") {
		t.Fatalf("missing goals should skip: %+v", res)
	}
	writeMemoryGoal(t, repo, "demo")
	res = CheckMemoryWrite(MemoryWriteOptions{RepoRoot: repo, Subject: "chore: release"})
	if res.Status != "skip" {
		t.Fatalf("unattributed should skip: %+v", res)
	}
	res = CheckMemoryWrite(MemoryWriteOptions{RepoRoot: repo, Subject: "docs: note (goals/demo/goal.md)"})
	if res.Status != "skip" {
		t.Fatalf("docs should skip: %+v", res)
	}
}

func TestCheckMemoryWriteGroundedMemoPassesAndMissingFails(t *testing.T) {
	repo := t.TempDir()
	writeMemoryGoal(t, repo, "demo")
	dbPath := filepath.Join(t.TempDir(), "memory.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.EnsureProject(repo)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()

	res := CheckMemoryWrite(MemoryWriteOptions{
		RepoRoot: repo,
		Subject:  "feat: demo (goals/demo/goal.md)",
		Staged:   []string{"demo.go"},
		DBPath:   dbPath,
	})
	if res.Status != "fail" || res.Code != "MEMORY_WRITE_MISSING" {
		t.Fatalf("missing write should fail: %+v", res)
	}

	st, err = store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertMemo(p.ID, "demo architecture decision", "tester", repo, []string{"demo.go"}); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	res = CheckMemoryWrite(MemoryWriteOptions{
		RepoRoot: repo,
		Subject:  "feat: demo (goals/demo/goal.md)",
		Staged:   []string{"demo.go"},
		DBPath:   dbPath,
	})
	if res.Status != "pass" || res.Memo != 1 {
		t.Fatalf("grounded write should pass: %+v", res)
	}
}

func TestCheckMemoryWriteWaivers(t *testing.T) {
	repo := t.TempDir()
	writeMemoryGoal(t, repo, "demo")
	for _, args := range [][]string{
		{"init"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test"},
		{"add", "."},
		{"commit", "-m", "feat: demo (goals/demo/goal.md)"},
	} {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	head, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.TrimSpace(string(head))

	writeWaiver := func(body string) {
		dir := filepath.Join(repo, ".sila")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "memory-write-waiver.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	valid := `{"schema":"sila/memory-write-waiver/v1","goal":"demo","reason":"pure refactor with no durable decision","approved_by":"test","expires_commit":"` + sha + `"}`
	writeWaiver(valid)
	res := CheckMemoryWrite(MemoryWriteOptions{RepoRoot: repo, Subject: "feat: demo (goals/demo/goal.md)", Now: time.Now()})
	if res.Status != "pass" || !res.Waived {
		t.Fatalf("valid waiver should pass: %+v", res)
	}

	writeWaiver(strings.Replace(valid, sha, "0000000000000000000000000000000000000000", 1))
	res = CheckMemoryWrite(MemoryWriteOptions{RepoRoot: repo, Subject: "feat: demo (goals/demo/goal.md)"})
	if res.Status != "fail" || res.Code != "MEMORY_WAIVER_EXPIRED" {
		t.Fatalf("expired waiver should fail: %+v", res)
	}

	writeWaiver(`{"schema":"sila/memory-write-waiver/v1","goal":"other","reason":"short","expires_commit":"` + sha + `"}`)
	res = CheckMemoryWrite(MemoryWriteOptions{RepoRoot: repo, Subject: "feat: demo (goals/demo/goal.md)"})
	if res.Status != "fail" || res.Code != "MEMORY_WAIVER_INVALID" {
		t.Fatalf("invalid waiver should fail: %+v", res)
	}
}

func TestCheckMemoryWriteCorruptStoreFailsClosed(t *testing.T) {
	repo := t.TempDir()
	writeMemoryGoal(t, repo, "demo")
	dbPath := filepath.Join(t.TempDir(), "corrupt.db")
	if err := os.WriteFile(dbPath, []byte("not a sqlite database"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := CheckMemoryWrite(MemoryWriteOptions{
		RepoRoot: repo,
		Subject:  "feat: demo (goals/demo/goal.md)",
		Staged:   []string{"demo.go"},
		DBPath:   dbPath,
	})
	if res.Status != "fail" || res.Code != "MEMORY_STORE_UNAVAILABLE" {
		t.Fatalf("corrupt store should fail closed: %+v", res)
	}
}

func TestCheckMemoryWritePreClaimSessionGraceWindow(t *testing.T) {
	repo := t.TempDir()
	writeMemoryGoal(t, repo, "demo")
	dbPath := filepath.Join(t.TempDir(), "grace.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.EnsureProject(repo)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertMemo(p.ID, "grounded memo recorded before claim in same session", "tester", repo, []string{"demo.go"}); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	// Claimed 30 minutes AFTER the memo was written (within 2h PreClaimMemoryGraceWindow)
	claimedAt := time.Now().UTC().Add(30 * time.Minute).Format(time.RFC3339)
	claimPath := filepath.Join(repo, "goals", "demo", "claim.json")
	if err := os.WriteFile(claimPath, []byte(`{"agent":"tester","claimed_at":"`+claimedAt+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	res := CheckMemoryWrite(MemoryWriteOptions{
		RepoRoot: repo,
		Subject:  "feat: demo (goals/demo/goal.md)",
		Staged:   []string{"demo.go"},
		DBPath:   dbPath,
	})
	if res.Status != "pass" {
		t.Fatalf("expected memo written 30m before claim_at to pass within 2h grace window, got: %+v", res)
	}

	// Claimed 3 hours AFTER the memo was written (outside 2h PreClaimMemoryGraceWindow)
	staleClaimedAt := time.Now().UTC().Add(3 * time.Hour).Format(time.RFC3339)
	if err := os.WriteFile(claimPath, []byte(`{"agent":"tester","claimed_at":"`+staleClaimedAt+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	resStale := CheckMemoryWrite(MemoryWriteOptions{
		RepoRoot: repo,
		Subject:  "feat: demo (goals/demo/goal.md)",
		Staged:   []string{"demo.go"},
		DBPath:   dbPath,
	})
	if resStale.Status != "fail" || resStale.Code != "MEMORY_WRITE_MISSING" {
		t.Fatalf("expected memo written 3h before claim_at to fail outside 2h grace window, got: %+v", resStale)
	}
}

func TestCheckMemoryWriteWaiverSchemaHint(t *testing.T) {
	hint := MemoryWaiverSchemaHint("my-goal")
	for _, want := range []string{`"schema":"sila/memory-write-waiver/v1"`, `"goal":"my-goal"`, `"expires_commit":"<HEAD>"`} {
		if !strings.Contains(hint, want) {
			t.Fatalf("MemoryWaiverSchemaHint missing %s: %s", want, hint)
		}
	}
}

func TestCheckMemoryWriteStagedIntersectionRule(t *testing.T) {
	repo := t.TempDir()
	writeMemoryGoal(t, repo, "sila-onboarding")
	if err := os.WriteFile(filepath.Join(repo, "SPEC.md"), []byte("# Spec\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "cmd", "fs-relay"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "cmd", "fs-relay", "serve.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "goals", "README.md"), []byte("# Goals\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(t.TempDir(), "intersection.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.EnsureProject(repo)
	if err != nil {
		t.Fatal(err)
	}
	// Branch A (AC-F1-a): fresh memo grounded to existing files not in the staged closure diff.
	if _, err := st.InsertMemo(p.ID, "Errno travels as a number in error.code.", "opencode", repo, []string{"SPEC.md", "cmd/fs-relay/serve.go"}); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	res := CheckMemoryWrite(MemoryWriteOptions{
		RepoRoot: repo,
		Subject:  "chore: initial commit",
		Staged:   []string{"goals/sila-onboarding/evidence.md", "goals/sila-onboarding/plan.md"},
		DBPath:   dbPath,
	})
	if res.Status != "fail" || res.Code != "MEMORY_WRITE_MISSING" {
		t.Fatalf("expected fail when memo files do not intersect staged diff, got: %+v", res)
	}
	if !strings.Contains(res.Detail, "none is grounded") {
		t.Fatalf("expected the ungrounded-writes rule in diagnostic, got: %q", res.Detail)
	}
	if !strings.Contains(res.Detail, "SPEC.md") {
		t.Fatalf("expected unmatched window file in diagnostic, got: %q", res.Detail)
	}

	// Branch B (AC-F1-b): memo grounded to a staged file passes.
	st, err = store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertMemo(p.ID, "goals/README.md is generated by sila goals.", "opencode", repo, []string{"goals/README.md"}); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	resPass := CheckMemoryWrite(MemoryWriteOptions{
		RepoRoot: repo,
		Subject:  "chore: initial commit",
		Staged:   []string{"goals/sila-onboarding/evidence.md", "goals/sila-onboarding/plan.md", "goals/README.md"},
		DBPath:   dbPath,
	})
	if resPass.Status != "pass" || resPass.Memo != 1 {
		t.Fatalf("expected memo grounded to staged file to pass, got: %+v", resPass)
	}
}

func TestCheckMemoryWriteSessionBindingAndSymbolHints(t *testing.T) {
	repo := t.TempDir()
	writeMemoryGoal(t, repo, "session-fix")
	nowRFC := time.Now().UTC().Format(time.RFC3339)
	claim := fmt.Sprintf(`{"goal_slug":"session-fix","agent":"codex","session_id":"sess-bind-77","claimed_at":%q,"updated_at":%q}`, nowRFC, nowRFC)
	if err := os.WriteFile(filepath.Join(repo, "goals", "session-fix", "claim.json"), []byte(claim), 0o644); err != nil {
		t.Fatal(err)
	}

	// Unbound session skips with non-cryptic message.
	skipRes := CheckMemoryWrite(MemoryWriteOptions{
		RepoRoot:  repo,
		Subject:   "chore: unrelated work",
		SessionID: "sess-other",
	})
	if skipRes.Status != "skip" || !strings.Contains(skipRes.Detail, "not a goal-closure commit") {
		t.Fatalf("expected updated skip detail, got: %+v", skipRes)
	}

	dbPath := filepath.Join(t.TempDir(), "mem_session.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.EnsureProject(repo); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	// Bound session without slug in subject still enforces gate and emits symbol-aware fix hint.
	diff := "@@ -10,0 +11,3 @@ func RefreshToken(id string) error {\n+func ValidateWebhook(sig string) bool {\n"
	failRes := CheckMemoryWrite(MemoryWriteOptions{
		RepoRoot:  repo,
		Subject:   "fix: repair signature check",
		Staged:    []string{"auth.go"},
		DBPath:    dbPath,
		SessionID: "sess-bind-77",
		DiffText:  diff,
	})
	if failRes.Status != "fail" || failRes.Code != "MEMORY_WRITE_MISSING" {
		t.Fatalf("expected session-bound commit without memory write to fail, got: %+v", failRes)
	}
	if !strings.Contains(failRes.Detail, "sila lesson") || !strings.Contains(failRes.Detail, "RefreshToken") || !strings.Contains(failRes.Detail, "ValidateWebhook") {
		t.Fatalf("expected symbol-aware sila lesson hint, got: %q", failRes.Detail)
	}
	if strings.Index(failRes.Detail, "sila lesson") > strings.Index(failRes.Detail, "sila memo") {
		t.Fatalf("fix commit should recommend sila lesson before sila memo, got: %q", failRes.Detail)
	}
}

func TestCheckMemoryWriteSameSessionWithoutFileOverlap(t *testing.T) {
	repo := t.TempDir()
	writeMemoryGoal(t, repo, "demo")
	dbPath := filepath.Join(t.TempDir(), "session.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.EnsureProject(repo)
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	if _, err := st.InsertMemoWithSession(p.ID, "session scoped decision", "tester", "", []string{"other.go"}, "ses-same"); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	res := CheckMemoryWrite(MemoryWriteOptions{
		RepoRoot:  repo,
		Subject:   "feat: demo (goals/demo/goal.md)",
		Staged:    []string{"demo.go"},
		DBPath:    dbPath,
		SessionID: "ses-same",
	})
	if res.Status != "pass" || res.Memo != 1 {
		t.Fatalf("same-session memo must ground the gate: %+v", res)
	}
}

func TestCheckMemoryWriteOtherProjectMemoFails(t *testing.T) {
	repo := t.TempDir()
	writeMemoryGoal(t, repo, "demo")
	dbPath := filepath.Join(t.TempDir(), "other.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		st.Close()
		t.Fatal(err)
	}
	op, err := st.EnsureProject(other)
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	if _, err := st.InsertMemoWithSession(op.ID, "other project decision", "tester", "", []string{"demo.go"}, "ses-other"); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	res := CheckMemoryWrite(MemoryWriteOptions{
		RepoRoot: repo,
		Subject:  "feat: demo (goals/demo/goal.md)",
		Staged:   []string{"demo.go"},
		DBPath:   dbPath,
	})
	if res.Status != "fail" || res.Code != "MEMORY_WRITE_MISSING" {
		t.Fatalf("other-project memo must not ground the gate: %+v", res)
	}
	if !strings.Contains(res.Detail, "no grounded memo") {
		t.Fatalf("other-project memo must fail closed: %s", res.Detail)
	}
}

func TestMemoryWriteFailureDetailSeparatesCases(t *testing.T) {
	withWrites := memoryWriteFailureDetail(MemoryWriteResult{InWindow: 2, UnmatchedFiles: []string{"src/other.go"}}, "48h", "record a memo", "waiver")
	if !strings.Contains(withWrites, "reference src/other.go") || strings.Contains(withWrites, "no grounded memo") {
		t.Fatalf("writes-exist detail wrong: %s", withWrites)
	}
	noWrites := memoryWriteFailureDetail(MemoryWriteResult{}, "48h", "record a memo", "waiver")
	if !strings.Contains(noWrites, "no grounded memo") {
		t.Fatalf("no-writes detail wrong: %s", noWrites)
	}
}

func TestMemoryEventsAloneDoNotGroundGate(t *testing.T) {
	repo := t.TempDir()
	writeMemoryGoal(t, repo, "demo")
	dbPath := filepath.Join(t.TempDir(), "events.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.EnsureProject(repo)
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	if err := st.RecordMemoryEvent(store.MemoryEvent{
		ProjectID: p.ID, SessionID: "ses-same", Agent: "mcp", Verb: "memo", Outcome: "ok", Source: "mcp",
	}); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	res := CheckMemoryWrite(MemoryWriteOptions{
		RepoRoot:  repo,
		Subject:   "feat: demo (goals/demo/goal.md)",
		Staged:    []string{"demo.go"},
		DBPath:    dbPath,
		SessionID: "ses-same",
	})
	if res.Status != "fail" {
		t.Fatalf("memory_events must not satisfy the gate: %+v", res)
	}
}

func TestCleanCommitMessage_StripsCommentsAndScissorsDiff(t *testing.T) {
	raw := "# leading editor comment referencing (goals/comment-only/goal.md)\r\n" +
		"\r\n" +
		"feat(gate): enforce memory hook (goals/demo/goal.md)\r\n" +
		"\r\n" +
		"Body line explaining the fix.\r\n" +
		"# Please enter the commit message for your changes.\r\n" +
		"# ------------------------ >8 ------------------------\r\n" +
		"# Do not modify or remove the line above.\r\n" +
		"diff --git a/goals/README.md b/goals/README.md\r\n" +
		"+| [other-goal](goals/other-goal/goal.md) |\r\n" +
		"+[goal: third-goal]\r\n"

	cleaned := CleanCommitMessage(raw)
	if strings.Contains(cleaned, "comment-only") || strings.Contains(cleaned, "other-goal") || strings.Contains(cleaned, "third-goal") {
		t.Fatalf("CleanCommitMessage leaked comments or scissors diff:\n%s", cleaned)
	}
	if strings.Contains(cleaned, "\r") {
		t.Fatalf("CleanCommitMessage did not normalize CRLF:\n%q", cleaned)
	}
	if got := CommitSubjectLine(cleaned); got != "feat(gate): enforce memory hook (goals/demo/goal.md)" {
		t.Fatalf("CommitSubjectLine = %q, want subject line", got)
	}

	slug, closure, docsOnly, ambiguous := ParseAttribution(raw)
	if slug != "demo" || !closure || docsOnly || ambiguous {
		t.Fatalf("ParseAttribution(verbose) = (%q,%v,%v,%v), want (demo,true,false,false)", slug, closure, docsOnly, ambiguous)
	}

	repo := t.TempDir()
	writeMemoryGoal(t, repo, "demo")
	dbPath := filepath.Join(t.TempDir(), "verbose.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.EnsureProject(repo)
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	if _, err := st.InsertMemo(p.ID, "grounded memo for verbose commit", "tester", repo, []string{"demo.go"}); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	res := CheckMemoryWrite(MemoryWriteOptions{
		RepoRoot: repo,
		Subject:  raw,
		Staged:   []string{"demo.go"},
		DBPath:   dbPath,
	})
	if res.Status != "pass" || res.Memo != 1 {
		t.Fatalf("expected verbose commit with grounded memo to pass without false ambiguity, got: %+v", res)
	}
}

func TestCheckMemoryWrite_PreCommitMode(t *testing.T) {
	repo := t.TempDir()
	writeMemoryGoal(t, repo, "demo")
	nowRFC := time.Now().UTC().Format(time.RFC3339)
	claim := fmt.Sprintf(`{"goal_slug":"demo","agent":"tester","session_id":"sess-pre","claimed_at":%q,"updated_at":%q}`, nowRFC, nowRFC)
	if err := os.WriteFile(filepath.Join(repo, "goals", "demo", "claim.json"), []byte(claim), 0o644); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(t.TempDir(), "precommit.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.EnsureProject(repo)
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	// Subjectless PreCommitMode with non-closure staged files defers to commit-msg
	// even when a goal is actively claimed in the session.
	deferred := CheckMemoryWrite(MemoryWriteOptions{
		RepoRoot:      repo,
		Subject:       "",
		Staged:        []string{"docs/note.md"},
		DBPath:        dbPath,
		SessionID:     "sess-pre",
		PreCommitMode: true,
	})
	if deferred.Status != "skip" || !strings.Contains(deferred.Detail, "deferred to commit-msg hook") {
		t.Fatalf("expected subjectless non-closure PreCommitMode to skip/defer, got: %+v", deferred)
	}

	// Subjectless PreCommitMode with staged closure artifact fails immediately when ungrounded.
	failClosure := CheckMemoryWrite(MemoryWriteOptions{
		RepoRoot:      repo,
		Subject:       "",
		Staged:        []string{"goals/demo/evidence.md"},
		DBPath:        dbPath,
		SessionID:     "sess-pre",
		PreCommitMode: true,
	})
	if failClosure.Status != "fail" || failClosure.Code != "MEMORY_WRITE_MISSING" {
		t.Fatalf("expected ungrounded staged evidence.md in PreCommitMode to fail, got: %+v", failClosure)
	}

	// Explicit subject in PreCommitMode evaluates the subject directly.
	failExplicit := CheckMemoryWrite(MemoryWriteOptions{
		RepoRoot:      repo,
		Subject:       "feat: demo (goals/demo/goal.md)",
		Staged:        []string{"demo.go"},
		DBPath:        dbPath,
		SessionID:     "sess-pre",
		PreCommitMode: true,
	})
	if failExplicit.Status != "fail" || failExplicit.Code != "MEMORY_WRITE_MISSING" {
		t.Fatalf("expected explicit subject in PreCommitMode to fail when ungrounded, got: %+v", failExplicit)
	}

	// Once grounded, staged closure artifact passes in PreCommitMode.
	st, err = store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertMemo(p.ID, "grounded memo for demo", "tester", repo, []string{"demo.go"}); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	passClosure := CheckMemoryWrite(MemoryWriteOptions{
		RepoRoot:      repo,
		Subject:       "",
		Staged:        []string{"goals/demo/evidence.md"},
		DBPath:        dbPath,
		SessionID:     "sess-pre",
		PreCommitMode: true,
	})
	if passClosure.Status != "pass" || passClosure.Memo != 1 {
		t.Fatalf("expected grounded staged evidence.md in PreCommitMode to pass, got: %+v", passClosure)
	}
}
