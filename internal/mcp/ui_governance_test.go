package mcp

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/store"
)

func TestUIHandoffPayloadCaps120Rows(t *testing.T) {
	srv, st, _ := revisionServer(t)
	srv.SetUIApps(true)
	repo := t.TempDir()
	proj, err := st.EnsureProject(repo)
	if err != nil {
		t.Fatal(err)
	}

	base := time.Now().UTC().Add(-2 * time.Hour)
	for i := 0; i < 120; i++ {
		ts := base.Add(time.Duration(i) * time.Second).Format(time.RFC3339)
		summary := fmt.Sprintf("Synthetic handoff #%03d covering batch work on branch feat/cap-%d", i, i)
		h := store.Handoff{
			ID:        store.HandoffID(proj.ID, summary, ts),
			ProjectID: proj.ID,
			Agent:     "agent-test",
			Branch:    fmt.Sprintf("feat/cap-%d", i),
			Summary:   summary,
			OpenItems: []string{"finish task A", "verify tests"},
			Status:    "open",
			CreatedAt: ts,
		}
		if err := st.InsertHandoff(h); err != nil {
			t.Fatalf("insert handoff %d: %v", i, err)
		}
	}

	// 1. show_handoff_card: total_handoffs == 120, len(handoffs) == 8, JSON < 64 KiB
	cardResp := callUITool(t, srv, "show_handoff_card", map[string]any{
		"all_projects": true,
	})
	cardRes := cardResp["result"].(map[string]any)
	if cardRes["isError"] == true {
		t.Fatalf("show_handoff_card failed: %+v", cardRes)
	}
	cardSC := cardRes["structuredContent"].(map[string]any)
	if int(cardSC["total_handoffs"].(float64)) != 120 {
		t.Fatalf("card total_handoffs = %v, want 120", cardSC["total_handoffs"])
	}
	cardRows := cardSC["handoffs"].([]any)
	if len(cardRows) != 8 {
		t.Fatalf("card len(handoffs) = %d, want 8", len(cardRows))
	}
	encoded, _ := json.Marshal(cardSC)
	if len(encoded) >= 64*1024 {
		t.Fatalf("card payload %d bytes >= 64 KiB", len(encoded))
	}

	// 2. ui_load_handoffs: total_handoffs == 120, len(handoffs) == 40
	boardResp := callUITool(t, srv, "ui_load_handoffs", map[string]any{
		"project_dir": repo,
	})
	boardSC := boardResp["result"].(map[string]any)["structuredContent"].(map[string]any)
	if int(boardSC["total_handoffs"].(float64)) != 120 {
		t.Fatalf("board total_handoffs = %v, want 120", boardSC["total_handoffs"])
	}
	boardRows := boardSC["handoffs"].([]any)
	if len(boardRows) != 40 {
		t.Fatalf("board len(handoffs) = %d, want 40", len(boardRows))
	}
}

