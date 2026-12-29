package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jadmadi/sila/internal/config"
	"github.com/jadmadi/sila/internal/goals"
)

func TestUIGoalAuditAndSquadUncertifiedAndCertified(t *testing.T) {
	srv, st, _ := revisionServer(t)
	srv.SetUIApps(true)
	repo := seedUIGoalsRepo(t)
	if _, err := st.EnsureProject(repo); err != nil {
		t.Fatal(err)
	}

	// 1. Uncertified goal returns L0, certified=false, non-empty recommended_squad
	r0 := callUITool(t, srv, "ui_goal_audit_and_squad", map[string]any{
		"project_dir": repo,
		"slug":        "alpha-foundation",
	})
	res0 := r0["result"].(map[string]any)
	if res0["isError"] == true {
		t.Fatalf("ui_goal_audit_and_squad failed: %+v", res0)
	}
	sc0 := res0["structuredContent"].(map[string]any)
	if sc0["verification_level"] != "L0" || sc0["certified"] != false {
		t.Fatalf("expected L0 uncertified, got %+v", sc0)
	}
	squad := sc0["recommended_squad"].([]any)
	if len(squad) == 0 {
		t.Fatalf("expected non-empty recommended_squad, got %+v", sc0)
	}

	// 2. Write synthetic certification.json -> verified L3 with reviewer
	cert := goals.CertificationRecord{
		GoalSlug:      "alpha-foundation",
		CertifiedAt:   time.Now().UTC(),
		CertifiedBy:   "@verifier",
		SelfCertified: false,
		Verified:      true,
		CommitSHA:     "abcdef1234567890",
	}
	certBytes, _ := json.Marshal(cert)
	if err := os.WriteFile(filepath.Join(repo, "goals", "alpha-foundation", "certification.json"), certBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	r1 := callUITool(t, srv, "ui_goal_audit_and_squad", map[string]any{
		"project_dir": repo,
		"slug":        "alpha-foundation",
	})
	sc1 := r1["result"].(map[string]any)["structuredContent"].(map[string]any)
	if sc1["verification_level"] != "L3" || sc1["certified"] != true || sc1["reviewer"] != "@verifier" {
		t.Fatalf("expected L3 certified by @verifier, got %+v", sc1)
	}
}

func TestUIFleetNilUpstreamAndUnknownServerRejection(t *testing.T) {
	srv, st, _ := revisionServer(t)
	srv.SetUIApps(true)
	srv.SetUpstreamManager(nil)
	repo := t.TempDir()
	if _, err := st.EnsureProject(repo); err != nil {
		t.Fatal(err)
	}

	// 1. Nil upstreamMgr returns clean empty upstreams slice with no panic
	fResp := callUITool(t, srv, "ui_load_fleet_and_upstreams", map[string]any{
		"project_dir": repo,
	})
	fRes := fResp["result"].(map[string]any)
	if fRes["isError"] == true {
		t.Fatalf("ui_load_fleet_and_upstreams failed with nil upstreamMgr: %+v", fRes)
	}
	fSC := fRes["structuredContent"].(map[string]any)
	upstreams, ok := fSC["upstreams"].([]any)
	if !ok || len(upstreams) != 0 {
		t.Fatalf("expected empty upstreams slice, got %+v", fSC["upstreams"])
	}

	// 2. Toggle with nil upstreamMgr returns isError:true without panic
	tNil := callUITool(t, srv, "ui_toggle_upstream", map[string]any{
		"server":  "cloudflare",
		"enabled": true,
	})
	if tNil["result"].(map[string]any)["isError"] != true {
		t.Fatalf("expected isError:true when upstreamMgr is nil, got %+v", tNil)
	}

	// 3. Configure UpstreamManager with secret env/token and verify:
	//    (a) unknown server "evil-mcp" returns isError:true
	//    (b) ui_load_fleet_and_upstreams NEVER leaks secret tokens/env values
	secretVal := "sila_super_secret_token_99999"
	cfg := &config.Config{
		MCPUpstreamsEnabled: true,
		MCPUpstreams: map[string]config.UpstreamMCPServer{
			"cloudflare": {
				ServerURL: "https://docs.mcp.cloudflare.com/mcp",
				AuthToken: secretVal,
				Headers:   map[string]string{"Authorization": "Bearer " + secretVal},
				Env:       map[string]string{"API_KEY": secretVal},
			},
		},
	}
	um := NewUpstreamManager(st, cfg)
	t.Cleanup(func() { _ = um.Close() })
	srv.SetUpstreamManager(um)

	evilResp := callUITool(t, srv, "ui_toggle_upstream", map[string]any{
		"server":  "evil-mcp",
		"enabled": true,
	})
	if evilResp["result"].(map[string]any)["isError"] != true {
		t.Fatalf("expected isError:true for unknown server evil-mcp, got %+v", evilResp)
	}

	goodToggle := callUITool(t, srv, "ui_toggle_upstream", map[string]any{
		"server":  "cloudflare",
		"enabled": false,
	})
	if goodToggle["result"].(map[string]any)["isError"] == true {
		t.Fatalf("valid toggle failed: %+v", goodToggle)
	}

	fleetResp := callUITool(t, srv, "ui_load_fleet_and_upstreams", map[string]any{
		"project_dir": repo,
	})
	encoded, _ := json.Marshal(fleetResp)
	if strings.Contains(string(encoded), secretVal) {
		t.Fatalf("secret leaked in ui_load_fleet_and_upstreams output!")
	}
}
