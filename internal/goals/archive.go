package goals

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// ArchivedGoalEntry is one period-end roll-forward record in goals/GOALS_LOG.md.
type ArchivedGoalEntry struct {
	Slug       string `json:"slug"`
	DateIn     string `json:"date_in"`
	HexIn      string `json:"hex_in"`
	DateVerify string `json:"date_verify"`
	HexVerify  string `json:"hex_verify"`
	DateOut    string `json:"date_out"`
	HexOut     string `json:"hex_out"`
	Summary    string `json:"summary"`
}

// ArchiveOptions tunes the safety checks of ArchiveGoalsWithOptions.
type ArchiveOptions struct {
	// Force allows archiving a legacy implemented goal whose content-bound
	// verification is unbound. The git safety checks still apply.
	Force bool
}

var (
	goalsLogEntryRE   = regexp.MustCompile(`^\*\s+([a-z0-9][a-z0-9-]*):\s+(.+)$`)
	goalsLogTripleRE  = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}) ([0-9a-f]{4,40}),\s*(\d{4}-\d{2}-\d{2}) ([0-9a-f]{4,40}),\s*(\d{4}-\d{2}-\d{2}) ([0-9a-f]{4,40})$`)
	goalsLogSummaryRE = regexp.MustCompile(`^\s{2,}\*\s+(.+)$`)
)

// ParseGoalsLog reads archived goal entries from a GOALS_LOG.md ledger.
func ParseGoalsLog(path string) ([]ArchivedGoalEntry, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []ArchivedGoalEntry
	var cur *ArchivedGoalEntry
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if m := goalsLogEntryRE.FindStringSubmatch(trimmed); m != nil {
			if tm := goalsLogTripleRE.FindStringSubmatch(strings.TrimSpace(m[2])); tm != nil {
				if cur != nil {
					out = append(out, *cur)
				}
				cur = &ArchivedGoalEntry{
					Slug:       m[1],
					DateIn:     tm[1],
					HexIn:      tm[2],
					DateVerify: tm[3],
					HexVerify:  tm[4],
					DateOut:    tm[5],
					HexOut:     tm[6],
				}
				continue
			}
		}
		if cur != nil {
			if m := goalsLogSummaryRE.FindStringSubmatch(line); m != nil {
				cur.Summary = strings.TrimSpace(m[1])
			}
		}
	}
	if cur != nil {
		out = append(out, *cur)
	}
	return out, nil
}

// ArchiveGoals rolls completed goals into goals/GOALS_LOG.md and removes their
// directories. It never runs git commit.
func ArchiveGoals(repoRoot string, slugs []string, dryRun bool) ([]ArchivedGoalEntry, error) {
	return ArchiveGoalsWithOptions(repoRoot, slugs, dryRun, ArchiveOptions{})
}

// ArchiveGoalsWithOptions is ArchiveGoals with explicit safety options.
func ArchiveGoalsWithOptions(repoRoot string, slugs []string, dryRun bool, opts ArchiveOptions) ([]ArchivedGoalEntry, error) {
	root := resolveGoalsRootDir(repoRoot)
	if len(slugs) == 0 {
		return nil, fmt.Errorf("at least one goal slug is required")
	}
	var (
		audit *AuditResult
		err   error
	)
	if dryRun {
		audit, err = ScanGoalsReadOnly(root)
	} else {
		audit, err = ScanGoals(root)
	}
	if err != nil {
		return nil, err
	}
	bySlug := make(map[string]*Goal, len(audit.Goals))
	for i := range audit.Goals {
		bySlug[audit.Goals[i].Slug] = &audit.Goals[i]
	}

	entries := make([]ArchivedGoalEntry, 0, len(slugs))
	seen := make(map[string]bool)
	for _, raw := range slugs {
		slug := strings.TrimSpace(raw)
		if slug == "" || seen[slug] {
			continue
		}
		seen[slug] = true
		goal, ok := bySlug[slug]
		if !ok {
			return nil, fmt.Errorf("goal %q not found", slug)
		}
		if goal.Status != "implemented" {
			return nil, fmt.Errorf("refusing to archive %q: status %q is not implemented", slug, goal.Status)
		}
		if goal.VerificationStatus != "verified" && !opts.Force {
			return nil, fmt.Errorf("refusing to archive %q: verification is %q, not verified (use --force for legacy unbound goals)", slug, goal.VerificationStatus)
		}
		if err := requireCleanCommittedGoal(root, slug); err != nil {
			return nil, err
		}
		hexOut := CurrentShortSHA(root)
		if hexOut == "" {
			return nil, fmt.Errorf("refusing to archive %q: cannot resolve HEAD outside a git repository", slug)
		}
		entries = append(entries, buildArchivedGoalEntry(root, *goal, hexOut))
	}

	if dryRun {
		return entries, nil
	}
	if err := appendGoalsLog(filepath.Join(root, "goals", "GOALS_LOG.md"), entries); err != nil {
		return nil, err
	}
	for _, entry := range entries {
		dir := filepath.Join(root, "goals", entry.Slug)
		if err := os.RemoveAll(dir); err != nil {
			return nil, fmt.Errorf("remove archived goal %q: %w", entry.Slug, err)
		}
	}
	return entries, nil
}

func requireCleanCommittedGoal(root, slug string) error {
	rel := filepath.ToSlash(filepath.Join("goals", slug))
	out, err := exec.Command("git", "-C", root, "ls-tree", "-r", "--name-only", "HEAD", "--", rel).Output()
	if err != nil || strings.TrimSpace(string(out)) == "" {
		return fmt.Errorf("refusing to archive %q: %s is not committed in HEAD", slug, rel)
	}
	status, err := exec.Command("git", "-C", root, "status", "--porcelain", "--", rel).Output()
	if err != nil || strings.TrimSpace(string(status)) != "" {
		return fmt.Errorf("refusing to archive %q: %s has uncommitted changes", slug, rel)
	}
	return nil
}

func buildArchivedGoalEntry(root string, goal Goal, hexOut string) ArchivedGoalEntry {
	headDate := gitCommitDate(root, hexOut)
	fallbackDate := headDate
	if fallbackDate == "" {
		fallbackDate = time.Now().UTC().Format("2006-01-02")
	}
	entry := ArchivedGoalEntry{
		Slug:       goal.Slug,
		DateIn:     fallbackDate,
		HexIn:      hexOut,
		DateVerify: fallbackDate,
		HexVerify:  hexOut,
		DateOut:    fallbackDate,
		HexOut:     hexOut,
		Summary:    oneLineSummary(goal),
	}
	if pp := goal.PinPoints; pp != nil {
		if validShortSHA(pp.Created) {
			entry.HexIn = pp.Created
			entry.DateIn = gitCommitDate(root, pp.Created)
		}
		verifySHA := pp.FirstVerified
		if !validShortSHA(verifySHA) {
			verifySHA = pp.LastVerified
		}
		if validShortSHA(verifySHA) {
			entry.HexVerify = verifySHA
			entry.DateVerify = gitCommitDate(root, verifySHA)
		}
	}
	if entry.DateIn == "" {
		entry.DateIn = fallbackDate
	}
	if entry.DateVerify == "" {
		entry.DateVerify = fallbackDate
	}
	return entry
}

func gitCommitDate(root, sha string) string {
	if !validShortSHA(sha) {
		return ""
	}
	out, err := exec.Command("git", "-C", root, "show", "-s", "--format=%cs", sha).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func oneLineSummary(goal Goal) string {
	text := strings.TrimSpace(goal.Title)
	if text == "" {
		text = strings.TrimSpace(goal.Description)
	}
	if i := strings.IndexAny(text, "\r\n"); i >= 0 {
		text = text[:i]
	}
	return strings.TrimSpace(text)
}

func appendGoalsLog(path string, entries []ArchivedGoalEntry) error {
	if len(entries) == 0 {
		return nil
	}
	var b strings.Builder
	if data, err := os.ReadFile(path); err == nil {
		b.WriteString(strings.TrimRight(string(data), "\n"))
		b.WriteString("\n")
	} else if os.IsNotExist(err) {
		b.WriteString("# Goals Log\n\n")
		b.WriteString("Period-end roll-forward ledger. Each entry records the exact commits where the goal entered, was verified, and last existed.\n")
	} else {
		return err
	}
	for _, e := range entries {
		fmt.Fprintf(&b, "\n* %s: %s %s, %s %s, %s %s\n", e.Slug, e.DateIn, e.HexIn, e.DateVerify, e.HexVerify, e.DateOut, e.HexOut)
		summary := strings.TrimSpace(e.Summary)
		if summary == "" {
			summary = e.Slug
		}
		fmt.Fprintf(&b, "  * %s\n", summary)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return AtomicWriteFile(path, []byte(b.String()), 0o644)
}
