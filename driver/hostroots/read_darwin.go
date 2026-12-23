package hostroots

import (
	"bytes"
	"os/exec"
	"time"
)

func read(_ string, _ Unchecked, now time.Time) (*Roots, error) {
	return readKeychains(runSecurity, now)
}

// runSecurity runs macOS's own certificate tool, by its path, so that
// nothing on PATH stands in for it.
func runSecurity(args ...string) ([]byte, error) {
	cmd := exec.Command("/usr/bin/security", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, &toolError{args: args, stdout: string(out), stderr: stderr.String(),
			err: err}
	}
	return out, nil
}
