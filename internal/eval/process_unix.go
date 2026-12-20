//go:build unix

package eval

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process != nil && cmd.Process.Pid > 0 {
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
}

func verifyFileOwner(info os.FileInfo, label string) error {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat == nil {
		return fmt.Errorf("%s: unable to verify UID ownership", label)
	}
	if int(stat.Uid) != os.Geteuid() {
		return fmt.Errorf("%s: owned by UID %d, require effective UID %d", label, stat.Uid, os.Geteuid())
	}
	return nil
}
