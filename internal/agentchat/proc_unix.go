//go:build !windows

package agentchat

import (
	"os/exec"
	"syscall"
)

// ownSession keeps an interactive shell off the terminal Bijou runs in,
// which would stop it.
func ownSession(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// quiet matters on Windows alone.
func quiet(*exec.Cmd) {}
