package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/goals"
	"github.com/jadmadi/sila/internal/store"
)

func seedUIGoalsRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	indep := true
	if _, err := goals.CreateGoal(goals.CreateGoalParams{
		RootDir:      repo,
		Slug:         "alpha-foundation",
		Title:        "Alpha Foundation",
		Description:  "Base foundation goal",
		FilesToTouch: []string{"main.go"},
		Independent:  &indep,
		Tasks:        []string{"First step", "Second step"},
	}); err != nil {
		t.Fatalf("create alpha goal: %v", err)
	}
	dep := false
	if _, err := goals.CreateGoal(goals.CreateGoalParams{
		RootDir:      repo,
		Slug:         "beta-consumer",
		Title:        "Beta Consumer",
		Description:  "Depends on alpha",
		FilesToTouch: []string{"consumer.go"},
		DependsOn:    []string{"alpha-foundation"},
		Independent:  &dep,
		Tasks:        []string{"Consume alpha"},
	}); err != nil {
		t.Fatalf("create beta goal: %v", err)
	}
	return repo
}

func TestUIAppsDisabledByDefault(t *testing.T) {
	srv, _, _ := revisionServer(t)
	srv.SetProfile(ProfileContinuity)

	responses := runResourceRequests(t, srv, []string{
		`{"jsonrpc":"2.0","id":1,"method":"resources/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"resources/read","params":{"uri":"ui://sila/goals.html"}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"open_goals_board","arguments":{}}}`,
	})
	if len(responses) != 4 {
		t.Fatalf("responses = %d, want 4", len(responses))
	}

	// 1. resources/list omits ui:// resources
	entries := responses[0]["result"].(map[string]any)["resources"].([]any)
	for _, raw := range entries {
		entry := raw.(map[string]any)
		uri := entry["uri"].(string)
		if strings.HasPrefix(uri, "ui://") {
			t.Fatalf("unexpected ui resource when disabled: %s", uri)
		}
	}

	// 2. resources/read rejects ui:// with -32602
	readErr, ok := responses[1]["error"].(map[string]any)
	if !ok || readErr["code"].(float64) != -32602 {
		t.Fatalf("expected -32602 for ui:// read when disabled, got %+v", responses[1])
	}

	// 3. tools/list omits UI tools and stays at exact continuity count
	tools := responses[2]["result"].(map[string]any)["tools"].([]any)
	if len(tools) != ContinuityToolCount {
		t.Fatalf("continuity tools = %d, want %d", len(tools), ContinuityToolCount)
	}
	for _, raw := range tools {
		name := raw.(map[string]any)["name"].(string)
		if isUIToolName(name) {
			t.Fatalf("unexpected UI tool %q when disabled", name)
		}
	}

	// 4. tools/call rejects open_goals_board with -32602
	callErr, ok := responses[3]["error"].(map[string]any)
	if !ok || callErr["code"].(float64) != -32602 {
		t.Fatalf("expected -32602 for open_goals_board when disabled, got %+v", responses[3])
	}
}

