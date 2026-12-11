//go:build windows

package exttools

import (
	"os/exec"
	"syscall"
)

// hideConsole prevents CLI shims (such as code.cmd or cursor.cmd) from
// flashing a console window on Windows.
func hideConsole(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	const createNoWindow = 0x08000000 // CREATE_NO_WINDOW
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= createNoWindow
}
