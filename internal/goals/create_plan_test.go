package goals

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeSlug(t *testing.T) {
	cases := []struct {
		name        string
		in          string
		wantSlug    string
		wantChanged bool
	}{
		{name: "already canonical", in: "async-await-trivial", wantSlug: "async-await-trivial", wantChanged: false},
		{name: "underscores", in: "async_await_trivial", wantSlug: "async-await-trivial", wantChanged: true},
		{name: "uppercase", in: "AsyncAwaitTrivial", wantSlug: "asyncawaittrivial", wantChanged: true},
		{name: "spaces", in: "async await trivial", wantSlug: "async-await-trivial", wantChanged: true},
		{name: "unicode", in: "café_goal", wantSlug: "caf-goal", wantChanged: true},
		{name: "leading trailing hyphens", in: "--foo-bar--", wantSlug: "foo-bar", wantChanged: true},
		{name: "repeated separators", in: "a__b--c", wantSlug: "a-b-c", wantChanged: true},
		{name: "digits and single hyphens", in: "r8-jar-2", wantSlug: "r8-jar-2", wantChanged: false},
		{name: "whitespace padding", in: "  demo-slug  ", wantSlug: "demo-slug", wantChanged: true},
		{name: "only punctuation", in: "___---", wantSlug: "", wantChanged: true},
		{name: "empty", in: "", wantSlug: "", wantChanged: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, changed := NormalizeSlug(tc.in)
			if got != tc.wantSlug || changed != tc.wantChanged {
				t.Fatalf("NormalizeSlug(%q) = (%q, %v), want (%q, %v)", tc.in, got, changed, tc.wantSlug, tc.wantChanged)
			}
			if got != "" && !validSlugRE.MatchString(got) {
				t.Fatalf("NormalizeSlug(%q) produced %q which violates validSlugRE", tc.in, got)
			}
		})
	}
}

func TestCreateGoalReportsRequestedSlugWhenNormalized(t *testing.T) {
	dir := t.TempDir()

	g, err := CreateGoal(CreateGoalParams{
		RootDir:      dir,
		Slug:         "async_await_trivial",
		Title:        "Async Await",
		FilesToTouch: []string{"a.py"},
	})
	if err != nil {
		t.Fatalf("CreateGoal failed: %v", err)
	}
	if g.Slug != "async-await-trivial" {
		t.Fatalf("Slug = %q, want async-await-trivial", g.Slug)
	}
	if g.RequestedSlug != "async_await_trivial" {
		t.Fatalf("RequestedSlug = %q, want async_await_trivial", g.RequestedSlug)
	}

	// Canonical slug must leave RequestedSlug empty.
	g2, err := CreateGoal(CreateGoalParams{
		RootDir:      dir,
		Slug:         "canonical-goal",
		Title:        "Canonical",
		FilesToTouch: []string{"b.py"},
	})
	if err != nil {
		t.Fatalf("CreateGoal canonical failed: %v", err)
	}
	if g2.RequestedSlug != "" {
		t.Fatalf("expected empty RequestedSlug for canonical input, got %q", g2.RequestedSlug)
	}
}

func TestPlanCreateGoalDryRunDoesNotMutateFilesystem(t *testing.T) {
	dir := t.TempDir()

	plan, err := PlanCreateGoal(CreateGoalParams{
		RootDir:      dir,
		Slug:         "async_await_trivial",
		Title:        "Async Await",
		Description:  "Lower async/await",
		FilesToTouch: []string{"a.py", "b.py"},
		Sequence:     12,
	})
	if err != nil {
		t.Fatalf("PlanCreateGoal failed: %v", err)
	}

	if plan.Slug != "async-await-trivial" {
		t.Fatalf("plan.Slug = %q, want async-await-trivial", plan.Slug)
	}
	if !plan.SlugNormalized || plan.RequestedSlug != "async_await_trivial" {
		t.Fatalf("expected SlugNormalized=true and RequestedSlug=async_await_trivial, got %+v", plan)
	}
	if plan.Dir != "goals/async-await-trivial" {
		t.Fatalf("plan.Dir = %q, want goals/async-await-trivial", plan.Dir)
	}
	if len(plan.Files) != 3 {
		t.Fatalf("expected 3 planned files (goal.md, facts.md, plan.md), got %d", len(plan.Files))
	}

	wantPaths := []string{
		"goals/async-await-trivial/goal.md",
		"goals/async-await-trivial/facts.md",
		"goals/async-await-trivial/plan.md",
	}
	for i, want := range wantPaths {
		if plan.Files[i].Path != want {
			t.Errorf("file[%d].Path = %q, want %q", i, plan.Files[i].Path, want)
		}
		if plan.Files[i].Action != "create" {
			t.Errorf("file[%d].Action = %q, want create", i, plan.Files[i].Action)
		}
		if strings.TrimSpace(plan.Files[i].Content) == "" {
			t.Errorf("file[%d].Content is empty", i)
		}
	}
	if !strings.Contains(plan.Files[0].Content, "a.py") || !strings.Contains(plan.Files[0].Content, "b.py") {
		t.Errorf("planned goal.md missing Files to Touch:\n%s", plan.Files[0].Content)
	}

	// Verify nothing was created on disk.
	if _, err := os.Stat(filepath.Join(dir, "goals")); !os.IsNotExist(err) {
		t.Fatalf("PlanCreateGoal must not create goals/ directory, stat err = %v", err)
	}
}

func TestPlanCreateGoalRejectsExistingWithoutOverwriteAndAllowsOverwrite(t *testing.T) {
	dir := t.TempDir()
	_, err := CreateGoal(CreateGoalParams{
		RootDir:      dir,
		Slug:         "demo-goal",
		Title:        "Demo",
		FilesToTouch: []string{"main.go"},
	})
	if err != nil {
		t.Fatalf("CreateGoal failed: %v", err)
	}

	if _, err := PlanCreateGoal(CreateGoalParams{
		RootDir:      dir,
		Slug:         "demo-goal",
		FilesToTouch: []string{"main.go"},
	}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected already exists error without Overwrite, got %v", err)
	}

	plan, err := PlanCreateGoal(CreateGoalParams{
		RootDir:      dir,
		Slug:         "demo-goal",
		FilesToTouch: []string{"main.go"},
		Overwrite:    true,
	})
	if err != nil {
		t.Fatalf("PlanCreateGoal with Overwrite failed: %v", err)
	}
	for _, f := range plan.Files {
		if f.Action != "overwrite" {
			t.Errorf("expected overwrite action for %s, got %q", f.Path, f.Action)
		}
	}
}
