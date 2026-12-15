//go:build windows

package voice

import (
	"os"
	"os/exec"
	"syscall"
)

func configureProcessCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}

func signalProcess(process *os.Process) error {
	return process.Kill()
}
