package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/jadmadi/sila/internal/config"
	"github.com/jadmadi/sila/internal/daemon"
	"github.com/jadmadi/sila/internal/mcp"
	"github.com/jadmadi/sila/internal/store"
)

func openMCPStore(dbPath string) (*store.Store, error) {
	return store.Open(dbPath)
}

func resolveMCPUIEnabled(flagEnabled bool) bool {
	if flagEnabled {
		return true
	}
	v := strings.TrimSpace(strings.ToLower(os.Getenv("SILA_MCP_UI")))
	return v == "1" || v == "true" || v == "yes"
}

// runMCP starts the Model Context Protocol stdio server.
func runMCP(dbPath string, upstreams, noUpstreams bool, profile string, traceArgs, uiApps bool) {
	uiEnabled := resolveMCPUIEnabled(uiApps)
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("SILA_DAEMON")))
	if mode == "" {
		mode = "off"
	}
	// Do not proxy through daemon when --ui is explicitly requested so the
	// local stdio server controls embedded UI resources and SILA_UI_DIR.
	if !uiEnabled && (mode == "auto" || mode == "require") {
		client, dialErr := daemon.Dial(daemon.DefaultSocketPath(), 2*time.Second)
		if dialErr == nil {
			defer client.Close()
			if proxyErr := daemon.ProxyStream(context.Background(), client, os.Stdin, os.Stdout); proxyErr != nil && proxyErr != io.EOF {
				fmt.Fprintf(os.Stderr, "sila mcp: %v\n", proxyErr)
				os.Exit(1)
			}
			return
		}
		if mode == "require" {
			fmt.Fprintln(os.Stderr, "daemon unavailable")
			os.Exit(1)
		}
	}
	st, err := openMCPStore(dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sila mcp: %v\n", err)
		os.Exit(1)
	}
	defer st.Close()

	cfg, _ := config.Load("")
	if noUpstreams {
		cfg.MCPUpstreamsEnabled = false
	} else if upstreams {
		cfg.MCPUpstreamsEnabled = true
	}
	upstreamMgr := mcp.NewUpstreamManager(st, cfg)
	defer upstreamMgr.Close()

	srv := mcp.NewServer(st, os.Stdin, os.Stdout)
	srv.SetUpstreamManager(upstreamMgr)
	srv.SetTraceArgs(traceArgs || os.Getenv("SILA_MCP_TRACE_ARGS") == "1")
	srv.SetUIApps(uiEnabled)
	if profile != "" {
		srv.SetProfile(profile)
	} else {
		srv.SetProfile(mcp.ProfileContinuity)
	}
	if err := srv.Run(); err != nil && err != io.EOF {
		fmt.Fprintf(os.Stderr, "sila mcp: %v\n", err)
		os.Exit(1)
	}
}
