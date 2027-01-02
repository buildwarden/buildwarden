//go:build windows

package drivers

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// OwnGroup starts cmd in a process group of its own, so that the console's
// Ctrl-C reaches warden only (DRV-52).
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
}

// killGroup kills the driver process: Windows has no process group to kill
// as one (DRV-52).
func killGroup(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
