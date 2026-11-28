package importmem

import (
	"strings"
	"testing"

	"github.com/jadmadi/sila/internal/loaders"
)

func TestRedactSecrets(t *testing.T) {
	cases := []struct {
		name   string
		input  string
		marker string
	}{
		{"github token", "token ghp_" + strings.Repeat("a", 36) + " end", "[REDACTED_GH_TOKEN]"},
		{"bearer", "Authorization: Bearer " + strings.Repeat("b", 24), "[REDACTED]"},
		{"api key", "key sk-" + strings.Repeat("c", 24), "[REDACTED_API_KEY]"},
		{"private key", "-----BEGIN RSA " + "PRIVATE KEY-----\nMIIEow\n-----END RSA " + "PRIVATE KEY-----", "[REDACTED_PRIVATE_KEY]"},
		{"aws key", "AKIA" + strings.Repeat("D", 16), "[REDACTED_AWS_KEY]"},
		{"jwt", "eyJ" + strings.Repeat("e", 12) + "." + strings.Repeat("f", 12) + "." + strings.Repeat("g", 12), "[REDACTED_JWT]"},
		{"parameter secret", "password=hunter2", "password=[REDACTED]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := Redact(tc.input, "")
			if err != nil {
				t.Fatalf("redact: %v", err)
			}
			if !strings.Contains(result.Text, tc.marker) {
				t.Fatalf("expected %q in %q", tc.marker, result.Text)
			}
			if strings.Contains(result.Text, "hunter2") || strings.Contains(result.Text, strings.Repeat("a", 36)) {
				t.Fatalf("secret survived: %q", result.Text)
			}
			if result.Counts["secret"] == 0 {
				t.Fatalf("secret count not incremented: %+v", result.Counts)
			}
		})
	}
}

func TestRedactEmailsAndPaths(t *testing.T) {
	repo := t.TempDir()
	text := "owner alice@example.com lives at /home/alice/work\n" +
		"repo file " + repo + "/internal/store/memory.go\n" +
		"external /opt/private/vault/data.txt\n" +
		"windows C:\\Users\\alice\\secret.txt\n" +
		"drive D:\\work\\notes.txt\n" +
		"control \x01 byte"
	result, err := Redact(text, repo)
	if err != nil {
		t.Fatal(err)
	}
	out := result.Text
	if strings.Contains(out, "alice@example.com") {
		t.Fatalf("email survived: %q", out)
	}
	if !strings.Contains(out, "[REDACTED_EMAIL]") {
		t.Fatalf("email marker missing: %q", out)
	}
	if strings.Contains(out, "/home/alice") || strings.Contains(out, "C:\\Users\\alice") {
		t.Fatalf("home path survived: %q", out)
	}
	if !strings.Contains(out, "internal/store/memory.go") {
		t.Fatalf("repo path was not made relative: %q", out)
	}
	if strings.Contains(out, "/opt/private") || strings.Contains(out, "D:\\work") {
		t.Fatalf("external path survived: %q", out)
	}
	if !strings.Contains(out, "[REDACTED_PATH]") {
		t.Fatalf("path marker missing: %q", out)
	}
	if strings.ContainsRune(out, '\x01') {
		t.Fatalf("control byte survived: %q", out)
	}
	if result.Counts["email"] != 1 || result.Counts["path"] < 2 || result.Counts["home_path"] < 1 || result.Counts["control"] != 1 {
		t.Fatalf("counts: %+v", result.Counts)
	}
}

func TestRedactFailureClosed(t *testing.T) {
	if _, err := Redact("abc\x00def", ""); err == nil || CodeOf(err) != CodeRedactionFailed {
		t.Fatalf("NUL error: %v", err)
	}
	if _, err := Redact("\x01\x02\x03", ""); err == nil || CodeOf(err) != CodeRedactionFailed {
		t.Fatalf("empty result error: %v", err)
	}
	// The shared scrubber now recognizes short residual GitHub tokens too, so
	// this input is scrubbed instead of failing closed.
	short := "ghp_" + strings.Repeat("a", 20)
	if _, err := Redact(short, ""); err != nil {
		t.Fatalf("short GitHub token must be scrubbed, got %v", err)
	}
}

func TestResidualSecretDiagnosticNamesRuleAndLine(t *testing.T) {
	secret := "ghp_" + strings.Repeat("a", 30)
	err := residualSecretError("safe line\nsafe line\n" + secret)
	if err == nil {
		t.Fatal("expected a residual secret error")
	}
	if CodeOf(err) != CodeRedactionFailed {
		t.Fatalf("code = %v, want %v", CodeOf(err), CodeRedactionFailed)
	}
	msg := err.Error()
	if !strings.Contains(msg, "rule=github_token") || !strings.Contains(msg, "line=3") {
		t.Fatalf("diagnostic = %s, want rule=github_token line=3", msg)
	}
	if strings.Contains(msg, secret) || strings.Contains(msg, strings.Repeat("a", 10)) {
		t.Fatalf("diagnostic leaked secret bytes: %s", msg)
	}
}

func TestResidualLayerDiagnosticNamesLayerAndLine(t *testing.T) {
	r := &Redactor{}
	err := r.residualLayerError("first line\npassword = \"hunter2\"\n")
	if err == nil {
		t.Fatal("expected a residual layer error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "layer=password_kv") || !strings.Contains(msg, "line=2") {
		t.Fatalf("diagnostic = %s, want layer=password_kv line=2", msg)
	}
	if strings.Contains(msg, "hunter2") {
		t.Fatalf("diagnostic leaked secret bytes: %s", msg)
	}
}

func TestScrubSecretsCoversResidualPatterns(t *testing.T) {
	samples := map[string]string{
		"github_token":   "ghp_" + strings.Repeat("a", 36),
		"github_pat":     "github_pat_" + strings.Repeat("b", 40),
		"aws_access_key": "AKIA" + strings.Repeat("C", 16),
		"api_key":        "sk-" + strings.Repeat("d", 24),
		"jwt":            "eyJ" + strings.Repeat("e", 12) + "." + strings.Repeat("f", 12) + "." + strings.Repeat("g", 12),
		"private_key":    "-----BEGIN RSA " + "PRIVATE KEY-----",
		"bearer_token":   "Bearer " + strings.Repeat("h", 24),
	}
	for _, pat := range residualSecretPatterns {
		sample, ok := samples[pat.Name]
		if !ok {
			t.Fatalf("no parity sample for residual rule %q", pat.Name)
		}
		clean := loaders.ScrubSecrets(sample)
		if line, found := firstMatchLine(clean, pat.Pattern); found {
			t.Errorf("rule %q survived ScrubSecrets at line %d: %q", pat.Name, line, clean)
		}
	}
	for _, pat := range residualLayerPatterns {
		if pat.Name == "password_kv" || pat.Name == "assignment" || pat.Name == "dsn_password" || pat.Name == "secret_put" || pat.Name == "pem" {
			continue
		}
		if pat.Pattern == nil {
			t.Errorf("layer %q has no pattern", pat.Name)
		}
	}
}
