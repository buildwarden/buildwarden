package drivers

import (
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"slices"
	"strings"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/drivercmd"
	"github.com/buildwarden/buildwarden/internal/config"
)

// The rule that selects a driver (specs/driver-contract/v1.md, Selection). It
// reads what drivers state and what is on the host, both given to it, so that
// its tests cover every host from any host. It is applied once, before
// anything is made, and no failure moves it on to another driver.

// builtinPrefer is the preference list when none is configured. It is one
// list for every host: what a driver states does the work a list per host
// would.
var builtinPrefer = append([]string{"vz", "hyperv", "firecracker", "qemu"},
	RuntimeNames...)

// driverStatement is what a driver states of itself that selection reads.
type driverStatement struct {
	host     string // its platform, <os>/<arch>
	guests   []string
	versions []int
	external drivercmd.External
}

// hostFacts is what selection reads of the host.
type hostFacts struct {
	// Platform is warden's own, <os>/<arch>.
	Platform string
	// onPath reports whether a program is found on PATH.
	onPath func(program string) bool
	// registered reports whether a Windows service is registered, running or
	// not; an error is a service manager that could not be asked.
	registered func(service string) (bool, error)
}

// ThisHost is the facts of the host warden runs on. Tests replace it.
var ThisHost = func() hostFacts {
	return hostFacts{Platform: runtime.GOOS + "/" + runtime.GOARCH,
		onPath: func(program string) bool {
			_, err := exec.LookPath(program)
			return err == nil
		}, registered: serviceRegistered}
}

// misfit is why a driver does not fit: the reason, the fix when the driver was
// named, and what to install to have a driver of its name that fits, empty
// when that is not known.
type misfit struct{ reason, fix, install string }

// orName ends the fix of a named driver that another could stand in for.
const orName = ", or name another driver with --driver"

// fit checks a driver's statement against the guest asked for and the host.
// It returns nil when the driver fits, else the first thing that does not
// hold. The error is a host that could not be read, which is not a misfit:
// passing the driver over for it would be a fall-through on a failure.
func (s driverStatement) fit(guest config.GuestSpec, h hostFacts) (*misfit, error) {
	// A driver of another contract version may state its host and its guests
	// in a form this one cannot read; they are then left out, and the version
	// is the reason.
	if s.host != "" && s.host != h.Platform {
		return &misfit{fmt.Sprintf("runs on %s, not %s", s.host, h.Platform),
			"install the driver's file for " + h.Platform + orName, ""}, nil
	}
	if len(s.guests) > 0 && !slices.Contains(s.guests, guest.String()) {
		return &misfit{fmt.Sprintf("runs %s, not %s", strings.Join(s.guests, ", "), guest),
			"ask for a guest it runs with --guest" + orName, ""}, nil
	}
	if !slices.Contains(s.versions, ContractVersion) {
		return &misfit{s.otherVersions(),
			"update the driver, or warden, so they share a contract version", ""}, nil
	}
	missing, install, err := h.lacks(s.external)
	if err != nil {
		return nil, err
	}
	if len(missing) == 0 {
		return nil, nil
	}
	what := strings.Join(install, " and ")
	fix := "install " + what
	if url := s.external.Instructions; url != "" {
		url = driver.EscapeOutside(url)
		fix, what = "see "+url, what+" (see "+url+")"
	}
	return &misfit{strings.Join(missing, "; "), fix, what}, nil
}

// lacks is what of a driver's external the host does not have: a reason for
// each, and what to install for it.
func (h hostFacts) lacks(external drivercmd.External) (missing, install []string,
	err error) {
	for _, p := range external.Executables {
		if !h.onPath(p) {
			missing, install = append(missing, p+" is not on PATH"), append(install, p)
		}
	}
	for _, name := range external.Services {
		ok, err := h.registered(name)
		if err != nil {
			return nil, nil, fmt.Errorf("looking up the Windows service %s: %w",
				name, err)
		}
		if !ok {
			missing = append(missing, "the Windows service "+name+" is not registered")
			install = append(install, "the Windows service "+name)
		}
	}
	return missing, install, nil
}

