package goals

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/jadmadi/sila/internal/config"
)

// GoalsIndexPolicy configures when generated goals/README.md is written.
// Stored in `<repo>/.sila/config.json`:
//
//	{
//	  "goals_index_mode": "default-branch",
//	  "goals_index_branch": "main"
//	}
type GoalsIndexPolicy struct {
	Mode          string `json:"goals_index_mode"`
	DefaultBranch string `json:"goals_index_branch"`
}

const (
	// GoalsIndexModeAlways updates goals/README.md on every branch (legacy default).
	GoalsIndexModeAlways = "always"
	// GoalsIndexModeDefaultBranch skips updating goals/README.md on non-default
	// feature branches so parallel PRs never conflict on the generated index.
	GoalsIndexModeDefaultBranch = "default-branch"
	// GoalsIndexModeNever disables automatic goals/README.md writes unless forced.
	GoalsIndexModeNever = "never"
)

// LoadGoalsIndexPolicy reads goals_index_mode / goals_index_branch from
// `<repo>/.sila/config.json`, defaulting to GoalsIndexModeAlways when unset.
func LoadGoalsIndexPolicy(rootDir string) GoalsIndexPolicy {
	policy := GoalsIndexPolicy{Mode: GoalsIndexModeAlways}
	cfgPath := config.FindProjectConfig(rootDir)
	if cfgPath == "" {
		return policy
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return policy
	}
	var raw GoalsIndexPolicy
	if json.Unmarshal(data, &raw) != nil {
		return policy
	}
	mode := strings.ToLower(strings.TrimSpace(raw.Mode))
	switch mode {
	case "", "always":
		policy.Mode = GoalsIndexModeAlways
	case "default-branch", "default_branch", "main-only", "main_only":
		policy.Mode = GoalsIndexModeDefaultBranch
	case "never", "off", "disabled":
		policy.Mode = GoalsIndexModeNever
	default:
		policy.Mode = GoalsIndexModeAlways
	}
	policy.DefaultBranch = strings.TrimSpace(raw.DefaultBranch)
	return policy
}

// ShouldSkipReadmeSync reports whether goals/README.md sync should be skipped
// under the repository's configured GoalsIndexPolicy.
func ShouldSkipReadmeSync(rootDir string, opts SyncReadmeOptions) (bool, string) {
	if opts.Force || opts.Resolve {
		return false, ""
	}
	policy := LoadGoalsIndexPolicy(rootDir)
	switch policy.Mode {
	case GoalsIndexModeNever:
		return true, "goals_index_mode=never"
	case GoalsIndexModeDefaultBranch:
		branch := currentGitBranch(rootDir)
		if branch == "" {
			return false, ""
		}
		defBranch := policy.DefaultBranch
		if defBranch == "" {
			defBranch = detectDefaultGitBranch(rootDir)
		}
		if defBranch != "" && branch != defBranch {
			return true, fmt.Sprintf("goals_index_mode=default-branch (on %q, default %q)", branch, defBranch)
		}
	}
	return false, ""
}

func currentGitBranch(dir string) string {
	cmd := exec.Command("git", "symbolic-ref", "--short", "HEAD")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func detectDefaultGitBranch(dir string) string {
	cmd := exec.Command("git", "symbolic-ref", "--short", "refs/remotes/origin/HEAD")
	cmd.Dir = dir
	if out, err := cmd.Output(); err == nil {
		ref := strings.TrimSpace(string(out))
		if after, ok := strings.CutPrefix(ref, "origin/"); ok && after != "" {
			return after
		}
		if ref != "" {
			return ref
		}
	}
	for _, candidate := range []string{"main", "master"} {
		check := exec.Command("git", "show-ref", "--verify", "--quiet", "refs/heads/"+candidate)
		check.Dir = dir
		if check.Run() == nil {
			return candidate
		}
	}
	return "main"
}

// hasConflictMarkers reports whether content contains a Git merge conflict
// block (<<<<<<< followed by ======= and >>>>>>>) rather than a lone Markdown
// Setext heading underline.
func hasConflictMarkers(content string) bool {
	state := 0
	for _, line := range strings.Split(content, "\n") {
		switch state {
		case 0:
			if strings.HasPrefix(line, "<<<<<<<") {
				state = 1
			}
		case 1:
			if strings.HasPrefix(line, "=======") {
				state = 2
			}
		case 2:
			if strings.HasPrefix(line, ">>>>>>>") {
				return true
			}
		}
	}
	return false
}
