package gate

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const unmaskedWrangler = `{
  "name": "worker-app",
  "account_id": "a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4",
  "d1_databases": [
    {
      "binding": "DB",
      "database_name": "test-db",
      "database_id": "12345678-1234-1234-1234-123456789abc"
    }
  ]
}`

const maskedWrangler = `{
  "name": "worker-app",
  "account_id": "<CLOUDFLARE_ACCOUNT_ID>",
  "d1_databases": [
    {
      "binding": "DB",
      "database_name": "test-db",
      "database_id": "00000000-0000-0000-0000-000000000000"
    }
  ]
}`

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// stageMaskedWrangler writes maskedWrangler into the repository index while the
// working tree keeps unmaskedWrangler, simulating a cfclean clean filter.
func stageMaskedWrangler(t *testing.T, repoDir, relPath string) {
	t.Helper()
	cmd := exec.Command("git", "-C", repoDir, "hash-object", "-w", "--stdin")
	cmd.Stdin = strings.NewReader(maskedWrangler)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("hash-object failed: %v", err)
	}
	hash := strings.TrimSpace(string(out))
	gitRun(t, repoDir, "update-index", "--add", "--cacheinfo", "100644", hash, relPath)
}

func TestAuditCFCleanNonWorker(t *testing.T) {
	tempDir := t.TempDir()
	res := AuditCFClean(tempDir, nil)
	if !res.Skipped {
		t.Errorf("expected AuditCFClean to skip non-worker repo, got skipped=%v", res.Skipped)
	}
}

func TestAuditCFCleanClean(t *testing.T) {
	tempDir := t.TempDir()
	wranglerContent := `{
  "name": "worker-app",
  "account_id": "<CLOUDFLARE_ACCOUNT_ID>",
  "d1_databases": [
    {
      "binding": "DB",
      "database_name": "test-db",
      "database_id": "00000000-0000-0000-0000-000000000000"
    }
  ]
}`
	if err := os.WriteFile(filepath.Join(tempDir, "wrangler.jsonc"), []byte(wranglerContent), 0o644); err != nil {
		t.Fatal(err)
	}

	res := AuditCFClean(tempDir, nil)
	if res.Skipped {
		t.Errorf("expected worker project to not be skipped")
	}
	if !res.Clean {
		t.Errorf("expected clean result for placeholder credentials, got %d violations: %+v", len(res.Violations), res.Violations)
	}
}

func TestAuditCFCleanUnmaskedCredentials(t *testing.T) {
	tempDir := t.TempDir()
	wranglerContent := `{
  "name": "worker-app",
  "account_id": "a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4",
  "d1_databases": [
    {
      "binding": "DB",
      "database_name": "test-db",
      "database_id": "12345678-1234-1234-1234-123456789abc"
    }
  ]
}`
	if err := os.WriteFile(filepath.Join(tempDir, "wrangler.json"), []byte(wranglerContent), 0o644); err != nil {
		t.Fatal(err)
	}

	res := AuditCFClean(tempDir, nil)
	if res.Clean {
		t.Errorf("expected unmasked credentials to fail audit")
	}
	if len(res.Violations) < 2 {
		t.Errorf("expected at least 2 violations (account_id and database_id), got %d: %+v", len(res.Violations), res.Violations)
	}
}

func TestScanFileForCFCredentials(t *testing.T) {
	content := []byte(`
# Cloudflare config
account_id = "0123456789abcdef0123456789abcdef"
database_id = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
`)
	violations := ScanFileForCFCredentials("wrangler.toml", content, "", "")
	if len(violations) != 2 {
		t.Errorf("expected 2 violations for TOML syntax, got %d", len(violations))
	}

	cleanContent := []byte(`
# Cloudflare config
account_id = "<CLOUDFLARE_ACCOUNT_ID>"
database_id = "00000000-0000-0000-0000-000000000000"
`)
	cleanViolations := ScanFileForCFCredentials("wrangler.toml", cleanContent, "", "")
	if len(cleanViolations) != 0 {
		t.Errorf("expected 0 violations for clean TOML, got %d", len(cleanViolations))
	}
}

func TestAuditCFCleanUsesIndexOverWorkingTree(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	tempDir := t.TempDir()
	gitRun(t, tempDir, "init", "-q")
	if err := os.WriteFile(filepath.Join(tempDir, "wrangler.jsonc"), []byte(unmaskedWrangler), 0o644); err != nil {
		t.Fatal(err)
	}
	stageMaskedWrangler(t, tempDir, "wrangler.jsonc")

	res := AuditCFClean(tempDir, nil)
	if !res.Clean {
		t.Fatalf("expected clean audit for masked index content, got %d violations: %+v", len(res.Violations), res.Violations)
	}

	// The working tree must keep the real identifiers for local deploys.
	data, err := os.ReadFile(filepath.Join(tempDir, "wrangler.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4") {
		t.Errorf("expected working tree to keep unmasked account id")
	}
}

func TestAuditCFCleanNestedRepoUsesIndex(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	outer := t.TempDir()
	inner := filepath.Join(outer, "app")
	if err := os.Mkdir(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, inner, "init", "-q")
	if err := os.WriteFile(filepath.Join(inner, "wrangler.jsonc"), []byte(unmaskedWrangler), 0o644); err != nil {
		t.Fatal(err)
	}
	stageMaskedWrangler(t, inner, "wrangler.jsonc")

	res := AuditCFClean(outer, nil)
	if !res.Clean {
		t.Fatalf("expected clean audit for nested repo with masked index, got %d violations: %+v", len(res.Violations), res.Violations)
	}
	if res.FilesScanned != 1 {
		t.Errorf("expected 1 scanned manifest, got %d", res.FilesScanned)
	}
}

func TestAuditCFCleanUntrackedWorkingTreeStillFails(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	tempDir := t.TempDir()
	gitRun(t, tempDir, "init", "-q")
	if err := os.WriteFile(filepath.Join(tempDir, "wrangler.jsonc"), []byte(unmaskedWrangler), 0o644); err != nil {
		t.Fatal(err)
	}

	res := AuditCFClean(tempDir, nil)
	if res.Clean {
		t.Fatal("expected untracked unmasked manifest to fail audit")
	}
}

func TestAuditCFCleanSmudgeActiveKeepsCleanIndex(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	tempDir := t.TempDir()
	gitRun(t, tempDir, "init", "-q")
	gitRun(t, tempDir, "config", "filter.cfclean.smudge", "cfclean smudge")
	if err := os.WriteFile(filepath.Join(tempDir, "wrangler.jsonc"), []byte(unmaskedWrangler), 0o644); err != nil {
		t.Fatal(err)
	}
	stageMaskedWrangler(t, tempDir, "wrangler.jsonc")

	res := AuditCFClean(tempDir, nil)
	if !res.Clean {
		t.Fatalf("clean index with smudged working tree must pass: %+v", res.Violations)
	}
	if !res.SmudgeActive {
		t.Fatal("expected SmudgeActive to report the configured smudge filter")
	}

	// A dirty index still fails closed even with the smudge filter active.
	gitRun(t, tempDir, "config", "filter.cfclean.clean", "cat")
	gitRun(t, tempDir, "add", "wrangler.jsonc")
	res = AuditCFClean(tempDir, nil)
	if res.Clean {
		t.Fatal("index blob with real identifiers must fail the audit")
	}
}
