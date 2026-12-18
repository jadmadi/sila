package ingest

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jadmadi/sila/internal/dream"
	"github.com/jadmadi/sila/internal/importmem"
	"github.com/jadmadi/sila/internal/loaders"
	"github.com/jadmadi/sila/internal/store"
)

// decide overlap tolerance: same project+role, within <window>, token-sim
// >= threshold, from a different tool.
const (
	overlapWindow    = 5 * time.Minute
	overlapThreshold = 0.5
)

// detectOverlaps leniently matches each newly written message against
// cross-tool messages in the same project/time window and records the overlap.
func detectOverlaps(st *store.Store, rows []store.LoadMessage) int {
	count := 0
	for _, r := range rows {
		t, err := time.Parse(time.RFC3339, r.TS)
		if err != nil {
			continue
		}
		lo := t.Add(-overlapWindow).UTC().Format(time.RFC3339)
		hi := t.Add(overlapWindow).UTC().Format(time.RFC3339)
		near, err := st.MessagesNear(r.ProjectID, r.Role, lo, hi)
		if err != nil {
			continue
		}
		m := dream.MatchOverlap(near, r.Content, r.Tool, overlapThreshold)
		if m == nil {
			continue
		}
		if err := st.RecordOverlap(store.Overlap{
			ProjectID:  r.ProjectID,
			MsgA:       r.ContentHash,
			MsgB:       m.ID,
			ToolsA:     []string{r.Tool},
			ToolsB:     m.Tools,
			Similarity: dream.Similarity(m.Content, r.Content),
		}); err == nil {
			count++
		}
	}
	return count
}

// Result summarizes one tool's ingest pass.
type Result struct {
	Tool       string
	Messages   int
	Sessions   int
	Projects   []string
	NewRecords int
	Merged     int
	Overlaps   int
	Error      error
}

// ToolProgress represents progress telemetry for an individual tool during ingest.
type ToolProgress struct {
	Tool       string
	Index      int
	Total      int
	Phase      string // "scanning", "scanned", "committing", "committed"
	Messages   int
	NewRecords int
	Merged     int
	Overlaps   int
	Error      error
}

// ProgressFunc is called when a tool progresses through scanning and committing.
type ProgressFunc func(p ToolProgress)

// Options controls a run.
type Options struct {
	Ctx        context.Context // optional context for graceful cancellation
	Tools      []string        // canonical names (empty = all)
	RunID      string          // "" = default store row
	ProjectSel string          // --project value
	Since      time.Time       // zero = all; only emit messages with TS >= Since
	Out        io.Writer       // human summary output
	Verbose    bool
	DryRun     bool         // preview planned ingestion without writing to database
	Full       bool         // ignore stored cursors and re-import all history
	OnProgress ProgressFunc // optional progress callback
}

// Run executes the ingest for the requested tools into st.
// st may be nil only when opts.DryRun is true.
func Run(st *store.Store, opts Options) ([]Result, error) {
	return runWithSources(st, loaders.AllSources(), opts)
}

// Preview runs a strictly read-only ingest scan without writing to st (st may be nil).
func Preview(st *store.Store, opts Options) ([]Result, error) {
	opts.DryRun = true
	return Run(st, opts)
}

// loaded is the read-only result of one tool's load phase, ready to be committed.
type loaded struct {
	name      string
	wmKey     string // watermark key; defaults to name, scoped for per-repo git
	filterSel string // resolved project selector used for strict normalize filtering
	msgs      []loaders.Message
	newWM     string
	err       error
}

