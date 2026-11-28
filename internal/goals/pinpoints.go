package goals

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// GitPinPoints records the exact commits for each goal lifecycle milestone so a
// later refactor can be bisected with `git diff <last_verified> HEAD`.
type GitPinPoints struct {
	Created       string `json:"created,omitempty"`
	Claimed       string `json:"claimed,omitempty"`
	Committed     string `json:"committed,omitempty"`
	FirstVerified string `json:"first_verified,omitempty"`
	LastVerified  string `json:"last_verified,omitempty"`
}

// IsZero reports whether no milestone has been recorded.
func (pp GitPinPoints) IsZero() bool {
	return pp == GitPinPoints{}
}

const gitPinPointsHeading = "## Git Pin Points"

var shortSHARE = regexp.MustCompile(`^[0-9a-f]{4,40}$`)

func validShortSHA(s string) bool {
	return shortSHARE.MatchString(strings.ToLower(strings.TrimSpace(s)))
}

// ParseGitPinPoints extracts the pin-point section from facts.md. Malformed or
// non-hex values are ignored rather than rejected.
func ParseGitPinPoints(factsMarkdown string) GitPinPoints {
	var pp GitPinPoints
	lines := strings.Split(factsMarkdown, "\n")
	fenced := fencedLineMask(lines)
	inSection := false
	for i, line := range lines {
		if fenced[i] {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			if inSection {
				break
			}
			if trimmed == gitPinPointsHeading {
				inSection = true
			}
			continue
		}
		if !inSection {
			continue
		}
		key, value, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(key, "-")))
		value = strings.Trim(strings.TrimSpace(value), "`'\"")
		if !validShortSHA(value) {
			continue
		}
		switch {
		case strings.Contains(key, "created"):
			pp.Created = value
		case strings.Contains(key, "claimed"):
			pp.Claimed = value
		case strings.Contains(key, "committed"):
			pp.Committed = value
		case strings.Contains(key, "first verification"):
			pp.FirstVerified = value
		case strings.Contains(key, "last verification"):
			pp.LastVerified = value
		}
	}
	return pp
}

// UpsertGitPinPoints merges update into factsPath. Created, Claimed, and
// FirstVerified are write-once; Committed and LastVerified advance. Other
// sections of facts.md are preserved verbatim.
func UpsertGitPinPoints(factsPath string, update GitPinPoints) error {
	data, err := os.ReadFile(factsPath)
	if os.IsNotExist(err) {
		data = nil
		err = nil
	}
	if err != nil {
		return err
	}
	merged := mergeGitPinPoints(ParseGitPinPoints(string(data)), update)
	if merged.IsZero() {
		return nil
	}
	section := renderGitPinPoints(merged)
	content := replaceGitPinPointsSection(string(data), section)
	if err := os.MkdirAll(filepath.Dir(factsPath), 0o755); err != nil {
		return err
	}
	return AtomicWriteFile(factsPath, []byte(content), 0o644)
}

func mergeGitPinPoints(existing, update GitPinPoints) GitPinPoints {
	out := existing
	writeOnce := func(cur *string, next string) {
		if !validShortSHA(*cur) && validShortSHA(next) {
			*cur = next
		}
	}
	writeAlways := func(cur *string, next string) {
		if validShortSHA(next) {
			*cur = next
		}
	}
	writeOnce(&out.Created, update.Created)
	writeOnce(&out.Claimed, update.Claimed)
	writeAlways(&out.Committed, update.Committed)
	writeOnce(&out.FirstVerified, update.FirstVerified)
	writeAlways(&out.LastVerified, update.LastVerified)
	return out
}

func renderGitPinPoints(pp GitPinPoints) string {
	var b strings.Builder
	b.WriteString(gitPinPointsHeading + "\n")
	line := func(label, sha string) {
		if validShortSHA(sha) {
			b.WriteString("- " + label + ": `" + sha + "`\n")
		}
	}
	line("goal created", pp.Created)
	line("goal claimed", pp.Claimed)
	line("goal committed", pp.Committed)
	line("goal first verification passed", pp.FirstVerified)
	line("goal last verification passed", pp.LastVerified)
	return b.String()
}

