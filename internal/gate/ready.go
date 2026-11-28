package gate

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// ReadyRow is one submission-readiness check.
type ReadyRow struct {
	Name   string `json:"name"`
	Status string `json:"status"` // pass | fail | skip
	Detail string `json:"detail,omitempty"`
}

// ReadyReport is the sila/gate-ready/v1 payload.
type ReadyReport struct {
	Schema  string     `json:"schema"`
	Target  string     `json:"target"`
	Repo    string     `json:"repo"`
	Clean   bool       `json:"clean"`
	Rows    []ReadyRow `json:"rows"`
	Snippet string     `json:"snippet,omitempty"`
}

// ReadyOptions configures the readiness check.
type ReadyOptions struct {
	RepoRoot string
	Target   string
	Network  bool
	Now      time.Time
}

var semverRE = regexp.MustCompile(`^v?\d+\.\d+\.\d+([-+][0-9A-Za-z.-]+)?$`)

// RunReadyChecks validates common awesome-go and package registry requirements.
// Network checks are opt-in; offline rows never touch the network.
func RunReadyChecks(opts ReadyOptions) (*ReadyReport, error) {
	target := strings.ToLower(strings.TrimSpace(opts.Target))
	if target == "" {
		return nil, fmt.Errorf("--target is required (awesome-go or pkg)")
	}
	if target != "awesome-go" && target != "pkg" {
		return nil, fmt.Errorf("unknown target %q (expected awesome-go or pkg)", target)
	}
	root := opts.RepoRoot
	if root == "" {
		var err error
		root, err = os.Getwd()
		if err != nil {
			return nil, err
		}
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	rep := &ReadyReport{Schema: "sila/gate-ready/v1", Target: target, Repo: abs, Clean: true}
	add := func(name, status, detail string) {
		rep.Rows = append(rep.Rows, ReadyRow{Name: name, Status: status, Detail: detail})
		if status == "fail" {
			rep.Clean = false
		}
	}

	tag := gitOut(abs, "describe", "--tags", "--exact-match", "HEAD")
	if tag == "" {
		tag = firstSemverTag(abs)
	}
	if semverRE.MatchString(tag) {
		add("semver-tag", "pass", "tag "+tag)
	} else {
		add("semver-tag", "fail", "HEAD has no SemVer tag (expected vMAJOR.MINOR.PATCH)")
	}

	if name := findLicense(abs); name != "" {
		add("license", "pass", name)
	} else {
		add("license", "fail", "no LICENSE or COPYING file at the repository root")
	}

	if ci := findCI(abs); ci != "" {
		add("ci", "pass", ci)
	} else {
		add("ci", "fail", "no .github/workflows or .gitlab-ci.yml")
	}

	origin := gitOut(abs, "remote", "get-url", "origin")
	if origin == "" {
		add("origin", "fail", "no origin remote")
	} else if strings.HasPrefix(origin, "/") || strings.HasPrefix(origin, ".") {
		add("origin", "fail", "origin is a local path, not a public remote: "+origin)
	} else {
		add("origin", "pass", origin)
	}

	if hasGoModule(abs) {
		if err := runGoVet(abs); err != nil {
			add("linter", "fail", err.Error())
		} else {
			add("linter", "pass", "go vet ./... is clean")
		}
	} else {
		add("linter", "skip", "no go.mod; linter check is not applicable")
	}

	if !opts.Network {
		add("pkg-index", "skip", "network check disabled; pass --network to query pkg.go.dev")
	} else if module := goModulePath(abs); module == "" {
		add("pkg-index", "fail", "no module path in go.mod")
	} else if tag == "" {
		add("pkg-index", "fail", "no tag to look up")
	} else if err := checkProxyIndex(module, tag); err != nil {
		add("pkg-index", "fail", err.Error())
	} else {
		add("pkg-index", "pass", module+"@"+tag+" is indexed")
	}

	rep.Snippet = submissionSnippet(target, abs, origin, tag)
	return rep, nil
}

func gitOut(root string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func firstSemverTag(root string) string {
	for _, line := range strings.Split(gitOut(root, "tag", "--points-at", "HEAD"), "\n") {
		if tag := strings.TrimSpace(line); semverRE.MatchString(tag) {
			return tag
		}
	}
	return ""
}

func findLicense(root string) string {
	for _, name := range []string{"LICENSE", "LICENSE.md", "LICENSE.txt", "COPYING", "COPYING.md"} {
		if fi, err := os.Stat(filepath.Join(root, name)); err == nil && !fi.IsDir() {
			return name
		}
	}
	return ""
}

func findCI(root string) string {
	if matches, _ := filepath.Glob(filepath.Join(root, ".github", "workflows", "*.yml")); len(matches) > 0 {
		return ".github/workflows/" + filepath.Base(matches[0])
	}
	if matches, _ := filepath.Glob(filepath.Join(root, ".github", "workflows", "*.yaml")); len(matches) > 0 {
		return ".github/workflows/" + filepath.Base(matches[0])
	}
	if fi, err := os.Stat(filepath.Join(root, ".gitlab-ci.yml")); err == nil && !fi.IsDir() {
		return ".gitlab-ci.yml"
	}
	return ""
}

func hasGoModule(root string) bool {
	fi, err := os.Stat(filepath.Join(root, "go.mod"))
	if err != nil || fi.IsDir() {
		return false
	}
	matches, _ := filepath.Glob(filepath.Join(root, "*.go"))
	return len(matches) > 0
}

func runGoVet(root string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "vet", "./...")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOCACHE="+filepath.Join(root, ".cache"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("go vet failed: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

func goModulePath(root string) string {
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "module "))
		}
	}
	return ""
}

func checkProxyIndex(module, tag string) error {
	version := strings.TrimPrefix(tag, "v")
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get("https://proxy.golang.org/" + module + "/@v/" + version + ".info")
	if err != nil {
		return fmt.Errorf("pkg.go.dev lookup failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("pkg.go.dev lookup returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func submissionSnippet(target, root, origin, tag string) string {
	name := filepath.Base(root)
	url := strings.TrimSuffix(strings.TrimSuffix(origin, ".git"), "/")
	if target == "awesome-go" {
		return fmt.Sprintf("- [%s](%s) - TODO: one-line description.", name, url)
	}
	module := goModulePath(root)
	if module == "" {
		return "go get <module>@" + tag
	}
	return "go get " + module + "@" + tag
}
