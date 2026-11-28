package agents

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureInstructionAlias(t *testing.T) {
	t.Run("only AGENTS.md links CLAUDE.md", func(t *testing.T) {
		repo := t.TempDir()
		if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("# Rules\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		action, err := EnsureInstructionAlias(repo)
		if err != nil || action != "CLAUDE.md -> AGENTS.md" {
			t.Fatalf("action=%q err=%v", action, err)
		}
		target, err := os.Readlink(filepath.Join(repo, "CLAUDE.md"))
		if err != nil || target != "AGENTS.md" {
			t.Fatalf("CLAUDE.md -> %q (err=%v)", target, err)
		}
	})

	t.Run("only CLAUDE.md links AGENTS.md", func(t *testing.T) {
		repo := t.TempDir()
		content := "# Claude Rules\n"
		if err := os.WriteFile(filepath.Join(repo, "CLAUDE.md"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		action, err := EnsureInstructionAlias(repo)
		if err != nil || action != "AGENTS.md -> CLAUDE.md" {
			t.Fatalf("action=%q err=%v", action, err)
		}
		target, err := os.Readlink(filepath.Join(repo, "AGENTS.md"))
		if err != nil || target != "CLAUDE.md" {
			t.Fatalf("AGENTS.md -> %q (err=%v)", target, err)
		}
		got, _ := os.ReadFile(filepath.Join(repo, "CLAUDE.md"))
		if string(got) != content {
			t.Fatalf("CLAUDE.md changed: %q", got)
		}
	})

	t.Run("both regular is drift", func(t *testing.T) {
		repo := t.TempDir()
		for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
			if err := os.WriteFile(filepath.Join(repo, name), []byte("# "+name+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		action, err := EnsureInstructionAlias(repo)
		if err != nil || action != "drift" {
			t.Fatalf("action=%q err=%v", action, err)
		}
		for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
			fi, err := os.Lstat(filepath.Join(repo, name))
			if err != nil || fi.Mode()&os.ModeSymlink != 0 {
				t.Fatalf("%s must remain a regular file", name)
			}
		}
	})

	t.Run("neither exists is a no-op", func(t *testing.T) {
		action, err := EnsureInstructionAlias(t.TempDir())
		if err != nil || action != "" {
			t.Fatalf("action=%q err=%v", action, err)
		}
	})

	t.Run("cycle attempt is refused", func(t *testing.T) {
		repo := t.TempDir()
		if err := os.Symlink("CLAUDE.md", filepath.Join(repo, "AGENTS.md")); err != nil {
			t.Fatal(err)
		}
		action, err := EnsureInstructionAlias(repo)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if action != "drift" && action != "" {
			t.Fatalf("cycle produced action %q", action)
		}
		if _, err := os.Lstat(filepath.Join(repo, "CLAUDE.md")); !os.IsNotExist(err) {
			t.Fatalf("cycle created CLAUDE.md: %v", err)
		}
	})
}
