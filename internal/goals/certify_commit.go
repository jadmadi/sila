package goals

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func normalizeAgentName(agent string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(agent), "@"))
}

// normalizeReceiptEvidencePath scrubs host-local absolute paths so certification.json
// stores a portable repository-relative path (e.g., "goals/<slug>/evidence.md").
func normalizeReceiptEvidencePath(rootDir, evPath string) string {
	if evPath == "" {
		return ""
	}
	if rootDir != "" {
		absRoot, rErr := filepath.Abs(rootDir)
		absEv, eErr := filepath.Abs(evPath)
		if rErr == nil && eErr == nil {
			if rel, relErr := filepath.Rel(absRoot, absEv); relErr == nil && rel != "." && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
				return filepath.ToSlash(rel)
			}
		}
	}
	slashed := filepath.ToSlash(filepath.Clean(evPath))
	if idx := strings.Index(slashed, "/goals/"); idx >= 0 {
		return slashed[idx+1:]
	}
	if idx := strings.Index(slashed, "/.sila/"); idx >= 0 {
		return slashed[idx+1:]
	}
	if home := os.Getenv("HOME"); home != "" {
		cleanHome := filepath.ToSlash(filepath.Clean(home))
		if strings.HasPrefix(slashed, cleanHome+"/") {
			return "~" + strings.TrimPrefix(slashed, cleanHome)
		}
	}
	if filepath.IsAbs(evPath) {
		return filepath.Base(evPath)
	}
	return slashed
}

// enforceProducerIndependence rejects certification or auditing by the agent
// that implemented or claimed the goal.
func enforceProducerIndependence(goalDir, agent, action string) error {
	return enforceProducerSessionIndependence(goalDir, agent, "", action)
}

// CheckProducerSessionIndependence exposes producer/session independence checks
// for preflight callers (such as atomic `sila goals commit --evidence`).
func CheckProducerSessionIndependence(rootDir, slug, agent, sessionID, action string) error {
	if strings.TrimSpace(slug) == "" {
		return nil
	}
	goalDir := filepath.Join(resolveGoalsRootDir(rootDir), "goals", filepath.Clean(slug))
	return enforceProducerSessionIndependence(goalDir, agent, sessionID, action)
}

// enforceProducerSessionIndependence rejects certification or auditing when the
// reviewer matches the producer agent or shares the same active session ID with
// a named producer (blocking same-session --agent alias spoofing).
func enforceProducerSessionIndependence(goalDir, agent, sessionID, action string) error {
	cert := normalizeAgentName(agent)
	if cert == "" {
		return nil
	}

	type producerBinding struct {
		agent   string
		session string
	}
	var bindings []producerBinding
	if data, err := os.ReadFile(filepath.Join(goalDir, "goal.md")); err == nil {
		if isnad := ParseIsnadHeader(string(data)); isnad != nil && isnad.ImplementedBy != "" {
			bindings = append(bindings, producerBinding{
				agent:   isnad.ImplementedBy,
				session: strings.TrimSpace(isnad.ImplementedSession),
			})
		}
	}
	if claim, err := readClaim(filepath.Join(goalDir, "claim.json")); err == nil && claim != nil {
		cSess := strings.TrimSpace(claim.SessionID)
		bindings = append(bindings,
			producerBinding{agent: claim.Agent, session: cSess},
			producerBinding{agent: claim.ClaimedBy, session: cSess},
		)
	}

	for _, b := range bindings {
		prod := normalizeAgentName(b.agent)
		if prod == "" || prod == "agent" {
			continue
		}
		if prod == cert {
			return fmt.Errorf("self-audit prohibited: producer (%s) cannot %s own goal", prod, action)
		}
	}

	sess := strings.TrimSpace(sessionID)
	if sess != "" && cert != "agent" {
		for _, b := range bindings {
			prod := normalizeAgentName(b.agent)
			if prod == "" || prod == "agent" {
				continue
			}
			if b.session != "" && b.session == sess {
				return fmt.Errorf("self-audit prohibited: session bleed detected: reviewer (%s) shares session (%s) with producer (%s)", cert, sess, prod)
			}
		}
	}
	return nil
}

