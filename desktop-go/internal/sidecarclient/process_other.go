//go:build !windows

package sidecarclient

import "os/exec"

func configureCommand(*exec.Cmd) {}
