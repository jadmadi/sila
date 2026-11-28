package gate

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// JustfileInfo describes a detected justfile and its gate-relevant recipes.
type JustfileInfo struct {
	Path     string   `json:"path"`
	HasCheck bool     `json:"has_check"`
	HasLint  bool     `json:"has_lint"`
	Recipes  []string `json:"recipes,omitempty"`
}

const justRecipeTimeout = 5 * time.Minute

var (
	justRecipeRE = regexp.MustCompile(`^@?([A-Za-z_][A-Za-z0-9_-]*)\b[^:=]*:(\s|$)`)
	justAliasRE  = regexp.MustCompile(`^alias\s+([A-Za-z_][A-Za-z0-9_-]*)\s*:=\s*([A-Za-z_][A-Za-z0-9_-]*)`)
)

// DetectJustfile finds the repository's justfile and parses top-level recipe
// headers. It never executes just. Only check and lint are surfaced.
func DetectJustfile(repoRoot string) (JustfileInfo, bool) {
	if strings.TrimSpace(repoRoot) == "" {
		return JustfileInfo{}, false
	}
	for _, name := range []string{"justfile", "Justfile", ".justfile"} {
		path := filepath.Join(repoRoot, name)
		fi, err := os.Stat(path)
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return JustfileInfo{Path: path}, true
		}
		return parseJustfile(path, string(data)), true
	}
	return JustfileInfo{}, false
}

func parseJustfile(path, content string) JustfileInfo {
	info := JustfileInfo{Path: path}
	seen := make(map[string]bool)
	for _, line := range strings.Split(content, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// Recipe bodies and nested constructs are indented; headers are not.
		if line[0] == ' ' || line[0] == '\t' {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "set ") || strings.HasPrefix(trimmed, "export ") || strings.HasPrefix(trimmed, "import ") || strings.HasPrefix(trimmed, "mod ") {
			continue
		}
		if m := justAliasRE.FindStringSubmatch(trimmed); m != nil {
			if !seen[m[1]] {
				seen[m[1]] = true
				info.Recipes = append(info.Recipes, m[1])
			}
			switch m[1] {
			case "check":
				info.HasCheck = true
			case "lint":
				info.HasLint = true
			}
			continue
		}
		m := justRecipeRE.FindStringSubmatch(trimmed)
		if m == nil {
			continue
		}
		name := m[1]
		if !seen[name] {
			seen[name] = true
			info.Recipes = append(info.Recipes, name)
		}
		switch name {
		case "check":
			info.HasCheck = true
		case "lint":
			info.HasLint = true
		}
	}
	return info
}

// RunJustRecipe executes only the allowlisted check or lint recipe through the
// just binary, with no shell wrapper and a bounded context.
func RunJustRecipe(ctx context.Context, repoRoot, recipe string) (string, time.Duration, error) {
	if recipe != "check" && recipe != "lint" {
		return "", 0, fmt.Errorf("recipe %q is not allowed: only check and lint may run", recipe)
	}
	info, ok := DetectJustfile(repoRoot)
	if !ok {
		return "", 0, fmt.Errorf("no justfile found in %s", repoRoot)
	}
	ctx, cancel := context.WithTimeout(ctx, justRecipeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "just", "--justfile", info.Path, "--working-directory", repoRoot, recipe)
	start := time.Now()
	out, err := cmd.CombinedOutput()
	return string(out), time.Since(start), err
}
