package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/buildwarden/buildwarden/driver"
)

// selectedDriver is the driver an invocation runs: linked into warden, or a
// binary reached through the exec transport. Exactly one of linked and bin
// is set.
type selectedDriver struct {
	found  *foundDriver
	linked *linkedDriver
	bin    *execDriver
	// guest is the guest a build of it runs, set once it is known to fit.
	guest guestSpec
}

func (s *selectedDriver) name() string { return s.found.Name }

// lists reports whether the driver lists command.
func (s *selectedDriver) lists(command string) bool {
	if s.bin != nil {
		return s.bin.desc.lists(command)
	}
	return slices.Contains(s.linked.Commands, command)
}

// caps is what the driver's describe reports under capabilities, and its guests.
func (s *selectedDriver) caps() capabilities {
	if s.bin != nil {
		return s.bin.desc.caps()
	}
	return s.linked.Capabilities
}

// statement is what the driver states: its describe's, or for a linked driver
// its row's guests and warden's own table of what it needs.
func (s *selectedDriver) statement() driverStatement {
	if s.bin != nil {
		return s.bin.desc.statement()
	}
	return linkedStatement(s.name(), runtime.GOOS+"/"+runtime.GOARCH)
}

// The guest's and the driver's sources, as the selection line and driver
// which say them, beside the flags' and the variables' own names.
const (
	sourceGuestFlag    = "--guest"
	sourceGuestEnv     = "WARDEN_GUEST"
	sourceGuestConfig  = "[runtime] guest"
	guestMachinesOwn   = "this machine's own"
	guestDriversFirst  = "the driver's first"
	driverFirstThatFit = "first that fits"
	envDriverPrefer    = "WARDEN_DRIVER_PREFER"
)

// driverChoice is the driver a command runs and how it was selected.
type driverChoice struct {
	// sd is the driver, nil when none was selected.
	sd *selectedDriver
	// named: it was named, by driverSource. Otherwise the preference list
	// gave it.
	named        bool
	driverSource string
	// guest is the guest a build runs. For a named driver it is set by
	// requireFit, since only a build asks for one.
	guest       guestSpec
	guestSource string
	// candidates are the names considered and what became of each.
	candidates []driverCandidate
}

// namedDriver is the driver cfg's sources name, by --driver, else
// WARDEN_DRIVER, else [runtime] driver; false when none does (DRV-11).
func namedDriver(cfg *Config) (selection, bool) {
	if cfg.Runtime.Driver == "" {
		return selection{}, false
	}
	src := cfg.Runtime.DriverSource
	if src == "" {
		src = sourceConfig
	}
	return selection{value: cfg.Runtime.Driver, source: src, file: cfg.File}, true
}

// askedGuest is the guest cfg's sources ask for, by --guest, else
// WARDEN_GUEST, else [runtime] guest, and which; the source is empty when
// none does.
func askedGuest(cfg *Config, arch string) (guestSpec, string, error) {
	src := cfg.Runtime.GuestSource
	if src == "" && cfg.Runtime.Guest == "" {
		return guestSpec{}, "", nil
	}
	place := src
	if src == "" {
		src = sourceGuestConfig
		place = src + " in " + driver.EscapeOutside(cfg.File)
	}
	g, err := parseGuest(cfg.Runtime.Guest, place, arch)
	return g, src, err
}

// preferenceList is the names a driver for a guest of system is selected
// from, in order: WARDEN_DRIVER_PREFER's, else [drivers.guest.<system>]
// prefer, else [drivers] prefer, else the built-in list. Each replaces the
// ones after it whole.
func preferenceList(cfg *Config, system string) ([]string, error) {
	list, place := cfg.Drivers.Prefer, "[drivers] prefer"
	if g := cfg.Drivers.Guest[system]; g.Prefer != nil {
		list, place = g.Prefer, "[drivers.guest."+system+"] prefer"
	}
	place += " in " + driver.EscapeOutside(cfg.File)
	example := `prefer = ["qemu", "container"]`
	if cfg.Drivers.EnvPrefer != "" {
		list, place = strings.Split(cfg.Drivers.EnvPrefer, ","), envDriverPrefer
		example = envDriverPrefer + "=qemu,container"
	}
	if list == nil {
		return builtinPrefer, nil
	}
	fix := "name drivers in the order to try them, as " + example
	if len(list) == 0 {
		return nil, driver.Fixable(fix, "%s is empty", place)
	}
	for i, n := range list {
		if !driverNameRE.MatchString(n) || checkDriverName(n) != nil {
			return nil, driver.Fixable(fix, "%s: %q is not a driver's name", place, n)
		}
		if slices.Contains(list[:i], n) {
			return nil, driver.Fixable(fix, "%s: %q is given twice", place, n)
		}
	}
	return list, nil
}

