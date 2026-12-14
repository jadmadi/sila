// Package dashboard provides a strictly read-only continuity surface over the
// canonical primary-checkout goals root and the local Sila knowledge store.
package dashboard

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jadmadi/sila/internal/goals"
	"github.com/jadmadi/sila/internal/render"
	"github.com/jadmadi/sila/internal/store"
)

// GoalCounts summarizes goal counts by lifecycle status from the canonical root.
type GoalCounts struct {
	Total       int `json:"total"`
	Ready       int `json:"ready"`
	Claimed     int `json:"claimed"`
	Pending     int `json:"pending"`
	Blocked     int `json:"blocked"`
	Implemented int `json:"implemented"`
	Verified    int `json:"verified"`
	Unverified  int `json:"unverified"`
	Superseded  int `json:"superseded"`
	Draft       int `json:"draft"`
}

// ClaimedGoal describes an actively claimed goal across any worktree.
type ClaimedGoal struct {
	Slug         string `json:"slug"`
	Title        string `json:"title"`
	Agent        string `json:"agent"`
	SessionID    string `json:"session_id,omitempty"`
	WorktreePath string `json:"worktree_path,omitempty"`
	ClaimedAt    string `json:"claimed_at,omitempty"`
	TasksMet     int    `json:"tasks_met"`
	TasksTotal   int    `json:"tasks_total"`
	Note         string `json:"note,omitempty"`
}

// SourceSync reports the last watermark timestamp for one ingested source.
type SourceSync struct {
	Tool     string `json:"tool"`
	SyncedAt string `json:"synced_at"`
	Age      string `json:"age"`
}

// SyncSummary captures overall and per-source ingestion freshness.
type SyncSummary struct {
	LastSyncedAt string       `json:"last_synced_at,omitempty"`
	LastSource   string       `json:"last_source,omitempty"`
	Age          string       `json:"age"`
	Sources      []SourceSync `json:"sources,omitempty"`
}

// HarnessCount reports message provenance counts for one harness or T3 provider.
type HarnessCount struct {
	Tool            string `json:"tool"`
	ProjectMessages int64  `json:"project_messages"`
	TotalMessages   int64  `json:"total_messages"`
	IsSubProvider   bool   `json:"is_sub_provider,omitempty"`
}

// HandoffBrief is a read-only summary of the latest project handoff.
type HandoffBrief struct {
	ID        string   `json:"id"`
	Agent     string   `json:"agent,omitempty"`
	Branch    string   `json:"branch,omitempty"`
	Summary   string   `json:"summary"`
	OpenItems []string `json:"open_items,omitempty"`
	CreatedAt string   `json:"created_at,omitempty"`
}

// StoreTotals summarizes store-wide record totals.
type StoreTotals struct {
	Messages      int `json:"messages"`
	Facts         int `json:"facts"`
	VerifiedFacts int `json:"verified_facts"`
	Projects      int `json:"projects"`
}

// Snapshot is the read-only continuity payload rendered by `sila dashboard`.
type Snapshot struct {
	ReadOnly      bool           `json:"read_only"`
	GeneratedAt   string         `json:"generated_at"`
	Project       string         `json:"project"`
	ProjectID     string         `json:"project_id,omitempty"`
	ProjectDir    string         `json:"project_dir"`
	GoalsRoot     string         `json:"goals_root"`
	StoreExists   bool           `json:"store_exists"`
	StoreTotals   StoreTotals    `json:"store_totals"`
	Counts        GoalCounts     `json:"counts"`
	ClaimedGoals  []ClaimedGoal  `json:"claimed_goals"`
	LastSync      SyncSummary    `json:"last_sync"`
	Harnesses     []HarnessCount `json:"harnesses"`
	LatestHandoff *HandoffBrief  `json:"latest_handoff,omitempty"`
}