// otherVersions is the reason of a driver that speaks none of warden's contract
// versions, the same wherever it is shown.
func (s driverStatement) otherVersions() string {
	var vs []string
	for _, v := range s.versions {
		vs = append(vs, fmt.Sprint(v))
	}
	return fmt.Sprintf("speaks driver contract %s, and warden speaks %d",
		strings.Join(vs, ", "), ContractVersion)
}

// The states of a candidate, as driver which --json gives them.
const (
	CandidateSelected      = "selected"
	CandidatePassedOver    = "passed-over"
	candidateNotConsidered = "not-considered"
)

// Candidate is one name of the preference list, or the named driver,
// and what became of it.
type Candidate struct {
	Name string `json:"name"`
	// Path and Found are where the lookup found it, empty when it did not.
	Path  string `json:"path"`
	Found string `json:"found"`
	State string `json:"state"`
	// Reason is why it was passed over, or what stopped the selection at it.
	Reason string `json:"reason"`
	// Version and Registry are of a driver that is only listed and would be
	// downloaded, and empty for every other.
	Version  string `json:"version"`
	Registry string `json:"registry"`
	// install is its misfit's, for the error when nothing fits. byNumber is the
	// command that installs a pre-release of it that would fit, and skipped the
	// files the lookup passed over, as its reason ends with them.
	install, byNumber, skipped string
}

// metDriver is what the lookup and describe of a name gave: the driver and
// its statement, or why it is absent.
type metDriver struct {
	sd     *Selected
	stated driverStatement
	absent string
	// skipped and byNumber are a candidate's.
	skipped, byNumber string
}

// pickDriver goes through names in order and returns the first driver that
// fits guest, or nil when none does, with what became of every name. meet
// looks one up and describes it; it is not called for a name after the
// selected one. An error of meet, a candidate that is there and broken, stops
// the selection there.
func pickDriver(names []string, guest config.GuestSpec, h hostFacts,
	meet func(name string) (*metDriver, error)) (*Selected, []Candidate, error) {
	cands := make([]Candidate, len(names))
	for i, n := range names {
		cands[i] = Candidate{Name: n, State: candidateNotConsidered}
	}
	for i, n := range names {
		c := &cands[i]
		met, err := meet(n)
		if err != nil {
			c.Reason = firstLine(err)
			return nil, cands, err
		}
		if met.absent != "" {
			c.State, c.Reason, c.skipped = CandidatePassedOver, met.absent, met.skipped
			continue
		}
		c.Path, c.Found = met.sd.Found.Path, met.sd.Found.Found
		why, err := met.stated.fit(guest, h)
		if err != nil {
			c.Reason = firstLine(err)
			return nil, cands, err
		}
		if why != nil {
			c.State, c.Reason, c.install = CandidatePassedOver, why.reason, why.install
			continue
		}
		c.State = CandidateSelected
		return met.sd, cands, nil
	}
	return nil, cands, nil
}

// meetDriver looks name up and describes it, for pickDriver. A name that is
// not found is absent; every other failure of the lookup or of describe is an
// error, but for a driver that speaks other contract versions only, which
// does not fit.
func meetDriver(name string, env LookupEnv) (*metDriver, error) {
	fd, err := findByName(name, env)
	if err != nil && fd != nil {
		skipped := passedOver(fd.Skipped)
		return &metDriver{absent: "not installed" + skipped, skipped: skipped}, nil
	}
	if err != nil {
		return nil, err
	}
	sd, err := DescribeFound(fd)
	var other *otherContractError
	if errors.As(err, &other) {
		return &metDriver{sd: &Selected{Found: fd}, stated: other.stated}, nil
	}
	if err != nil {
		return nil, err
	}
	return &metDriver{sd: sd, stated: sd.statement()}, nil
}
