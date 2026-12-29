package config

import (
	"fmt"
	"testing"

	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// TestParseGuest: every form of a guest spec and its default parts, and what
// is malformed. A system no driver runs is not.
func TestParseGuest(t *testing.T) {
	for s, want := range map[string]string{
		"linux":                 "vm:linux/arm64",
		"linux/amd64":           "vm:linux/amd64",
		"vm:windows":            "vm:windows/arm64",
		"vm:darwin/arm64":       "vm:darwin/arm64",
		"container:linux":       "container:linux/arm64",
		"container:linux/amd64": "container:linux/amd64",
		"plan9":                 "vm:plan9/arm64",
	} {
		g, err := ParseGuest(s, SourceGuestFlag, "arm64")
		if err != nil || g.String() != want {
			t.Errorf("%q is %s, %v; want %s", s, g, err, want)
		}
	}
	for _, s := range []string{"", "vm:", ":linux", "linux/", "/amd64", "Linux", "jail:linux",
		"linux/amd64/v2", "vm:linux:amd64", "a b", "linux\n"} {
		_, err := ParseGuest(s, SourceGuestFlag, "arm64")
		wardentest.WantFixable(t, err, fmt.Sprintf("--guest: %q is not a guest", s),
			"write it as [vm:|container:]<os>[/<arch>], such as linux, vm:windows or "+
				"container:linux")
	}
}
