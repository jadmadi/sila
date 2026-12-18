package dream

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jadmadi/sila/internal/goals"
	"github.com/jadmadi/sila/internal/store"
)

var (
	autoHandoffClockMu sync.RWMutex
	autoHandoffClock   = func() time.Time { return time.Now().UTC() }
	autoHandoffAnonSeq atomic.Uint64
)

func currentAutoHandoffTime() time.Time {
	autoHandoffClockMu.RLock()
	fn := autoHandoffClock
	autoHandoffClockMu.RUnlock()
	if fn == nil {
		return time.Now().UTC()
	}
	return fn().UTC()
}

// AutoHandoffResult reports whether the session-end hook wrote a handoff.
type AutoHandoffResult struct {
	HandoffID string `json:"handoff_id,omitempty"`
	Summary   string `json:"summary"`
	Written   bool   `json:"written"`
	Existing  bool   `json:"existing"`
	OpenItems int    `json:"open_items"`
	RepoFiles int    `json:"repo_files"`
	Reason    string `json:"reason,omitempty"`
}

// BuildAutoHandoff guarantees a handoff at session end. It is idempotent for
// the same nonempty session on the same project and branch within one hour,
// writes a distinct record when another session closes on that branch, and
// refuses to supersede pending human/other-agent handoffs or active claims
// owned by another session.
func BuildAutoHandoff(st *store.Store, projectID, projectDir, sessionID, requestedSummary string, dryRun bool) (*AutoHandoffResult, error) {
	if st == nil {
		return nil, fmt.Errorf("knowledge store is required")
	}
	if projectDir == "" {
		projectDir = "."
	}
	gitCtx := DetectGitContext(projectDir)
	if projectID == "" {
		projectID = store.ProjectID(projectDir)
	}
	sessionID = strings.TrimSpace(sessionID)
	now := currentAutoHandoffTime()
	result := &AutoHandoffResult{Existing: true}

	latest, _ := st.LatestHandoffForBranch(projectID, gitCtx.Branch)
	sameScope := latest != nil && latest.ProjectID == projectID && latest.Branch == gitCtx.Branch
	if !sameScope {
		if claimed, err := st.ListHandoffs(context.Background(), projectID, string(store.HandoffClaimed), 50); err == nil {
			for i := range claimed {
				if claimed[i].ProjectID == projectID && claimed[i].Branch == gitCtx.Branch {
					c := claimed[i]
					latest = &c
					sameScope = true
					break
				}
			}
		}
	}
	if sameScope {
		if sessionID != "" && latest.IsPending() && latest.SessionID == sessionID {
			if created, err := time.Parse(time.RFC3339, latest.CreatedAt); err == nil {
				age := now.Sub(created)
				if age >= 0 && age < time.Hour {
					result.HandoffID = latest.ID
					result.Summary = latest.Summary
					result.Reason = "handoff already recorded for this session"
					return result, nil
				}
			}
		}
		if latest.IsPending() && latest.Agent != "sila-hook" {
			result.HandoffID = latest.ID
			result.Summary = latest.Summary
			result.Reason = "another agent has a pending handoff; not superseding it"
			return result, nil
		}
		if latest.Status == string(store.HandoffClaimed) && latest.ClaimedBy != "" && (sessionID == "" || latest.SessionID != sessionID) {
			result.HandoffID = latest.ID
			result.Summary = latest.Summary
			result.Reason = "handoff is actively claimed by another session; preserving claim ownership"
			return result, nil
		}
	}

	var carryFrom *store.Handoff
	if sameScope && sessionID != "" && latest.SessionID == sessionID && latest.IsPending() {
		if stale, _ := store.CheckHandoffFreshnessWithStore(st, latest, projectDir, gitCtx.Commit, now); !stale {
			carryFrom = latest
		}
	}
	openItems := autoHandoffOpenItems(st, projectID, projectDir, carryFrom)
	repoFiles := gitChangedFiles(projectDir, 50)
	summary := strings.TrimSpace(requestedSummary)
	if summary == "" {
		branch := gitCtx.Branch
		if branch == "" {
			branch = "no-branch"
		}
		head := gitCtx.Commit
		if head == "" {
			head = "no-head"
		}
		goal := strings.TrimSpace(os.Getenv("SILA_ACTIVE_GOAL"))
		if goal == "" {
			goal = "none"
		}
		summary = fmt.Sprintf("sila-hook session handoff · branch %s · HEAD %s · %d changed file(s) · goal %s",
			branch, head, len(repoFiles), goal)
	}

	createdAt := now.Format(time.RFC3339)
	idSeed := sessionQualifiedHandoffSeed(sessionID, gitCtx.Branch, summary, now)
	handoffID, err := uniqueAutoHandoffID(st, projectID, idSeed, createdAt)
	if err != nil {
		return nil, fmt.Errorf("allocate auto-handoff id: %w", err)
	}
	handoff := store.Handoff{
		ID:            handoffID,
		ProjectID:     projectID,
		Agent:         "sila-hook",
		ToolName:      "sila-hook",
		Branch:        gitCtx.Branch,
		HeadSHA:       gitCtx.Commit,
		Summary:       summary,
		OpenItems:     openItems,
		RepoFiles:     repoFiles,
		FileRefsExist: true,
		CreatedAt:     createdAt,
		Status:        string(store.HandoffPending),
		SessionID:     sessionID,
	}

	result.HandoffID = handoff.ID
	result.Summary = summary
	result.Written = false
	result.Existing = false
	result.OpenItems = len(openItems)
	result.RepoFiles = len(repoFiles)
	if dryRun {
		result.Reason = "dry-run: no handoff written"
		return result, nil
	}
	if err := st.InsertHandoff(handoff); err != nil {
		return nil, fmt.Errorf("insert auto-handoff: %w", err)
	}
	result.Written = true
	return result, nil
}

