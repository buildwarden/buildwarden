package drivers

import (
	"errors"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver/drivercmd"
	"github.com/buildwarden/buildwarden/internal/drivers/registry"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// A copy that is not in the folder is named by its path and where it is.
func TestUsedCopy(t *testing.T) {
	for _, tc := range []struct{ found, want string }{
		{FoundBeside, "/w/f, which is beside warden"},
		{FoundOnPath, "/w/f, which is on PATH"},
	} {
		if got := usedCopy(Copy{"/w/f", tc.found}); got != tc.want {
			t.Errorf("%v is %q", tc, got)
		}
	}
}

// What the driver needs and this machine lacks is said last, with the page.
func TestInstallSaysWhatIsMissing(t *testing.T) {
	log := wardentest.CaptureLog(t)
	m := &Manager{host: hostFacts{onPath: func(p string) bool { return p == "there" },
		registered: func(s string) (bool, error) {
			if s == "ask" {
				return false, errors.New("no service manager")
			}
			return false, nil
		}}}
	for _, tc := range []struct {
		external *drivercmd.External
		want     string
	}{
		{nil, ""},
		{&drivercmd.External{Executables: []string{"there"}}, ""},
		{&drivercmd.External{Executables: []string{"there", "qemu-img"},
			Instructions: "https://a.example/get"},
			"qemu-img is not on PATH, and qemu needs it: see https://a.example/get"},
		{&drivercmd.External{Executables: []string{"a"}, Services: []string{"vmms"}},
			"a is not on PATH, the Windows service vmms is not registered; qemu needs them"},
		{&drivercmd.External{Services: []string{"ask"}}, "cannot tell whether this machine " +
			"has what qemu needs: looking up the Windows service ask: no service manager"},
	} {
		log.Reset()
		m.sayLacks(registry.Entry{Statement: drivercmd.Statement{Name: "qemu",
			External: tc.external}})
		if got := strings.TrimPrefix(strings.TrimSpace(log.String()), "[warden] "); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.external, got, tc.want)
		}
	}
}
