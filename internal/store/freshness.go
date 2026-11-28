package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// DefaultHandoffTTL is the freshness lifetime for active session handoffs and
// checkpoints when no explicit TTL is configured.
const DefaultHandoffTTL = 24 * time.Hour

func init() {
	migrations = append(migrations, migration{
		version: 55,
		name:    "memory_freshness_head_ttl",
		up: func(tx *sql.Tx) error {
			factCols := []struct{ name, ddl string }{
				{"head_sha", `ALTER TABLE facts ADD COLUMN head_sha TEXT NOT NULL DEFAULT ''`},
				{"branch", `ALTER TABLE facts ADD COLUMN branch TEXT NOT NULL DEFAULT ''`},
				{"ttl_seconds", `ALTER TABLE facts ADD COLUMN ttl_seconds INTEGER NOT NULL DEFAULT 0`},
			}
			for _, col := range factCols {
				var count int
				if err := tx.QueryRow(fmt.Sprintf("SELECT count(*) FROM pragma_table_info('facts') WHERE name='%s'", col.name)).Scan(&count); err != nil {
					return err
				}
				if count == 0 {
					if _, err := tx.Exec(col.ddl); err != nil {
						return fmt.Errorf("migration 55 facts.%s: %w", col.name, err)
					}
				}
			}
			handoffCols := []struct{ name, ddl string }{
				{"head_sha", `ALTER TABLE handoffs ADD COLUMN head_sha TEXT NOT NULL DEFAULT ''`},
				{"ttl_seconds", `ALTER TABLE handoffs ADD COLUMN ttl_seconds INTEGER NOT NULL DEFAULT 86400`},
			}
			for _, col := range handoffCols {
				var count int
				if err := tx.QueryRow(fmt.Sprintf("SELECT count(*) FROM pragma_table_info('handoffs') WHERE name='%s'", col.name)).Scan(&count); err != nil {
					return err
				}
				if count == 0 {
					if _, err := tx.Exec(col.ddl); err != nil {
						return fmt.Errorf("migration 55 handoffs.%s: %w", col.name, err)
					}
				}
			}
			if _, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_facts_head_sha ON facts(project_id, head_sha);`); err != nil {
				return fmt.Errorf("migration 55 index: %w", err)
			}
			return nil
		},
	})
}

// DetectGitHeadBranch resolves the current git HEAD SHA and branch name for dir.
// Returns empty strings when dir is not a git worktree or has no commits.
func DetectGitHeadBranch(dir string) (headSHA, branch string) {
	if strings.TrimSpace(dir) == "" {
		return "", ""
	}
	if out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output(); err == nil {
		headSHA = strings.TrimSpace(string(out))
	}
	if out, err := exec.Command("git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD").Output(); err == nil {
		b := strings.TrimSpace(string(out))
		if b != "" && b != "HEAD" {
			branch = b
		}
	}
	return headSHA, branch
}

// SameCommitPrefix reports whether two git commit hashes refer to the same
// commit (case-insensitive prefix match of at least 7 characters).
func SameCommitPrefix(a, b string) bool {
	a = strings.ToLower(strings.TrimSpace(a))
	b = strings.ToLower(strings.TrimSpace(b))
	if len(a) < 7 || len(b) < 7 {
		return false
	}
	return strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}

func shortSHA(sha string) string {
	sha = strings.TrimSpace(sha)
	if len(sha) > 8 {
		return sha[:8]
	}
	return sha
}

func formatCompactAge(d time.Duration) string {
	if d < time.Minute {
		return "<1m"
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	if d < 48*time.Hour {
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// ParseTTLSeconds parses a duration string (e.g. "24h", "30m", "7d") or integer
// seconds ("86400", "0", "-1") into seconds.
func ParseTTLSeconds(raw string) (int64, error) {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" {
		return 0, nil
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n, nil
	}
	if strings.HasSuffix(s, "d") {
		daysStr := strings.TrimSuffix(s, "d")
		if days, err := strconv.ParseFloat(daysStr, 64); err == nil && days >= 0 {
			return int64(days * 24 * 3600), nil
		}
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("invalid ttl %q: use duration like 24h, 7d, 30m or seconds", raw)
	}
	return int64(d.Seconds()), nil
}

// CheckFactFreshness evaluates whether a fact is stale based on explicit flags,
// validity windows, TTL expiration, or HEAD drift on referenced files.
func CheckFactFreshness(f Fact, projectDir, currentHEAD string, now time.Time, defaultTTL time.Duration) (bool, string) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if f.IsStaleFlag {
		if strings.TrimSpace(f.StaleReason) != "" {
			return true, f.StaleReason
		}
		return true, "marked stale"
	}
	if strings.TrimSpace(f.ValidUntil) != "" {
		if until, err := time.Parse(time.RFC3339, strings.TrimSpace(f.ValidUntil)); err == nil && !now.Before(until) {
			return true, "expired (past valid_until)"
		}
	}

	effectiveTTL := defaultTTL
	if f.TTLSeconds > 0 {
		effectiveTTL = time.Duration(f.TTLSeconds) * time.Second
	} else if f.TTLSeconds < 0 {
		effectiveTTL = 0
	}
	if effectiveTTL > 0 {
		refRaw := strings.TrimSpace(f.RefsCheckedAt)
		if refRaw == "" {
			refRaw = strings.TrimSpace(f.FirstSeen)
		}
		if refTime, err := time.Parse(time.RFC3339, refRaw); err == nil {
			refUTC := refTime.UTC()
			if refUTC.After(now) {
				refUTC = now
			}
			if age := now.Sub(refUTC); age > effectiveTTL {
				return true, fmt.Sprintf("expired (%s old > %s TTL)", formatCompactAge(age), formatCompactAge(effectiveTTL))
			}
		}
	}

	if f.HeadSHA != "" && currentHEAD != "" && !SameCommitPrefix(f.HeadSHA, currentHEAD) {
		if f.Kind == "ephemeral" || f.Kind == "checkpoint" {
			return true, fmt.Sprintf("recorded at %s (HEAD is %s)", shortSHA(f.HeadSHA), shortSHA(currentHEAD))
		}
		if len(f.RepoFiles) > 0 && projectDir != "" {
			if changed := gitChangedBetween(projectDir, f.HeadSHA, currentHEAD, f.RepoFiles); len(changed) > 0 {
				return true, fmt.Sprintf("%s changed since %s", changed[0], shortSHA(f.HeadSHA))
			}
		}
	}
	return false, ""
}

// CheckHandoffFreshness evaluates whether an active handoff is stale against its
// TTL (24h default) or current HEAD commit.
func CheckHandoffFreshness(h *Handoff, projectRoot, currentHEAD string, now time.Time) (bool, string) {
	return CheckHandoffFreshnessWithStore(nil, h, projectRoot, currentHEAD, now)
}

// CheckHandoffFreshnessWithStore evaluates whether an active handoff is stale
// against its TTL (24h default) or current HEAD commit, preserving freshness
// across linear same-session or goal-closure advance commits while failing
// closed on foreign-session or unrelated commits.
func CheckHandoffFreshnessWithStore(st *Store, h *Handoff, projectRoot, currentHEAD string, now time.Time) (bool, string) {
	if h == nil {
		return false, ""
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	effectiveTTL := DefaultHandoffTTL
	if h.TTLSeconds > 0 {
		effectiveTTL = time.Duration(h.TTLSeconds) * time.Second
	} else if h.TTLSeconds < 0 {
		effectiveTTL = 0
	}
	if effectiveTTL > 0 && strings.TrimSpace(h.CreatedAt) != "" {
		if created, err := time.Parse(time.RFC3339, strings.TrimSpace(h.CreatedAt)); err == nil {
			if age := now.Sub(created.UTC()); age > effectiveTTL {
				return true, fmt.Sprintf("expired (%s old > %s TTL)", formatCompactAge(age), formatCompactAge(effectiveTTL))
			}
		}
	}

	head := strings.TrimSpace(currentHEAD)
	if head != "" && strings.TrimSpace(h.HeadSHA) != "" {
		if SameCommitPrefix(h.HeadSHA, head) {
			return false, ""
		}
		if st == nil {
			dbPath := strings.TrimSpace(os.Getenv("SILA_DB"))
			if dbPath == "" && strings.TrimSpace(h.SessionID) != "" {
				dbPath = DefaultDBPath()
			}
			if dbPath != "" {
				if info, err := os.Stat(dbPath); err == nil && !info.IsDir() {
					if opened, err := OpenRO(dbPath); err == nil {
						defer opened.Close()
						st = opened
					}
				}
			}
		}
		if fresh, foreignSHA := isHandoffClosureAdvance(st, h, projectRoot, head); fresh {
			return false, ""
		} else if foreignSHA != "" {
			return true, fmt.Sprintf("behind HEAD %s (foreign session commit %s)", shortSHA(head), shortSHA(foreignSHA))
		}
		return true, fmt.Sprintf("behind HEAD %s (recorded at %s)", shortSHA(head), shortSHA(h.HeadSHA))
	}

	if head != "" && strings.TrimSpace(projectRoot) != "" && strings.TrimSpace(h.CreatedAt) != "" {
		if handoffTime, err := time.Parse(time.RFC3339, strings.TrimSpace(h.CreatedAt)); err == nil {
			if out, err := exec.Command("git", "-C", projectRoot, "log", "-1", "--format=%cI", "HEAD").Output(); err == nil {
				if headTime, err := time.Parse(time.RFC3339, strings.TrimSpace(string(out))); err == nil {
					if headTime.After(handoffTime.Add(time.Second)) {
						return true, fmt.Sprintf("behind current HEAD %s", shortSHA(head))
					}
				}
			}
		}
	}
	return false, ""
}

var (
	handoffGoalPathAttrRE    = regexp.MustCompile(`\(goals/([a-zA-Z0-9._-]+)/goal\.md\)`)
	handoffGoalBracketAttrRE = regexp.MustCompile(`\[goal:\s*([a-zA-Z0-9._-]+)\]`)
)

func isHandoffClosureAdvance(st *Store, h *Handoff, projectRoot, head string) (bool, string) {
	if h == nil || strings.TrimSpace(projectRoot) == "" {
		return false, ""
	}
	base := strings.TrimSpace(h.HeadSHA)
	head = strings.TrimSpace(head)
	if !isHexGitSHA(base) || !isHexGitSHA(head) {
		return false, ""
	}
	if err := exec.Command("git", "-C", projectRoot, "merge-base", "--is-ancestor", "--end-of-options", base, head).Run(); err != nil {
		return false, ""
	}
	out, err := exec.Command("git", "-C", projectRoot, "rev-list", "--reverse", "--end-of-options", base+".."+head).Output()
	if err != nil {
		return false, ""
	}
	var shas []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if s := strings.TrimSpace(line); s != "" {
			shas = append(shas, s)
		}
	}
	if len(shas) == 0 || len(shas) > 8 {
		return false, ""
	}

	hProject := strings.TrimSpace(h.ProjectID)
	hSess := strings.TrimSpace(h.SessionID)
	boundClosureSeen := false

	for _, sha := range shas {
		if !isHexGitSHA(sha) {
			return false, ""
		}
		if st != nil && hProject != "" {
			rec, ok, err := st.CommitReceipt(hProject, sha)
			if err == nil && ok && rec != nil && strings.TrimSpace(rec.SessionID) != "" {
				rSess := strings.TrimSpace(rec.SessionID)
				if hSess != "" && rSess != hSess {
					return false, sha
				}
				if hSess != "" && rSess == hSess {
					if !boundClosureSeen {
						if subjOut, sErr := exec.Command("git", "-C", projectRoot, "log", "-1", "--format=%s", "--end-of-options", sha).Output(); sErr == nil {
							if slug := extractSingleAttributedGoalSlug(strings.TrimSpace(string(subjOut))); slug != "" && goalBoundToHandoff(projectRoot, sha, slug, h) {
								boundClosureSeen = true
							}
						}
					}
					continue
				}
			}
		}

		subjOut, err := exec.Command("git", "-C", projectRoot, "log", "-1", "--format=%s", "--end-of-options", sha).Output()
		if err != nil {
			return false, ""
		}
		subject := strings.TrimSpace(string(subjOut))

		filesOut, err := exec.Command("git", "-C", projectRoot, "diff-tree", "--no-commit-id", "--name-only", "-r", "--end-of-options", sha).Output()
		if err != nil {
			return false, ""
		}
		var changedFiles []string
		for _, line := range strings.Split(strings.TrimSpace(string(filesOut)), "\n") {
			clean := filepath.ToSlash(filepath.Clean(strings.TrimSpace(line)))
			if clean != "" && clean != "." {
				changedFiles = append(changedFiles, clean)
			}
		}

		if slug := extractSingleAttributedGoalSlug(subject); slug != "" && goalBoundToHandoff(projectRoot, sha, slug, h) {
			boundClosureSeen = true
			continue
		}

		if len(changedFiles) > 0 && allGoalClosureArtifactPaths(changedFiles) {
			if boundClosureSeen {
				continue
			}
			evBound := false
			for _, p := range changedFiles {
				if slug := goalSlugFromEvidencePath(p); slug != "" && goalBoundToHandoff(projectRoot, sha, slug, h) {
					evBound = true
					boundClosureSeen = true
					break
				}
			}
			if evBound {
				continue
			}
		}

		return false, ""
	}
	return true, ""
}

func extractSingleAttributedGoalSlug(subject string) string {
	seen := make(map[string]struct{})
	var slug string
	for _, re := range []*regexp.Regexp{handoffGoalPathAttrRE, handoffGoalBracketAttrRE} {
		for _, m := range re.FindAllStringSubmatch(subject, -1) {
			if len(m) < 2 {
				continue
			}
			cand := strings.TrimSpace(m[1])
			if cand == "" || cand == "." || cand == ".." || strings.Contains(cand, "..") || strings.ContainsAny(cand, `/\`) {
				continue
			}
			if _, ok := seen[cand]; !ok {
				seen[cand] = struct{}{}
				slug = cand
			}
		}
	}
	if len(seen) != 1 {
		return ""
	}
	return slug
}

func goalBoundToHandoff(projectRoot, sha, slug string, h *Handoff) bool {
	if h == nil || strings.TrimSpace(projectRoot) == "" || strings.TrimSpace(slug) == "" {
		return false
	}
	cleanSlug := filepath.Clean(slug)
	if cleanSlug == "" || cleanSlug == "." || cleanSlug == ".." || strings.Contains(cleanSlug, "..") || strings.ContainsAny(cleanSlug, `/\`) {
		return false
	}
	if hID := strings.TrimSpace(h.ID); hID != "" {
		evDisk := filepath.Join(projectRoot, "goals", cleanSlug, "evidence.md")
		if data, err := os.ReadFile(evDisk); err == nil && strings.Contains(string(data), hID) {
			return true
		}
		if isHexGitSHA(sha) {
			relEv := "goals/" + cleanSlug + "/evidence.md"
			if data, err := exec.Command("git", "-C", projectRoot, "show", sha+":"+relEv).Output(); err == nil && strings.Contains(string(data), hID) {
				return true
			}
		}
	}
	if hSess := strings.TrimSpace(h.SessionID); hSess != "" {
		claimPath := filepath.Join(projectRoot, "goals", cleanSlug, "claim.json")
		if data, err := os.ReadFile(claimPath); err == nil {
			var claim struct {
				SessionID string `json:"session_id"`
			}
			if json.Unmarshal(data, &claim) == nil && strings.TrimSpace(claim.SessionID) == hSess {
				return true
			}
		}
	}
	return false
}

func allGoalClosureArtifactPaths(paths []string) bool {
	for _, p := range paths {
		if p != "goals/README.md" && !strings.HasPrefix(p, "goals/") {
			return false
		}
	}
	return len(paths) > 0
}

func goalSlugFromEvidencePath(p string) string {
	parts := strings.Split(p, "/")
	if len(parts) == 3 && parts[0] == "goals" && parts[1] != "" && parts[2] == "evidence.md" {
		return parts[1]
	}
	return ""
}

func isHexGitSHA(sha string) bool {
	sha = strings.TrimSpace(sha)
	if len(sha) < 7 || len(sha) > 64 {
		return false
	}
	for i := 0; i < len(sha); i++ {
		c := sha[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func gitChangedBetween(projectDir, baseSHA, headSHA string, files []string) []string {
	baseSHA = strings.TrimSpace(baseSHA)
	headSHA = strings.TrimSpace(headSHA)
	if strings.TrimSpace(projectDir) == "" || !isHexGitSHA(baseSHA) || !isHexGitSHA(headSHA) || len(files) == 0 {
		return nil
	}
	out, err := exec.Command("git", "-C", projectDir, "diff", "--name-only", "--end-of-options", baseSHA+".."+headSHA).Output()
	if err != nil {
		return nil
	}
	changedSet := make(map[string]bool)
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		clean := filepath.ToSlash(filepath.Clean(strings.TrimSpace(line)))
		if clean != "" && clean != "." {
			changedSet[clean] = true
		}
	}
	var hits []string
	for _, f := range files {
		clean := filepath.ToSlash(filepath.Clean(strings.TrimSpace(f)))
		if changedSet[clean] {
			hits = append(hits, clean)
		}
	}
	return hits
}

func (s *Store) projectDirByID(projectID string) string {
	if s == nil || s.DB == nil || strings.TrimSpace(projectID) == "" {
		return ""
	}
	var path string
	if err := s.DB.QueryRow(`SELECT path FROM projects WHERE id = ? LIMIT 1`, projectID).Scan(&path); err == nil {
		return path
	}
	return ""
}