// StripGitPinPointsSection removes only the unfenced "## Git Pin Points"
// section (up to the next unfenced "## " heading) while preserving all prose,
// fenced code blocks, and trailing sections verbatim for stable hashing.
func StripGitPinPointsSection(content string) string {
	norm := strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	fenced := fencedLineMask(lines)
	start := -1
	for i, line := range lines {
		if fenced[i] {
			continue
		}
		if strings.TrimSpace(line) == gitPinPointsHeading {
			start = i
			break
		}
	}
	if start < 0 {
		trimmed := strings.TrimRight(norm, "\n")
		if trimmed == "" {
			return ""
		}
		return trimmed + "\n"
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if fenced[i] {
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "## ") {
			end = i
			break
		}
	}
	before := strings.TrimRight(strings.Join(lines[:start], "\n"), "\n")
	after := strings.Trim(strings.Join(lines[end:], "\n"), "\n")
	switch {
	case before != "" && after != "":
		return before + "\n\n" + after + "\n"
	case before != "":
		return before + "\n"
	case after != "":
		return after + "\n"
	default:
		return ""
	}
}

// replaceGitPinPointsSection swaps only the pin-point block, leaving prose
// before and after it untouched. A missing block is appended at the end.
func replaceGitPinPointsSection(content, section string) string {
	lines := strings.Split(content, "\n")
	fenced := fencedLineMask(lines)
	start := -1
	for i, line := range lines {
		if fenced[i] {
			continue
		}
		if strings.TrimSpace(line) == gitPinPointsHeading {
			start = i
			break
		}
	}
	if start < 0 {
		trimmed := strings.TrimRight(content, "\n")
		if trimmed == "" {
			return section
		}
		return trimmed + "\n\n" + section
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if fenced[i] {
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "## ") {
			end = i
			break
		}
	}
	before := strings.TrimRight(strings.Join(lines[:start], "\n"), "\n")
	after := strings.Trim(strings.Join(lines[end:], "\n"), "\n")
	var b strings.Builder
	if before != "" {
		b.WriteString(before)
		b.WriteString("\n\n")
	}
	b.WriteString(section)
	if after != "" {
		b.WriteString("\n")
		b.WriteString(after)
		b.WriteString("\n")
	}
	return b.String()
}

// CurrentShortSHA returns the short hash of HEAD, or "" outside a git
// repository or when git is unavailable.
func CurrentShortSHA(repoRoot string) string {
	if strings.TrimSpace(repoRoot) == "" {
		return ""
	}
	out, err := exec.Command("git", "-C", repoRoot, "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		return ""
	}
	sha := strings.TrimSpace(string(out))
	if !validShortSHA(sha) {
		return ""
	}
	return sha
}

// RecordGitPinPoint updates one or more pin points for a goal package. It is a
// no-op outside git, when the goal has no facts.md, or when update is empty.
func RecordGitPinPoint(repoRoot, slug string, update GitPinPoints) {
	if update.IsZero() {
		return
	}
	root := resolveGoalsRootDir(repoRoot)
	factsPath := filepath.Join(root, "goals", slug, "facts.md")
	if !fileExists(factsPath) {
		return
	}
	_ = UpsertGitPinPoints(factsPath, update)
}

// recordVerifiedPinPoints advances the verification milestones after a passing
// certification or audit. FirstVerified is write-once; LastVerified advances.
func recordVerifiedPinPoints(rootDir, slug string) {
	sha := CurrentShortSHA(rootDir)
	if sha == "" {
		return
	}
	RecordGitPinPoint(rootDir, slug, GitPinPoints{FirstVerified: sha, LastVerified: sha})
}
