package dream

import (
	"context"
	"path/filepath"
	"strings"
	"sync"

	"github.com/jadmadi/sila/internal/goals"
	"github.com/jadmadi/sila/internal/store"
	"github.com/jadmadi/sila/internal/symbols"
)

// GoalScanner scans a normalized goals root and returns its read-only audit result.
type GoalScanner func(rootDir string) (*goals.AuditResult, error)

type goalSnapshotEntry struct {
	root  string
	audit *goals.AuditResult
	err   error
}

// GoalSnapshot caches read-only goal audit results for the lifetime of a single
// request, keyed by normalized resolved goals root. Callers construct a fresh
// snapshot per request and never store instances in package globals.
type GoalSnapshot struct {
	mu      sync.Mutex
	scanner GoalScanner
	entries map[string]goalSnapshotEntry
	aliases map[string]string
}

// NewGoalSnapshot creates a request-local GoalSnapshot backed by goals.ScanGoalsReadOnly.
func NewGoalSnapshot() *GoalSnapshot {
	return &GoalSnapshot{
		scanner: goals.ScanGoalsReadOnly,
		entries: make(map[string]goalSnapshotEntry),
		aliases: make(map[string]string),
	}
}

// NewGoalSnapshotWithScanner creates a request-local GoalSnapshot using a custom
// scanner (primarily for deterministic testing).
func NewGoalSnapshotWithScanner(scanner GoalScanner) *GoalSnapshot {
	if scanner == nil {
		scanner = goals.ScanGoalsReadOnly
	}
	return &GoalSnapshot{
		scanner: scanner,
		entries: make(map[string]goalSnapshotEntry),
		aliases: make(map[string]string),
	}
}

func canonicalSnapshotKey(dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return ""
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = filepath.Clean(dir)
	}
	if eval, err := filepath.EvalSymlinks(abs); err == nil {
		abs = eval
	}
	return filepath.Clean(abs)
}

// NormalizeGoalRoot resolves dir to its canonical goals root path so calls from
// the repository root, nested subdirectories, or symlinks share one snapshot key.
// Returns "" when no goals root exists for dir.
func NormalizeGoalRoot(dir string, allowEnv bool) string {
	if strings.TrimSpace(dir) == "" {
		return ""
	}
	target := goals.CanonicalGoalsRootForTarget(dir, allowEnv)
	root := goals.FindGoalsRoot(target)
	if root == "" {
		return ""
	}
	return canonicalSnapshotKey(root)
}

// Load returns the cached read-only goal audit for dir's normalized goals root,
// scanning at most once per resolved root within this snapshot.
func (s *GoalSnapshot) Load(dir string, allowEnv bool) (string, *goals.AuditResult, error) {
	return s.LoadContext(context.Background(), dir, allowEnv)
}

// LoadContext returns the cached read-only goal audit for dir's normalized goals
// root, respecting ctx cancellation before invoking the underlying scanner.
// A non-nil error distinguishes unavailable goal state from an empty goal list.
func (s *GoalSnapshot) LoadContext(ctx context.Context, dir string, allowEnv bool) (string, *goals.AuditResult, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return "", nil, err
		}
	}
	if s == nil {
		root := NormalizeGoalRoot(dir, allowEnv)
		if root == "" {
			return "", nil, nil
		}
		audit, err := goals.ScanGoalsReadOnly(root)
		return root, audit, err
	}

	dirKey := canonicalSnapshotKey(dir)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entries == nil {
		s.entries = make(map[string]goalSnapshotEntry)
	}
	if s.aliases == nil {
		s.aliases = make(map[string]string)
	}
	if dirKey != "" {
		if aliasedRoot, ok := s.aliases[dirKey]; ok {
			if entry, found := s.entries[aliasedRoot]; found {
				return entry.root, entry.audit, entry.err
			}
		}
	}
	root := NormalizeGoalRoot(dir, allowEnv)
	if root == "" {
		return "", nil, nil
	}
	if entry, ok := s.entries[root]; ok {
		if dirKey != "" {
			s.aliases[dirKey] = root
		}
		return entry.root, entry.audit, entry.err
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return "", nil, err
		}
	}
	scanner := s.scanner
	if scanner == nil {
		scanner = goals.ScanGoalsReadOnly
	}
	audit, err := scanner(root)
	s.entries[root] = goalSnapshotEntry{
		root:  root,
		audit: audit,
		err:   err,
	}
	if dirKey != "" {
		s.aliases[dirKey] = root
	}
	return root, audit, err
}

