package assess

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIsCFWorkerProject(t *testing.T) {
	tmpDir := t.TempDir()

	// 1. Initially empty directory
	if IsCFWorkerProject(tmpDir) {
		t.Fatalf("expected false for empty directory")
	}

	// 2. Directory with wrangler.jsonc
	wranglerPath := filepath.Join(tmpDir, "wrangler.jsonc")
	if err := os.WriteFile(wranglerPath, []byte(`{"name": "test-worker"}`), 0644); err != nil {
		t.Fatalf("failed to write wrangler.jsonc: %v", err)
	}
	if !IsCFWorkerProject(tmpDir) {
		t.Fatalf("expected true for directory with wrangler.jsonc")
	}
	_ = os.Remove(wranglerPath)

	// 3. Directory with sub-repo worker/wrangler.toml
	subDir := filepath.Join(tmpDir, "worker")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatalf("failed to create worker subdir: %v", err)
	}
	tomlPath := filepath.Join(subDir, "wrangler.toml")
	if err := os.WriteFile(tomlPath, []byte(`name = "test-worker"`), 0644); err != nil {
		t.Fatalf("failed to write wrangler.toml: %v", err)
	}
	if !IsCFWorkerProject(tmpDir) {
		t.Fatalf("expected true when child directory contains wrangler.toml")
	}
}

func TestScanCFWorkerDiff_Secret500Masking(t *testing.T) {
	diffWith500Masking := `diff --git a/src/middleware/auth.ts b/src/middleware/auth.ts
new file mode 100644
index 0000000..1111111
--- /dev/null
+++ b/src/middleware/auth.ts
@@ -0,0 +1,15 @@
+export async function authMiddleware(c, next) {
+  const secret = c.req.header("X-Custom-Secret");
+  if (!secret) {
+    return c.text("Unauthorized: missing secret", 500);
+  }
+  if (secret !== c.env.AUTH_SECRET) {
+    throw new Error("Unauthorized: invalid secret token");
+  }
+  await next();
+}`

	violations := ScanCFWorkerDiff(diffWith500Masking)
	if len(violations) != 1 {
		t.Fatalf("expected only the 500 return to be flagged, got %d: %+v", len(violations), violations)
	}
	if violations[0].LineNumber != 4 {
		t.Fatalf("expected the 500 return on line 4, got line %d", violations[0].LineNumber)
	}
	for _, v := range violations {
		if v.LineNumber == 7 {
			t.Fatalf("plain throw new Error(\"unauthorized\") must not be a 500-mask violation")
		}
	}
}

func TestScanCFWorkerDiff_ValidAuthClean(t *testing.T) {
	cleanDiff := `diff --git a/src/middleware/auth.ts b/src/middleware/auth.ts
new file mode 100644
index 0000000..1111111
--- /dev/null
+++ b/src/middleware/auth.ts
@@ -0,0 +1,12 @@
+export async function authMiddleware(c, next) {
+  const secret = c.req.header("X-Custom-Secret");
+  if (!secret) {
+    return c.text("Unauthorized: missing secret", 401);
+  }
+  if (secret !== c.env.AUTH_SECRET) {
+    return c.text("Forbidden: invalid secret", 403);
+  }
+  await next();
+}`

	violations := ScanCFWorkerDiff(cleanDiff)
	if len(violations) != 0 {
		t.Fatalf("expected 0 violations for clean 401/403 auth, got %d: %+v", len(violations), violations)
	}
}

func TestScanCFWorkerDiff_TestNodeEnvCheck(t *testing.T) {
	diffWithNodeEnvInTest := `diff --git a/src/routes/api.test.ts b/src/routes/api.test.ts
new file mode 100644
index 0000000..2222222
--- /dev/null
+++ b/src/routes/api.test.ts
@@ -0,0 +1,8 @@
+import { describe, it, expect } from "vitest";
+
+describe("Worker route", () => {
+  it("runs only in test env", () => {
+    expect(process.env.NODE_ENV).toBe("test");
+  });
+});`

	violations := ScanCFWorkerDiff(diffWithNodeEnvInTest)
	if len(violations) != 1 {
		t.Fatalf("expected 1 violation for process.env.NODE_ENV in test file, got %d", len(violations))
	}

	if violations[0].RuleID != "cf-test-node-env-check" {
		t.Errorf("expected RuleID cf-test-node-env-check, got %s", violations[0].RuleID)
	}
	if violations[0].LineNumber != 5 {
		t.Errorf("expected LineNumber 5, got %d", violations[0].LineNumber)
	}
}

func TestRunCFWorkerSentry(t *testing.T) {
	tmpDir := t.TempDir()

	// 1. Non-worker project skips
	res := RunCFWorkerSentry(tmpDir, "")
	if !res.Skipped {
		t.Fatalf("expected non-worker dir to be skipped")
	}

	// 2. Add wrangler manifest
	_ = os.WriteFile(filepath.Join(tmpDir, "wrangler.json"), []byte(`{}`), 0644)

	// 3. A clean tree has no subject: skip, never walk the workspace.
	resClean := RunCFWorkerSentry(tmpDir, "")
	if !resClean.Skipped {
		t.Fatalf("expected empty diff to skip, got %+v", resClean)
	}

	// 4. Run with bad diff
	badDiff := `diff --git a/src/worker.test.ts b/src/worker.test.ts
new file mode 100644
--- /dev/null
+++ b/src/worker.test.ts
@@ -0,0 +1,3 @@
+if (process.env.NODE_ENV === "test") {
+  console.log("running test");
+}`
	resBad := RunCFWorkerSentry(tmpDir, badDiff)
	if resBad.Clean {
		t.Fatalf("expected bad diff to fail sentry")
	}
	if len(resBad.Violations) != 1 {
		t.Fatalf("expected 1 violation, got %d", len(resBad.Violations))
	}
}

func TestRunCFWorkerSentryForPathsIgnoresSafePatterns(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "wrangler.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "src", "api", "auth"), 0o755); err != nil {
		t.Fatal(err)
	}
	src := `export function getAuth(c) {
  const token = c.req.header("authorization");
  if (!token) {
    throw new Error("unauthorized");
  }
  return token;
}

export async function passwordVerify(password, secret) {
  return verify(password, secret, 500);
}
`
	if err := os.WriteFile(filepath.Join(dir, "src", "api", "auth", "index.ts"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	res := RunCFWorkerSentryForPaths(dir, []string{"src/api/auth/index.ts"})
	if res.Skipped || !res.Clean || res.FilesScanned != 1 {
		t.Fatalf("safe patterns must be clean: %+v", res)
	}
}

func TestRunCFWorkerSentryForPathsFlagsHTTP500(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "wrangler.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	src := "export function guard(c) {\n" +
		"  if (!c.env.SECRET) { return c.text(\"Unauthorized\", 500); }\n" +
		"  throw new HTTPException(500, { message: \"unauthorized\" });\n" +
		"}\n"
	if err := os.WriteFile(filepath.Join(dir, "src", "guard.ts"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	res := RunCFWorkerSentryForPaths(dir, []string{"src/guard.ts"})
	if res.Clean || len(res.Violations) != 2 {
		t.Fatalf("expected two 500-mask violations, got %+v", res)
	}
}

func TestRunCFWorkerSentryForPathsSkipsWithoutWorkerSources(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "wrangler.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	res := RunCFWorkerSentryForPaths(dir, []string{"README.md"})
	if !res.Skipped || res.FilesScanned != 0 {
		t.Fatalf("expected skip without worker sources: %+v", res)
	}
}