func TestUIApprovalPositiveAndNegativeTransitions(t *testing.T) {
	srv, st, _ := revisionServer(t)
	srv.SetUIApps(true)
	repo := t.TempDir()
	proj, err := st.EnsureProject(repo)
	if err != nil {
		t.Fatal(err)
	}

	if err := st.InsertApproval(&store.Approval{
		ID:             "appr_ui_01",
		Project:        proj.ID,
		Agent:          "worker-1",
		Prompt:         "Deploy migration 047",
		RiskLevel:      "high",
		TimeoutSeconds: 300,
		Status:         "pending",
		CreatedAt:      time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertApproval(&store.Approval{
		ID:             "appr_ui_02",
		Project:        proj.ID,
		Agent:          "worker-2",
		Prompt:         "Drop legacy table",
		RiskLevel:      "critical",
		TimeoutSeconds: 300,
		Status:         "pending",
		CreatedAt:      time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	// Approve first
	ap1 := callUITool(t, srv, "ui_approval_action", map[string]any{
		"id":       "appr_ui_01",
		"decision": "approve",
		"reason":   "verified in staging",
	})
	if ap1["result"].(map[string]any)["isError"] == true {
		t.Fatalf("approve failed: %+v", ap1)
	}
	if ap1["result"].(map[string]any)["structuredContent"].(map[string]any)["status"] != "approved" {
		t.Fatalf("expected approved status, got %+v", ap1)
	}

	// Reject second
	ap2 := callUITool(t, srv, "ui_approval_action", map[string]any{
		"id":       "appr_ui_02",
		"decision": "reject",
		"reason":   "freeze active",
	})
	if ap2["result"].(map[string]any)["isError"] == true {
		t.Fatalf("reject failed: %+v", ap2)
	}
	if ap2["result"].(map[string]any)["structuredContent"].(map[string]any)["status"] != "rejected" {
		t.Fatalf("expected rejected status, got %+v", ap2)
	}

	// Negative: already-resolved ID returns isError:true
	dup := callUITool(t, srv, "ui_approval_action", map[string]any{
		"id":       "appr_ui_01",
		"decision": "reject",
		"reason":   "too late",
	})
	if dup["result"].(map[string]any)["isError"] != true {
		t.Fatalf("expected isError:true on already-resolved approval, got %+v", dup)
	}

	// Negative: nonexistent ID returns isError:true
	missing := callUITool(t, srv, "ui_approval_action", map[string]any{
		"id":       "appr_does_not_exist",
		"decision": "approve",
	})
	if missing["result"].(map[string]any)["isError"] != true {
		t.Fatalf("expected isError:true on nonexistent approval, got %+v", missing)
	}
}

func TestUIDecisionsAndDeepGatesValidation(t *testing.T) {
	srv, st, _ := revisionServer(t)
	srv.SetUIApps(true)
	repo := seedSyntheticGoPkg(t)
	if _, err := st.EnsureProject(repo); err != nil {
		t.Fatal(err)
	}

	// Create + resolve decision + list decisions
	cResp := callUITool(t, srv, "ui_decision_action", map[string]any{
		"project_dir": repo,
		"action":      "create",
		"title":       "Use pure-Go SQLite driver",
		"rationale":   "Zero CGO portability",
	})
	if cResp["result"].(map[string]any)["isError"] == true {
		t.Fatalf("decision create failed: %+v", cResp)
	}
	dec := cResp["result"].(map[string]any)["structuredContent"].(map[string]any)["decision"].(map[string]any)
	addr := dec["address"].(string)

	rResp := callUITool(t, srv, "ui_decision_action", map[string]any{
		"project_dir": repo,
		"action":      "resolve",
		"id":          addr,
		"choice":      "A",
		"rationale":   "Approved by maintainer",
	})
	if rResp["result"].(map[string]any)["isError"] == true {
		t.Fatalf("decision resolve failed: %+v", rResp)
	}

	lResp := callUITool(t, srv, "ui_load_decisions", map[string]any{
		"project_dir": repo,
	})
	lSC := lResp["result"].(map[string]any)["structuredContent"].(map[string]any)
	if len(lSC["decisions"].([]any)) != 1 {
		t.Fatalf("expected 1 decision, got %+v", lSC)
	}

	// Negative: invalid gate_mode "rm-rf" returns isError:true on both tools
	badHealth := callUITool(t, srv, "ui_load_health_and_gates", map[string]any{
		"project_dir": repo,
		"run_gate":    true,
		"gate_mode":   "rm-rf",
	})
	if badHealth["result"].(map[string]any)["isError"] != true {
		t.Fatalf("expected isError:true for invalid gate_mode rm-rf, got %+v", badHealth)
	}

	badCard := callUITool(t, srv, "show_gate_card", map[string]any{
		"project_dir": repo,
		"mode":        "rm-rf",
	})
	if badCard["result"].(map[string]any)["isError"] != true {
		t.Fatalf("expected isError:true for invalid card mode rm-rf, got %+v", badCard)
	}

	// Valid report-card + rules & skills check succeeds
	okHealth := callUITool(t, srv, "ui_load_health_and_gates", map[string]any{
		"project_dir":            repo,
		"run_gate":               true,
		"gate_mode":              "report-card",
		"check_rules_and_skills": true,
	})
	okRes := okHealth["result"].(map[string]any)
	if okRes["isError"] == true {
		t.Fatalf("valid health & gates failed: %+v", okRes)
	}
	okSC := okRes["structuredContent"].(map[string]any)
	if okSC["gate"] == nil || okSC["rule_drift"] == nil || okSC["skill_bloat"] == nil {
		t.Fatalf("expected gate, rule_drift, and skill_bloat in response, got %+v", okSC)
	}
}
