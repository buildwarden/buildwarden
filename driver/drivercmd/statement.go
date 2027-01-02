package drivercmd

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Statement is what a driver says of itself in its describe and in an entry of
// a driver registry, member for member (docs/design/driver-registry.md, "What a
// driver states"). Its members are in a registry entry's order.
type Statement struct {
	Name        string    `json:"name"`
	Version     string    `json:"version"`
	SpecVersion []int     `json:"spec_version"`
	Host        string    `json:"host"`
	Guests      []string  `json:"guests"`
	External    *External `json:"external,omitempty"`
}

// Statement is the statement of the driver ds describes, built for the host
// platform host, <os>/<arch>. ds.Guests and ds.External are taken as host's:
// a driver whose guests or programs follow its platform gives those of host.
// describe takes its members from here, so a release that asks for the
// statement of a file it cannot run gets what that file's describe prints.
func (ds *Describe) Statement(host string) (*Statement, error) {
	s := &Statement{Name: ds.Name, Version: ds.Version, SpecVersion: ContractVersions,
		Host: host, Guests: ds.Guests, External: ds.External}
	if err := s.Check(); err != nil {
		return nil, err
	}
	return s, nil
}

// External is what must be on the host that nothing installs for the driver
// (v1.md, describe). Every name of both lists is needed: a driver that can
// use any one of several programs is several drivers.
type External struct {
	// Executables are program names, each found on the host's PATH.
	Executables []string `json:"executables,omitempty"`
	// Services are Windows service names, each registered on the host.
	Services []string `json:"services,omitempty"`
	// Instructions is the https URL of a page that says how to get them.
	Instructions string `json:"instructions,omitempty"`
}

// The limits of the statement, those a registry entry has: the elements of a
// list, and the bytes of External.Instructions.
const (
	maxStated       = 64
	maxInstructions = 2048
)

// The forms of the statement's values, as v1.schema.json has them.
var (
	hostForm     = regexp.MustCompile(`^[a-z0-9]+/[a-z0-9]+$`)
	guestForm    = regexp.MustCompile(`^(vm|container):[a-z0-9]+/[a-z0-9]+$`)
	externalName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`)
)

// GuestSystems are the operating systems of guests, each once and in the
// guests' order: the values start's guest_os takes, the first the default.
func GuestSystems(guests []string) []string {
	var out []string
	for _, g := range guests {
		_, platform, _ := strings.Cut(g, ":")
		system, _, _ := strings.Cut(platform, "/")
		if !slices.Contains(out, system) {
			out = append(out, system)
		}
	}
	return out
}

// RunsVM reports whether one of guests is a virtual machine, which makes
// their driver one that takes the shared VM settings.
func RunsVM(guests []string) bool {
	return slices.ContainsFunc(guests, func(g string) bool {
		return strings.HasPrefix(g, "vm:")
	})
}

// Check refuses a statement whose host, guests or external is not of the form
// a registry entry needs, since an entry is made from describe unchanged.
func (s *Statement) Check() error {
	if !hostForm.MatchString(s.Host) {
		return fmt.Errorf("host: %q is not a platform, <os>/<arch>", s.Host)
	}
	if len(s.Guests) == 0 {
		return errors.New("guests is empty: name each guest the driver runs, " +
			"as vm:linux/arm64")
	}
	if err := checkStated("guests", s.Guests, guestForm,
		"a guest written in full, <vm|container>:<os>/<arch>"); err != nil {
		return err
	}
	if s.External == nil {
		return nil
	}
	const nameForm = "a name of at most 64 letters, digits and . _ + -, and never a path"
	if err := checkStated("external.executables", s.External.Executables, externalName,
		nameForm); err != nil {
		return err
	}
	if err := checkStated("external.services", s.External.Services, externalName,
		nameForm); err != nil {
		return err
	}
	return checkInstructions(s.External.Instructions)
}

// checkStated refuses a list of the statement that is too long, or holds a
// value twice or one not of form, which want puts in words.
func checkStated(field string, values []string, form *regexp.Regexp, want string) error {
	if len(values) > maxStated {
		return fmt.Errorf("%s has %d values, more than %d", field, len(values), maxStated)
	}
	for i, v := range values {
		if !form.MatchString(v) {
			return fmt.Errorf("%s: %q is not %s", field, v, want)
		}
		if slices.Contains(values[:i], v) {
			return fmt.Errorf("%s: %q is given twice", field, v)
		}
	}
	return nil
}

// checkInstructions refuses an external.instructions that is set and is not
// an https URL with a host.
func checkInstructions(s string) error {
	if s == "" {
		return nil
	}
	if len(s) > maxInstructions {
		return fmt.Errorf("external.instructions has %d bytes, more than %d", len(s),
			maxInstructions)
	}
	u, err := url.Parse(s)
	// The prefix as well as the parse: a URL's scheme may be written in any
	// letter case, and the schema's pattern takes the lowercase one.
	if err != nil || u.Host == "" || !strings.HasPrefix(s, "https://") {
		return fmt.Errorf("external.instructions: %q is not an https URL", s)
	}
	return nil
}
