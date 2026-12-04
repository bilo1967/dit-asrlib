//go:build windows

package kroko

import (
	"os/exec"
	"syscall"
)

// hideConsole starts the shared Kroko server without a console window.
func hideConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000, // CREATE_NO_WINDOW
	}
}