func TestUIAppsEnabledWireContract(t *testing.T) {
	srv, _, _ := revisionServer(t)
	srv.SetProfile(ProfileContinuity)
	srv.SetUIApps(true)

	responses := runResourceRequests(t, srv, []string{
		`{"jsonrpc":"2.0","id":1,"method":"resources/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"resources/read","params":{"uri":"ui://sila/goals.html"}}`,
		`{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"ui://sila/card.html"}}`,
		`{"jsonrpc":"2.0","id":4,"method":"resources/read","params":{"uri":"ui://sila/nope.html"}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/list"}`,
	})
	if len(responses) != 5 {
		t.Fatalf("responses = %d, want 5", len(responses))
	}

	// Check both ui:// resources appear with correct MIME and _meta
	entries := responses[0]["result"].(map[string]any)["resources"].([]any)
	foundGoals, foundCard := false, false
	for _, raw := range entries {
		entry := raw.(map[string]any)
		uri := entry["uri"].(string)
		if uri == uiGoalsResourceURI || uri == uiCardResourceURI {
			if entry["mimeType"] != uiResourceMIME {
				t.Fatalf("%s mimeType = %v, want %s", uri, entry["mimeType"], uiResourceMIME)
			}
			meta, ok := entry["_meta"].(map[string]any)
			if !ok {
				t.Fatalf("%s missing _meta", uri)
			}
			uiMeta := meta["ui"].(map[string]any)
			if uiMeta["prefersBorder"] != false {
				t.Fatalf("%s prefersBorder = %v, want false", uri, uiMeta["prefersBorder"])
			}
			if uri == uiGoalsResourceURI {
				foundGoals = true
			} else {
				foundCard = true
			}
		}
	}
	if !foundGoals || !foundCard {
		t.Fatalf("missing ui resources: goals=%v card=%v", foundGoals, foundCard)
	}

	// Check both embedded HTML resources are non-empty and under 10 MiB
	const maxHTML = 10 * 1024 * 1024
	for idx, uri := range []string{uiGoalsResourceURI, uiCardResourceURI} {
		contents := responses[idx+1]["result"].(map[string]any)["contents"].([]any)[0].(map[string]any)
		if contents["mimeType"] != uiResourceMIME {
			t.Fatalf("%s content mimeType = %v", uri, contents["mimeType"])
		}
		text, _ := contents["text"].(string)
		if len(text) == 0 || len(text) >= maxHTML || !strings.Contains(text, "<html") {
			t.Fatalf("%s invalid HTML length=%d", uri, len(text))
		}
	}

	// Unknown ui:// URI returns -32602
	unknownErr, ok := responses[3]["error"].(map[string]any)
	if !ok || unknownErr["code"].(float64) != -32602 {
		t.Fatalf("expected -32602 for unknown ui:// URI, got %+v", responses[3])
	}

	// Verify open_goals_board entrypoints and app-only helper visibility
	tools := responses[4]["result"].(map[string]any)["tools"].([]any)
	byName := make(map[string]map[string]any)
	for _, raw := range tools {
		tool := raw.(map[string]any)
		byName[tool["name"].(string)] = tool
	}

	boardTool, ok := byName["open_goals_board"]
	if !ok {
		t.Fatal("open_goals_board missing from tools/list")
	}
	meta := boardTool["_meta"].(map[string]any)
	uiMeta := meta["ui"].(map[string]any)
	if uiMeta["resourceUri"] != uiGoalsResourceURI {
		t.Fatalf("resourceUri = %v, want %s", uiMeta["resourceUri"], uiGoalsResourceURI)
	}
	agyUI := meta["com.google.antigravity/ui"].(map[string]any)
	eps := agyUI["entrypoints"].([]any)
	hasAux, hasGlobal := false, false
	for _, rawEP := range eps {
		ep := rawEP.(map[string]any)
		switch ep["type"] {
		case "aux_pane":
			hasAux = true
		case "global":
			hasGlobal = true
		}
	}
	if !hasAux || !hasGlobal {
		t.Fatalf("expected aux_pane and global entrypoints, got %+v", eps)
	}

	for _, helper := range []string{"load_project_goals", "get_goal_detail", "toggle_goal_task", "goal_action", "load_portfolio"} {
		ht, exists := byName[helper]
		if !exists {
			t.Fatalf("missing app-only helper %q", helper)
		}
		hMeta := ht["_meta"].(map[string]any)["ui"].(map[string]any)
		vis := hMeta["visibility"].([]any)
		if len(vis) != 1 || vis[0] != "app" {
			t.Fatalf("%s visibility = %+v, want [app]", helper, vis)
		}
	}
}