// EstimatorDocumentation defines the canonical token estimator formula used across Sila.
const EstimatorDocumentation = "chars/4 (store.EstimateTokens: (len+3)/4)"

// PrimeBudgetMetrics records measured token consumption across serialized surfaces.
type PrimeBudgetMetrics struct {
	Estimator              string `json:"estimator"`                  // Documented estimator formula
	MaxTokens              int    `json:"max_tokens"`                 // Configured budget limit
	ReservedMetadataTokens int    `json:"reserved_metadata_tokens"`   // Immutable envelope headers & routing
	ContentTokens          int    `json:"content_tokens"`             // Dynamic context (handoff, facts, goals, runbook)
	SerializedTotalTokens  int    `json:"serialized_total_tokens"`    // Total estimated tokens of the serialized payload
	AlwaysLoadedTokens     int    `json:"always_loaded_tokens"`       // Separate measure of static files on disk (CLAUDE.md, etc.)
	FitsBudget             bool   `json:"fits_budget"`                // Whether SerializedTotalTokens <= MaxTokens
	BudgetTooSmall         bool   `json:"budget_too_small,omitempty"` // True when MaxTokens cannot fit immutable envelope
	MinimumRequiredTokens  int    `json:"minimum_required_tokens,omitempty"`
}

// CompactGoalSummary provides a bounded representation of a completed roadmap goal.
type CompactGoalSummary struct {
	Slug   string `json:"slug"`
	Title  string `json:"title"`
	Commit string `json:"commit,omitempty"`
}

// PrimeOptions configures context priming, token budgeting, and representation selection.
type PrimeOptions struct {
	ProjectSel         string               `json:"project"`
	ProjectDir         string               `json:"project_dir"`
	MaxFacts           int                  `json:"max_facts"`
	Budget             int                  `json:"budget"`
	MaxTokens          int                  `json:"max_tokens"`
	IncludeMarkdown    bool                 `json:"include_markdown"`
	AllGoals           bool                 `json:"all_goals"`
	CachePinned        bool                 `json:"cache_pinned"`
	ForcedPressure     store.WindowPressure `json:"forced_pressure,omitempty"`
	DisableCodebaseMap bool                 `json:"disable_codebase_map,omitempty"`
	CodebaseMapChars   int                  `json:"codebase_map_chars,omitempty"`
	Context            *RecallContext       `json:"context,omitempty"`
	IncludeArchived    bool                 `json:"include_archived,omitempty"`
	IncludeStale       bool                 `json:"include_stale,omitempty"`
	Ctx                context.Context      `json:"-"`
	GoalSnapshot       *GoalSnapshot        `json:"-"`
}

// RecallContext scopes ranking to the task at hand. Paths are
// repository-relative and symbols are bare names or canonical ids.
type RecallContext struct {
	Task    string   `json:"task,omitempty"`
	Paths   []string `json:"paths,omitempty"`
	Branch  string   `json:"branch,omitempty"`
	Head    string   `json:"head,omitempty"`
	Symbols []string `json:"symbols,omitempty"`
}

// RecallContextSummary is the privacy-safe projection of RecallContext that
// output may carry. It reports counts instead of the task text or path list.
type RecallContextSummary struct {
	TaskPresent     bool             `json:"task_present"`
	PathsCount      int              `json:"paths_count"`
	Branch          string           `json:"branch,omitempty"`
	Head            string           `json:"head,omitempty"`
	SymbolsCount    int              `json:"symbols_count,omitempty"`
	PathDiagnostics []PathDiagnostic `json:"path_diagnostics,omitempty"`
}

