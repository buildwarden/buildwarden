//go:build darwin

package vz

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// hostProcesses is the Mac's process table, read with sysctl.
var hostProcesses = processes{
	started:    processStarted,
	executable: processExecutable,
	named:      processesNamed,
	kill:       killProcessID,
}

// procZombie is a process's state once it has exited and is not yet
// collected by its parent (SZOMB): it runs nothing, and counts as gone.
const procZombie = 5

// maxComm is the most of an executable's file name the system keeps as the
// process's command name (MAXCOMLEN).
const maxComm = 16

func processStarted(pid int) (string, bool, error) {
	kps, err := unix.SysctlKinfoProcSlice("kern.proc.pid", pid)
	if err != nil {
		return "", false, err
	}
	for i := range kps {
		p := &kps[i].Proc
		if int(p.P_pid) == pid && p.P_stat != procZombie {
			return startTime(p), true, nil
		}
	}
	return "", false, nil
}

// startTime is a process's start time as the state file holds it.
func startTime(p *unix.ExternProc) string {
	return fmt.Sprintf("%d.%06d", p.P_starttime.Sec, p.P_starttime.Usec)
}

// processExecutable is the path the process pid was executed from, which
// kern.procargs2 holds after the argument count.
func processExecutable(pid int) (string, error) {
	buf, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return "", fmt.Errorf("reading the executable of process %d: %w", pid, err)
	}
	if len(buf) <= 4 {
		return "", fmt.Errorf("reading the executable of process %d: no path", pid)
	}
	path := buf[4:]
	if i := bytes.IndexByte(path, 0); i >= 0 {
		path = path[:i]
	}
	return string(path), nil
}

// processesNamed lists every user's processes once and keeps those whose
// command name is name's, as far as the system keeps one (maxComm), then
// reads the executable of each: one whose file name is name is returned,
// and one that cannot be read is an error, since it may be one.
func processesNamed(name string) ([]process, error) {
	kps, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, err
	}
	comm := name
	if len(comm) > maxComm {
		comm = comm[:maxComm]
	}
	var out []process
	for i := range kps {
		p := &kps[i].Proc
		if p.P_stat == procZombie || unix.ByteSliceToString(p.P_comm[:]) != comm {
			continue
		}
		pid := int(p.P_pid)
		exe, err := processExecutable(pid)
		if err != nil {
			return nil, err
		}
		if filepath.Base(exe) == name {
			out = append(out,
				process{PID: pid, Started: startTime(p), Executable: exe})
		}
	}
	return out, nil
}

func killProcessID(pid int) error {
	if err := unix.Kill(pid, unix.SIGKILL); err != nil && !errors.Is(err, unix.ESRCH) {
		return err
	}
	return nil
}
