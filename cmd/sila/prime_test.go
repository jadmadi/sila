package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrimeInstructionAlias(t *testing.T) {
	t.Run("links the missing sibling", func(t *testing.T) {
		repo := t.TempDir()
		if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("# Rules\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		stderr := captureStderr(t, func() { ensurePrimeInstructionAlias(repo) })
		if !strings.Contains(stderr, "linked CLAUDE.md -> AGENTS.md") {
			t.Fatalf("stderr = %q", stderr)
		}
		target, err := os.Readlink(filepath.Join(repo, "CLAUDE.md"))
		if err != nil || target != "AGENTS.md" {
			t.Fatalf("CLAUDE.md -> %q (err=%v)", target, err)
		}
	})

	t.Run("reports drift without touching files", func(t *testing.T) {
		repo := t.TempDir()
		for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
			if err := os.WriteFile(filepath.Join(repo, name), []byte("# "+name+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		stderr := captureStderr(t, func() { ensurePrimeInstructionAlias(repo) })
		if !strings.Contains(stderr, "separate regular files") {
			t.Fatalf("stderr = %q", stderr)
		}
		for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
			fi, err := os.Lstat(filepath.Join(repo, name))
			if err != nil || fi.Mode()&os.ModeSymlink != 0 {
				t.Fatalf("%s must stay a regular file", name)
			}
		}
	})

	t.Run("empty cwd is a no-op", func(t *testing.T) {
		if stderr := captureStderr(t, func() { ensurePrimeInstructionAlias("") }); stderr != "" {
			t.Fatalf("stderr = %q", stderr)
		}
	})
}