func TestUIAppsResourceOverrideEnv(t *testing.T) {
	dir := t.TempDir()
	custom := "<!doctype html><html><body>override-ui</body></html>"
	if err := os.WriteFile(filepath.Join(dir, "goals.html"), []byte(custom), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SILA_UI_DIR", dir)

	srv, _, _ := revisionServer(t)
	srv.SetUIApps(true)
	responses := runResourceRequests(t, srv, []string{
		`{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":"ui://sila/goals.html"}}`,
	})
	text := responses[0]["result"].(map[string]any)["contents"].([]any)[0].(map[string]any)["text"].(string)
	if text != custom {
		t.Fatalf("expected SILA_UI_DIR override, got %q", text)
	}
}

func TestUIAppsEmptyFallbackAndInProcessHandlers(t *testing.T) {
	srv, st, _ := revisionServer(t)
	srv.SetUIApps(true)

	// Start in an empty cwd with no goals/ directory -> must not panic and must
	// return non-nil projects slice + error string when zero projects exist.
	emptyCwd := t.TempDir()
	oldWd, _ := os.Getwd()
	if err := os.Chdir(emptyCwd); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldWd) })

	emptyRes := runResourceRequests(t, srv, []string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"open_goals_board","arguments":{}}}`,
	})
	emptySC := emptyRes[0]["result"].(map[string]any)["structuredContent"].(map[string]any)
	if emptySC["error"] == "" || emptySC["error"] == nil {
		t.Fatalf("expected friendly empty-state error, got %+v", emptySC)
	}
	if _, ok := emptySC["projects"].([]any); !ok {
		t.Fatalf("expected non-nil projects array, got %T", emptySC["projects"])
	}

	// Register a real goals repo in store; empty {} must fall back to it!
	repo := seedUIGoalsRepo(t)
	if _, err := st.EnsureProject(repo); err != nil {
		t.Fatalf("register repo: %v", err)
	}

	reqToggle, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "toggle_goal_task",
			"arguments": map[string]any{
				"project_dir": repo,
				"slug":        "alpha-foundation",
				"index":       1,
				"completed":   true,
			},
		},
	})
	reqDetail, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "get_goal_detail",
			"arguments": map[string]any{
				"project_dir": repo,
				"slug":        "alpha-foundation",
			},
		},
	})
	reqClaim, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "goal_action",
			"arguments": map[string]any{
				"project_dir": repo,
				"action":      "claim",
				"slug":        "alpha-foundation",
				"agent":       "cli-ui-test",
			},
		},
	})

	responses := runResourceRequests(t, srv, []string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"open_goals_board","arguments":{}}}`,
		string(reqDetail),
		string(reqToggle),
		string(reqClaim),
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"load_portfolio","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"load_portfolio","arguments":{}}}`,
	})
	if len(responses) != 6 {
		t.Fatalf("responses = %d, want 6", len(responses))
	}

	// 1. open_goals_board falls back to registered repo & computes downstream_slugs
	boardSC := responses[0]["result"].(map[string]any)["structuredContent"].(map[string]any)
	board := boardSC["board"].(map[string]any)
	goalsList := board["goals"].([]any)
	if len(goalsList) != 2 {
		t.Fatalf("goals count = %d, want 2", len(goalsList))
	}
	foundDownstream := false
	for _, rawG := range goalsList {
		g := rawG.(map[string]any)
		if g["slug"] == "alpha-foundation" {
			ds := g["downstream_slugs"].([]any)
			if len(ds) == 1 && ds[0] == "beta-consumer" {
				foundDownstream = true
			}
		}
	}
	if !foundDownstream {
		t.Fatalf("expected alpha-foundation downstream_slugs=[beta-consumer], got %+v", goalsList)
	}

	// 2. get_goal_detail returns tasks
	detailSC := responses[1]["result"].(map[string]any)["structuredContent"].(map[string]any)
	if int(detailSC["tasks_total"].(float64)) != 2 {
		t.Fatalf("detail tasks_total = %v, want 2", detailSC["tasks_total"])
	}

	// 3. toggle_goal_task updates plan.md on disk
	toggleRes := responses[2]["result"].(map[string]any)
	if toggleRes["isError"] == true {
		t.Fatalf("toggle_goal_task failed: %+v", toggleRes)
	}
	planBytes, err := os.ReadFile(filepath.Join(repo, "goals", "alpha-foundation", "plan.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(planBytes), "- [x]") {
		t.Fatalf("expected plan.md to contain checked task, got:\n%s", string(planBytes))
	}

	// 4. goal_action claim succeeds
	claimRes := responses[3]["result"].(map[string]any)
	if claimRes["isError"] == true {
		t.Fatalf("claim failed: %+v", claimRes)
	}

	// 5-6. load_portfolio first call uncached, second call cached
	p1 := responses[4]["result"].(map[string]any)["structuredContent"].(map[string]any)
	p2 := responses[5]["result"].(map[string]any)["structuredContent"].(map[string]any)
	if p1["cached"] != false || p2["cached"] != true {
		t.Fatalf("expected cached false then true, got %v then %v", p1["cached"], p2["cached"])
	}
}

