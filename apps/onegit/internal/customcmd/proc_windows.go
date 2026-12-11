//go:build windows

package customcmd

import (
	"context"
	"os/exec"
	"syscall"
	"time"
)

func defaultShell() ShellType {
	return ShellCmd
}

func buildShellCommand(ctx context.Context, shell ShellType, script string) (*exec.Cmd, error) {
	var cmd *exec.Cmd
	switch shell {
	case ShellCmd:
		// Pass the script verbatim via CmdLine using /d (skip AutoRun) and /s
		// so cmd.exe strips only the outermost quotes and preserves inner
		// quotes and operators intact.
		cmd = exec.CommandContext(ctx, "cmd.exe")
		hideConsole(cmd)
		cmd.SysProcAttr.CmdLine = `cmd.exe /d /s /c "` + script + `"`
	case ShellPowerShell:
		cmd = exec.CommandContext(ctx, "powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script)
		hideConsole(cmd)
	case ShellPWSH:
		cmd = exec.CommandContext(ctx, "pwsh.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script)
		hideConsole(cmd)
	case ShellBash:
		cmd = exec.CommandContext(ctx, "bash", "-c", script)
		hideConsole(cmd)
	case ShellSH:
		cmd = exec.CommandContext(ctx, "sh", "-c", script)
		hideConsole(cmd)
	default:
		cmd = exec.CommandContext(ctx, "cmd.exe")
		hideConsole(cmd)
		cmd.SysProcAttr.CmdLine = `cmd.exe /d /s /c "` + script + `"`
	}
	cmd.WaitDelay = 2 * time.Second
	return cmd, nil
}

// hideConsole keeps child shells from flashing a console window on Windows.
func hideConsole(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	const createNoWindow = 0x08000000 // CREATE_NO_WINDOW
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= createNoWindow
}
