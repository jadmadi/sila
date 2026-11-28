package goals

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const pinPointsFixture = `# Facts: Example

## Observed Gap
Prose before the section.

## Git Pin Points
- goal created: ` + "`abc1234`" + `
- goal claimed: ` + "`abc1234`" + `
- goal first verification passed: ` + "`def5678`" + `

## Constraints
Prose after the section.
`

func TestGitPinPointsParse(t *testing.T) {
	pp := ParseGitPinPoints(pinPointsFixture)
	if pp.Created != "abc1234" || pp.Claimed != "abc1234" {
		t.Fatalf("created/claimed = %+v", pp)
	}
	if pp.FirstVerified != "def5678" {
		t.Fatalf("first_verified = %q", pp.FirstVerified)
	}
	if pp.Committed != "" || pp.LastVerified != "" {
		t.Fatalf("unexpected fields: %+v", pp)
	}

	invalid := "## Git Pin Points\n- goal created: `not-a-sha`\n- goal claimed: 123\n"
	if pp := ParseGitPinPoints(invalid); !pp.IsZero() {
		t.Fatalf("invalid SHAs accepted: %+v", pp)
	}
}

func TestGitPinPointsUpsertWriteOnceAndPreservesProse(t *testing.T) {
	dir := t.TempDir()
	factsPath := filepath.Join(dir, "facts.md")
	if err := os.WriteFile(factsPath, []byte(pinPointsFixture), 0o644); err != nil {
		t.Fatal(err)
	}

	err := UpsertGitPinPoints(factsPath, GitPinPoints{
		Created:       "ffff000",
		Claimed:       "feed123",
		Committed:     "c0ffee1",
		FirstVerified: "ffff000",
		LastVerified:  "cafe123",
	})
	if err != nil {
		t.Fatal(err)
	}
	got := readPinFacts(t, factsPath)
	if !strings.Contains(got, "Prose before the section.") || !strings.Contains(got, "Prose after the section.") {
		t.Fatalf("surrounding prose lost:\n%s", got)
	}
	pp := ParseGitPinPoints(got)
	if pp.Created != "abc1234" {
		t.Fatalf("created overwritten: %q", pp.Created)
	}
	if pp.FirstVerified != "def5678" {
		t.Fatalf("first_verified overwritten: %q", pp.FirstVerified)
	}
	if pp.Claimed != "abc1234" {
		t.Fatalf("claimed overwritten: %q", pp.Claimed)
	}
	if pp.Committed != "c0ffee1" || pp.LastVerified != "cafe123" {
		t.Fatalf("committed/last_verified = %+v", pp)
	}

	// Second verification advances LastVerified only.
	if err := UpsertGitPinPoints(factsPath, GitPinPoints{FirstVerified: "9999999", LastVerified: "9999999"}); err != nil {
		t.Fatal(err)
	}
	pp = ParseGitPinPoints(readPinFacts(t, factsPath))
	if pp.FirstVerified != "def5678" {
		t.Fatalf("first_verified advanced: %q", pp.FirstVerified)
	}
	if pp.LastVerified != "9999999" {
		t.Fatalf("last_verified = %q", pp.LastVerified)
	}

	// Idempotent: a no-op upsert leaves the bytes unchanged.
	before := readPinFacts(t, factsPath)
	if err := UpsertGitPinPoints(factsPath, GitPinPoints{FirstVerified: "9999999", LastVerified: "9999999"}); err != nil {
		t.Fatal(err)
	}
	if after := readPinFacts(t, factsPath); after != before {
		t.Fatalf("upsert is not idempotent:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

func TestGitPinPointsAppendsMissingSection(t *testing.T) {
	factsPath := filepath.Join(t.TempDir(), "facts.md")
	if err := os.WriteFile(factsPath, []byte("# Facts\n\n## Constraints\nKeep this.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := UpsertGitPinPoints(factsPath, GitPinPoints{Created: "abc1234"}); err != nil {
		t.Fatal(err)
	}
	got := readPinFacts(t, factsPath)
	if !strings.Contains(got, "## Git Pin Points") || !strings.Contains(got, "- goal created: `abc1234`") {
		t.Fatalf("missing section:\n%s", got)
	}
	if !strings.Contains(got, "## Constraints\nKeep this.") {
		t.Fatalf("existing section lost:\n%s", got)
	}
}

func TestCurrentShortSHAOutsideGit(t *testing.T) {
	if sha := CurrentShortSHA(t.TempDir()); sha != "" {
		t.Fatalf("non-git SHA = %q, want empty", sha)
	}
	if err := UpsertGitPinPoints(filepath.Join(t.TempDir(), "facts.md"), GitPinPoints{Created: "not-hex"}); err != nil {
		t.Fatalf("invalid upsert errored: %v", err)
	}
}

func TestScanGoalsExposesPinPoints(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "goals", "pin-goal")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"goal.md":  "# Goal: Pin Goal\n\n## Goal Description\nFixture.\n",
		"plan.md":  "# Plan\n\n- [x] Phase 1 - Do it\n",
		"facts.md": "# Facts\n\n## Git Pin Points\n- goal created: `abc1234`\n- goal last verification passed: `def5678`\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	audit, err := ScanGoals(root)
	if err != nil {
		t.Fatal(err)
	}
	var found *Goal
	for i := range audit.Goals {
		if audit.Goals[i].Slug == "pin-goal" {
			found = &audit.Goals[i]
		}
	}
	if found == nil {
		t.Fatal("pin-goal missing from audit")
	}
	if found.PinPoints == nil || found.PinPoints.Created != "abc1234" || found.PinPoints.LastVerified != "def5678" {
		t.Fatalf("pin points = %+v", found.PinPoints)
	}
}

func readPinFacts(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestGitPinPointsIgnoresFencedExample(t *testing.T) {
	facts := "# Facts\n\nExample:\n\n```markdown\n## Git Pin Points\n- goal created: `1111111`\n```\n\n## Git Pin Points\n- goal created: `abc1234`\n- goal last verification passed: `def5678`\n"
	pp := ParseGitPinPoints(facts)
	if pp.Created != "abc1234" || pp.LastVerified != "def5678" {
		t.Fatalf("parsed fenced example instead of real section: %+v", pp)
	}

	path := filepath.Join(t.TempDir(), "facts.md")
	if err := os.WriteFile(path, []byte(facts), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := UpsertGitPinPoints(path, GitPinPoints{LastVerified: "9999999"}); err != nil {
		t.Fatal(err)
	}
	got := readPinFacts(t, path)
	if !strings.Contains(got, "```markdown\n## Git Pin Points\n- goal created: `1111111`\n```") {
		t.Fatalf("fenced example was modified:\n%s", got)
	}
	pp = ParseGitPinPoints(got)
	if pp.Created != "abc1234" || pp.LastVerified != "9999999" {
		t.Fatalf("real section not updated: %+v", pp)
	}
}

func TestRecordVerifiedPinPointsWritesSection(t *testing.T) {
	root := t.TempDir()
	gitTest(t, root, "init", "-q")
	dir := filepath.Join(root, "goals", "pin-goal")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	factsPath := filepath.Join(dir, "facts.md")
	if err := os.WriteFile(factsPath, []byte("# Facts\n\n## Constraints\nKeep.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "goal.md"), []byte("# Goal: Pin\n\n## Goal Description\nFixture.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCommitAll(t, root, "docs(goals): add pin fixture")
	recordVerifiedPinPoints(root, "pin-goal")
	sha := CurrentShortSHA(root)
	if sha == "" {
		t.Fatal("short SHA unavailable")
	}
	pp := ParseGitPinPoints(readPinFacts(t, factsPath))
	if pp.FirstVerified != sha || pp.LastVerified != sha {
		t.Fatalf("pin points = %+v, want first/last %s", pp, sha)
	}
	if !strings.Contains(readPinFacts(t, factsPath), "## Constraints\nKeep.") {
		t.Fatal("existing facts section lost")
	}
}

func TestCertifyBindsVerificationAfterPinPointWrite(t *testing.T) {
	root := t.TempDir()
	gitTest(t, root, "init", "-q")
	slug := "pin-cert-goal"
	dir := filepath.Join(root, "goals", slug)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	goal := "---\nfiles_to_touch:\n  - internal/example.go\n---\n# Goal: Pin Cert Goal\n\n## Goal Description\nFixture.\n"
	if err := os.WriteFile(filepath.Join(dir, "goal.md"), []byte(goal), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plan.md"), []byte("# Plan\n\n- [x] Phase 1 - Do it\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "facts.md"), []byte("# Facts\n\n## Constraints\nKeep this.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "internal"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "internal", "example.go"), []byte("package example\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	evidence := filepath.Join(root, "facts-result.json")
	ev := `{"facts":[{"id":"f1","fact":"works","automatedVerification":true,"passed":true}]}`
	if err := os.WriteFile(evidence, []byte(ev), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCommitAll(t, root, "feat: add pin cert fixture (goals/"+slug+"/goal.md)")

	if _, err := CertifyGoal(root, slug, evidence, "@agent", "fixture"); err != nil {
		t.Fatalf("certify: %v", err)
	}
	rec, err := LoadVerification(root, slug)
	if err != nil || rec == nil {
		t.Fatalf("load verification: %v", err)
	}
	state, changed, err := ComputeVerificationState(root, slug, rec)
	if err != nil {
		t.Fatal(err)
	}
	if state != StateVerified {
		t.Fatalf("verification state = %s after certification (changed: %v); pin points must be written before the spec hash", state, changed)
	}
	pp := ParseGitPinPoints(readPinFacts(t, filepath.Join(dir, "facts.md")))
	if pp.FirstVerified == "" || pp.LastVerified == "" {
		t.Fatalf("pin points missing after certification: %+v", pp)
	}
	if !strings.Contains(readPinFacts(t, filepath.Join(dir, "facts.md")), "## Constraints\nKeep this.") {
		t.Fatal("facts prose lost during pin point write")
	}
}

func TestStripGitPinPointsSection(t *testing.T) {
	fixtures := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "empty",
			input: "",
			want:  "",
		},
		{
			name:  "only_pinpoints",
			input: "## Git Pin Points\n- goal created: `abc1234`\n",
			want:  "",
		},
		{
			name:  "without_pinpoints",
			input: "# Facts\n\n## Constraints\nKeep this.\n",
			want:  "# Facts\n\n## Constraints\nKeep this.\n",
		},
		{
			name:  "trailing_pinpoints",
			input: "# Facts\n\n## Constraints\nKeep this.\n\n## Git Pin Points\n- goal created: `abc1234`\n- goal last verification passed: `def5678`\n",
			want:  "# Facts\n\n## Constraints\nKeep this.\n",
		},
		{
			name:  "middle_pinpoints_preserves_appendix",
			input: "# Facts\n\n## Observed\nLine A.\n\n## Git Pin Points\n- goal created: `abc1234`\n\n## Appendix\nKeep appendix.\n",
			want:  "# Facts\n\n## Observed\nLine A.\n\n## Appendix\nKeep appendix.\n",
		},
		{
			name:  "fenced_heading_preserved_real_stripped",
			input: "# Facts\n\n```markdown\n## Git Pin Points\n- goal created: `1111111`\n```\n\n## Git Pin Points\n- goal created: `abc1234`\n\n## Appendix\nStill here.\n",
			want:  "# Facts\n\n```markdown\n## Git Pin Points\n- goal created: `1111111`\n```\n\n## Appendix\nStill here.\n",
		},
		{
			name:  "crlf_normalized",
			input: "# Facts\r\n\r\n## Observed\r\nLine A.\r\n\r\n## Git Pin Points\r\n- goal created: `abc1234`\r\n\r\n## Appendix\r\nTail.\r\n",
			want:  "# Facts\n\n## Observed\nLine A.\n\n## Appendix\nTail.\n",
		},
	}

	pp := GitPinPoints{
		Created:       "abc1234",
		Claimed:       "badc0de",
		Committed:     "c0ffee1",
		FirstVerified: "def5678",
		LastVerified:  "9999999",
	}
	section := renderGitPinPoints(pp)

	for _, tc := range fixtures {
		t.Run(tc.name, func(t *testing.T) {
			got := StripGitPinPointsSection(tc.input)
			if got != tc.want {
				t.Fatalf("StripGitPinPointsSection:\ngot:\n%q\nwant:\n%q", got, tc.want)
			}
			withPP := replaceGitPinPointsSection(tc.input, section)
			after := StripGitPinPointsSection(withPP)
			if after != got {
				t.Fatalf("pinpoint invariance broken:\nbefore:\n%q\nafter:\n%q", got, after)
			}
		})
	}

	base := "# Facts\n\n## Observed\nLine A.\n\n## Git Pin Points\n- goal created: `abc1234`\n\n## Appendix\nTail.\n"
	edited := strings.Replace(base, "Line A.", "Line B.", 1)
	if StripGitPinPointsSection(base) == StripGitPinPointsSection(edited) {
		t.Fatal("editing prose outside ## Git Pin Points must change StripGitPinPointsSection output")
	}
}
