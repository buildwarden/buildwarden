//go:build !darwin

package vz

import (
	"fmt"
	"runtime"
)

// hostProcesses is the process table of a system no vz build runs on: every
// lookup is an error, so a state file that names a process is never
// reported as reaped here.
var hostProcesses = processes{
	started:    func(int) (string, bool, error) { return "", false, errNoProcesses() },
	executable: func(int) (string, error) { return "", errNoProcesses() },
	named:      func(string) ([]process, error) { return nil, errNoProcesses() },
	kill:       func(int) error { return errNoProcesses() },
}

func errNoProcesses() error {
	return fmt.Errorf("the vz driver looks up processes on macOS only, not on %s",
		runtime.GOOS)
}
