//go:build windows

package providers

import (
	"os/exec"
	"syscall"
)

// hideWindow keeps a console helper (whisper.cpp) from flashing a window.
func hideWindow(cmd *exec.Cmd) {
	const createNoWindow = 0x08000000
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}