// PathDiagnostic names one rejected context path by position. It never carries
// the rejected text, so a diagnostic cannot disclose filesystem data.
type PathDiagnostic struct {
	Index  int    `json:"index"`
	Code   string `json:"code"`
	Reason string `json:"reason,omitempty"`
}

// RecallPackItem is one bounded, ranked entry in a recall pack.
type RecallPackItem struct {
	Kind         string   `json:"kind"`
	ID           string   `json:"id"`
	MemoryID     string   `json:"memory_id,omitempty"`
	ProjectID    string   `json:"project_id,omitempty"`
	Resolution   string   `json:"resolution"`
	Score        float64  `json:"score"`
	Grounded     bool     `json:"grounded"`
	SourceRef    string   `json:"source_ref,omitempty"`
	MatchReasons []string `json:"match_reasons,omitempty"`
}

// RecallPack is a task-scoped, token-bounded selection of ranked memories.
// An empty pack is a successful result; EmptyReason explains why it is empty.
// RetrievalID identifies the recorded item set that feedback binds to.
type RecallPack struct {
	Items          []RecallPackItem      `json:"items"`
	Tokens         int                   `json:"tokens"`
	Omitted        int                   `json:"omitted"`
	EmptyReason    string                `json:"empty_reason,omitempty"`
	RankingVersion string                `json:"ranking_version"`
	RetrievalID    string                `json:"retrieval_id,omitempty"`
	Context        *RecallContextSummary `json:"context,omitempty"`
}

// PrimeSummary contains the consolidated context briefing for an agent session start.
type PrimeSummary struct {
	Initialized         bool                        `json:"initialized"`
	ProjectID           string                      `json:"project_id"`
	ProjectDir          string                      `json:"project_dir,omitempty"`
	Git                 GitContext                  `json:"git"`
	ActiveHandoff       *store.Handoff              `json:"active_handoff,omitempty"`
	StaleHandoff        *store.Handoff              `json:"stale_handoff,omitempty"`
	StaleHandoffIgnored bool                        `json:"stale_handoff_ignored,omitempty"`
	LastGate            *GateSignal                 `json:"last_gate,omitempty"`
	ActiveGoal          *goals.Goal                 `json:"active_goal,omitempty"`
	ActiveContract      *goals.VerificationContract `json:"active_contract,omitempty"`
	CompletedGoals      []goals.Goal                `json:"completed_goals,omitempty"`
	CompletedGoalsCount int                         `json:"completed_goals_count"`
	CompletedGoalsRoute string                      `json:"completed_goals_route,omitempty"`
	Runbook             *RunbookSummary             `json:"runbook,omitempty"`
	CodebaseMap         *symbols.CodebaseMap        `json:"codebase_map,omitempty"`
	RecallPack          *RecallPack                 `json:"recall_pack,omitempty"`
	StateBlock          string                      `json:"state_block,omitempty"`
	TopFacts            []store.Fact                `json:"top_facts"`
	Lessons             []store.Fact                `json:"lessons,omitempty"`
	Cases               []store.Fact                `json:"cases,omitempty"`
	Candidates          []store.Fact                `json:"candidates,omitempty"`
	AttachedDocs        []store.Doc                 `json:"attached_docs,omitempty"`
	VisionNonGoals      []string                    `json:"vision_nongoals,omitempty"`
	TotalVerified       int                         `json:"total_verified"`
	TotalClaims         int                         `json:"total_claims"`
	ContextBudget       store.ContextBudget         `json:"context_budget"`
	Markdown            string                      `json:"markdown,omitempty"`
	BudgetMetrics       *PrimeBudgetMetrics         `json:"budget_metrics,omitempty"`
	Compression         *CompressionResult          `json:"compression,omitempty"`
	Shrink              *store.ShrinkResult         `json:"shrink,omitempty"`
	Error               string                      `json:"error,omitempty"`
}
