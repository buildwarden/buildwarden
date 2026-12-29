package config

import (
	"regexp"
	"strings"

	"github.com/buildwarden/buildwarden/driver"
)

// The kinds of guest a guest spec names.
const (
	KindVM        = "vm"
	KindContainer = "container"
)

// GuestSpec is what a build runs in, every part given: the form of one of a
// driver's guests (specs/driver-contract/v1.md, describe).
type GuestSpec struct{ Kind, OS, Arch string }

func (g GuestSpec) String() string { return g.Kind + ":" + g.OS + "/" + g.Arch }

// guestForm is the form a guest is asked for in: a kind and an architecture
// may be left out.
var guestForm = regexp.MustCompile(`^(?:(vm|container):)?([a-z0-9]+)(?:/([a-z0-9]+))?$`)

// StatedGuestForm is the form a driver states a guest in, every part given.
var StatedGuestForm = regexp.MustCompile(`^(vm|container):[a-z0-9]+/[a-z0-9]+$`)

// GuestSystemForm is the form of a guest's system.
var GuestSystemForm = regexp.MustCompile(`^[a-z0-9]+$`)

// ParseGuest reads the guest spec s, which place set (a flag, a variable or a
// config key): with no kind it is a vm, with no architecture arch, the
// host's. A system no driver runs is not refused here: selection says what
// each driver does run.
func ParseGuest(s, place, arch string) (GuestSpec, error) {
	m := guestForm.FindStringSubmatch(s)
	if m == nil {
		return GuestSpec{}, driver.Fixable("write it as [vm:|container:]<os>[/<arch>], "+
			"such as linux, vm:windows or container:linux",
			"%s: %q is not a guest", place, s)
	}
	g := GuestSpec{Kind: m[1], OS: m[2], Arch: m[3]}
	if g.Kind == "" {
		g.Kind = KindVM
	}
	if g.Arch == "" {
		g.Arch = arch
	}
	return g, nil
}

// PlatformArch is the architecture of a platform, <os>/<arch>.
func PlatformArch(platform string) string {
	_, arch, _ := strings.Cut(platform, "/")
	return arch
}

// StatedGuest is a guest as a driver states it, written in full.
func StatedGuest(s string) GuestSpec {
	kind, platform, _ := strings.Cut(s, ":")
	system, arch, _ := strings.Cut(platform, "/")
	return GuestSpec{Kind: kind, OS: system, Arch: arch}
}
