package gate

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDetectJustfile(t *testing.T) {
	pythonFixture := "check:\n    ty check Py2APK\n\nlint:\n    ruff check .\n"
	cases := []struct {
		name       string
		filename   string
		content    string
		wantOK     bool
		wantCheck  bool
		wantLint   bool
		wantRecipe []string
	}{
		{"python check and lint", "justfile", pythonFixture, true, true, true, []string{"check", "lint"}},
		{"capitalized Justfile", "Justfile", pythonFixture, true, true, true, nil},
		{"dot justfile", ".justfile", pythonFixture, true, true, true, nil},
		{"silent recipe", "justfile", "@check:\n    ty check .\n", true, true, false, []string{"check"}},
		{"assignment is not a recipe", "justfile", "check := \"not-a-recipe\"\nlint := \"nope\"\n", true, false, false, nil},
		{"indented body is not a recipe", "justfile", "build:\n    check:\n        echo nested\n", true, false, false, []string{"build"}},
		{"alias check", "justfile", "alias check := pycheck\npycheck:\n    ty check .\n", true, true, false, []string{"check", "pycheck"}},
		{"set directive ignored", "justfile", "set shell := [\"bash\", \"-c\"]\n\ncheck:\n    true\n", true, true, false, []string{"check"}},
		{"parameters", "justfile", "check target:\n    echo {{target}}\n", true, true, false, []string{"check"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, tc.filename), []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}
			info, ok := DetectJustfile(dir)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tc.wantOK)
			}
			if !ok {
				return
			}
			if info.HasCheck != tc.wantCheck || info.HasLint != tc.wantLint {
				t.Fatalf("check=%v lint=%v, want %v/%v (%+v)", info.HasCheck, info.HasLint, tc.wantCheck, tc.wantLint, info)
			}
			for _, recipe := range tc.wantRecipe {
				found := false
				for _, got := range info.Recipes {
					if got == recipe {
						found = true
					}
				}
				if !found {
					t.Fatalf("recipe %q missing from %v", recipe, info.Recipes)
				}
			}
		})
	}

	if _, ok := DetectJustfile(t.TempDir()); ok {
		t.Fatal("empty directory reported a justfile")
	}
}

func TestRunJustRecipeRejectsDisallowedRecipes(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "justfile"), []byte("check:\n    true\ndeploy:\n    rm -rf /\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, err := RunJustRecipe(context.Background(), dir, "deploy")
	if err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("deploy was not rejected: %v", err)
	}
	if _, _, err := RunJustRecipe(context.Background(), dir, "check"); err != nil {
		if _, lookErr := exec.LookPath("just"); lookErr != nil {
			t.Skip("just not installed; allowlist check covered above")
		}
		t.Fatalf("check recipe failed: %v", err)
	}
}

func TestRunJustRecipeMissingJustfile(t *testing.T) {
	_, _, err := RunJustRecipe(context.Background(), t.TempDir(), "check")
	if err == nil || !strings.Contains(err.Error(), "no justfile") {
		t.Fatalf("missing justfile error = %v", err)
	}
}

func TestRunJustRecipeExecutesCheck(t *testing.T) {
	if _, err := exec.LookPath("just"); err != nil {
		t.Skip("just not installed")
	}
	dir := t.TempDir()
	content := "check:\n    @echo just-check-marker\nlint:\n    @echo just-lint-marker\n"
	if err := os.WriteFile(filepath.Join(dir, "justfile"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	out, dur, err := RunJustRecipe(context.Background(), dir, "check")
	if err != nil {
		t.Fatalf("run check: %v\n%s", err, out)
	}
	if !strings.Contains(out, "just-check-marker") {
		t.Fatalf("output = %q", out)
	}
	if dur <= 0 {
		t.Fatalf("duration = %v", dur)
	}
	out, _, err = RunJustRecipe(context.Background(), dir, "lint")
	if err != nil || !strings.Contains(out, "just-lint-marker") {
		t.Fatalf("run lint: %v\n%s", err, out)
	}
}
