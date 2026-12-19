package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func initResumeFixtureGit(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.name", "Sila Fixture"},
		{"config", "user.email", "fixture@example.invalid"},
		{"config", "commit.gpgsign", "false"},
	} {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v in %s: %v\n%s", args, dir, err, string(out))
		}
	}
}

func runResumeFixtureGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func setupParentWithSiblingRepos(t *testing.T, parentMode string) (st *Store, p, other Project, root, otherRoot, sha string, localMsg, foreignMsg int64) {
	t.Helper()
	parent := t.TempDir()
	switch parentMode {
	case "no_marker":
		// Plain directory with no ancestor Git markers.
	case "empty_dot_git":
		if err := os.MkdirAll(filepath.Join(parent, ".git"), 0o700); err != nil {
			t.Fatal(err)
		}
	case "initialized_outer_repo":
		initResumeFixtureGit(t, parent)
		if err := os.WriteFile(filepath.Join(parent, "outer.txt"), []byte("outer\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		runResumeFixtureGit(t, parent, "add", "outer.txt")
		runResumeFixtureGit(t, parent, "commit", "-m", "chore: outer repo")
	default:
		t.Fatalf("unknown parentMode %q", parentMode)
	}

	root = filepath.Join(parent, "repo-a")
	otherRoot = filepath.Join(parent, "repo-b")
	for _, d := range []string{root, otherRoot} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		initResumeFixtureGit(t, d)
	}

	var err error
	st, err = Open(filepath.Join(t.TempDir(), "roots.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	p, err = st.EnsureProject(root)
	if err != nil {
		t.Fatal(err)
	}
	other, err = st.EnsureProject(otherRoot)
	if err != nil {
		t.Fatal(err)
	}
	if p.Path == other.Path || p.ID == other.ID {
		t.Fatalf("[%s] sibling repos must have distinct canonical paths and IDs: p=%+v other=%+v", parentMode, p, other)
	}
	if CanonicalProjectPath(root) == CanonicalProjectPath(parent) {
		t.Fatalf("[%s] child repo %s collapsed onto outer parent %s", parentMode, root, parent)
	}

	if err := os.WriteFile(filepath.Join(root, "evidence.go"), []byte("package evidence\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runResumeFixtureGit(t, root, "add", "evidence.go")
	runResumeFixtureGit(t, root, "commit", "-m", "feat: add evidence")
	sha = runResumeFixtureGit(t, root, "rev-parse", "HEAD")

	if err := os.WriteFile(filepath.Join(otherRoot, "sibling.go"), []byte("package sibling\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runResumeFixtureGit(t, otherRoot, "add", "sibling.go")
	runResumeFixtureGit(t, otherRoot, "commit", "-m", "feat: add sibling")

	for _, d := range []Doc{
		{ID: "doc_owner", ProjectID: p.ID, Title: "Owner", Content: "owner bytes"},
		{ID: "doc_sibling", ProjectID: other.ID, Title: "Sibling", Content: "sibling bytes"},
	} {
		if err := st.InsertDoc(d); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if _, _, err := st.WriteRun("roots-fixture", "codex", "", []LoadMessage{
		{ProjectID: p.ID, ContentHash: "h-owner", TS: now, Role: "user", Content: "owner msg", Tool: "codex"},
		{ProjectID: other.ID, ContentHash: "h-sibling", TS: now, Role: "user", Content: "sibling msg", Tool: "codex"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.DB.QueryRow(`SELECT id FROM messages WHERE project_id=?`, p.ID).Scan(&localMsg); err != nil {
		t.Fatal(err)
	}
	if err := st.DB.QueryRow(`SELECT id FROM messages WHERE project_id=?`, other.ID).Scan(&foreignMsg); err != nil {
		t.Fatal(err)
	}
	for _, f := range []Fact{
		{ID: "stmt_owner", ProjectID: p.ID, Claim: "owner claim"},
		{ID: "stmt_sibling", ProjectID: other.ID, Claim: "sibling claim"},
	} {
		if err := st.UpsertFact(f); err != nil {
			t.Fatal(err)
		}
	}
	return st, p, other, root, otherRoot, sha, localMsg, foreignMsg
}

func TestResumeRoots(t *testing.T) {
	for _, mode := range []string{"no_marker", "empty_dot_git", "initialized_outer_repo"} {
		t.Run(mode, func(t *testing.T) {
			st, p, other, root, _, sha, localMsg, _ := setupParentWithSiblingRepos(t, mode)

			cases := []struct {
				name, kind, id, span string
			}{
				{name: "local-file", kind: "file", id: "evidence.go"},
				{name: "abs-local-file", kind: "file", id: filepath.Join(root, "evidence.go")},
				{name: "local-doc", kind: "doc", id: "doc_owner", span: "bytes:0-5"},
				{name: "local-message", kind: "message", id: "msg:" + strconv.FormatInt(localMsg, 10)},
				{name: "local-commit", kind: "git_commit", id: sha},
			}
			for _, tc := range cases {
				// Must verify in owner project.
				ownerA := Assertion{
					ID:           "owner_" + tc.name,
					ProjectID:    p.ID,
					StatementID:  "stmt_owner",
					EvidenceType: tc.kind,
					EvidenceID:   tc.id,
					EvidenceRef:  tc.span,
				}
				if err := st.InsertAssertion(ownerA); err != nil {
					t.Fatalf("InsertAssertion(%s): %v", ownerA.ID, err)
				}
				rows, err := st.AssertionsForStatement("stmt_owner")
				if err != nil {
					t.Fatal(err)
				}
				matched := false
				for _, r := range rows {
					if r.ID == ownerA.ID {
						matched = true
						if !r.Verified {
							t.Fatalf("[%s] expected %s verified in owner project, got %+v", mode, tc.name, r)
						}
					}
				}
				if !matched {
					t.Fatalf("[%s] missing assertion %s", mode, ownerA.ID)
				}

				// Same evidence must NOT verify in sibling project.
				foreignA := Assertion{
					ID:           "sibling_" + tc.name,
					ProjectID:    other.ID,
					StatementID:  "stmt_sibling",
					EvidenceType: tc.kind,
					EvidenceID:   tc.id,
					EvidenceRef:  tc.span,
				}
				if err := st.InsertAssertion(foreignA); err != nil {
					t.Fatalf("InsertAssertion(%s): %v", foreignA.ID, err)
				}
				sibRows, err := st.AssertionsForStatement("stmt_sibling")
				if err != nil {
					t.Fatal(err)
				}
				for _, r := range sibRows {
					if r.ID == foreignA.ID && r.Verified {
						t.Fatalf("[%s] owner evidence %s must NOT verify in sibling project: %+v", mode, tc.name, r)
					}
				}
			}
		})
	}
}

func TestResumeRootsReject(t *testing.T) {
	st, p, other, root, otherRoot, _, _, foreignMsg := setupParentWithSiblingRepos(t, "initialized_outer_repo")
	if p.ID == other.ID || p.Path == other.Path {
		t.Fatalf("must never accept a shared parent ID: p=%+v other=%+v", p, other)
	}

	siblingFile := filepath.Join(otherRoot, "sibling.go")
	symlinkEscape := filepath.Join(root, "escape.go")
	if err := os.Symlink(siblingFile, symlinkEscape); err != nil {
		t.Fatal(err)
	}

	rejectCases := []struct {
		name, kind, id string
	}{
		{name: "symlink-into-sibling", kind: "file", id: "escape.go"},
		{name: "abs-path-into-sibling", kind: "file", id: siblingFile},
		{name: "rel-path-into-sibling", kind: "file", id: "../repo-b/sibling.go"},
		{name: "foreign-message", kind: "message", id: "msg:" + strconv.FormatInt(foreignMsg, 10)},
		{name: "foreign-doc", kind: "doc", id: "doc_sibling"},
	}
	for _, tc := range rejectCases {
		t.Run(tc.name, func(t *testing.T) {
			a := Assertion{
				ID:           "reject_" + tc.name,
				ProjectID:    p.ID,
				StatementID:  "stmt_owner",
				EvidenceType: tc.kind,
				EvidenceID:   tc.id,
				Verified:     true,
				VerifiedAt:   "2025-01-01T00:00:00Z",
			}
			if err := st.InsertAssertion(a); err != nil {
				t.Fatal(err)
			}
			rows, err := st.AssertionsForStatement("stmt_owner")
			if err != nil {
				t.Fatal(err)
			}
			for _, got := range rows {
				if got.ID == a.ID {
					if got.Verified {
						t.Fatalf("%s unexpectedly verified: %+v", tc.name, got)
					}
					if strings.TrimSpace(got.VerificationError) == "" {
						t.Fatalf("%s rejected without reason: %+v", tc.name, got)
					}
					if got.VerifiedAt != "" {
						t.Fatalf("%s did not clear old VerifiedAt: %+v", tc.name, got)
					}
				}
			}
		})
	}

	// Deleted evidence file must fail stale reconciliation, record reason, and clear old timestamp.
	t.Run("deleted-evidence-clears-timestamp", func(t *testing.T) {
		a := Assertion{
			ID:           "will_delete",
			ProjectID:    p.ID,
			StatementID:  "stmt_owner",
			EvidenceType: "file",
			EvidenceID:   "evidence.go",
		}
		if err := st.InsertAssertion(a); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(root, "evidence.go")); err != nil {
			t.Fatal(err)
		}
		if _, err := st.ReconcileAssertionLineage(root, p.ID); err != nil {
			t.Fatalf("ReconcileAssertionLineage: %v", err)
		}
		rows, err := st.AssertionsForStatement("stmt_owner")
		if err != nil {
			t.Fatal(err)
		}
		for _, got := range rows {
			if got.ID == "will_delete" {
				if got.Verified {
					t.Fatalf("deleted file still marked verified: %+v", got)
				}
				if strings.TrimSpace(got.VerificationError) == "" {
					t.Fatalf("deleted file missing rejection reason: %+v", got)
				}
				if got.VerifiedAt != "" {
					t.Fatalf("deleted file did not clear VerifiedAt: %+v", got)
				}
			}
		}
	})
}