// Collect reads a fresh continuity snapshot from the canonical goals root and
// the knowledge store without mutating either.
func Collect(dbPath, projectSel string, now time.Time) (*Snapshot, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	var st *store.Store
	storeExists := false
	if strings.TrimSpace(dbPath) != "" {
		opened, exists, oErr := store.OpenInspection(dbPath)
		if oErr != nil {
			return nil, fmt.Errorf("open store for inspection: %w", oErr)
		}
		if exists && opened != nil {
			st = opened
			storeExists = true
			defer st.Close()
		}
	}

	rootDir, err := goals.ResolveReadProjectDir(st, projectSel)
	if err != nil {
		if strings.TrimSpace(projectSel) != "" {
			return nil, err
		}
		cwd, _ := os.Getwd()
		rootDir = goals.CanonicalGoalsRoot(cwd)
	}

	audit, err := goals.ScanGoalsReadOnly(rootDir)
	if err != nil {
		return nil, fmt.Errorf("scan canonical goals root: %w", err)
	}

	snap := &Snapshot{
		ReadOnly:    true,
		GeneratedAt: now.Format(time.RFC3339),
		Project:     audit.Project,
		ProjectDir:  audit.ProjectDir,
		GoalsRoot:   audit.GoalsRoot,
		StoreExists: storeExists,
		Counts: GoalCounts{
			Total:       audit.Total,
			Ready:       audit.ReadyCount,
			Claimed:     audit.ClaimedCount,
			Pending:     audit.PendingCount,
			Blocked:     audit.BlockedCount,
			Implemented: audit.ImplementedCount,
			Verified:    audit.VerifiedCount,
			Unverified:  audit.UnverifiedCount,
			Superseded:  audit.SupersededCount,
			Draft:       audit.DraftCount,
		},
		ClaimedGoals: []ClaimedGoal{},
		LastSync: SyncSummary{
			Age: "never",
		},
		Harnesses: []HarnessCount{},
	}

	for _, g := range audit.Goals {
		activeForeignClaim := g.Claim != nil &&
			strings.TrimSpace(g.Claim.WorktreePath) != "" &&
			!goals.SameWorktreePath(g.Claim.WorktreePath, audit.ProjectDir)
		if g.Status != "claimed" && !activeForeignClaim {
			continue
		}
		cg := ClaimedGoal{
			Slug:       g.Slug,
			Title:      g.Title,
			Agent:      "agent",
			TasksMet:   g.TasksMet,
			TasksTotal: g.TasksTotal,
		}
		if g.Claim != nil {
			if g.Claim.ClaimedBy != "" {
				cg.Agent = g.Claim.ClaimedBy
			} else if g.Claim.Agent != "" {
				cg.Agent = g.Claim.Agent
			}
			cg.SessionID = g.Claim.SessionID
			cg.WorktreePath = g.Claim.WorktreePath
			cg.Note = g.Claim.Note
			if !g.Claim.ClaimedAt.IsZero() {
				cg.ClaimedAt = g.Claim.ClaimedAt.UTC().Format(time.RFC3339)
			}
		}
		snap.ClaimedGoals = append(snap.ClaimedGoals, cg)
	}
	if len(snap.ClaimedGoals) > snap.Counts.Claimed {
		snap.Counts.Claimed = len(snap.ClaimedGoals)
	}

	if st == nil {
		return snap, nil
	}

	msgs, facts, verified, projects, err := st.Counts()
	if err == nil {
		snap.StoreTotals = StoreTotals{
			Messages:      msgs,
			Facts:         facts,
			VerifiedFacts: verified,
			Projects:      projects,
		}
	}

	projectID := ""
	if p, ok, pErr := st.ProjectForDir(audit.ProjectDir); pErr == nil && ok {
		projectID = p.ID
	} else if strings.TrimSpace(projectSel) != "" {
		if p, rErr := st.ResolveProject(projectSel); rErr == nil {
			projectID = p.ID
		}
	}
	snap.ProjectID = projectID

	if wmTimes, wErr := st.WatermarkTimes(); wErr == nil && len(wmTimes) > 0 {
		snap.LastSync = buildSyncSummary(wmTimes, now)
	}

	globalCounts, _ := st.ToolMessageCounts()
	var projCounts map[string]int64
	if projectID != "" {
		projCounts, _ = st.ToolMessageCountsForProject(projectID)
	}
	snap.Harnesses = buildHarnessCounts(projCounts, globalCounts)

	lookupProj := projectID
	if lookupProj == "" {
		lookupProj = audit.Project
	}
	if lookupProj != "" {
		if h, hErr := st.LatestHandoff(lookupProj); hErr == nil && h != nil {
			snap.LatestHandoff = &HandoffBrief{
				ID:        h.ID,
				Agent:     h.Agent,
				Branch:    h.Branch,
				Summary:   h.Summary,
				OpenItems: h.OpenItems,
				CreatedAt: h.CreatedAt,
			}
		}
	}

	return snap, nil
}

