package agentchat

import (
	"os/exec"
	"syscall"
)

func ownSession(*exec.Cmd) {}

const createNoWindow = 0x08000000

// quiet runs a console program without a console window.
func quiet(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}
