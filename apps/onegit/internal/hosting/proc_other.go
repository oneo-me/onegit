//go:build !windows

package hosting

import "os/exec"

func hideConsole(*exec.Cmd) {}
