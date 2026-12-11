//go:build !windows

package exttools

import "os/exec"

func hideConsole(*exec.Cmd) {}