func TestUIAppsEmptyArgsPrefersActiveSessionProject(t *testing.T) {
	srv, st, _ := revisionServer(t)
	srv.SetUIApps(true)

	bigRepo := t.TempDir()
	for _, slug := range []string{"g-one", "g-two", "g-three"} {
		dir := filepath.Join(bigRepo, "goals", slug)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "goal.md"), []byte("# Goal: "+slug+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	activeRepo := t.TempDir()
	activeGoalDir := filepath.Join(activeRepo, "goals", "active-goal")
	if err := os.MkdirAll(activeGoalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(activeGoalDir, "goal.md"), []byte("# Goal: Active Goal\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := st.EnsureProjectWithID(bigRepo, "big-repo"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.EnsureProjectWithID(activeRepo, "active-repo"); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	if err := st.UpsertAgentSession(store.AgentSession{
		SessionID:  "sess-old-big",
		ProjectID:  "big-repo",
		Harness:    "antigravity",
		Agent:      "antigravity",
		Source:     "test",
		StartedAt:  now.Add(-2 * time.Hour),
		LastSeenAt: now.Add(-1 * time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertAgentSession(store.AgentSession{
		SessionID:  "sess-current-active",
		ProjectID:  "active-repo",
		Harness:    "antigravity",
		Agent:      "antigravity",
		Source:     "test",
		StartedAt:  now.Add(-5 * time.Minute),
		LastSeenAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	// Simulate global plugin MCP server launched with cwd outside any project.
	pluginDir := t.TempDir()
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(pluginDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	responses := runResourceRequests(t, srv, []string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"open_goals_board","arguments":{}}}`,
	})
	if len(responses) != 1 {
		t.Fatalf("responses = %d, want 1", len(responses))
	}
	sc := responses[0]["result"].(map[string]any)["structuredContent"].(map[string]any)
	board := sc["board"].(map[string]any)
	if got := board["project_dir"]; got != activeRepo {
		t.Fatalf("open_goals_board {} picked %q, want active session repo %q", got, activeRepo)
	}
}

func TestUIAppsSilaBrandingAndFileViewer(t *testing.T) {
	srv, _, _ := revisionServer(t)
	srv.SetUIApps(true)

	responses := runResourceRequests(t, srv, []string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"resources/read","params":{"uri":"ui://sila/card.html"}}`,
		`{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"ui://sila/file.html"}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"open_sila_file","arguments":{"file":{"name":"pack.sila","resourceUri":"antigravity-file://123/pack.sila"}}}}`,
	})
	if len(responses) != 4 {
		t.Fatalf("responses = %d, want 4", len(responses))
	}
	toolsList := responses[0]["result"].(map[string]any)["tools"].([]any)
	var boardTool, fileTool map[string]any
	for _, raw := range toolsList {
		tm := raw.(map[string]any)
		switch tm["name"] {
		case "open_goals_board":
			boardTool = tm
		case "open_sila_file":
			fileTool = tm
		}
	}
	if boardTool == nil || boardTool["title"] != "Sila" {
		t.Fatalf("open_goals_board title = %v, want Sila", boardTool["title"])
	}
	agMeta := boardTool["_meta"].(map[string]any)["com.google.antigravity/ui"].(map[string]any)
	eps := agMeta["entrypoints"].([]any)
	aux := eps[0].(map[string]any)
	if aux["title"] != "Sila" || aux["hideFloatingComposer"] != true {
		t.Fatalf("aux_pane entrypoint = %v, want title=Sila and hideFloatingComposer=true", aux)
	}
	if fileTool == nil {
		t.Fatal("open_sila_file tool missing")
	}
	fileEps := fileTool["_meta"].(map[string]any)["com.google.antigravity/ui"].(map[string]any)["entrypoints"].([]any)
	if fileEps[0].(map[string]any)["type"] != "file" {
		t.Fatalf("open_sila_file entrypoint = %v, want type=file", fileEps[0])
	}
	cardContent := responses[1]["result"].(map[string]any)["contents"].([]any)[0].(map[string]any)
	cardAg := cardContent["_meta"].(map[string]any)["com.google.antigravity/ui"].(map[string]any)
	if cardAg["scrollable"] != false {
		t.Fatalf("card.html scrollable = %v, want false", cardAg["scrollable"])
	}
	fileHTML := responses[2]["result"].(map[string]any)["contents"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(fileHTML, "Sila Pack Viewer") {
		t.Fatal("file.html missing Sila Pack Viewer markup")
	}
	fileSC := responses[3]["result"].(map[string]any)["structuredContent"].(map[string]any)["file"].(map[string]any)
	if fileSC["name"] != "pack.sila" || fileSC["resourceUri"] != "antigravity-file://123/pack.sila" {
		t.Fatalf("open_sila_file result = %v", fileSC)
	}
}

func TestUIAppsNegativeCasesNoDiskWrites(t *testing.T) {
	srv, _, _ := revisionServer(t)
	srv.SetUIApps(true)
	repo := seedUIGoalsRepo(t)
	planPath := filepath.Join(repo, "goals", "alpha-foundation", "plan.md")
	beforeBytes, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		tool string
		args map[string]any
	}{
		{
			name: "zero index",
			tool: "toggle_goal_task",
			args: map[string]any{"project_dir": repo, "slug": "alpha-foundation", "index": 0, "completed": true},
		},
		{
			name: "negative index",
			tool: "toggle_goal_task",
			args: map[string]any{"project_dir": repo, "slug": "alpha-foundation", "index": -3, "completed": true},
		},
		{
			name: "path traversal slug in toggle",
			tool: "toggle_goal_task",
			args: map[string]any{"project_dir": repo, "slug": "../etc", "index": 1, "completed": true},
		},
		{
			name: "slash slug in detail",
			tool: "get_goal_detail",
			args: map[string]any{"project_dir": repo, "slug": "alpha/beta"},
		},
		{
			name: "backslash slug in action",
			tool: "goal_action",
			args: map[string]any{"project_dir": repo, "action": "claim", "slug": `..\outside`},
		},
	}

	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reqBytes, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      i + 1,
				"method":  "tools/call",
				"params": map[string]any{
					"name":      tc.tool,
					"arguments": tc.args,
				},
			})
			responses := runResourceRequests(t, srv, []string{string(reqBytes)})
			res, ok := responses[0]["result"].(map[string]any)
			if !ok || res["isError"] != true {
				t.Fatalf("expected isError:true for %s, got %+v", tc.name, responses[0])
			}
		})
	}

	afterBytes, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(beforeBytes) != string(afterBytes) {
		t.Fatal("negative cases modified plan.md on disk")
	}
}