func buildSyncSummary(wmTimes map[string]string, now time.Time) SyncSummary {
	keys := make([]string, 0, len(wmTimes))
	for k := range wmTimes {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var latestTime time.Time
	var latestRaw, latestTool string
	sources := make([]SourceSync, 0, len(keys))
	for _, tool := range keys {
		raw := strings.TrimSpace(wmTimes[tool])
		if raw == "" {
			continue
		}
		age := raw
		if parsed, err := time.Parse(time.RFC3339Nano, raw); err == nil {
			age = formatAge(now.Sub(parsed))
			if latestTime.IsZero() || parsed.After(latestTime) {
				latestTime = parsed
				latestRaw = parsed.UTC().Format(time.RFC3339)
				latestTool = tool
			}
		} else if latestRaw == "" || raw > latestRaw {
			latestRaw = raw
			latestTool = tool
		}
		sources = append(sources, SourceSync{
			Tool:     tool,
			SyncedAt: raw,
			Age:      age,
		})
	}
	if len(sources) == 0 {
		return SyncSummary{Age: "never"}
	}
	overallAge := latestRaw
	if !latestTime.IsZero() {
		overallAge = formatAge(now.Sub(latestTime))
	}
	return SyncSummary{
		LastSyncedAt: latestRaw,
		LastSource:   latestTool,
		Age:          overallAge,
		Sources:      sources,
	}
}

func buildHarnessCounts(projCounts, globalCounts map[string]int64) []HarnessCount {
	seen := map[string]bool{}
	for k := range globalCounts {
		if k != "" {
			seen[k] = true
		}
	}
	for k := range projCounts {
		if k != "" {
			seen[k] = true
		}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)

	out := make([]HarnessCount, 0, len(names))
	for _, name := range names {
		out = append(out, HarnessCount{
			Tool:            name,
			ProjectMessages: projCounts[name],
			TotalMessages:   globalCounts[name],
			IsSubProvider:   strings.Contains(name, "/"),
		})
	}
	return out
}

func formatAge(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds ago", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

// RenderText formats a Snapshot for human terminal output via internal/render.
func RenderText(ui render.UI, snap *Snapshot) string {
	var b strings.Builder
	b.WriteString(ui.Cyan(ui.Bold("sila · dashboard")) + " — read-only continuity view\n")
	b.WriteString(fmt.Sprintf("  %-14s %s\n", "Project:", ui.Bold(snap.Project)))
	b.WriteString(fmt.Sprintf("  %-14s %s\n", "Goals Root:", ui.Dim(snap.GoalsRoot)))
	syncLine := snap.LastSync.Age
	if snap.LastSync.LastSource != "" {
		syncLine = fmt.Sprintf("%s (%s · %s)", snap.LastSync.Age, snap.LastSync.LastSource, snap.LastSync.LastSyncedAt)
	}
	b.WriteString(fmt.Sprintf("  %-14s %s\n\n", "Last Sync:", syncLine))

	b.WriteString(ui.Cyan(ui.Bold("Goals by status")) + "\n")
	countRows := [][]string{
		{
			strconv.Itoa(snap.Counts.Total),
			strconv.Itoa(snap.Counts.Ready),
			strconv.Itoa(snap.Counts.Claimed),
			strconv.Itoa(snap.Counts.Pending),
			strconv.Itoa(snap.Counts.Blocked),
			strconv.Itoa(snap.Counts.Draft),
			strconv.Itoa(snap.Counts.Implemented),
			strconv.Itoa(snap.Counts.Verified),
		},
	}
	b.WriteString(ui.Table(
		[]string{"total", "ready", "claimed", "pending", "blocked", "draft", "implemented", "verified"},
		countRows,
		[]string{"right", "right", "right", "right", "right", "right", "right", "right"},
	))

	if len(snap.ClaimedGoals) > 0 {
		b.WriteString("\n" + ui.Cyan(ui.Bold("Claimed goals")) + "\n")
		claimRows := make([][]string, 0, len(snap.ClaimedGoals))
		for _, cg := range snap.ClaimedGoals {
			tasks := "-"
			if cg.TasksTotal > 0 {
				tasks = fmt.Sprintf("%d/%d", cg.TasksMet, cg.TasksTotal)
			}
			claimRows = append(claimRows, []string{cg.Slug, cg.Agent, tasks, cg.Title})
		}
		b.WriteString(ui.Table([]string{"slug", "agent", "tasks", "title"}, claimRows, []string{"left", "left", "right", "left"}))
	}

	if len(snap.Harnesses) > 0 {
		b.WriteString("\n" + ui.Cyan(ui.Bold("Messages by harness")) + "\n")
		hRows := make([][]string, 0, len(snap.Harnesses))
		for _, h := range snap.Harnesses {
			hRows = append(hRows, []string{
				h.Tool,
				render.FormatNumber(h.ProjectMessages),
				render.FormatNumber(h.TotalMessages),
			})
		}
		b.WriteString(ui.Table([]string{"harness", "project", "store"}, hRows, []string{"left", "right", "right"}))
	}
	return b.String()
}

// RenderTOON formats a Snapshot in Token-Oriented Object Notation.
func RenderTOON(snap *Snapshot) string {
	var b strings.Builder
	b.WriteString(render.FormatTOONObject("dashboard", [][2]string{
		{"project", snap.Project},
		{"project_dir", snap.ProjectDir},
		{"goals_root", snap.GoalsRoot},
		{"last_sync_age", snap.LastSync.Age},
		{"last_synced_at", snap.LastSync.LastSyncedAt},
		{"goals_total", strconv.Itoa(snap.Counts.Total)},
		{"goals_ready", strconv.Itoa(snap.Counts.Ready)},
		{"goals_claimed", strconv.Itoa(snap.Counts.Claimed)},
		{"goals_pending", strconv.Itoa(snap.Counts.Pending)},
		{"goals_blocked", strconv.Itoa(snap.Counts.Blocked)},
		{"goals_implemented", strconv.Itoa(snap.Counts.Implemented)},
	}))
	if len(snap.ClaimedGoals) > 0 {
		rows := make([][]string, 0, len(snap.ClaimedGoals))
		for _, cg := range snap.ClaimedGoals {
			rows = append(rows, []string{cg.Slug, cg.Agent, fmt.Sprintf("%d/%d", cg.TasksMet, cg.TasksTotal), cg.Title})
		}
		b.WriteString(render.FormatTOONTable("claimed_goals", []string{"slug", "agent", "tasks", "title"}, rows))
	}
	if len(snap.Harnesses) > 0 {
		rows := make([][]string, 0, len(snap.Harnesses))
		for _, h := range snap.Harnesses {
			rows = append(rows, []string{h.Tool, strconv.FormatInt(h.ProjectMessages, 10), strconv.FormatInt(h.TotalMessages, 10)})
		}
		b.WriteString(render.FormatTOONTable("harnesses", []string{"tool", "project_messages", "total_messages"}, rows))
	}
	return b.String()
}

// IsLoopbackHost reports whether h (Host header or bind host, optional port
// stripped) is a loopback name or address. Addresses are parsed via net.ParseIP
// so DNS names such as 127.attacker.invalid never pass as loopback.
func IsLoopbackHost(h string) bool {
	cleaned := strings.Trim(hostOnly(strings.TrimSpace(h)), "[]")
	switch strings.ToLower(cleaned) {
	case "localhost", "::1":
		return true
	}
	if ip := net.ParseIP(cleaned); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// HostAllowed reports whether a request's Host header may be served by a
// dashboard bound to boundHost, defending against DNS-rebinding attacks.
func HostAllowed(hostHeader, boundHost string) bool {
	h := strings.Trim(hostOnly(strings.TrimSpace(hostHeader)), "[]")
	if h == "" {
		return true
	}
	if net.ParseIP(h) != nil {
		return true
	}
	if IsLoopbackHost(h) {
		return true
	}
	bound := strings.Trim(hostOnly(strings.TrimSpace(boundHost)), "[]")
	return bound != "" && strings.EqualFold(h, bound)
}

func hostOnly(hostPort string) string {
	if h, _, err := net.SplitHostPort(hostPort); err == nil {
		return h
	}
	return hostPort
}

// NewHandler returns a strictly read-only HTTP handler serving the HTML
// dashboard at `/` and the JSON continuity snapshot at `/api/snapshot`,
// enforcing loopback/IP Host-header validation against DNS rebinding.
func NewHandler(dbPath, projectSel string) http.Handler {
	return NewHandlerWithHost(dbPath, projectSel, "127.0.0.1")
}

// NewHandlerWithHost returns a strictly read-only HTTP handler validating
// incoming Host headers against loopback, IP literals, and boundHost.
func NewHandlerWithHost(dbPath, projectSel, boundHost string) http.Handler {
	mux := http.NewServeMux()
	readOnlyGuard := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "no-store")
			if !HostAllowed(r.Host, boundHost) {
				http.Error(w, "forbidden host header", http.StatusForbidden)
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				w.Header().Set("Allow", "GET, HEAD")
				http.Error(w, "dashboard is read-only", http.StatusMethodNotAllowed)
				return
			}
			next(w, r)
		}
	}

	mux.HandleFunc("/healthz", readOnlyGuard(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte(`{"status":"ok","read_only":true}` + "\n"))
	}))

	mux.HandleFunc("/api/snapshot", readOnlyGuard(func(w http.ResponseWriter, r *http.Request) {
		snap, err := Collect(dbPath, projectSel, time.Now().UTC())
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
			return
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(snap)
	}))

	mux.HandleFunc("/", readOnlyGuard(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		snap, err := Collect(dbPath, projectSel, time.Now().UTC())
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		var buf bytes.Buffer
		if err := pageTemplate.Execute(&buf, snap); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(buf.Bytes())
	}))

	return mux
}

