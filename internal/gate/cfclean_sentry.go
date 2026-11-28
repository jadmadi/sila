package gate

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jadmadi/sila/internal/assess"
)

const (
	PlaceholderAccountID  = "<CLOUDFLARE_ACCOUNT_ID>"
	PlaceholderDatabaseID = "00000000-0000-0000-0000-000000000000"
)

var (
	jsonAccountRegex = regexp.MustCompile(`("account_id"\s*:\s*)"[0-9a-fA-F]{32}"`)
	tomlAccountRegex = regexp.MustCompile(`(account_id\s*=\s*)"[0-9a-fA-F]{32}"`)

	jsonDatabaseRegex = regexp.MustCompile(`("database_id"\s*:\s*)"[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}"`)
	tomlDatabaseRegex = regexp.MustCompile(`(database_id\s*=\s*)"[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}"`)
)

// CFCleanViolation represents an unmasked Cloudflare account or database identifier.
type CFCleanViolation struct {
	File       string `json:"file"`
	LineNumber int    `json:"line_number"`
	Kind       string `json:"kind"`
	Line       string `json:"line"`
}

// CFCleanResult captures the outcome of Cloudflare credential sanitization checks.
type CFCleanResult struct {
	Clean        bool               `json:"clean"`
	Skipped      bool               `json:"skipped"`
	SkipReason   string             `json:"skip_reason,omitempty"`
	SmudgeActive bool               `json:"smudge_active,omitempty"`
	Violations   []CFCleanViolation `json:"violations,omitempty"`
	FilesScanned int                `json:"files_scanned"`
}

// IsWranglerFile checks if the path points to a Cloudflare Worker wrangler configuration file.
func IsWranglerFile(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	if base == "wrangler.json" || base == "wrangler.jsonc" || base == "wrangler.toml" {
		return true
	}
	if strings.Contains(base, "wrangler") && (strings.HasSuffix(base, ".json") || strings.HasSuffix(base, ".jsonc") || strings.HasSuffix(base, ".toml")) {
		return true
	}
	return false
}

// DiscoverCFCredentials looks for known credentials in .env.local and .env files.
func DiscoverCFCredentials(repoRoot string) (accountID, databaseID string) {
	for _, envName := range []string{".env.local", ".env"} {
		data, err := os.ReadFile(filepath.Join(repoRoot, envName))
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(bytes.NewReader(data))
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			parts := strings.SplitN(line, "=", 2)
			if len(parts) != 2 {
				continue
			}
			key := strings.TrimSpace(parts[0])
			val := strings.Trim(strings.TrimSpace(parts[1]), "\"'")
			if accountID == "" && (key == "CLOUDFLARE_ACCOUNT_ID" || key == "CF_ACCOUNT_ID") {
				accountID = val
			}
			if databaseID == "" && (key == "CLOUDFLARE_DATABASE_ID" || key == "CF_DATABASE_ID") {
				databaseID = val
			}
		}
	}
	if accountID == "" {
		if v := os.Getenv("CLOUDFLARE_ACCOUNT_ID"); v != "" {
			accountID = v
		} else if v := os.Getenv("CF_ACCOUNT_ID"); v != "" {
			accountID = v
		}
	}
	if databaseID == "" {
		if v := os.Getenv("CLOUDFLARE_DATABASE_ID"); v != "" {
			databaseID = v
		} else if v := os.Getenv("CF_DATABASE_ID"); v != "" {
			databaseID = v
		}
	}
	return accountID, databaseID
}

// ScanFileForCFCredentials scans a file's content for unmasked Cloudflare credentials.
func ScanFileForCFCredentials(filePath string, content []byte, knownAccountID, knownDatabaseID string) []CFCleanViolation {
	var violations []CFCleanViolation
	scanner := bufio.NewScanner(bytes.NewReader(content))
	lineNum := 0

	for scanner.Scan() {
		lineNum++
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)

		// Check account ID
		if knownAccountID != "" && strings.Contains(trimmed, knownAccountID) && knownAccountID != PlaceholderAccountID {
			violations = append(violations, CFCleanViolation{
				File:       filePath,
				LineNumber: lineNum,
				Line:       trimmed,
				Kind:       "Known Cloudflare Account ID",
			})
		} else if (jsonAccountRegex.MatchString(trimmed) || tomlAccountRegex.MatchString(trimmed)) && !strings.Contains(trimmed, PlaceholderAccountID) {
			violations = append(violations, CFCleanViolation{
				File:       filePath,
				LineNumber: lineNum,
				Line:       trimmed,
				Kind:       "Unmasked 32-hex Account ID",
			})
		}

		// Check database ID
		if knownDatabaseID != "" && strings.Contains(trimmed, knownDatabaseID) && knownDatabaseID != PlaceholderDatabaseID {
			violations = append(violations, CFCleanViolation{
				File:       filePath,
				LineNumber: lineNum,
				Line:       trimmed,
				Kind:       "Known Cloudflare Database ID",
			})
		} else if (jsonDatabaseRegex.MatchString(trimmed) || tomlDatabaseRegex.MatchString(trimmed)) && !strings.Contains(trimmed, PlaceholderDatabaseID) {
			violations = append(violations, CFCleanViolation{
				File:       filePath,
				LineNumber: lineNum,
				Line:       trimmed,
				Kind:       "Unmasked 36-char Database UUID",
			})
		}
	}

	return violations
}

