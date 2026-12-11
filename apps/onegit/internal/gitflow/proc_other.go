//go:build !windows

package gitflow

import "os/exec"

func hideConsole(*exec.Cmd) {}
