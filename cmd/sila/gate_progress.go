package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	gateProgressTTYDelay       = 300 * time.Millisecond
	gateProgressNonTTYDelay    = 2 * time.Second
	gateProgressHeartbeatEvery = 10 * time.Second
)

// gateProgress streams live step status and periodic elapsed heartbeats to
// stderr while sila gate runs so long-running checks never look hung.
// It is disabled for machine-readable output (--json / --toon) or when
// SILA_GATE_PROGRESS=0.
type gateProgress struct {
	w         io.Writer
	enabled   bool
	verbose   bool
	tier      string
	delay     time.Duration
	heartbeat time.Duration

	mu     sync.Mutex
	detail string
}

func newGateProgress(tier string, jsonOut, toonOut bool) *gateProgress {
	if jsonOut || toonOut {
		return &gateProgress{enabled: false}
	}
	env := strings.TrimSpace(os.Getenv("SILA_GATE_PROGRESS"))
	if env == "0" || strings.EqualFold(env, "false") || strings.EqualFold(env, "off") {
		return &gateProgress{enabled: false}
	}
	isTTY := env == "1" || strings.EqualFold(env, "true") || gateIsTerminal(os.Stderr)
	delay := gateProgressNonTTYDelay
	if isTTY {
		delay = gateProgressTTYDelay
	}
	p := &gateProgress{
		w:         os.Stderr,
		enabled:   true,
		verbose:   isTTY,
		tier:      tier,
		delay:     delay,
		heartbeat: gateProgressHeartbeatEvery,
	}
	if isTTY {
		if tier == "pre-commit" {
			p.printf("[sila gate · %s] running checks...\n", tier)
		} else {
			p.printf("[sila gate · %s] running checks (tip: 'sila gate fast' for quick pre-commit checks)\n", tier)
		}
	}
	return p
}

// setDetail updates the human-readable subcommand label shown in live progress
// lines for the currently executing step (for example, "go test -race ./cmd/sila").
func (p *gateProgress) setDetail(detail string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.detail = strings.TrimSpace(detail)
	p.mu.Unlock()
}

func (p *gateProgress) currentDetail() string {
	if p == nil {
		return ""
	}
	p.mu.Lock()
	d := p.detail
	p.mu.Unlock()
	return d
}

func (p *gateProgress) printf(format string, args ...any) {
	if p == nil || !p.enabled || p.w == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	fmt.Fprintf(p.w, format, args...)
}

var (
	activeGateProgMu sync.Mutex
	activeGateProg   *gateProgress
)

// setGateProgressDetail records the subcommand currently running inside an
// active gateProgress.run call so live stderr lines show the exact command.
func setGateProgressDetail(detail string) {
	activeGateProgMu.Lock()
	p := activeGateProg
	activeGateProgMu.Unlock()
	if p != nil {
		p.setDetail(detail)
	}
}

// run executes fn, records its wall-clock DurationMS, and streams live
// running/heartbeat/completion lines to stderr if the step exceeds p.delay.
func (p *gateProgress) run(name string, fn func() gateCheck) gateCheck {
	start := time.Now()
	if p == nil || !p.enabled || p.w == nil {
		return timedGateCheck(fn)
	}
	p.setDetail("")
	activeGateProgMu.Lock()
	prev := activeGateProg
	activeGateProg = p
	activeGateProgMu.Unlock()
	defer func() {
		activeGateProgMu.Lock()
		activeGateProg = prev
		activeGateProgMu.Unlock()
		p.setDetail("")
	}()

	delay := p.delay
	if delay <= 0 {
		delay = gateProgressTTYDelay
	}
	hb := p.heartbeat
	if hb <= 0 {
		hb = gateProgressHeartbeatEvery
	}

	done := make(chan struct{})
	var announced bool
	var annMu sync.Mutex
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		delayTimer := time.NewTimer(delay)
		defer delayTimer.Stop()
		select {
		case <-done:
			return
		case <-delayTimer.C:
			annMu.Lock()
			announced = true
			annMu.Unlock()
			if d := p.currentDetail(); d != "" {
				p.printf("  → [%s] running: %s\n", name, d)
			} else {
				p.printf("  → [%s] running...\n", name)
			}
		}

		ticker := time.NewTicker(hb)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				elapsed := time.Since(start).Round(time.Second)
				if d := p.currentDetail(); d != "" {
					p.printf("  … [%s] still running: %s (%s elapsed)\n", name, d, elapsed)
				} else {
					p.printf("  … [%s] still running (%s elapsed)\n", name, elapsed)
				}
			}
		}
	}()

	c := fn()
	close(done)
	wg.Wait()

	if c.DurationMS <= 0 {
		c.DurationMS = durMS(time.Since(start))
	}

	annMu.Lock()
	wasAnnounced := announced
	annMu.Unlock()
	if wasAnnounced {
		label := c.Name
		if label == "" {
			label = name
		}
		p.printf("  · [%s] %s (%s)\n", label, c.Status, gateCheckDuration(c.DurationMS))
	}
	return c
}

const (
	defaultGateExternalTestTimeout = 5 * time.Minute
	defaultGateScopedRaceTimeout   = 10 * time.Minute
)

// gateExternalTestEnv returns a sanitized child test environment with CI=true
// set when absent so JS/TS runners (vitest, jest, react-scripts) run once
// instead of hanging in interactive watch mode.
func gateExternalTestEnv() []string {
	env := sanitizedChildTestEnv()
	for _, entry := range env {
		if key, _, _ := strings.Cut(entry, "="); key == "CI" {
			return env
		}
	}
	return append(env, "CI=true")
}

// gateExternalTestTimeout returns the per-command timeout for external or
// scoped gate tests, honoring SILA_GATE_TEST_TIMEOUT when valid.
func gateExternalTestTimeout(fallback time.Duration) time.Duration {
	if raw := strings.TrimSpace(os.Getenv("SILA_GATE_TEST_TIMEOUT")); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d > 0 {
			return d
		}
	}
	if fallback > 0 {
		return fallback
	}
	return defaultGateExternalTestTimeout
}