func sessionQualifiedHandoffSeed(sessionID, branch, summary string, now time.Time) string {
	if sessionID != "" {
		return sessionID + "\x00" + branch + "\x00" + summary
	}
	seq := autoHandoffAnonSeq.Add(1)
	return fmt.Sprintf("anon:%d:%d\x00%s\x00%s", now.UnixNano(), seq, branch, summary)
}

func uniqueAutoHandoffID(st *store.Store, projectID, baseSeed, createdAt string) (string, error) {
	seed := baseSeed
	for attempt := 0; attempt < 64; attempt++ {
		candidate := store.HandoffID(projectID, seed, createdAt)
		_, err := st.GetHandoff(context.Background(), candidate)
		if errors.Is(err, store.ErrHandoffNotFound) {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
		seq := autoHandoffAnonSeq.Add(1)
		seed = fmt.Sprintf("%s\x00seq:%d", baseSeed, seq)
	}
	return "", fmt.Errorf("could not allocate unique handoff ID after 64 attempts")
}

func autoHandoffOpenItems(st *store.Store, projectID, projectDir string, latest *store.Handoff) []string {
	var items []string
	seen := map[string]bool{}
	add := func(item string) {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			return
		}
		seen[item] = true
		items = append(items, item)
	}
	if latest != nil {
		for _, item := range latest.OpenItems {
			if !strings.HasPrefix(item, "- [x]") && !strings.HasPrefix(item, "[x]") {
				add(item)
			}
		}
	}
	activeGoal := strings.TrimSpace(os.Getenv("SILA_ACTIVE_GOAL"))
	if activeGoal != "" {
		add("Active goal: " + activeGoal)
	}
	if audit, err := goals.ScanGoals(projectDir); err == nil && audit != nil && activeGoal != "" {
		count := 0
		for _, goal := range audit.Goals {
			if goal.Status != "pending" {
				continue
			}
			for _, dep := range goal.DependsOn {
				if dep == activeGoal {
					add("Unblocks: " + goal.Slug)
					count++
					break
				}
			}
			if count >= 10 {
				break
			}
		}
	}
	return items
}

func gitChangedFiles(projectDir string, limit int) []string {
	cmd := exec.Command("git", "-C", projectDir, "status", "--porcelain")
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var files []string
	for _, line := range strings.Split(strings.TrimRight(string(out), "\n"), "\n") {
		if len(line) < 4 {
			continue
		}
		path := strings.TrimSpace(line[3:])
		if idx := strings.Index(path, " -> "); idx >= 0 {
			path = strings.TrimSpace(path[idx+4:])
		}
		if path == "" || seen[path] {
			continue
		}
		seen[path] = true
		files = append(files, path)
		if len(files) >= limit {
			break
		}
	}
	sort.Strings(files)
	return files
}