var pageTemplate = template.Must(template.New("dashboard").Parse(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Sila Continuity Dashboard · {{.Project}}</title>
  <style>
    :root {
      color-scheme: dark light;
      --bg: #0d1117;
      --panel: #161b22;
      --border: #30363d;
      --text: #e6edf3;
      --muted: #8b949e;
      --accent: #58a6ff;
      --ok: #3fb950;
      --warn: #d29922;
    }
    @media (prefers-color-scheme: light) {
      :root {
        --bg: #f6f8fa;
        --panel: #ffffff;
        --border: #d0d7de;
        --text: #1f2328;
        --muted: #57606a;
        --accent: #0969da;
        --ok: #1a7f37;
        --warn: #9a6700;
      }
    }
    * { box-sizing: border-box; }
    body {
      margin: 0;
      padding: 24px;
      background: var(--bg);
      color: var(--text);
      font: 14px/1.5 ui-sans-serif, system-ui, -apple-system, sans-serif;
    }
    main { max-width: 1040px; margin: 0 auto; }
    header {
      display: flex;
      flex-wrap: wrap;
      justify-content: space-between;
      align-items: baseline;
      gap: 12px;
      margin-bottom: 20px;
      padding-bottom: 14px;
      border-bottom: 1px solid var(--border);
    }
    h1 { font-size: 18px; margin: 0; }
    h2 { font-size: 14px; margin: 0 0 12px; color: var(--muted); text-transform: uppercase; letter-spacing: 0.04em; }
    .badge {
      display: inline-block;
      padding: 2px 8px;
      border: 1px solid var(--border);
      border-radius: 999px;
      font-size: 12px;
      color: var(--muted);
    }
    .meta { color: var(--muted); font-size: 13px; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; word-break: break-all; }
    .grid {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(110px, 1fr));
      gap: 10px;
      margin-bottom: 20px;
    }
    .stat, .panel {
      background: var(--panel);
      border: 1px solid var(--border);
      border-radius: 8px;
      padding: 14px;
    }
    .stat-label { color: var(--muted); font-size: 12px; }
    .stat-val { font-size: 24px; font-weight: 600; margin-top: 4px; font-variant-numeric: tabular-nums; }
    .stat-val.ok { color: var(--ok); }
    .stat-val.warn { color: var(--warn); }
    .stat-val.accent { color: var(--accent); }
    .columns {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(320px, 1fr));
      gap: 16px;
      margin-bottom: 16px;
    }
    table { width: 100%; border-collapse: collapse; font-variant-numeric: tabular-nums; }
    th, td { text-align: left; padding: 7px 8px; border-bottom: 1px solid var(--border); font-size: 13px; }
    th { color: var(--muted); font-weight: 600; }
    td.num, th.num { text-align: right; }
    tr.sub td:first-child { padding-left: 20px; color: var(--muted); }
    code { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12px; }
    .empty { color: var(--muted); font-size: 13px; margin: 4px 0; }
  </style>