// runWithSources is Run with an injectable source map (used by tests to avoid
// scanning the dev machine's real tool databases). The expensive loader scans
// run concurrently (bounded pool), then commits are serialized to avoid SQLite
// write-lock contention.
func runWithSources(st *store.Store, sources map[string]*loaders.Source, opts Options) ([]Result, error) {
	if len(opts.Tools) == 0 {
		opts.Tools = loaders.SortedNames(sources)
	}

	ld := make([]loaded, len(opts.Tools))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 16)
	for i, name := range opts.Tools {
		src, ok := sources[name]
		if !ok {
			continue
		}
		if opts.Ctx != nil && opts.Ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(i int, src *loaders.Source) {
			defer wg.Done()
			if opts.Ctx != nil {
				select {
				case <-opts.Ctx.Done():
					return
				case sem <- struct{}{}:
				}
			} else {
				sem <- struct{}{}
			}
			defer func() { <-sem }()
			if opts.Ctx != nil && opts.Ctx.Err() != nil {
				return
			}
			if opts.OnProgress != nil {
				opts.OnProgress(ToolProgress{
					Tool:  src.Name,
					Index: i + 1,
					Total: len(opts.Tools),
					Phase: "scanning",
				})
			}
			res := loadTool(st, src, opts)
			ld[i] = res
			if opts.OnProgress != nil {
				opts.OnProgress(ToolProgress{
					Tool:     src.Name,
					Index:    i + 1,
					Total:    len(opts.Tools),
					Phase:    "scanned",
					Messages: len(res.msgs),
					Error:    res.err,
				})
			}
		}(i, src)
	}
	wg.Wait()

	if opts.Ctx != nil && opts.Ctx.Err() != nil {
		return nil, opts.Ctx.Err()
	}

	var results []Result
	var missingSources []string
	for i, name := range opts.Tools {
		if _, ok := sources[name]; !ok {
			continue
		}
		if opts.Ctx != nil && opts.Ctx.Err() != nil {
			break
		}
		if opts.OnProgress != nil {
			opts.OnProgress(ToolProgress{
				Tool:     name,
				Index:    i + 1,
				Total:    len(opts.Tools),
				Phase:    "committing",
				Messages: len(ld[i].msgs),
			})
		}
		res := commitTool(st, ld[i], opts)
		results = append(results, res)
		if opts.Out != nil && res.Error != nil {
			if loaders.IsMissingSource(res.Error) {
				missingSources = append(missingSources, name)
			} else {
				fmt.Fprintf(opts.Out, "%s: %v\n", name, res.Error)
			}
		}
		if opts.OnProgress != nil {
			opts.OnProgress(ToolProgress{
				Tool:       name,
				Index:      i + 1,
				Total:      len(opts.Tools),
				Phase:      "committed",
				Messages:   res.Messages,
				NewRecords: res.NewRecords,
				Merged:     res.Merged,
				Overlaps:   res.Overlaps,
				Error:      res.Error,
			})
		}
	}
	if opts.Out != nil && len(missingSources) > 0 {
		if opts.Verbose {
			for _, name := range missingSources {
				fmt.Fprintf(opts.Out, "%s: source data not found\n", name)
			}
		} else {
			fmt.Fprintf(opts.Out, "%d harness sources not found: %s (run 'sila sync --verbose' to list)\n", len(missingSources), strings.Join(missingSources, ", "))
		}
	}
	return results, nil
}

// SyntheticNoProjectPath returns the canonicalized-free synthetic directory path
// assigned to transcript messages that have no working directory.
func SyntheticNoProjectPath() string {
	return filepath.Clean(filepath.Join(os.Getenv("HOME"), "sila", "no-project"))
}

// resolveSymlinksPreserveNonexistent resolves filesystem symlinks on the deepest
// existing ancestor of p without walking up to any enclosing Git root.
func resolveSymlinksPreserveNonexistent(p string) string {
	clean := filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return filepath.Clean(resolved)
	}
	cur := clean
	var tail []string
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			parts := []string{resolved}
			for i := len(tail) - 1; i >= 0; i-- {
				parts = append(parts, tail[i])
			}
			return filepath.Clean(filepath.Join(parts...))
		}
	}
}

// IsSyntheticNoProjectSelector reports whether sel explicitly targets the
// synthetic no-project bucket (by name, path, or symlink alias) without
// collapsing through any enclosing Git repository root.
func IsSyntheticNoProjectSelector(sel string) bool {
	sel = strings.TrimSpace(sel)
	if sel == "" {
		return false
	}
	if strings.EqualFold(sel, "no-project") {
		return true
	}
	noProj := SyntheticNoProjectPath()
	noProjReal := resolveSymlinksPreserveNonexistent(noProj)
	check := func(candidate string) bool {
		c := filepath.Clean(candidate)
		if c == noProj || c == noProjReal {
			return true
		}
		cr := resolveSymlinksPreserveNonexistent(c)
		return cr == noProj || cr == noProjReal
	}
	if check(sel) {
		return true
	}
	if abs, err := filepath.Abs(sel); err == nil && check(abs) {
		return true
	}
	return false
}

// resolveProjectFilter canonicalizes an explicit project selector for strict
// filtering: existing directories (including relative paths like ".") resolve to
// their canonical project root path, and registered project IDs resolve to their
// stored canonical path so distinct repos sharing a basename never collide.
func resolveProjectFilter(st *store.Store, sel string) string {
	sel = strings.TrimSpace(sel)
	if sel == "" {
		return ""
	}
	if IsSyntheticNoProjectSelector(sel) {
		return SyntheticNoProjectPath()
	}
	if st != nil && !filepath.IsAbs(sel) && !strings.ContainsRune(sel, filepath.Separator) && sel != "." && sel != ".." {
		if p, err := st.ResolveProject(sel); err == nil && p.Path != "" {
			return store.CanonicalProjectPath(p.Path)
		}
	}
	if fi, err := os.Stat(sel); err == nil && fi.IsDir() {
		if abs, aErr := filepath.Abs(sel); aErr == nil {
			return store.CanonicalProjectPath(abs)
		}
		return store.CanonicalProjectPath(sel)
	}
	if filepath.IsAbs(sel) {
		return store.CanonicalProjectPath(sel)
	}
	return sel
}

