package dream

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	gateLastRunMaxBytes = 32 * 1024
	gateMaxFailedChecks = 3
	gateMaxDetailRunes  = 80
)

// GateSignal is a compact, cross-session summary of the latest failing
// `.sila/gate/last-run.log` receipt surfaced in `sila prime`.
type GateSignal struct {
	Tier         string   `json:"tier,omitempty"`
	Clean        bool     `json:"clean"`
	ExitCode     int      `json:"exit_code"`
	FailedChecks []string `json:"failed_checks,omitempty"`
	UpdatedAt    string   `json:"updated_at,omitempty"`
}

// ReadLatestGateSignal inspects `<projectRoot>/.sila/gate/last-run.log` without
// following symlinks and returns a bounded GateSignal when the latest recorded
// gate run failed. Passing runs, absent files, and symlinks return nil so clean
// sessions carry zero extra prime tokens.
func ReadLatestGateSignal(projectRoot string) *GateSignal {
	root := strings.TrimSpace(projectRoot)
	if root == "" {
		return nil
	}
	cur := root
	for _, dirPart := range []string{".sila", "gate"} {
		cur = filepath.Join(cur, dirPart)
		info, err := os.Lstat(cur)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return nil
		}
	}
	logPath := filepath.Join(cur, "last-run.log")
	info, err := os.Lstat(logPath)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil
	}
	f, err := os.Open(logPath)
	if err != nil {
		return nil
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, gateLastRunMaxBytes))
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}

	sig := parseGateReceiptSignal(raw)
	if sig == nil || sig.Clean {
		return nil
	}
	sig.UpdatedAt = info.ModTime().UTC().Format("2006-01-02T15:04:05Z")
	return sig
}

func parseGateReceiptSignal(raw []byte) *GateSignal {
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	var sig GateSignal
	seenHeader := false
	inFail := false
	currentFail := ""
	flushFail := func() {
		if currentFail != "" && len(sig.FailedChecks) < gateMaxFailedChecks {
			sig.FailedChecks = append(sig.FailedChecks, currentFail)
		}
		currentFail = ""
		inFail = false
	}

	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		trimmed := strings.TrimSpace(line)
		if !seenHeader {
			if trimmed == "" {
				continue
			}
			if trimmed != "sila gate receipt" {
				return nil
			}
			seenHeader = true
			continue
		}
		switch {
		case strings.HasPrefix(trimmed, "tier:"):
			sig.Tier = strings.TrimSpace(strings.TrimPrefix(trimmed, "tier:"))
		case strings.HasPrefix(trimmed, "clean:"):
			sig.Clean = strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(trimmed, "clean:")), "true")
		case strings.HasPrefix(trimmed, "exit:"):
			if n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(trimmed, "exit:"))); err == nil {
				sig.ExitCode = n
			}
		case strings.HasPrefix(trimmed, "[") && strings.Contains(trimmed, "] "):
			flushFail()
			if strings.HasPrefix(trimmed, "[FAIL] ") {
				name := strings.TrimSpace(strings.TrimPrefix(trimmed, "[FAIL] "))
				if idx := strings.Index(name, " ("); idx > 0 {
					name = strings.TrimSpace(name[:idx])
				}
				if name != "" {
					currentFail = name
					inFail = true
				}
			}
		case inFail && strings.HasPrefix(trimmed, "detail:"):
			detail := strings.TrimSpace(strings.TrimPrefix(trimmed, "detail:"))
			if detail != "" {
				if r := []rune(detail); len(r) > gateMaxDetailRunes {
					detail = string(r[:gateMaxDetailRunes]) + "..."
				}
				currentFail = currentFail + ": " + detail
			}
			inFail = false
		}
	}
	flushFail()
	if !seenHeader {
		return nil
	}
	return &sig
}

func formatGateSignal(sig *GateSignal) string {
	if sig == nil || sig.Clean {
		return ""
	}
	tier := sig.Tier
	if tier == "" {
		tier = "gate"
	}
	summary := fmt.Sprintf("exit %d", sig.ExitCode)
	if len(sig.FailedChecks) > 0 {
		summary = strings.Join(sig.FailedChecks, "; ")
	}
	return fmt.Sprintf("**Last Gate Failed** (`%s`, exit %d): %s — inspect `.sila/gate/last-run.log` or re-run `sila gate`.\n\n", tier, sig.ExitCode, summary)
}