// chooseDriver selects the driver cfg asks for (DRV-6, DRV-11, DRV-38): the
// named one, looked up and described, or the first of the preference list
// that fits the guest. The choice is returned with an error too, holding what
// was found before it.
func chooseDriver(cfg *Config) (*driverChoice, error) {
	if sel, ok := namedDriver(cfg); ok {
		c := &driverChoice{named: true, driverSource: sel.source,
			candidates: []driverCandidate{
				{Name: sel.value, State: candidatePassedOver}}}
		if sel.source == sourceConfig {
			c.driverSource = "[runtime] driver"
		}
		sd, err := findNamed(cfg)
		if err != nil {
			c.candidates[0].Reason = firstLine(err)
			return c, err
		}
		c.sd = sd
		c.candidates[0] = driverCandidate{Name: sd.name(), Path: sd.found.Path,
			Found: sd.found.Found, State: candidateSelected}
		return c, nil
	}
	host := thisHost()
	guest, src, err := askedGuest(cfg, platformArch(host.platform))
	if err != nil {
		return &driverChoice{driverSource: driverFirstThatFit}, err
	}
	if src == "" {
		guest, src = statedGuest(kindVM+":"+host.platform), guestMachinesOwn
	}
	c := &driverChoice{driverSource: driverFirstThatFit, guest: guest, guestSource: src}
	names, err := preferenceList(cfg, guest.os)
	if err != nil {
		return c, err
	}
	env := hostLookupEnv()
	c.sd, c.candidates, err = pickDriver(names, guest, host,
		func(name string) (*metDriver, error) { return meetDriver(name, env) })
	if err != nil {
		return c, err
	}
	if c.sd == nil {
		return c, errNoneFits
	}
	c.sd.guest = guest
	if c.sd.bin != nil {
		c.sd.bin.teardown = cfg.Build.teardown()
	}
	return c, nil
}

// firstLine is err's first line, for a table and a JSON string: the whole
// error follows them.
func firstLine(err error) string {
	line, _, _ := strings.Cut(err.Error(), "\n")
	return line
}

// findNamed finds the driver cfg names and, for a binary, runs its describe
// once.
func findNamed(cfg *Config) (*selectedDriver, error) {
	sel, _ := namedDriver(cfg)
	fd, err := findDriver(sel, hostLookupEnv())
	if err != nil {
		return nil, err
	}
	sd, err := describeFound(fd)
	if err != nil {
		return nil, err
	}
	if sd.bin != nil {
		sd.bin.teardown = cfg.Build.teardown()
	}
	return sd, nil
}

// describeFound is the driver the lookup found: a binary, described, or the
// linked one.
func describeFound(fd *foundDriver) (*selectedDriver, error) {
	if fd.Linked {
		return &selectedDriver{found: fd, linked: linkedDrivers[fd.Name]}, nil
	}
	bin, err := describeDriver(fd, time.After)
	if err != nil {
		return nil, err
	}
	return &selectedDriver{found: fd, bin: bin}, nil
}

// selectDriver selects the driver for a command that is not a build.
func selectDriver(cfg *Config) (*driverChoice, error) {
	c, err := chosenDriver(cfg)
	return c, c.explain(err, sourceGuestEnv)
}

// chosenDriver is chooseDriver, or the choice the scan of the command line
// made, when it was made from the same configuration.
func chosenDriver(cfg *Config) (*driverChoice, error) {
	if st := driverFlags; st.choice != nil && st.key == choiceKey(cfg) {
		return st.choice, st.choiceErr
	}
	return chooseDriver(cfg)
}

// choiceKey is what of cfg a choice is made from.
func choiceKey(cfg *Config) string {
	return fmt.Sprintf("%q %q %q", fmt.Sprint(cfg.Runtime), fmt.Sprint(cfg.Drivers),
		cfg.File)
}

// selectForBuild is selectDriver for a build or a shell, which a named driver
// has to fit.
func selectForBuild(cfg *Config) (*driverChoice, error) {
	c, err := chosenDriver(cfg)
	if err != nil {
		return c, c.explain(err, sourceGuestFlag)
	}
	return c, c.requireFit(cfg, thisHost())
}

