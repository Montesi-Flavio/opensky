//go:build !windows

package voice

import (
	"os"
	"os/exec"
	"syscall"
)

func configureProcessCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func signalProcess(process *os.Process) error {
	return process.Signal(syscall.SIGTERM)
}
