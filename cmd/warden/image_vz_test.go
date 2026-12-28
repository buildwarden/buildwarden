package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
)

// Behaviour 3: --update is vz's flag, and only vz declares it; on another
// driver it is the one unknown-flag refusal, with the fix that points to
// that driver's help.
func TestImageUpdateIsVZs(t *testing.T) {
	for _, drv := range []string{"qemu", "hyperv", "firecracker", "container"} {
		inConfigFiles(t, "")
		_, err := runOldCopy(t, "image", "prepare", "--driver", drv, "--update")
		want := `unknown flag --update for driver "` + drv + `"`
		var fe *driver.FixableError
		if err == nil || err.Error() != want || !errors.As(err, &fe) ||
			!strings.Contains(fe.Fix, "--driver "+drv+" --help") {
			t.Errorf("--update on %s: %v (want %q with a fix)", drv, err, want)
		}
	}
}
