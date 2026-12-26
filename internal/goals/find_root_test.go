package goals

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindGoalsRoot_IgnoresGoAndSourcePackages(t *testing.T) {
	tests := []struct {
		name     string
		childDir string
		fileName string
		content  string
	}{
		{
			name:     "go internal package",
			childDir: "internal",
			fileName: "goals.go",
			content:  "package goals\n",
		},
		{
			name:     "go pkg package",
			childDir: "pkg",
			fileName: "goals.go",
			content:  "package goals\n",
		},
		{
			name:     "typescript src module",
			childDir: "src",
			fileName: "index.ts",
			content:  "export const goals = [];\n",
		},
		{
			name:     "custom folder with python source",
			childDir: "custom",
			fileName: "goals.py",
			content:  "GOALS = []\n",
		},
		{
			name:     "custom folder with go.mod manifest",
			childDir: "service",
			fileName: "go.mod",
			content:  "module example.com/goals\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := t.TempDir()
			if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
				t.Fatal(err)
			}
			fakeGoals := filepath.Join(repo, tc.childDir, "goals")
			if err := os.MkdirAll(fakeGoals, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(fakeGoals, tc.fileName), []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}

			if got := FindGoalsRoot(repo); got != "" {
				t.Fatalf("FindGoalsRoot(%q) = %q, want empty string", repo, got)
			}
			if got := ResolveGoalsRootDir(repo); got != repo {
				t.Fatalf("ResolveGoalsRootDir(%q) = %q, want %q", repo, got, repo)
			}
		})
	}
}

func TestFindGoalsRoot_UpwardSkipsSourceGoalsPackage(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	realGoalDir := filepath.Join(repo, "goals", "real-goal")
	if err := os.MkdirAll(realGoalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realGoalDir, "goal.md"), []byte("# Real Goal\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	internalDir := filepath.Join(repo, "internal")
	pkgGoalsDir := filepath.Join(internalDir, "goals")
	if err := os.MkdirAll(pkgGoalsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgGoalsDir, "goals.go"), []byte("package goals\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, start := range []string{internalDir, pkgGoalsDir} {
		if got := FindGoalsRoot(start); got != repo {
			t.Fatalf("FindGoalsRoot(%q) = %q, want %q", start, got, repo)
		}
		if got := ResolveGoalsRootDir(start); got != repo {
			t.Fatalf("ResolveGoalsRootDir(%q) = %q, want %q", start, got, repo)
		}
	}
}

func TestFindGoalsRoot_PrefersValidChildOverSourceTree(t *testing.T) {
	ws := t.TempDir()
	pkgGoals := filepath.Join(ws, "internal", "goals")
	if err := os.MkdirAll(pkgGoals, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgGoals, "goals.go"), []byte("package goals\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cliDir := filepath.Join(ws, "cli")
	if err := os.MkdirAll(filepath.Join(cliDir, "goals", "alpha"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cliDir, "goals", "alpha", "goal.md"), []byte("# Alpha\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if got := FindGoalsRoot(ws); got != cliDir {
		t.Fatalf("FindGoalsRoot(%q) = %q, want %q", ws, got, cliDir)
	}
}

func TestCreateGoal_DoesNotWriteIntoInternalGoalsPackage(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	pkgGoals := filepath.Join(repo, "internal", "goals")
	if err := os.MkdirAll(pkgGoals, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgGoals, "goals.go"), []byte("package goals\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := CreateGoal(CreateGoalParams{
		RootDir:      repo,
		Slug:         "guard-source-dir",
		Title:        "Guard Source Dir",
		Description:  "Verify goal creation lands at repo root, not internal/goals.",
		FilesToTouch: []string{"internal/goals/goals.go"},
	})
	if err != nil {
		t.Fatalf("CreateGoal failed: %v", err)
	}

	wantGoal := filepath.Join(repo, "goals", "guard-source-dir", "goal.md")
	if _, err := os.Stat(wantGoal); err != nil {
		t.Fatalf("expected goal.md at %q: %v", wantGoal, err)
	}
	wrongGoal := filepath.Join(pkgGoals, "guard-source-dir")
	if _, err := os.Stat(wrongGoal); !os.IsNotExist(err) {
		t.Fatalf("CreateGoal polluted Go package directory %q", wrongGoal)
	}
}