</head>
<body>
<main>
  <header>
    <div>
      <h1>sila · continuity dashboard <span class="badge">read-only</span></h1>
      <div class="meta">project: <strong id="project">{{.Project}}</strong> · canonical root: <span id="goals-root">{{.GoalsRoot}}</span></div>
    </div>
    <div class="meta">last sync: <strong id="last-sync">{{.LastSync.Age}}</strong><span id="last-source-wrap">{{if .LastSync.LastSource}} (<span id="last-source">{{.LastSync.LastSource}}</span>){{end}}</span></div>
  </header>

  <section class="grid" aria-label="Goals by status">
    <div class="stat"><div class="stat-label">Total Goals</div><div class="stat-val" id="c-total">{{.Counts.Total}}</div></div>
    <div class="stat"><div class="stat-label">Ready</div><div class="stat-val accent" id="c-ready">{{.Counts.Ready}}</div></div>
    <div class="stat"><div class="stat-label">Claimed</div><div class="stat-val warn" id="c-claimed">{{.Counts.Claimed}}</div></div>
    <div class="stat"><div class="stat-label">Pending</div><div class="stat-val" id="c-pending">{{.Counts.Pending}}</div></div>
    <div class="stat"><div class="stat-label">Blocked</div><div class="stat-val" id="c-blocked">{{.Counts.Blocked}}</div></div>
    <div class="stat"><div class="stat-label">Draft</div><div class="stat-val" id="c-draft">{{.Counts.Draft}}</div></div>
    <div class="stat"><div class="stat-label">Implemented</div><div class="stat-val ok" id="c-implemented">{{.Counts.Implemented}}</div></div>
    <div class="stat"><div class="stat-label">Verified</div><div class="stat-val ok" id="c-verified">{{.Counts.Verified}}</div></div>
  </section>

  <div class="columns">
    <section class="panel">
      <h2>Claimed Goals</h2>
      <div id="claimed-panel">
      {{if .ClaimedGoals}}
      <table>
        <thead><tr><th>Goal</th><th>Agent</th><th class="num">Tasks</th></tr></thead>
        <tbody id="claimed-body">
          {{range .ClaimedGoals}}
          <tr>
            <td><code>{{.Slug}}</code><div>{{.Title}}</div></td>
            <td><code>{{.Agent}}</code></td>
            <td class="num">{{if gt .TasksTotal 0}}{{.TasksMet}}/{{.TasksTotal}}{{else}}-{{end}}</td>
          </tr>
          {{end}}
        </tbody>
      </table>
      {{else}}
      <p class="empty" id="claimed-empty">No active goal claims across worktrees.</p>
      {{end}}
      </div>
    </section>

    <section class="panel">
      <h2>Messages by Harness</h2>
      <div id="harness-panel">
      {{if .Harnesses}}
      <table>
        <thead><tr><th>Harness</th><th class="num">Project</th><th class="num">Store</th></tr></thead>
        <tbody id="harness-body">
          {{range .Harnesses}}
          <tr{{if .IsSubProvider}} class="sub"{{end}}>
            <td><code>{{.Tool}}</code></td>
            <td class="num">{{.ProjectMessages}}</td>
            <td class="num">{{.TotalMessages}}</td>
          </tr>
          {{end}}
        </tbody>
      </table>
      {{else}}
      <p class="empty">No ingested messages yet. Run <code>sila sync</code> or <code>sila ingest t3</code>.</p>
      {{end}}
      </div>
    </section>
  </div>

  <section class="panel" id="handoff-section" style="margin-bottom:16px"{{if not .LatestHandoff}} hidden{{end}}>
    <h2>Latest Handoff</h2>
    <div id="handoff-panel">
      {{if .LatestHandoff}}
      <div>{{.LatestHandoff.Summary}}</div>
      {{if .LatestHandoff.OpenItems}}
      <ul>
        {{range .LatestHandoff.OpenItems}}<li>{{.}}</li>{{end}}
      </ul>
      {{end}}
      {{end}}
    </div>
  </section>

  <section class="panel">
    <h2>Sync Sources</h2>
    <div id="sources-panel">
    {{if .LastSync.Sources}}
    <table>
      <thead><tr><th>Source</th><th>Last Synced</th><th class="num">Age</th></tr></thead>
      <tbody id="sources-body">
        {{range .LastSync.Sources}}
        <tr><td><code>{{.Tool}}</code></td><td><code>{{.SyncedAt}}</code></td><td class="num">{{.Age}}</td></tr>
        {{end}}
      </tbody>
    </table>
    {{else}}
    <p class="empty">No sync watermarks recorded in local store.</p>
    {{end}}
    </div>
  </section>
