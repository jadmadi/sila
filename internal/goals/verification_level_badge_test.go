package goals

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jadmadi/sila/internal/render"
)

func TestVerificationLevelBadgesInReadmeAndTerminal(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "goals"), 0o755); err != nil {
		t.Fatal(err)
	}
	res := &AuditResult{
		Project:          "demo",
		ProjectDir:       root,
		ImplementedCount: 3,
		VerifiedCount:    3,
		Goals: []Goal{
			{Slug: "doc-reviewed", Status: "implemented", Independent: true, VerificationStatus: "verified", VerificationLevel: LevelL1, Commit: "aaaa111"},
			{Slug: "tests-passed", Status: "implemented", Independent: true, VerificationStatus: "verified", VerificationLevel: LevelL2, Commit: "bbbb222"},
			{Slug: "full-audited", Status: "implemented", Independent: true, VerificationStatus: "verified", VerificationLevel: LevelL3, Commit: "cccc333"},
		},
	}

	if err := SyncReadmeWithOpts(root, res, SyncReadmeOptions{}); err != nil {
		t.Fatalf("SyncReadmeWithOpts: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "goals", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	readme := string(raw)
	for _, want := range []string{"reviewed 📜 (L1)", "verified ✅ (L2)", "audited 🛡️ (L3)"} {
		if !strings.Contains(readme, want) {
			t.Errorf("goals/README.md missing %q:\n%s", want, readme)
		}
	}

	origStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	PrintAuditTable(render.New(w, true), res, "")
	_ = w.Close()
	os.Stdout = origStdout
	termBytes, err := io.ReadAll(r)
	_ = r.Close()
	if err != nil {
		t.Fatal(err)
	}
	term := string(termBytes)
	for _, want := range []string{"[reviewed 📜 (L1)]", "[verified ✅ (L2)]", "[audited 🛡️ (L3)]"} {
		if !strings.Contains(term, want) {
			t.Errorf("terminal output missing %q:\n%s", want, term)
		}
	}
}

func TestCertifyMarkdownOmitsFactsCounts(t *testing.T) {
	prev := markdownEvidenceVerifier
	SetMarkdownEvidenceVerifier(func(_, _, _ string, data []byte) error {
		return nil
	})
	t.Cleanup(func() { SetMarkdownEvidenceVerifier(prev) })

	root := t.TempDir()
	slug := "md-omit-counts"
	goalDir := filepath.Join(root, "goals", slug)
	if err := os.MkdirAll(goalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte("# Goal: Omit Counts\n\n## Files to Touch\n- a.go\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	evPath := filepath.Join(goalDir, "evidence.md")
	if err := os.WriteFile(evPath, []byte("# Evidence\n\nVerdict: PASS\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cert, err := CertifyGoalWithOptions(root, slug, evPath, "reviewer-one", "reviewed", CertifyOptions{NoMemory: true, Reason: "unit test"})
	if err != nil {
		t.Fatalf("CertifyGoalWithOptions: %v", err)
	}
	if cert.EvidenceKind != "review_document" {
		t.Fatalf("evidence_kind = %q, want review_document", cert.EvidenceKind)
	}
	if cert.FactsPassed != 0 || cert.FactsTotal != 0 {
		t.Fatalf("expected 0 facts counts on review_document, got %d/%d", cert.FactsPassed, cert.FactsTotal)
	}

	raw, err := os.ReadFile(filepath.Join(goalDir, "certification.json"))
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	if _, hasPassed := parsed["facts_passed"]; hasPassed {
		t.Fatalf("certification.json must omit facts_passed for review_document:\n%s", string(raw))
	}
	if _, hasTotal := parsed["facts_total"]; hasTotal {
		t.Fatalf("certification.json must omit facts_total for review_document:\n%s", string(raw))
	}
}
