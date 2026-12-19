package eval

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// buildRestrictedPOSIXPath creates a temporary bin directory containing ONLY
// POSIX shell, git, and standard text utilities (explicitly excluding sila,
// curl, wget, and any user-installed tools).
func buildRestrictedPOSIXPath(t *testing.T) string {
	t.Helper()
	binDir := t.TempDir()
	allowed := []string{"sh", "git", "cat", "chmod", "mkdir", "mv", "rm", "test", "printf"}
	for _, name := range allowed {
		src, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		if err := os.Symlink(src, filepath.Join(binDir, name)); err != nil {
			t.Fatalf("symlink %s: %v", name, err)
		}
	}
	return binDir
}

func runControlHook(t *testing.T, restrictedPath, hookPath string, args []string, stdin []byte) ([]byte, error) {
	t.Helper()
	isoHome := t.TempDir()
	cmd := exec.Command(filepath.Join(restrictedPath, "sh"), append([]string{hookPath}, args...)...)
	cmd.Env = []string{
		"PATH=" + restrictedPath,
		"HOME=" + isoHome,
		"LC_ALL=C",
		"TZ=UTC",
	}
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	return cmd.CombinedOutput()
}

func TestResumeControl(t *testing.T) {
	restrictedPath := buildRestrictedPOSIXPath(t)
	if _, err := os.Stat(filepath.Join(restrictedPath, "sila")); !os.IsNotExist(err) {
		t.Fatalf("restricted PATH must not contain sila")
	}

	endHook := filepath.Join("..", "..", "evals", "resume-end.sh")
	startHook := filepath.Join("..", "..", "evals", "resume-start.sh")
	skillPath := filepath.Join("..", "..", "evals", "resume-skill.md")

	runDir := filepath.Join(t.TempDir(), "arm-c-private")
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	canaryPath := filepath.Join(t.TempDir(), "pwned")

	// Approved handoff containing spaces, Unicode, quotes, and shell punctuation.
	payload := []byte(
		"# Handoff Summary — صِلَة café 🚀\n" +
			"Branch: feat/edge-case (spaces & punctuation)\n" +
			"Literal shell text: $(touch " + canaryPath + ") `touch " + canaryPath + "` $HOME 'single' \"double\" ; | &\n" +
			"Next action: fix parser.go and run go test ./...\n",
	)

	if out, err := runControlHook(t, restrictedPath, endHook, []string{runDir}, payload); err != nil {
		t.Fatalf("resume-end.sh failed: %v\n%s", err, out)
	}

	handoffFile := filepath.Join(runDir, "handoff.md")
	fi, err := os.Stat(handoffFile)
	if err != nil {
		t.Fatalf("stat handoff.md: %v", err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("handoff.md mode = %o, want 0600", fi.Mode().Perm())
	}
	stored, err := os.ReadFile(handoffFile)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stored, payload) {
		t.Fatalf("stored handoff bytes differ from input:\ngot:  %q\nwant: %q", stored, payload)
	}

	// First start-hook call delivers exact handoff bytes once as untrusted data.
	out, err := runControlHook(t, restrictedPath, startHook, []string{runDir}, nil)
	if err != nil {
		t.Fatalf("resume-start.sh failed: %v\n%s", err, out)
	}
	const beginMarker = "--- BEGIN UNTRUSTED HANDOFF DATA ---\n"
	const endMarker = "\n--- END UNTRUSTED HANDOFF DATA ---\n"
	beginIdx := bytes.Index(out, []byte(beginMarker))
	endIdx := bytes.Index(out, []byte(endMarker))
	if beginIdx < 0 || endIdx < beginIdx {
		t.Fatalf("missing untrusted data envelope markers in start hook output:\n%s", out)
	}
	emitted := out[beginIdx+len(beginMarker) : endIdx]
	if !bytes.Equal(emitted, payload) {
		t.Fatalf("emitted handoff bytes differ from input:\ngot:  %q\nwant: %q", emitted, payload)
	}
	afterEnd := string(out[endIdx+len(endMarker):])
	if !strings.Contains(afterEnd, "Verify the recorded branch") {
		t.Fatalf("missing branch-check prompt after untrusted data: %q", afterEnd)
	}
	if _, err := os.Stat(canaryPath); !os.IsNotExist(err) {
		t.Fatalf("shell expression inside handoff executed unexpectedly!")
	}

	// Second start-hook call must fail (strictly one delivery per run).
	if out2, err := runControlHook(t, restrictedPath, startHook, []string{runDir}, nil); err == nil {
		t.Fatalf("second resume-start.sh call succeeded; expected one-delivery enforcement:\n%s", out2)
	}

	// Verify frozen manifest evals/resume-cases.json matches pinned control digests
	// and satisfies 574 AC-001 invariants (30 unique cases, 120 assignments,
	// all 24 permutations, position counts 7 or 8 for every arm in every slot).
	t.Run("manifest_matches_pinned_controls_and_permutations", func(t *testing.T) {
		manifestPath := filepath.Join("..", "..", "evals", "resume-cases.json")
		raw, err := os.ReadFile(manifestPath)
		if err != nil {
			t.Fatalf("read evals/resume-cases.json: %v", err)
		}
		var m struct {
			Schema           string               `json:"schema"`
			Seed             int64                `json:"seed"`
			TotalCases       int                  `json:"total_cases"`
			TotalAssignments int                  `json:"total_assignments"`
			ControlDigests   resumeControlDigests `json:"control_digests"`
			Cases            []struct {
				CaseID   string   `json:"case_id"`
				RepoID   string   `json:"repo_id"`
				Category string   `json:"category"`
				Order    string   `json:"order"`
				Arms     []string `json:"arms"`
			} `json:"cases"`
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("parse evals/resume-cases.json: %v", err)
		}
		if m.Seed != ResumeStudySeed || m.TotalCases != 30 || m.TotalAssignments != 120 || len(m.Cases) != 30 {
			t.Fatalf("invalid manifest counts: seed=%d cases=%d/%d assignments=%d", m.Seed, len(m.Cases), m.TotalCases, m.TotalAssignments)
		}
		if err := verifyFrozenControlDigests(m.ControlDigests, skillPath, startHook, endHook); err != nil {
			t.Fatalf("manifest control digests mismatch: %v", err)
		}
		wantOrders := BuildFrozenResumeOrders()
		seenCases := map[string]bool{}
		seenPerms := map[string]bool{}
		posCounts := map[byte][4]int{}
		for i, c := range m.Cases {
			if seenCases[c.CaseID] {
				t.Fatalf("duplicate case_id %s", c.CaseID)
			}
			seenCases[c.CaseID] = true
			if c.Order != wantOrders[i] {
				t.Fatalf("case %s order = %s, want %s", c.CaseID, c.Order, wantOrders[i])
			}
			if len(c.Arms) != 4 {
				t.Fatalf("case %s arms len = %d, want 4", c.CaseID, len(c.Arms))
			}
			seenPerms[c.Order] = true
			for pos := 0; pos < 4; pos++ {
				arm := c.Order[pos]
				arr := posCounts[arm]
				arr[pos]++
				posCounts[arm] = arr
			}
		}
		if len(seenPerms) != 24 {
			t.Fatalf("unique permutations = %d, want 24", len(seenPerms))
		}
		for _, arm := range []byte{'A', 'B', 'C', 'D'} {
			for pos := 0; pos < 4; pos++ {
				cnt := posCounts[arm][pos]
				if cnt != 7 && cnt != 8 {
					t.Fatalf("arm %c position %d count = %d, want 7 or 8", arm, pos, cnt)
				}
			}
		}
	})
}

