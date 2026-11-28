//go:build !linux && !windows

package daemon

import (
	"os/exec"
	"strconv"
	"strings"
)

// ProcessArgs returns the argv for a live process using ps on Unix systems.
func ProcessArgs(pid int) ([]string, bool) {
	out, err := exec.Command("ps", "-ww", "-p", strconv.Itoa(pid), "-o", "args=").Output()
	if err != nil {
		return nil, false
	}
	args := strings.Fields(strings.TrimSpace(string(out)))
	if len(args) == 0 {
		return nil, false
	}
	return args, true
}
