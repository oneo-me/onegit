//go:build !windows

package customcmd

import (
	"context"
	"os/exec"
	"syscall"
	"time"
)

func defaultShell() ShellType {
	return ShellSH
}

func buildShellCommand(ctx context.Context, shell ShellType, script string) (*exec.Cmd, error) {
	var cmd *exec.Cmd
	switch shell {
	case ShellBash:
		cmd = exec.CommandContext(ctx, "bash", "-c", script)
	case ShellPWSH, ShellPowerShell:
		cmd = exec.CommandContext(ctx, "pwsh", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script)
	case ShellCmd:
		cmd = exec.CommandContext(ctx, "cmd", "/c", script)
	default:
		cmd = exec.CommandContext(ctx, "/bin/sh", "-c", script)
	}
	// Run in an isolated process group so cancellation terminates child
	// processes spawned by the shell as well.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 2 * time.Second
	return cmd, nil
}

func hideConsole(*exec.Cmd) {}