// HasVerifiedCommitClosure checks if git history contains a valid commit verifying the goal slug.
func HasVerifiedCommitClosure(rootDir, slug string) bool {
	commits := scanGitCommitsRaw(rootDir, []string{slug})
	_, ok := commits[slug]
	return ok
}

// GetEffectiveActiveReopenReadOnly returns the active ReopenRecord for slug if
// present and not yet resolved by a newer qualifying closure commit in git
// history, without mutating reopen.json on disk.
func GetEffectiveActiveReopenReadOnly(rootDir, slug string) (*ReopenRecord, error) {
	rec, err := GetActiveReopen(rootDir, slug)
	if err != nil || rec == nil || !rec.Active {
		return rec, err
	}
	_, _, _, _, _, resolvedReopens := scanGitCommitsWithOpts(rootDir, []string{slug}, true)
	if resolvedReopens[slug] {
		return nil, nil
	}
	return rec, nil
}

// HasEffectiveCommitClosureReadOnly reports whether git history in rootDir has
// an effective (non-reopened or already remediated) closure commit for slug
// without mutating reopen.json on disk.
func HasEffectiveCommitClosureReadOnly(rootDir, slug string) bool {
	commits, _, _, _, _, resolvedReopens := scanGitCommitsWithOpts(rootDir, []string{slug}, true)
	if _, ok := commits[slug]; !ok {
		return false
	}
	if rec, err := GetActiveReopen(rootDir, slug); err == nil && rec != nil && rec.Active && !resolvedReopens[slug] {
		return false
	}
	return !goalHasUncheckedTasks(rootDir, slug)
}

func isGitRepository(rootDir string) bool {
	if _, err := os.Stat(filepath.Join(rootDir, ".git")); err == nil {
		return true
	}
	out, err := exec.Command("git", "-C", rootDir, "rev-parse", "--is-inside-work-tree").Output()
	return err == nil && strings.TrimSpace(string(out)) == "true"
}

// resolveAttributedCommitSHA returns the full commit SHA of the attributed
// implementation commit for slug in git repositories. Non-git directories
// return ("", nil) to preserve evidence-only certification. When no attributed
// implementation commit exists in a git repo, it fails closed with
// NO_IMPLEMENTATION_COMMIT unless allowUncommitted is true (returning "pending").
func resolveAttributedCommitSHA(rootDir, slug string, allowUncommitted bool) (string, error) {
	if !isGitRepository(rootDir) {
		return "", nil
	}
	commits := scanGitCommitsRaw(rootDir, []string{slug})
	if shortHash := strings.TrimSpace(commits[slug]); shortHash != "" {
		if fullOut, err := exec.Command("git", "-C", rootDir, "rev-parse", "--verify", shortHash).Output(); err == nil {
			if full := strings.TrimSpace(string(fullOut)); full != "" {
				return full, nil
			}
		}
		return shortHash, nil
	}
	if allowUncommitted {
		return "pending", nil
	}
	return "", fmt.Errorf("NO_IMPLEMENTATION_COMMIT: goal %q has no attributed implementation commit in git history; commit changes with a feat:, fix:, refactor:, perf:, or chore: subject attributing (goals/%s/goal.md) or [goal: %s] first, or pass --allow-uncommitted to stage certification with commit_sha=\"pending\"", slug, slug, slug)
}

// releaseClaimLockIfClosed releases .claim.lock immediately, but only removes claim.json and the
// charter if commit reconciliation proves the goal has closed in git history.
func releaseClaimLockIfClosed(rootDir, goalDir, slug string) {
	lockPath := filepath.Join(goalDir, ".claim.lock")
	if fileExists(lockPath) {
		_ = os.Remove(lockPath)
	}

	if HasVerifiedCommitClosure(rootDir, slug) {
		claimPath := filepath.Join(goalDir, "claim.json")
		if fileExists(claimPath) {
			_ = os.Remove(claimPath)
		}
		_ = RemoveCharter(rootDir, slug)
	}
}