func gitScopeFor(st *store.Store, selector string) (string, string) {
	if st != nil {
		return st.GitScope(selector)
	}
	dir := strings.TrimSpace(selector)
	if dir == "" {
		if wd, err := os.Getwd(); err == nil {
			dir = wd
		}
	} else if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
		if abs, aErr := filepath.Abs(dir); aErr == nil {
			dir = abs
		}
	}
	dir = store.CanonicalProjectPath(dir)
	return dir, "git:" + store.ProjectID(dir)
}

// loadTool runs the read-only loader scan for one source.
func loadTool(st *store.Store, src *loaders.Source, opts Options) loaded {
	filterSel := resolveProjectFilter(st, opts.ProjectSel)
	ld := loaded{name: src.Name, wmKey: src.Name, filterSel: filterSel}
	loader, err := loaders.BuildLoader(src)
	if err != nil {
		ld.err = err
		return ld
	}
	isSyntheticNoProj := IsSyntheticNoProjectSelector(filterSel)
	var projSel *string
	if filterSel != "" && !isSyntheticNoProj {
		s := filterSel
		projSel = &s
	}
	// Git is repository-scoped: the loader needs a directory, not a project
	// selector, and its cursor is tracked per repository so a sync in one
	// workspace cannot skip commits in another.
	if src.Name == "git" {
		repoDir, wmKey := gitScopeFor(st, opts.ProjectSel)
		ld.wmKey = wmKey
		projSel = &repoDir
	} else if isSyntheticNoProj {
		ld.wmKey = src.Name + ":synthetic:no-project"
	} else if opts.ProjectSel != "" {
		ld.wmKey = src.Name + ":" + opts.ProjectSel
	}
	var wm string
	if st != nil {
		wm, err = st.GetWatermark(opts.RunID, ld.wmKey)
		if err != nil {
			ld.err = err
			return ld
		}
		if wm == "" && opts.ProjectSel != "" && src.Name != "git" && !isSyntheticNoProj {
			// Preserve legacy <tool>:<projectID> scoped cursors when selector was
			// canonicalized from a project ID to a directory path.
			if p, ok, pErr := st.ProjectForDir(filterSel); pErr == nil && ok && p.ID != "" && p.ID != opts.ProjectSel {
				wm, _ = st.GetWatermark(opts.RunID, src.Name+":"+p.ID)
			}
			if wm == "" {
				wm, _ = st.GetWatermark(opts.RunID, src.Name)
			}
		}
	}
	if opts.Full {
		// A full run re-reads every source record, which backfills source
		// occurrences for history ingested before occurrence tracking existed.
		// Exact content dedup keeps the message rows themselves unchanged.
		wm = ""
	}
	msgs, newWM, err := loader.Load(wm, projSel)
	if err != nil {
		ld.err = err
		return ld
	}
	if !opts.Since.IsZero() {
		kept := msgs[:0]
		for _, m := range msgs {
			if !m.TS.Before(opts.Since) {
				kept = append(kept, m)
			}
		}
		msgs = kept
	}
	ld.msgs, ld.newWM = msgs, newWM
	return ld
}

// commitTool writes a tool's loaded messages into the store (serialized).
func commitTool(st *store.Store, ld loaded, opts Options) Result {
	res := Result{Tool: ld.name}
	if ld.err != nil {
		res.Error = ld.err
		return res
	}
	res.Messages = len(ld.msgs)
	dryRun := opts.DryRun || st == nil
	rows, projects, err := normalizeWithProjects(st, ld.name, ld.msgs, ld.filterSel, dryRun)
	if err != nil {
		res.Error = err
		return res
	}
	res.Sessions = countDistinctSessions(rows)
	res.Projects = projects
	wmToCommit := ld.newWM
	if dryRun {
		res.NewRecords = len(rows)
		return res
	}

	const commitBatchSize = 250
	var newRecords, merged int
	for start := 0; start < len(rows) || (start == 0 && len(rows) == 0); start += commitBatchSize {
		end := start + commitBatchSize
		if end > len(rows) {
			end = len(rows)
		}
		batchWM := ""
		if end == len(rows) {
			batchWM = wmToCommit
		}
		bNew, bMerged, wErr := st.WriteRunScoped(opts.RunID, ld.name, ld.wmKey, batchWM, rows[start:end])
		if wErr != nil {
			res.Error = wErr
			return res
		}
		newRecords += bNew
		merged += bMerged
		if len(rows) == 0 {
			break
		}
	}
	res.NewRecords = newRecords
	res.Merged = merged
	if newRecords > 0 {
		res.Overlaps = detectOverlaps(st, rows)
	}
	return res
}

