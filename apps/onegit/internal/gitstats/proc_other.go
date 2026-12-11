//go:build !windows

package gitstats

import "os/exec"

func hideConsole(*exec.Cmd) {}
