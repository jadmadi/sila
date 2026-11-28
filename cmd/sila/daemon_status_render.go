package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jadmadi/sila/internal/render"
)

// daemonStatusView is the typed daemon status payload.
type daemonStatusView struct {
	PID           int64  `json:"pid"`
	Version       string `json:"version"`
	UptimeSeconds int64  `json:"uptime_seconds"`
	Clients       int64  `json:"clients"`
	Socket        string `json:"socket"`
	Messages      int64  `json:"messages"`
	Facts         int64  `json:"facts"`
	Projects      int64  `json:"projects"`
	VerifiedFacts int64  `json:"verified_facts"`
	GoalsReady    int64  `json:"goals_ready"`
	GoalsInFlight int64  `json:"goals_in_flight"`
	Claims        int64  `json:"claims"`
	SyncRuns      int64  `json:"sync_runs"`
	LastSyncAt    string `json:"last_sync_at"`
}

func decodeDaemonStatus(raw []byte) (daemonStatusView, error) {
	var view daemonStatusView
	if err := json.Unmarshal(raw, &view); err != nil {
		return view, err
	}
	return view, nil
}

// formatDaemonUptime renders seconds as a compact human duration.
func formatDaemonUptime(seconds int64) string {
	if seconds < 0 {
		seconds = 0
	}
	d := time.Duration(seconds) * time.Second
	h := int64(d / time.Hour)
	d -= time.Duration(h) * time.Hour
	m := int64(d / time.Minute)
	d -= time.Duration(m) * time.Minute
	s := int64(d / time.Second)
	switch {
	case h > 0:
		return fmt.Sprintf("%dh %dm %ds", h, m, s)
	case m > 0:
		return fmt.Sprintf("%dm %ds", m, s)
	default:
		return fmt.Sprintf("%ds", s)
	}
}

// formatDaemonLastSync renders the last sync as a relative age.
func formatDaemonLastSync(raw string, now time.Time) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "never"
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return raw
	}
	age := now.Sub(parsed)
	if age < 0 {
		age = 0
	}
	if age < time.Minute {
		return fmt.Sprintf("%ds ago", int64(age.Seconds()))
	}
	if age < time.Hour {
		return fmt.Sprintf("%dm ago", int64(age.Minutes()))
	}
	if age < 24*time.Hour {
		return fmt.Sprintf("%dh %dm ago", int64(age.Hours()), int64(age.Minutes())%60)
	}
	return fmt.Sprintf("%dd ago", int64(age.Hours()/24))
}

// renderDaemonStatus renders a readable status card without raw map dumps.
func renderDaemonStatus(ui render.UI, view daemonStatusView) string {
	var b strings.Builder
	b.WriteString(render.RenderHeader(ui, render.Header{Command: "daemon status"}))
	fmt.Fprintf(&b, "  %-14s %d\n", "PID", view.PID)
	if view.Version != "" {
		fmt.Fprintf(&b, "  %-14s %s\n", "Version", view.Version)
	}
	fmt.Fprintf(&b, "  %-14s %s\n", "Uptime", formatDaemonUptime(view.UptimeSeconds))
	fmt.Fprintf(&b, "  %-14s %d\n", "Clients", view.Clients)
	if view.Socket != "" {
		fmt.Fprintf(&b, "  %-14s %s\n", "Socket", view.Socket)
	}
	fmt.Fprintf(&b, "  %-14s %s\n", "Last sync", formatDaemonLastSync(view.LastSyncAt, time.Now().UTC()))
	fmt.Fprintf(&b, "  %-14s %d\n", "Sync runs", view.SyncRuns)
	fmt.Fprintf(&b, "  %-14s projects %d · facts %d · verified %d · messages %d · claims %d\n",
		"Store", view.Projects, view.Facts, view.VerifiedFacts, view.Messages, view.Claims)
	return b.String()
}

// renderDaemonStopped renders the clean stopped state.
func renderDaemonStopped(ui render.UI, socket string) string {
	var b strings.Builder
	b.WriteString(render.RenderHeader(ui, render.Header{Command: "daemon status"}))
	b.WriteString("  Status         stopped\n")
	if socket != "" {
		fmt.Fprintf(&b, "  %-14s %s\n", "Socket", socket)
	}
	return b.String()
}
