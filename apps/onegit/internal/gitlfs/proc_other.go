//go:build !windows

package gitlfs

import "os/exec"

func hideConsole(*exec.Cmd) {}
