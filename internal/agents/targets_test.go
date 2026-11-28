package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSyncForceRepairsModeAndSymlink(t *testing.T) {
	repo := t.TempDir()
	opts := CompileOptions{RepoRoot: repo, ProjectName: "demo"}
	if _, err := DeployTargets(repo, opts, []string{"claude"}); err != nil {
		t.Fatal(err)
	}
	agentsPath := filepath.Join(repo, "AGENTS.md")
	claudePath := filepath.Join(repo, "CLAUDE.md")
	if err := os.Chmod(agentsPath, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(claudePath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "other.md"), []byte("other"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("other.md", claudePath); err != nil {
		t.Fatal(err)
	}

	force := opts
	force.Force = true
	res, err := DeployTargets(repo, force, []string{"claude"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Forced || res.Written == 0 {
		t.Fatalf("force result = %+v, want forced writes", res)
	}
	info, err := os.Stat(agentsPath)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o644 {
		t.Fatalf("AGENTS.md mode = %o, want 644", perm)
	}
	target, err := os.Readlink(claudePath)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Clean(target) != "AGENTS.md" {
		t.Fatalf("CLAUDE.md -> %q, want AGENTS.md", target)
	}
}

func TestSyncForceNeverReplacesForeignCursor(t *testing.T) {
	repo := t.TempDir()
	dir := filepath.Join(repo, ".cursor", "rules")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	foreignPath := filepath.Join(dir, "000-sila-core.mdc")
	foreign := []byte("user-owned cursor rule\n")
	if err := os.WriteFile(foreignPath, foreign, 0o644); err != nil {
		t.Fatal(err)
	}

	opts := CompileOptions{RepoRoot: repo, ProjectName: "demo", Force: true}
	res, err := DeployTargets(repo, opts, []string{"cursor"})
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(foreignPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(foreign) {
		t.Fatalf("force replaced a foreign Cursor file without --replace:\n%s", after)
	}
	found := false
	for _, p := range res.Plan {
		if p.Path == ".cursor/rules/000-sila-core.mdc" && p.Action == "skip" {
			found = true
			if !strings.Contains(p.SkipReason, "--replace") {
				t.Fatalf("skip reason = %q", p.SkipReason)
			}
		}
	}
	if !found {
		t.Fatalf("foreign Cursor file was not reported as skipped: %+v", res.Plan)
	}
}

func TestSyncForceDryRunWritesNothing(t *testing.T) {
	repo := t.TempDir()
	opts := CompileOptions{RepoRoot: repo, ProjectName: "demo"}
	if _, err := DeployTargets(repo, opts, []string{"claude"}); err != nil {
		t.Fatal(err)
	}
	agentsPath := filepath.Join(repo, "AGENTS.md")
	if err := os.Chmod(agentsPath, 0o600); err != nil {
		t.Fatal(err)
	}
	preview := opts
	preview.Force = true
	preview.Preview = true
	res, err := DeployTargets(repo, preview, []string{"claude"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.FilesWritten) != 0 || len(res.Symlinks) != 0 {
		t.Fatalf("dry-run wrote: %+v", res)
	}
	info, _ := os.Stat(agentsPath)
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("dry-run changed mode to %o", perm)
	}
}

func TestSyncChangedOnlyCountsAndSummary(t *testing.T) {
	repo := t.TempDir()
	opts := CompileOptions{RepoRoot: repo, ProjectName: "demo"}
	first, err := DeployTargets(repo, opts, []string{"claude"})
	if err != nil {
		t.Fatal(err)
	}
	if first.Written == 0 || !first.ChangedOnly {
		t.Fatalf("first sync = %+v", first)
	}
	second, err := DeployTargets(repo, opts, []string{"claude"})
	if err != nil {
		t.Fatal(err)
	}
	if second.Written != 0 || second.Skipped == 0 || second.Failed != 0 {
		t.Fatalf("second sync was not idle: %+v", second)
	}
	if second.ChangedOnly != true || second.Forced {
		t.Fatalf("changed-only flags = %+v", second)
	}
}

func TestEnsureRuleFileSymlinkParity(t *testing.T) {
	t.Run("only AGENTS.md", func(t *testing.T) {
		repo := t.TempDir()
		if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("# Team Rules\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		action, link, err := EnsureRuleFileSymlinkParity(repo, false)
		if err != nil {
			t.Fatal(err)
		}
		if action != "linked" || link != "CLAUDE.md -> AGENTS.md" {
			t.Fatalf("action=%q link=%q", action, link)
		}
		target, err := os.Readlink(filepath.Join(repo, "CLAUDE.md"))
		if err != nil || filepath.Clean(target) != "AGENTS.md" {
			t.Fatalf("CLAUDE.md -> %q (err=%v)", target, err)
		}
	})

	t.Run("only CLAUDE.md", func(t *testing.T) {
		repo := t.TempDir()
		content := "# Team Rules\n\nClaude is canonical.\n"
		if err := os.WriteFile(filepath.Join(repo, "CLAUDE.md"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		action, link, err := EnsureRuleFileSymlinkParity(repo, false)
		if err != nil {
			t.Fatal(err)
		}
		if action != "linked" || link != "AGENTS.md -> CLAUDE.md" {
			t.Fatalf("action=%q link=%q", action, link)
		}
		target, err := os.Readlink(filepath.Join(repo, "AGENTS.md"))
		if err != nil || filepath.Clean(target) != "CLAUDE.md" {
			t.Fatalf("AGENTS.md -> %q (err=%v)", target, err)
		}
		got, err := os.ReadFile(filepath.Join(repo, "CLAUDE.md"))
		if err != nil || string(got) != content {
			t.Fatalf("CLAUDE.md content changed: %q (err=%v)", got, err)
		}
	})

	t.Run("both regular is drift", func(t *testing.T) {
		repo := t.TempDir()
		for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
			if err := os.WriteFile(filepath.Join(repo, name), []byte("# "+name+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		action, link, err := EnsureRuleFileSymlinkParity(repo, false)
		if err != nil {
			t.Fatal(err)
		}
		if action != "drift" || link != "" {
			t.Fatalf("action=%q link=%q", action, link)
		}
		for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
			fi, err := os.Lstat(filepath.Join(repo, name))
			if err != nil || fi.Mode()&os.ModeSymlink != 0 {
				t.Fatalf("%s must stay a regular file", name)
			}
		}
	})

	t.Run("neither exists", func(t *testing.T) {
		action, link, err := EnsureRuleFileSymlinkParity(t.TempDir(), false)
		if err != nil || action != "none" || link != "" {
			t.Fatalf("action=%q link=%q err=%v", action, link, err)
		}
	})

	t.Run("broken CLAUDE link is repaired", func(t *testing.T) {
		repo := t.TempDir()
		if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("# Team Rules\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("MISSING.md", filepath.Join(repo, "CLAUDE.md")); err != nil {
			t.Fatal(err)
		}
		action, link, err := EnsureRuleFileSymlinkParity(repo, false)
		if err != nil || action != "linked" {
			t.Fatalf("action=%q link=%q err=%v", action, link, err)
		}
		target, err := os.Readlink(filepath.Join(repo, "CLAUDE.md"))
		if err != nil || filepath.Clean(target) != "AGENTS.md" {
			t.Fatalf("CLAUDE.md -> %q (err=%v)", target, err)
		}
	})

	t.Run("preview creates nothing", func(t *testing.T) {
		repo := t.TempDir()
		if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("# Team Rules\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		action, link, err := EnsureRuleFileSymlinkParity(repo, true)
		if err != nil || action != "linked" || link != "CLAUDE.md -> AGENTS.md" {
			t.Fatalf("action=%q link=%q err=%v", action, link, err)
		}
		if _, err := os.Lstat(filepath.Join(repo, "CLAUDE.md")); !os.IsNotExist(err) {
			t.Fatal("preview created CLAUDE.md")
		}
	})
}

func TestSyncToTargetsOnlyAgentsSymlinksClaude(t *testing.T) {
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("# Team Rules\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := CompileOptions{RepoRoot: repo, ProjectName: "demo"}
	res, err := DeployTargets(repo, opts, []string{"claude"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("errors: %v", res.Errors)
	}
	target, err := os.Readlink(filepath.Join(repo, "CLAUDE.md"))
	if err != nil || filepath.Clean(target) != "AGENTS.md" {
		t.Fatalf("CLAUDE.md -> %q (err=%v)", target, err)
	}
	if !strings.Contains(readString(t, filepath.Join(repo, "AGENTS.md")), "# Team Rules") {
		t.Fatal("user content lost from AGENTS.md")
	}
}

func TestSyncToTargetsClaudeOnlySymlinkParity(t *testing.T) {
	repo := t.TempDir()
	content := "# Team Rules\n\nClaude is canonical.\n"
	if err := os.WriteFile(filepath.Join(repo, "CLAUDE.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := CompileOptions{RepoRoot: repo, ProjectName: "demo"}
	res, err := DeployTargets(repo, opts, []string{"claude"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("errors: %v", res.Errors)
	}
	target, err := os.Readlink(filepath.Join(repo, "AGENTS.md"))
	if err != nil || filepath.Clean(target) != "CLAUDE.md" {
		t.Fatalf("AGENTS.md -> %q (err=%v)", target, err)
	}
	got := readString(t, filepath.Join(repo, "CLAUDE.md"))
	if !strings.Contains(got, "Claude is canonical.") {
		t.Fatalf("user content lost from CLAUDE.md:\n%s", got)
	}
	if !strings.Contains(got, OwnedBlockBegin) {
		t.Fatalf("managed block not written into the canonical CLAUDE.md:\n%s", got)
	}
	if !strings.Contains(res.FilesWritten[0], "CLAUDE.md") {
		t.Fatalf("FilesWritten = %v, want CLAUDE.md", res.FilesWritten)
	}
}

func TestSyncToTargetsDriftKeepsBothFiles(t *testing.T) {
	repo := t.TempDir()
	agentsContent := "# Agents Rules\n"
	claudeContent := "# Claude Rules\n\nKeep this exact text.\n"
	if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte(agentsContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "CLAUDE.md"), []byte(claudeContent), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := CompileOptions{RepoRoot: repo, ProjectName: "demo", IncludePrinciples: true}
	res, err := DeployTargets(repo, opts, []string{"claude"})
	if err != nil {
		t.Fatal(err)
	}
	if got := readString(t, filepath.Join(repo, "CLAUDE.md")); got != claudeContent {
		t.Fatalf("CLAUDE.md changed during drift:\n%s", got)
	}
	if got := readString(t, filepath.Join(repo, "AGENTS.md")); !strings.Contains(got, OwnedBlockBegin) {
		t.Fatalf("AGENTS.md did not receive the managed block:\n%s", got)
	}
	found := false
	for _, p := range res.Plan {
		if p.Path == "CLAUDE.md" && p.Action == "skip" && strings.Contains(p.Detail, "--replace") {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing drift skip in plan: %+v", res.Plan)
	}
}
