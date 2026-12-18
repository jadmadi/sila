package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jadmadi/sila/internal/render"
)

func TestGoalsCreateHelpIncludesRequiredFlags(t *testing.T) {
	ui := render.New(os.Stdout, true)

	var genericBuf bytes.Buffer
	subcommandUsageTo("goals", ui, &genericBuf)
	genericHelp := genericBuf.String()
	for _, want := range []string{"--files", "--touch", "--dry-run", "--reviewer", "--self-certify"} {
		if !strings.Contains(genericHelp, want) {
			t.Errorf("generic `sila goals --help` missing %q", want)
		}
	}

	var createBuf bytes.Buffer
	if !subcommandActionUsageTo("goals", "create", ui, &createBuf) {
		t.Fatal("expected dedicated help for `goals create`")
	}
	createHelp := createBuf.String()
	for _, want := range []string{
		"sila goals create",
		"--files=<path,...>",
		"--touch",
		"--dry-run",
		"--json",
		"^[a-z0-9]+(?:-[a-z0-9]+)*$",
	} {
		if !strings.Contains(createHelp, want) {
			t.Errorf("`sila goals create --help` missing %q", want)
		}
	}
}

func TestCLIGoalsCreateHelpDryRunAndSlugNormalization(t *testing.T) {
	bin := buildSilaTestBinary(t)
	repoDir := t.TempDir()

	// 1. `sila goals create --help` prints create-specific help with --files/--touch.
	cmd := exec.Command(bin, "goals", "create", "--help")
	cmd.Dir = repoDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("sila goals create --help failed: %v\n%s", err, string(out))
	}
	helpText := string(out)
	if !strings.Contains(helpText, "sila goals create") || !strings.Contains(helpText, "--files=") || !strings.Contains(helpText, "--dry-run") {
		t.Fatalf("unexpected `sila goals create --help` output:\n%s", helpText)
	}

	// 2. `--dry-run --json` exits non-zero when required `--files` is missing.
	cmd = exec.Command(bin, "goals", "create", "demo_slug", "--dry-run", "--json")
	cmd.Dir = repoDir
	out, err = cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("expected non-zero exit when --files is omitted with --dry-run --json; out:\n%s", string(out))
	}
	if _, statErr := os.Stat(filepath.Join(repoDir, "goals")); !os.IsNotExist(statErr) {
		t.Fatalf("failed dry-run must not create goals/ directory")
	}

	// 3. `--dry-run --json` with valid `--files` previews files and reports normalized slug without writing.
	cmd = exec.Command(bin, "goals", "create", "async_await_trivial", "--title=Async Test", "--files=a.py,b.py", "--dry-run", "--json")
	cmd.Dir = repoDir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("sila goals create --dry-run --json failed: %v\nstdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
	}
	var payload struct {
		DryRun         bool   `json:"dry_run"`
		Created        bool   `json:"created"`
		Slug           string `json:"slug"`
		RequestedSlug  string `json:"requested_slug"`
		SlugNormalized bool   `json:"slug_normalized"`
		Dir            string `json:"dir"`
		Files          []struct {
			Path    string `json:"path"`
			Action  string `json:"action"`
			Content string `json:"content"`
		} `json:"files"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal dry-run JSON: %v\nraw:\n%s", err, stdout.String())
	}
	if !payload.DryRun || payload.Created {
		t.Fatalf("expected dry_run=true created=false, got %+v", payload)
	}
	if payload.Slug != "async-await-trivial" || payload.RequestedSlug != "async_await_trivial" || !payload.SlugNormalized {
		t.Fatalf("unexpected slug normalization fields: %+v", payload)
	}
	if payload.Dir != "goals/async-await-trivial" || len(payload.Files) != 3 {
		t.Fatalf("unexpected planned dir/files: %+v", payload)
	}
	if _, statErr := os.Stat(filepath.Join(repoDir, "goals")); !os.IsNotExist(statErr) {
		t.Fatalf("dry-run must not write goals/ to disk")
	}

	// 4. Real create with underscored slug emits an explicit normalization warning on stderr.
	cmd = exec.Command(bin, "goals", "create", "async_await_trivial", "--title=Async Test", "--files=a.py")
	cmd.Dir = repoDir
	stdout.Reset()
	stderr.Reset()
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("sila goals create failed: %v\nstdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), `requested slug "async_await_trivial" normalized to "async-await-trivial"`) {
		t.Fatalf("expected slug normalization warning on stderr, got:\n%s", stderr.String())
	}
	if _, statErr := os.Stat(filepath.Join(repoDir, "goals", "async-await-trivial", "goal.md")); statErr != nil {
		t.Fatalf("expected goals/async-await-trivial/goal.md to exist: %v", statErr)
	}
}

func buildSilaTestBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "sila-test")
	cmd := exec.Command("go", "build", "-o", bin, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build cmd/sila failed: %v\n%s", err, string(out))
	}
	return bin
}
