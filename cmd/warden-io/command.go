//go:build darwin || windows

package main

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
)

// runCommand runs one of the system's own tools to its end, with stdin as its
// input, and returns its standard output. The error of one that fails has what it
// wrote, on one line, since that is where these tools say why. It is a variable
// so that a test stands in for the system.
var runCommand = func(stdin, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if err != nil {
		if said := oneLine(stderr.String() + "\n" + stdout.String()); said != "" {
			err = fmt.Errorf("%w: %s", err, said)
		}
	}
	return stdout.String(), err
}

// oneLine is a tool's output as one line of at most 400 bytes.
func oneLine(out string) string {
	var lines []string
	for l := range strings.Lines(out) {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	s := strings.Join(lines, "; ")
	if len(s) > 400 {
		s = s[:400] + "..."
	}
	return s
}
