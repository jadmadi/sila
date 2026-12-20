//go:build !unix

package eval

import (
	"os"
	"os/exec"
)

func configureProcessGroup(cmd *exec.Cmd) {
	// Fallback to default cancellation on non-unix platforms
}

func verifyFileOwner(os.FileInfo, string) error {
	// POSIX UID ownership is not applicable on non-unix platforms.
	return nil
}
