package workspace

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func writeGoal(t *testing.T, dir, slug string) {
	t.Helper()
	goalDir := filepath.Join(dir, "goals", slug)
	if err := os.MkdirAll(goalDir, 0o755); err != nil {
		t.Fatalf("mkdir goal: %v", err)
	}
	if err := os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte("# Goal: "+slug+"\n"), 0o644); err != nil {
		t.Fatalf("write goal: %v", err)
	}
}

func initRepo(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
}

func writeWorkspace(t *testing.T, root, name string, folders ...string) {
	t.Helper()
	body := `{"folders":[`
	for i, f := range folders {
		if i > 0 {
			body += ","
		}
		body += `{"path":"` + f + `"}`
	}
	body += `]}`
	if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
		t.Fatalf("write workspace: %v", err)
	}
}

func TestResolveSingleChild(t *testing.T) {
	root := t.TempDir()
	initRepo(t, root)
	writeWorkspace(t, root, "sila.code-workspace", "cli")
	cli := filepath.Join(root, "cli")
	initRepo(t, cli)
	writeGoal(t, cli, "demo")

	id, err := Resolve(root)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if id.ProjectID != "sila-cli" || id.ActiveDir != cli || id.Source != "single-child" {
		t.Fatalf("unexpected identity: %+v", id)
	}
	if id.WorkspaceID != "sila" || id.Ambiguous {
		t.Fatalf("unexpected workspace fields: %+v", id)
	}
}

func TestResolvePreferredChild(t *testing.T) {
	root := t.TempDir()
	initRepo(t, root)
	writeWorkspace(t, root, "sila.code-workspace", "alpha", "cli")
	for _, name := range []string{"alpha", "cli"} {
		dir := filepath.Join(root, name)
		initRepo(t, dir)
		writeGoal(t, dir, "demo")
	}

	id, err := Resolve(root)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if id.ProjectID != "sila-cli" || id.Source != "preferred-child" {
		t.Fatalf("unexpected identity: %+v", id)
	}
}

func TestResolveAmbiguous(t *testing.T) {
	root := t.TempDir()
	initRepo(t, root)
	writeWorkspace(t, root, "sila.code-workspace", "alpha", "beta")
	for _, name := range []string{"alpha", "beta"} {
		dir := filepath.Join(root, name)
		initRepo(t, dir)
		writeGoal(t, dir, "demo")
	}

	id, err := Resolve(root)
	if !errors.Is(err, ErrAmbiguous) {
		t.Fatalf("want ErrAmbiguous, got %v", err)
	}
	if !id.Ambiguous || len(id.Candidates) != 2 {
		t.Fatalf("unexpected ambiguity fields: %+v", id)
	}
	if id.Candidates[0] >= id.Candidates[1] {
		t.Fatalf("candidates not sorted: %v", id.Candidates)
	}
}

func TestResolveRootGoals(t *testing.T) {
	root := t.TempDir()
	initRepo(t, root)
	writeWorkspace(t, root, "sila.code-workspace", "cli")
	writeGoal(t, root, "root-demo")

	id, err := Resolve(root)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if id.ProjectID != "sila" || id.Source != "root-goals" {
		t.Fatalf("unexpected identity: %+v", id)
	}
}

func TestResolveSpecificChildDoesNotJumpToSibling(t *testing.T) {
	root := t.TempDir()
	initRepo(t, root)
	writeWorkspace(t, root, "sila.code-workspace", "cli", "worker")
	cli := filepath.Join(root, "cli")
	initRepo(t, cli)
	writeGoal(t, cli, "demo")
	worker := filepath.Join(root, "worker")
	initRepo(t, worker)

	id, err := Resolve(worker)
	if err != nil {
		t.Fatalf("Resolve(worker): %v", err)
	}
	if id.ActiveDir != worker || id.Source != "repo" {
		t.Fatalf("worker should not resolve to a sibling: %+v", id)
	}
}

func TestResolveSubdirectoryCollapsesToRepo(t *testing.T) {
	root := t.TempDir()
	initRepo(t, root)
	writeWorkspace(t, root, "sila.code-workspace", "cli")
	cli := filepath.Join(root, "cli")
	initRepo(t, cli)
	writeGoal(t, cli, "demo")
	sub := filepath.Join(cli, "internal", "store")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	id, err := Resolve(sub)
	if err != nil {
		t.Fatalf("Resolve(sub): %v", err)
	}
	if id.ActiveDir != cli || id.ProjectID != "sila-cli" {
		t.Fatalf("subdirectory did not collapse to repo: %+v", id)
	}
}

func TestResolveNoWorkspaceDerivesDir(t *testing.T) {
	root := t.TempDir()
	id, err := Resolve(root)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if id.Source != "derived" || id.ProjectID == "" {
		t.Fatalf("unexpected identity: %+v", id)
	}
}

func runGitWorkspaceTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
}