</main>
<script>
(() => {
  const mk = (tag, cls, text) => {
    const el = document.createElement(tag);
    if (cls) el.className = cls;
    if (text !== undefined) el.textContent = String(text);
    return el;
  };
  const buildTable = (headers, rows) => {
    const tbl = mk('table');
    const thead = mk('thead');
    const htr = mk('tr');
    for (const [label, cls] of headers) htr.appendChild(mk('th', cls, label));
    thead.appendChild(htr);
    tbl.appendChild(thead);
    const tbody = mk('tbody');
    for (const r of rows) tbody.appendChild(r);
    tbl.appendChild(tbody);
    return tbl;
  };
  setInterval(async () => {
    try {
      const res = await fetch('/api/snapshot', { cache: 'no-store' });
      if (!res.ok) return;
      const s = await res.json();
      const set = (id, v) => { const el = document.getElementById(id); if (el) el.textContent = String(v); };
      set('project', s.project || '');
      set('goals-root', s.goals_root || '');
      set('last-sync', (s.last_sync && s.last_sync.age) || 'never');
      const srcWrap = document.getElementById('last-source-wrap');
      if (srcWrap) {
        srcWrap.textContent = (s.last_sync && s.last_sync.last_source) ? ' (' + s.last_sync.last_source + ')' : '';
      }
      if (s.counts) {
        set('c-total', s.counts.total);
        set('c-ready', s.counts.ready);
        set('c-claimed', s.counts.claimed);
        set('c-pending', s.counts.pending);
        set('c-blocked', s.counts.blocked);
        set('c-draft', s.counts.draft);
        set('c-implemented', s.counts.implemented);
        set('c-verified', s.counts.verified);
      }

      const claimedPanel = document.getElementById('claimed-panel');
      if (claimedPanel) {
        const list = Array.isArray(s.claimed_goals) ? s.claimed_goals : [];
        if (list.length === 0) {
          claimedPanel.replaceChildren(mk('p', 'empty', 'No active goal claims across worktrees.'));
        } else {
          const rows = list.map((cg) => {
            const tr = mk('tr');
            const tdGoal = mk('td');
            tdGoal.appendChild(mk('code', '', cg.slug || ''));
            tdGoal.appendChild(mk('div', '', cg.title || ''));
            const tdAgent = mk('td');
            tdAgent.appendChild(mk('code', '', cg.agent || 'agent'));
            const tasks = cg.tasks_total > 0 ? (cg.tasks_met + '/' + cg.tasks_total) : '-';
            tr.append(tdGoal, tdAgent, mk('td', 'num', tasks));
            return tr;
          });
          claimedPanel.replaceChildren(buildTable([['Goal', ''], ['Agent', ''], ['Tasks', 'num']], rows));
        }
      }

      const harnessPanel = document.getElementById('harness-panel');
      if (harnessPanel) {
        const list = Array.isArray(s.harnesses) ? s.harnesses : [];
        if (list.length === 0) {
          harnessPanel.replaceChildren(mk('p', 'empty', 'No ingested messages yet. Run sila sync or sila ingest t3.'));
        } else {
          const rows = list.map((h) => {
            const tr = mk('tr', h.is_sub_provider ? 'sub' : '');
            const tdTool = mk('td');
            tdTool.appendChild(mk('code', '', h.tool || ''));
            tr.append(tdTool, mk('td', 'num', h.project_messages || 0), mk('td', 'num', h.total_messages || 0));
            return tr;
          });
          harnessPanel.replaceChildren(buildTable([['Harness', ''], ['Project', 'num'], ['Store', 'num']], rows));
        }
      }

      const handoffSection = document.getElementById('handoff-section');
      const handoffPanel = document.getElementById('handoff-panel');
      if (handoffSection && handoffPanel) {
        if (!s.latest_handoff) {
          handoffSection.hidden = true;
          handoffPanel.replaceChildren();
        } else {
          handoffSection.hidden = false;
          const nodes = [mk('div', '', s.latest_handoff.summary || '')];
          if (Array.isArray(s.latest_handoff.open_items) && s.latest_handoff.open_items.length > 0) {
            const ul = mk('ul');
            for (const item of s.latest_handoff.open_items) ul.appendChild(mk('li', '', item));
            nodes.push(ul);
          }
          handoffPanel.replaceChildren(...nodes);
        }
      }

      const sourcesPanel = document.getElementById('sources-panel');
      if (sourcesPanel) {
        const list = (s.last_sync && Array.isArray(s.last_sync.sources)) ? s.last_sync.sources : [];
        if (list.length === 0) {
          sourcesPanel.replaceChildren(mk('p', 'empty', 'No sync watermarks recorded in local store.'));
        } else {
          const rows = list.map((src) => {
            const tr = mk('tr');
            const tdTool = mk('td');
            tdTool.appendChild(mk('code', '', src.tool || ''));
            const tdAt = mk('td');
            tdAt.appendChild(mk('code', '', src.synced_at || ''));
            tr.append(tdTool, tdAt, mk('td', 'num', src.age || ''));
            return tr;
          });
          sourcesPanel.replaceChildren(buildTable([['Source', ''], ['Last Synced', ''], ['Age', 'num']], rows));
        }
      }
    } catch (_) {}
  }, 5000);
})();
</script>
</body>
</html>
`))
