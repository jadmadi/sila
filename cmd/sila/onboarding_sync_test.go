package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/render"
	"github.com/jadmadi/sila/internal/store"
)

func initOnboardingTestRepo(t *testing.T, dir, relFile, fileBody, commitMsg string) {
	t.Helper()
	fullFile := filepath.Join(dir, relFile)
	if err := os.MkdirAll(filepath.Dir(fullFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fullFile, []byte(fileBody), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Onboarding Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Onboarding Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-q", "-b", "main")
	runGit("add", ".")
	runGit("commit", "-qm", commitMsg)
}

func TestSingleProjectOnboardingSyncPreviewAndTwoAgentHandoff(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))

	// Two distinct repositories that intentionally share the same basename ("app")
	// to prove project-scoped preview and sync isolate by canonical path.
	repoA := filepath.Join(home, "org-a", "app")
	repoASub := filepath.Join(repoA, "pkg", "auth")
	repoB := filepath.Join(home, "org-b", "app")
	initOnboardingTestRepo(t, repoA, "pkg/auth/token.go", "package auth\n", "feat(auth): bootstrap token package")
	initOnboardingTestRepo(t, repoB, "pkg/billing/invoice.go", "package billing\n", "feat(billing): unrelated repo B commit")

	// Seed Claude Code transcripts for both repoA (including a subdirectory) and repoB.
	claudeRoot := filepath.Join(home, ".claude", "projects")
	dirA := filepath.Join(claudeRoot, "-org-a-app")
	dirB := filepath.Join(claudeRoot, "-org-b-app")
	for _, d := range []string{dirA, dirB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	transcriptA := strings.Join([]string{
		fmt.Sprintf(`{"type":"user","sessionId":"sess-a1","timestamp":"2026-12-18T10:00:01Z","cwd":%q,"gitBranch":"main","message":{"role":"user","content":"how should we validate JWT issuers in pkg/auth/token.go?"}}`, repoA),
		fmt.Sprintf(`{"type":"assistant","sessionId":"sess-a1","timestamp":"2026-12-18T10:00:02Z","cwd":%q,"message":{"role":"assistant","content":[{"type":"text","text":"Validate the JWT issuer before rotating signing keys."}]}}`, repoA),
		fmt.Sprintf(`{"type":"user","sessionId":"sess-a2","timestamp":"2026-12-18T10:00:03Z","cwd":%q,"gitBranch":"main","message":{"role":"user","content":"follow-up from subdir pkg/auth"}}`, repoASub),
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dirA, "sess-a.jsonl"), []byte(transcriptA), 0o644); err != nil {
		t.Fatal(err)
	}
	transcriptB := strings.Join([]string{
		fmt.Sprintf(`{"type":"user","sessionId":"sess-b1","timestamp":"2026-12-18T10:00:04Z","cwd":%q,"gitBranch":"main","message":{"role":"user","content":"SECRET_REPO_B_BILLING_TOKEN_NEVER_LEAK"}}`, repoB),
		fmt.Sprintf(`{"type":"assistant","sessionId":"sess-b1","timestamp":"2026-12-18T10:00:05Z","cwd":%q,"message":{"role":"assistant","content":[{"type":"text","text":"Handled unrelated billing flow in repo B."}]}}`, repoB),
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dirB, "sess-b.jsonl"), []byte(transcriptB), 0o644); err != nil {
		t.Fatal(err)
	}

	// Brand-new store path that does NOT exist on disk yet.
	dbPath := filepath.Join(home, "fresh-store", "sila.db")
	t.Setenv("SILA_DB", dbPath)
	t.Chdir(repoA)
	ui := render.New(os.Stdout, true)

	// 1. `sila sources --project=. --json` previews repoA sessions/messages without creating sila.db.
	srcJSON := captureStdout(t, func() {
		runSources(ui, dbPath, ".", true, false, nil)
	})
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatalf("sila sources --project=. created store on disk: %v", err)
	}
	var parsedSources struct {
		Project string            `json:"project"`
		Tools   []jsonSourcesTool `json:"tools"`
	}
	if err := json.Unmarshal([]byte(srcJSON), &parsedSources); err != nil {
		t.Fatalf("unmarshal sources json: %v\n%s", err, srcJSON)
	}
	wantRepoA := store.CanonicalProjectPath(repoA)
	if parsedSources.Project != wantRepoA {
		t.Fatalf("sources project = %q, want %q", parsedSources.Project, wantRepoA)
	}
	var foundClaude bool
	for _, tool := range parsedSources.Tools {
		if tool.Name == "claude-code" {
			foundClaude = true
			if tool.ProjectSessions != 2 || tool.ProjectMessages != 3 {
				t.Fatalf("claude-code project preview = (%d sessions, %d msgs), want (2, 3)", tool.ProjectSessions, tool.ProjectMessages)
			}
		}
	}
	if !foundClaude {
		t.Fatalf("claude-code missing from sources json: %s", srcJSON)
	}

	// 2. `sila sync --dry-run --project=. --json` works before sila.db exists and previews only repoA.
	dryJSON := captureStdout(t, func() {
		runSync(ui, dbPath, ".", false, false, true, false, true, false, "15s", time.Time{}, false, false, nil)
	})
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatalf("sila sync --dry-run created store on disk: %v", err)
	}
	var parsedDry jsonSync
	if err := json.Unmarshal([]byte(dryJSON), &parsedDry); err != nil {
		t.Fatalf("unmarshal dry-run sync json: %v\n%s", err, dryJSON)
	}
	if !parsedDry.DryRun {
		t.Fatalf("expected dry_run=true, got %+v", parsedDry)
	}
	if parsedDry.Scope != wantRepoA {
		t.Fatalf("dry-run scope = %q, want %q", parsedDry.Scope, wantRepoA)
	}
	var claudePreview *jsonSyncToolPreview
	for i := range parsedDry.Tools {
		if parsedDry.Tools[i].Tool == "claude-code" {
			claudePreview = &parsedDry.Tools[i]
		}
	}
	if claudePreview == nil || claudePreview.Sessions != 2 || claudePreview.NewRecords != 3 {
		t.Fatalf("unexpected claude-code dry-run preview: %+v (all tools: %+v)", claudePreview, parsedDry.Tools)
	}
	wantRepoB := store.CanonicalProjectPath(repoB)
	for _, p := range parsedDry.PreviewProjects {
		if p == wantRepoB {
			t.Fatalf("unrelated repo B leaked into dry-run preview projects: %v", parsedDry.PreviewProjects)
		}
	}

	// 3. `sila sync --project=. --json` imports strictly repoA into the fresh store.
	_ = captureStdout(t, func() {
		runSync(ui, dbPath, ".", false, false, false, false, true, false, "15s", time.Time{}, false, false, nil)
	})
	st, err := store.OpenRO(dbPath)
	if err != nil {
		t.Fatalf("open synced store: %v", err)
	}
	projects, err := st.Projects()
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	for _, p := range projects {
		if store.CanonicalProjectPath(p.Path) == wantRepoB || filepath.Base(p.Path) == "no-project" {
			st.Close()
			t.Fatalf("unrelated project leaked into scoped sync store: %+v", p)
		}
	}
	var leakedB int
	if err := st.DB.QueryRow(`SELECT COUNT(*) FROM messages WHERE content LIKE '%SECRET_REPO_B_BILLING_TOKEN_NEVER_LEAK%'`).Scan(&leakedB); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()
	if leakedB != 0 {
		t.Fatalf("expected 0 repoB messages in scoped store, found %d", leakedB)
	}

	// 4. Agent A (claude-code) records a grounded memo and handoff in repoA.
	_ = captureStdout(t, func() {
		runMemo(ui, dbPath, repoA, "claude-code", "pkg/auth/token.go", "", memoOptions{}, []string{
			"Always validate JWT issuer before rotating signing keys in pkg/auth/token.go",
		})
	})
	_ = captureStdout(t, func() {
		runHandoff(ui, dbPath, repoA, "main", "claude-code", "Add revocation table test", "", "pkg/auth/token.go", false, false, []string{
			"Finished token issuer guard; next wire refresh-token revocation",
		})
	})

	// 5. Agent B (codex) runs `sila prime` in repoA and receives Agent A's grounded brief with zero repoB leakage.
	t.Setenv("SILA_AGENT", "codex")
	primeOut := captureStdout(t, func() {
		runPrime(ui, dbPath, repoA, false, false, 10, "")
	})
	if !strings.Contains(primeOut, "Always validate JWT issuer before rotating signing keys") {
		t.Fatalf("Agent B prime missing Agent A grounded memo:\n%s", primeOut)
	}
	if !strings.Contains(primeOut, "Finished token issuer guard; next wire refresh-token revocation") {
		t.Fatalf("Agent B prime missing Agent A handoff:\n%s", primeOut)
	}
	if strings.Contains(primeOut, "SECRET_REPO_B_BILLING_TOKEN_NEVER_LEAK") {
		t.Fatalf("Agent B prime leaked unrelated repo B context:\n%s", primeOut)
	}
}