// requireFit holds a named driver to the guest asked for, or its first when
// none is, and to the host. No other driver is tried. A driver the preference
// list gave fits already.
func (c *driverChoice) requireFit(cfg *Config, host hostFacts) error {
	if !c.named {
		return nil
	}
	sd := c.sd
	// A choice that is refused holds no driver, and the reason.
	refuse := func(reason string, err error) error {
		c.sd = nil
		c.candidates = []driverCandidate{{Name: sd.name(), Path: sd.found.Path,
			Found: sd.found.Found, State: candidatePassedOver, Reason: reason}}
		return err
	}
	guest, src, err := askedGuest(cfg, platformArch(host.platform))
	if err != nil {
		return refuse(firstLine(err), err)
	}
	stated := sd.statement()
	if src == "" {
		guest, src = statedGuest(stated.guests[0]), guestDriversFirst
	}
	c.guest, c.guestSource = guest, src
	why, err := stated.fit(guest, host)
	if err != nil {
		return refuse(firstLine(err), err)
	}
	if why != nil {
		return refuse(why.reason, driver.Fixable(why.fix, "driver %q: %s", sd.name(),
			why.reason))
	}
	sd.guest = guest
	return nil
}

// errNoneFits is a list with no driver that fits, which explain words.
var errNoneFits = errors.New("no driver fits")

// explain is err, or for errNoneFits every candidate with its reason and the
// fix. guestBy is how the command takes a guest: --guest, or WARDEN_GUEST for
// one that has no such flag.
func (c *driverChoice) explain(err error, guestBy string) error {
	if !errors.Is(err, errNoneFits) {
		return err
	}
	msg := fmt.Sprintf("no driver fits %s (%s):", c.guest, c.guestSource)
	for _, k := range c.candidates {
		msg += "\n  " + k.Name + ": " + k.Reason
	}
	fix := "install what one of them lacks, ask for another guest with " + guestBy +
		", or name a driver with --driver"
	if c.guestSource == guestMachinesOwn && guestBy == sourceGuestFlag {
		fix += "; a container build is --guest container:linux"
	}
	return driver.Fixable(fix, "%s", msg)
}

// line is the selection line: the driver, the guest, and where each came
// from.
func (c *driverChoice) line() string {
	name := "none"
	if c.sd != nil {
		name = c.sd.name()
	}
	return fmt.Sprintf("driver: %s for %s (driver: %s; guest: %s)", name, c.guest,
		c.driverSource, c.guestSource)
}

// report gives say the selection line and, with verbose, a line before it for
// each candidate passed over.
func (c *driverChoice) report(verbose bool, say func(string)) {
	for _, k := range c.candidates {
		if verbose && k.State == candidatePassedOver {
			say("passed over " + k.Name + ": " + k.Reason)
		}
	}
	say(c.line())
}

// reportUnnamed is report for a command that is not a build: it runs a named
// driver whatever the guest, and has nothing to say of one.
func (c *driverChoice) reportUnnamed(verbose bool, say func(string)) {
	if !c.named {
		c.report(verbose, say)
	}
}

// driverJSON is <output>/driver.json: which driver ran a build, where it was
// found, and the copies its lookup passed over. It is unsigned and not part
// of the ledger.
type driverJSON struct {
	Name     string       `json:"name"`
	Version  string       `json:"version"`
	Contract int          `json:"contract"`
	Path     string       `json:"path"`
	SHA256   string       `json:"sha256"`
	Found    string       `json:"found"`
	Shadowed []driverCopy `json:"shadowed"`
}

// newDriverJSON is the driver.json of a build of s; for a linked driver the
// path and digest are warden's own.
func newDriverJSON(s *selectedDriver) (*driverJSON, error) {
	dj := &driverJSON{Name: s.name(), Version: version, Contract: contractVersion,
		Path: s.found.Path, Found: s.found.Found,
		Shadowed: append([]driverCopy{}, s.found.Shadowed...)}
	if s.bin != nil {
		dj.Version, dj.Contract = s.bin.desc.Version, s.bin.contract
	}
	sum, err := fileSHA256(s.found.Path)
	if err != nil {
		return nil, fmt.Errorf("the digest of driver %s: %w",
			driver.EscapeOutside(s.found.Path), err)
	}
	dj.SHA256 = sum
	return dj, nil
}

// write writes driver.json into the output directory dir.
func (dj *driverJSON) write(dir string) error {
	data, err := json.MarshalIndent(dj, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "driver.json"), append(data, '\n'), 0o644)
}

// fileSHA256 is the hex SHA-256 digest of the file at path.
func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
