package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jadmadi/sila/internal/dashboard"
	"github.com/jadmadi/sila/internal/render"
)

// runDashboard implements `sila dashboard`: a read-only local continuity surface
// over the canonical primary-checkout goals root and the local knowledge store.
func runDashboard(ui render.UI, dbPath, project string, port int, host string, noOpen, expose, jsonOut, toonOut, plain bool, args []string) {
	oneShot := toonOut || plain
	if len(args) > 0 {
		switch strings.ToLower(strings.TrimSpace(args[0])) {
		case "snapshot", "status", "once":
			oneShot = true
			args = args[1:]
		case "serve":
			args = args[1:]
		default:
			if project == "" && !strings.HasPrefix(args[0], "-") {
				project = args[0]
				args = args[1:]
			}
		}
	}
	if len(args) > 0 && project == "" && !strings.HasPrefix(args[0], "-") {
		project = args[0]
	}

	if plain {
		ui = render.New(os.Stdout, true)
	}

	if oneShot {
		snap, err := dashboard.Collect(dbPath, project, time.Now().UTC())
		if err != nil {
			if jsonOut {
				emitErrorEnvelope("DASHBOARD_ERROR", err.Error(), "sila dashboard snapshot --json")
			} else {
				fmt.Fprintf(os.Stderr, "sila dashboard: %v\n", err)
			}
			os.Exit(1)
		}
		if jsonOut {
			emitJSON(snap)
			return
		}
		if toonOut {
			fmt.Print(dashboard.RenderTOON(snap))
			return
		}
		fmt.Print(dashboard.RenderText(ui, snap))
		return
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	if err := runDashboardServeContext(ctx, ui, dbPath, project, port, host, noOpen, expose, jsonOut); err != nil {
		if jsonOut {
			fixHint := "sila dashboard --host=127.0.0.1"
			if strings.Contains(err.Error(), "--expose") {
				fixHint = "sila dashboard --host=127.0.0.1  # or pass --expose to bind non-loopback"
			}
			emitErrorEnvelope("DASHBOARD_SERVE_FAILED", err.Error(), fixHint)
		} else {
			fmt.Fprintf(os.Stderr, "sila dashboard: %v\n", err)
		}
		os.Exit(1)
	}
}

func runDashboardServeContext(ctx context.Context, ui render.UI, dbPath, project string, port int, host string, noOpen, expose, jsonOut bool) error {
	if strings.TrimSpace(host) == "" {
		host = "127.0.0.1"
	}
	if !dashboard.IsLoopbackHost(host) && !expose {
		return fmt.Errorf("refusing to bind non-loopback host %q without explicit expose; keep the default 127.0.0.1 or pass --expose to accept the risk", host)
	}
	if port <= 0 {
		port = 7452
	}

	snap, err := dashboard.Collect(dbPath, project, time.Now().UTC())
	if err != nil {
		return err
	}

	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		listener, err = net.Listen("tcp", net.JoinHostPort(host, "0"))
		if err != nil {
			return fmt.Errorf("listen on %s: %w", host, err)
		}
	}
	defer listener.Close()

	actualPort := listener.Addr().(*net.TCPAddr).Port
	url := fmt.Sprintf("http://%s", net.JoinHostPort(host, fmt.Sprintf("%d", actualPort)))

	srv := &http.Server{
		Handler:           dashboard.NewHandlerWithHost(dbPath, project, host),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
	}

	serverErr := make(chan error, 1)
	go func() {
		if serveErr := srv.Serve(listener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			serverErr <- serveErr
		}
	}()

	if jsonOut {
		emitJSON(map[string]any{
			"url":           url,
			"host":          host,
			"port":          actualPort,
			"status":        "serving",
			"read_only":     true,
			"project":       snap.Project,
			"project_dir":   snap.ProjectDir,
			"goals_root":    snap.GoalsRoot,
			"counts":        snap.Counts,
			"claimed_goals": snap.ClaimedGoals,
			"last_sync":     snap.LastSync,
			"harnesses":     snap.Harnesses,
		})
	} else {
		fmt.Print(dashboard.RenderText(ui, snap))
		fmt.Fprintf(os.Stdout, "\n  %-14s %s\n", "URL:", ui.Green(ui.Bold(url)))
		fmt.Fprintf(os.Stdout, "  %-14s %s\n", "Mode:", ui.Dim("read-only · live 5s refresh · press Ctrl+C to stop"))
	}

	if !noOpen {
		openBrowser(url)
	}

	select {
	case <-ctx.Done():
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer shutdownCancel()
		_ = srv.Shutdown(shutdownCtx)
		return nil
	case serveErr := <-serverErr:
		return serveErr
	}
}
