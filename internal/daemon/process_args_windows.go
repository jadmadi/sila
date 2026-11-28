//go:build windows

package daemon

import (
	"os/exec"
	"strconv"
	"strings"
)

// ProcessArgs returns the argv for a live process on Windows via PowerShell.
func ProcessArgs(pid int) ([]string, bool) {
	cmd := exec.Command("powershell", "-NoProfile", "-Command",
		"(Get-CimInstance Win32_Process -Filter \"ProcessId="+strconv.Itoa(pid)+"\").CommandLine")
	out, err := cmd.Output()
	if err != nil {
		return nil, false
	}
	args := splitWindowsCommandLine(strings.TrimSpace(string(out)))
	if len(args) == 0 {
		return nil, false
	}
	return args, true
}

// splitWindowsCommandLine is a small quote-aware splitter for CommandLine.
func splitWindowsCommandLine(line string) []string {
	var out []string
	var b strings.Builder
	inQuote := false
	for _, r := range line {
		switch {
		case r == '"':
			inQuote = !inQuote
		case r == ' ' && !inQuote:
			if b.Len() > 0 {
				out = append(out, b.String())
				b.Reset()
			}
		default:
			b.WriteRune(r)
		}
	}
	if b.Len() > 0 {
		out = append(out, b.String())
	}
	return out
}
