//go:build !windows

package kroko

import "os/exec"

// hideConsole leaves non-Windows process attributes unchanged.
func hideConsole(cmd *exec.Cmd) {}
