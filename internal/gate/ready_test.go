package gate

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func readyRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.test",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.test")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "LICENSE"), []byte("MIT\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".github", "workflows"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".github", "workflows", "ci.yml"), []byte("name: ci\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-qm", "init")
	run("tag", "v1.2.3")
	run("remote", "add", "origin", "https://github.com/example/project.git")
	return dir
}

func rowStatus(rep *ReadyReport, name string) string {
	for _, row := range rep.Rows {
		if row.Name == name {
			return row.Status
		}
	}
	return ""
}

func TestRunReadyChecksCleanAwesomeGo(t *testing.T) {
	rep, err := RunReadyChecks(ReadyOptions{RepoRoot: readyRepo(t), Target: "awesome-go"})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Clean {
		t.Fatalf("expected clean report: %+v", rep.Rows)
	}
	for _, name := range []string{"semver-tag", "license", "ci", "origin"} {
		if rowStatus(rep, name) != "pass" {
			t.Fatalf("%s = %s, want pass: %+v", name, rowStatus(rep, name), rep.Rows)
		}
	}
	if rowStatus(rep, "linter") != "skip" || rowStatus(rep, "pkg-index") != "skip" {
		t.Fatalf("expected offline skips: %+v", rep.Rows)
	}
	if !strings.Contains(rep.Snippet, "https://github.com/example/project") {
		t.Fatalf("snippet = %q", rep.Snippet)
	}
}

func TestRunReadyChecksFailsMissingTagAndLicense(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command("git", "-C", dir, "init", "-q")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	rep, err := RunReadyChecks(ReadyOptions{RepoRoot: dir, Target: "awesome-go"})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Clean {
		t.Fatal("missing tag, license, CI, and origin must fail")
	}
	for _, name := range []string{"semver-tag", "license", "ci", "origin"} {
		if rowStatus(rep, name) != "fail" {
			t.Fatalf("%s = %s, want fail: %+v", name, rowStatus(rep, name), rep.Rows)
		}
	}
}

func TestRunReadyChecksUnknownTarget(t *testing.T) {
	if _, err := RunReadyChecks(ReadyOptions{RepoRoot: t.TempDir(), Target: "crates"}); err == nil {
		t.Fatal("unknown target must error")
	}
}

func TestRunReadyChecksNetworkRequiresModule(t *testing.T) {
	rep, err := RunReadyChecks(ReadyOptions{RepoRoot: readyRepo(t), Target: "pkg", Network: true})
	if err != nil {
		t.Fatal(err)
	}
	if rowStatus(rep, "pkg-index") != "fail" {
		t.Fatalf("network lookup without go.mod must fail: %+v", rep.Rows)
	}
}