func TestLinkedWorktreeResolvesMainProjectIDAndKeepsLocalActiveDir(t *testing.T) {
	t.Run("external linked worktree of code-workspace child resolves sila-cli and preserves local ActiveDir", func(t *testing.T) {
		wsRoot := t.TempDir()
		writeWorkspace(t, wsRoot, "sila.code-workspace", "cli")
		cli := filepath.Join(wsRoot, "cli")
		if err := os.MkdirAll(cli, 0o755); err != nil {
			t.Fatal(err)
		}
		runGitWorkspaceTest(t, cli, "init", "-b", "main")
		writeGoal(t, cli, "demo")
		runGitWorkspaceTest(t, cli, "add", "-A")
		runGitWorkspaceTest(t, cli, "commit", "-m", "chore: seed")

		extWt := filepath.Join(t.TempDir(), "ext-wt-99")
		runGitWorkspaceTest(t, cli, "worktree", "add", "--detach", extWt, "HEAD")

		if mainRoot, ok := MainWorktreeRoot(extWt); !ok || !samePath(mainRoot, cli) {
			t.Fatalf("MainWorktreeRoot(%q) = (%q, %v), want (%q, true)", extWt, mainRoot, ok, cli)
		}
		if _, ok := MainWorktreeRoot(cli); ok {
			t.Fatalf("MainWorktreeRoot(main repo %q) should return false", cli)
		}
		if got, ok := DetectProjectID(extWt); !ok || got != "sila-cli" {
			t.Fatalf("DetectProjectID(%q) = (%q, %v), want (\"sila-cli\", true)", extWt, got, ok)
		}
		if got := ProjectID(extWt); got != "sila-cli" {
			t.Fatalf("ProjectID(%q) = %q, want \"sila-cli\"", extWt, got)
		}

		id, err := Resolve(extWt)
		if err != nil {
			t.Fatalf("Resolve(%q): %v", extWt, err)
		}
		if id.ProjectID != "sila-cli" {
			t.Fatalf("id.ProjectID = %q, want \"sila-cli\" (%+v)", id.ProjectID, id)
		}
		if id.WorkspaceID != "sila" {
			t.Fatalf("id.WorkspaceID = %q, want \"sila\" (%+v)", id.WorkspaceID, id)
		}
		if !samePath(id.WorkspaceRoot, wsRoot) {
			t.Fatalf("id.WorkspaceRoot = %q, want %q (%+v)", id.WorkspaceRoot, wsRoot, id)
		}
		if !samePath(id.ActiveDir, extWt) {
			t.Fatalf("id.ActiveDir = %q, want linked worktree %q (must NOT collapse to mainRepo %q)", id.ActiveDir, extWt, cli)
		}

		// Subdirectory inside the external linked worktree keeps ActiveDir bound to extWt.
		sub := filepath.Join(extWt, "goals", "demo")
		subID, err := Resolve(sub)
		if err != nil {
			t.Fatalf("Resolve(sub): %v", err)
		}
		if subID.ProjectID != "sila-cli" || !samePath(subID.ActiveDir, extWt) {
			t.Fatalf("Resolve(sub) = %+v, want ProjectID=sila-cli ActiveDir=%q", subID, extWt)
		}
	})

	t.Run("standalone repo external linked worktree resolves main repo slug and keeps local ActiveDir", func(t *testing.T) {
		mainRepo := filepath.Join(t.TempDir(), "my-app")
		if err := os.MkdirAll(mainRepo, 0o755); err != nil {
			t.Fatal(err)
		}
		runGitWorkspaceTest(t, mainRepo, "init", "-b", "main")
		if err := os.WriteFile(filepath.Join(mainRepo, "README.md"), []byte("# my-app\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitWorkspaceTest(t, mainRepo, "add", "-A")
		runGitWorkspaceTest(t, mainRepo, "commit", "-m", "chore: seed")

		extWt := filepath.Join(t.TempDir(), "wt-fix-42")
		runGitWorkspaceTest(t, mainRepo, "worktree", "add", "--detach", extWt, "HEAD")

		if got := ProjectID(extWt); got != "my-app" {
			t.Fatalf("ProjectID(%q) = %q, want \"my-app\"", extWt, got)
		}
		id, err := Resolve(extWt)
		if err != nil {
			t.Fatalf("Resolve(%q): %v", extWt, err)
		}
		if id.ProjectID != "my-app" {
			t.Fatalf("id.ProjectID = %q, want \"my-app\"", id.ProjectID)
		}
		if !samePath(id.ActiveDir, extWt) {
			t.Fatalf("id.ActiveDir = %q, want %q", id.ActiveDir, extWt)
		}
	})

	t.Run("marker fallback resolves worktree without commondir", func(t *testing.T) {
		mainRepo := filepath.Join(t.TempDir(), "marker-app")
		wtMeta := filepath.Join(mainRepo, ".git", "worktrees", "lane-1")
		if err := os.MkdirAll(wtMeta, 0o755); err != nil {
			t.Fatal(err)
		}
		extWt := filepath.Join(t.TempDir(), "lane-1")
		if err := os.MkdirAll(extWt, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(extWt, ".git"), []byte("gitdir: "+wtMeta+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := ProjectID(extWt); got != "marker-app" {
			t.Fatalf("ProjectID(%q) = %q, want \"marker-app\"", extWt, got)
		}

		nestedWt := filepath.Join(mainRepo, ".worktrees", "lane-2")
		if err := os.MkdirAll(nestedWt, 0o755); err != nil {
			t.Fatal(err)
		}
		if got := ProjectID(nestedWt); got != "marker-app" {
			t.Fatalf("ProjectID(%q) = %q, want \"marker-app\"", nestedWt, got)
		}
	})
}