func countDistinctSessions(rows []store.LoadMessage) int {
	if len(rows) == 0 {
		return 0
	}
	seen := make(map[string]struct{})
	for _, r := range rows {
		if id := strings.TrimSpace(r.SessionID); id != "" {
			seen[id] = struct{}{}
		}
	}
	if len(seen) == 0 {
		return 1
	}
	return len(seen)
}

// normalize resolves each message's project id and content hash, falling back
// to a synthetic project for messages without a working dir. When projectSel is
// set, unrelated directories and unscoped messages (empty ProjectDir) are dropped
// so scoped syncs never import unrelated repositories.
func normalize(st *store.Store, tool string, msgs []loaders.Message, projectSel string, dryRun bool) ([]store.LoadMessage, error) {
	rows, _, err := normalizeWithProjects(st, tool, msgs, projectSel, dryRun)
	return rows, err
}

func normalizeWithProjects(st *store.Store, tool string, msgs []loaders.Message, projectSel string, dryRun bool) ([]store.LoadMessage, []string, error) {
	rows := make([]store.LoadMessage, 0, len(msgs))
	seen := map[string]string{} // projectDir -> id
	syntheticNoProject := SyntheticNoProjectPath()
	for _, m := range msgs {
		if projectSel != "" {
			if strings.TrimSpace(m.ProjectDir) == "" {
				if !IsSyntheticNoProjectSelector(projectSel) {
					continue
				}
			} else if IsSyntheticNoProjectSelector(projectSel) || !dirMatches(m.ProjectDir, projectSel) {
				continue
			}
		}
		projPath := m.ProjectDir
		if projPath == "" {
			projPath = syntheticNoProject
		} else {
			projPath = store.CanonicalProjectPath(projPath)
		}
		id, ok := seen[projPath]
		if !ok {
			if dryRun || st == nil {
				if st != nil {
					if p, okP, _ := st.ProjectForDir(projPath); okP {
						id = p.ID
					} else {
						id = store.ProjectID(projPath)
					}
				} else {
					id = store.ProjectID(projPath)
				}
			} else {
				p, err := st.EnsureProject(projPath)
				if err != nil {
					return nil, nil, err
				}
				id = p.ID
			}
			seen[projPath] = id
		}
		content := m.Content
		if redacted, redactErr := importmem.Redact(m.Content, projPath); redactErr == nil {
			content = redacted.Text
		} else {
			return nil, nil, fmt.Errorf("redact transcript %s: %w", m.SourceLocation, redactErr)
		}
		rowTool := tool
		if mt := strings.TrimSpace(m.Tool); mt != "" {
			rowTool = mt
		}
		rows = append(rows, store.LoadMessage{
			ProjectID:      id,
			ContentHash:    store.ContentHash(m.Role, content),
			TS:             m.TS.UTC().Format(time.RFC3339),
			Role:           m.Role,
			Content:        content,
			Tool:           rowTool,
			SessionID:      m.SessionID,
			SourceLocation: m.SourceLocation,
			SourceOrder:    m.SourceOrder,
			SourceTime:     store.SortableTime(m.TS),
		})
	}
	var projects []string
	if len(seen) > 0 {
		projects = make([]string, 0, len(seen))
		for p := range seen {
			projects = append(projects, p)
		}
		sort.Strings(projects)
	}
	return rows, projects, nil
}

// dirMatches reports whether dir belongs to sel. When sel is a path (absolute
// or containing a path separator), dir must equal sel or be a subdirectory of
// sel after canonicalization so distinct repos sharing a basename never collide.
// When sel is a bare project name/ID, dir's basename matches case-insensitively.
func dirMatches(dir, sel string) bool {
	if strings.TrimSpace(dir) == "" || strings.TrimSpace(sel) == "" {
		return false
	}
	cleanDir := filepath.Clean(store.CanonicalProjectPath(dir))
	if filepath.IsAbs(sel) || strings.ContainsRune(sel, filepath.Separator) {
		cleanSel := filepath.Clean(store.CanonicalProjectPath(sel))
		if cleanDir == cleanSel {
			return true
		}
		prefix := cleanSel
		if !strings.HasSuffix(prefix, string(os.PathSeparator)) {
			prefix += string(os.PathSeparator)
		}
		return strings.HasPrefix(cleanDir, prefix)
	}
	cleanSel := filepath.Clean(store.CanonicalProjectPath(sel))
	if cleanDir == cleanSel {
		return true
	}
	base := filepath.Base(cleanDir)
	return base == sel || strings.EqualFold(base, sel)
}