// AuditCFClean audits staged files or project wrangler configs for unmasked Cloudflare credentials.
func AuditCFClean(repoRoot string, stagedFiles []StagedFile) CFCleanResult {
	res := CFCleanResult{
		Clean:      true,
		Violations: make([]CFCleanViolation, 0),
	}

	if repoRoot == "" {
		repoRoot, _ = os.Getwd()
	}

	if !assess.IsCFWorkerProject(repoRoot) && !assess.IsCloudflareWorkerProject(repoRoot) {
		res.Skipped = true
		res.SkipReason = "no Cloudflare Worker configuration detected"
		return res
	}

	knownAccountID, knownDatabaseID := DiscoverCFCredentials(repoRoot)

	// Determine files to scan
	var filesToScan []string
	if len(stagedFiles) > 0 {
		for _, sf := range stagedFiles {
			if sf.Status == "D" {
				continue
			}
			if IsWranglerFile(sf.Path) {
				filesToScan = append(filesToScan, sf.Path)
			}
		}
	} else {
		// If no staged files provided, walk project for wrangler manifests
		_ = filepath.Walk(repoRoot, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return nil
			}
			if info.IsDir() {
				name := info.Name()
				if strings.HasPrefix(name, ".") || name == "node_modules" || name == "dist" || name == "build" || name == "vendor" {
					return filepath.SkipDir
				}
				return nil
			}
			if IsWranglerFile(path) {
				rel, _ := filepath.Rel(repoRoot, path)
				if rel == "" {
					rel = path
				}
				filesToScan = append(filesToScan, rel)
			}
			return nil
		})
	}

	res.FilesScanned = len(filesToScan)

	// Pure-Go scanner over the content a commit would actually contain. The Git
	// index is preferred so a cfclean clean filter can keep real identifiers in
	// the working tree while only placeholders reach the repository.
	smudgeHydrates := cfcleanSmudgeHydrates(repoRoot)
	for _, relPath := range filesToScan {
		data, ok := committedContent(repoRoot, relPath)
		if !ok {
			continue
		}
		if _, fromIndex := indexContent(repoRoot, relPath); fromIndex {
			if smudgeHydrates {
				res.SmudgeActive = true
			}
		}
		violations := ScanFileForCFCredentials(relPath, data, knownAccountID, knownDatabaseID)
		if len(violations) == 0 {
			continue
		}
		if smudgeHydrates && isTrackedFile(repoRoot, relPath) {
			// The index blob could not be read, so the working-tree IDs may be
			// smudge hydration. Still fail closed: unproven bytes are not clean.
			res.SmudgeActive = true
		}
		res.Violations = append(res.Violations, violations...)
	}

	if len(res.Violations) > 0 {
		res.Clean = false
	}

	return res
}

// cfcleanSmudgeHydrates reports whether the repository asks cfclean to
// re-hydrate working-tree identifiers on checkout.
func cfcleanSmudgeHydrates(repoRoot string) bool {
	cmd := exec.Command("git", "-C", repoRoot, "config", "filter.cfclean.smudge")
	out, err := cmd.Output()
	return err == nil && strings.TrimSpace(string(out)) == "cfclean smudge"
}

// indexContent returns the staged bytes for relPath when the owning Git index
// can produce them.
func indexContent(repoRoot, relPath string) ([]byte, bool) {
	if owner, ownerRel, ok := owningGitRepo(filepath.Join(repoRoot, relPath)); ok {
		cmd := exec.Command("git", "-C", owner, "show", ":"+ownerRel)
		if out, err := cmd.Output(); err == nil {
			return out, true
		}
	}
	return nil, false
}

// isTrackedFile reports whether Git tracks relPath in its owning repository.
func isTrackedFile(repoRoot, relPath string) bool {
	owner, ownerRel, ok := owningGitRepo(filepath.Join(repoRoot, relPath))
	if !ok {
		return false
	}
	return exec.Command("git", "-C", owner, "ls-files", "--error-unmatch", "--", ownerRel).Run() == nil
}

// committedContent returns the content the next commit would contain for
// relPath. It prefers the Git index blob of the repository that owns the file,
// so a cfclean clean filter can keep real identifiers in the working tree while
// only placeholders reach the repository. Untracked files, and files outside
// Git, fall back to their working-tree bytes.
func committedContent(repoRoot, relPath string) ([]byte, bool) {
	if data, ok := indexContent(repoRoot, relPath); ok {
		return data, true
	}
	data, err := os.ReadFile(filepath.Join(repoRoot, relPath))
	if err != nil {
		return nil, false
	}
	return data, true
}

// owningGitRepo walks up from path until it finds a .git entry and returns the
// repository root plus the path relative to it.
func owningGitRepo(path string) (string, string, bool) {
	dir := filepath.Dir(path)
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			rel, err := filepath.Rel(dir, path)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return "", "", false
			}
			return dir, filepath.ToSlash(rel), true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", "", false
		}
		dir = parent
	}
}
