package main

import (
	"regexp"
	"strings"

	"github.com/buildwarden/buildwarden/driver"
)

// The kinds of guest a guest spec names.
const (
	kindVM        = "vm"
	kindContainer = "container"
)

// guestSpec is what a build runs in, every part given: the form of one of a
// driver's guests (specs/driver-contract/v1.md, describe).
type guestSpec struct{ kind, os, arch string }

func (g guestSpec) String() string { return g.kind + ":" + g.os + "/" + g.arch }

// guestForm is the form a guest is asked for in: a kind and an architecture
// may be left out.
var guestForm = regexp.MustCompile(`^(?:(vm|container):)?([a-z0-9]+)(?:/([a-z0-9]+))?$`)

// statedGuestForm is the form a driver states a guest in, every part given.
var statedGuestForm = regexp.MustCompile(`^(vm|container):[a-z0-9]+/[a-z0-9]+$`)

// guestSystemForm is the form of a guest's system.
var guestSystemForm = regexp.MustCompile(`^[a-z0-9]+$`)

// parseGuest reads the guest spec s, which place set (a flag, a variable or a
// config key): with no kind it is a vm, with no architecture arch, the
// host's. A system no driver runs is not refused here: selection says what
// each driver does run.
func parseGuest(s, place, arch string) (guestSpec, error) {
	m := guestForm.FindStringSubmatch(s)
	if m == nil {
		return guestSpec{}, driver.Fixable("write it as [vm:|container:]<os>[/<arch>], "+
			"such as linux, vm:windows or container:linux",
			"%s: %q is not a guest", place, s)
	}
	g := guestSpec{kind: m[1], os: m[2], arch: m[3]}
	if g.kind == "" {
		g.kind = kindVM
	}
	if g.arch == "" {
		g.arch = arch
	}
	return g, nil
}

// platformArch is the architecture of a platform, <os>/<arch>.
func platformArch(platform string) string {
	_, arch, _ := strings.Cut(platform, "/")
	return arch
}

// statedGuest is a guest as a driver states it, written in full.
func statedGuest(s string) guestSpec {
	kind, platform, _ := strings.Cut(s, ":")
	system, arch, _ := strings.Cut(platform, "/")
	return guestSpec{kind: kind, os: system, arch: arch}
}