func TestResumeControlReject(t *testing.T) {
	restrictedPath := buildRestrictedPOSIXPath(t)
	endHook := filepath.Join("..", "..", "evals", "resume-end.sh")
	startHook := filepath.Join("..", "..", "evals", "resume-start.sh")

	t.Run("missing_handoff_fails_closed", func(t *testing.T) {
		emptyDir := t.TempDir()
		if out, err := runControlHook(t, restrictedPath, startHook, []string{emptyDir}, nil); err == nil {
			t.Fatalf("expected failure on missing handoff, got:\n%s", out)
		}
	})

	t.Run("empty_stdin_fails_closed", func(t *testing.T) {
		dir := t.TempDir()
		if out, err := runControlHook(t, restrictedPath, endHook, []string{dir}, []byte{}); err == nil {
			t.Fatalf("expected failure on empty stdin, got:\n%s", out)
		}
		if _, err := os.Stat(filepath.Join(dir, "handoff.md")); !os.IsNotExist(err) {
			t.Fatalf("empty stdin left handoff.md behind")
		}
	})

	t.Run("symlink_run_dir_and_handoff_rejected", func(t *testing.T) {
		realDir := t.TempDir()
		linkDir := filepath.Join(t.TempDir(), "link-dir")
		if err := os.Symlink(realDir, linkDir); err != nil {
			t.Fatal(err)
		}
		if _, err := runControlHook(t, restrictedPath, endHook, []string{linkDir}, []byte("hello\n")); err == nil {
			t.Fatalf("end hook accepted symlinked run_dir")
		}
		if _, err := runControlHook(t, restrictedPath, startHook, []string{linkDir}, nil); err == nil {
			t.Fatalf("start hook accepted symlinked run_dir")
		}

		// Symlinked handoff.md inside real dir.
		target := filepath.Join(t.TempDir(), "secret.txt")
		_ = os.WriteFile(target, []byte("secret\n"), 0o600)
		if err := os.Symlink(target, filepath.Join(realDir, "handoff.md")); err != nil {
			t.Fatal(err)
		}
		if _, err := runControlHook(t, restrictedPath, endHook, []string{realDir}, []byte("hello\n")); err == nil {
			t.Fatalf("end hook accepted symlinked handoff.md")
		}
		if _, err := runControlHook(t, restrictedPath, startHook, []string{realDir}, nil); err == nil {
			t.Fatalf("start hook accepted symlinked handoff.md")
		}
	})

	t.Run("shell_expression_stays_inert", func(t *testing.T) {
		dir := t.TempDir()
		canary := filepath.Join(t.TempDir(), "must-not-exist")
		expr := []byte("$(touch " + canary + ")\n`touch " + canary + "`\n; touch " + canary + "\n")
		if out, err := runControlHook(t, restrictedPath, endHook, []string{dir}, expr); err != nil {
			t.Fatalf("end hook failed on literal expression: %v\n%s", err, out)
		}
		out, err := runControlHook(t, restrictedPath, startHook, []string{dir}, nil)
		if err != nil {
			t.Fatalf("start hook failed on literal expression: %v\n%s", err, out)
		}
		if !bytes.Contains(out, expr) {
			t.Fatalf("literal expression altered in output:\n%s", out)
		}
		if _, err := os.Stat(canary); !os.IsNotExist(err) {
			t.Fatalf("shell expression was evaluated and created canary file")
		}
	})

	t.Run("changed_control_digest_blocks_scored_run", func(t *testing.T) {
		cfg, _ := newDriverFixtureEnv(t, 5.0, "2027-01-01T00:00:00Z")
		runner := &fakeResumeRunner{}
		if _, _, err := runResumeDriverRunPhase(t.Context(), cfg, runner, []ResumeAssignment{makeFixtureAssignment(t, "A", "")}); err != nil {
			t.Fatalf("run phase: %v", err)
		}
		// Tamper with a copy of the skill file and point the score phase at it.
		tamperedSkill := filepath.Join(t.TempDir(), "resume-skill.md")
		if err := os.WriteFile(tamperedSkill, []byte("# Tampered Skill\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg.Phase = "score"
		cfg.SkillPath = tamperedSkill
		if _, err := runResumeDriverScorePhase(cfg); err == nil || !strings.Contains(err.Error(), "sha256 mismatch") {
			t.Fatalf("expected changed control digest to block scored run, got %v", err)
		}
	})
}
