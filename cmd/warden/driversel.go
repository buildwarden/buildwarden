package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/buildwarden/buildwarden/driver"
)

// selectedDriver is the driver an invocation runs: a binary reached through the
// exec transport, or one that can be installed: one of bin and offer is set.
type selectedDriver struct {
	found *foundDriver
	bin   *execDriver
	// offer is a driver that is not installed and that a registry lists. It can
	// be stated and installed (driverChoice.ready), and nothing else.
	offer *driverOffer
	// fetched is where this command downloaded it from, nil when it was there.
	fetched *installedFrom
	// guest is the guest a build of it runs, set once it is known to fit.
	// guestSource says who asked for it.
	guest       guestSpec
	guestSource string
}

func (s *selectedDriver) name() string { return s.found.Name }

// lists reports whether the driver lists command.
func (s *selectedDriver) lists(command string) bool {
	return s.bin.desc.lists(command)
}

// caps is what the driver's describe reports under capabilities, and its guests.
func (s *selectedDriver) caps() capabilities {
	return s.bin.desc.caps()
}

// statement is what the driver states: its describe's, or for one that is only
// listed its entry's.
func (s *selectedDriver) statement() driverStatement {
	if s.offer != nil {
		return s.offer.statement()
	}
	return s.bin.desc.statement()
}

// The guest's and the driver's sources, as the selection line and driver
// which say them, beside the flags' and the variables' own names.
const (
	guestMachinesOwn   = "this machine's own"
	guestDriversFirst  = "the driver's first"
	driverFirstThatFit = "first that fits"
)

// driverChoice is the driver a command runs and how it was selected.
type driverChoice struct {
	// sd is the driver, nil when none was selected.
	sd *selectedDriver
	// named: it was named, by driverSource. Otherwise the preference list
	// gave it.
	named        bool
	driverSource string
	// namedAs is the selection that named it, and version the version asked for
	// with it, empty for none.
	namedAs selection
	version string
	// guest is the guest a build runs. For a named driver it is set by
	// requireFit, since only a build asks for one.
	guest       guestSpec
	guestSource string
	// candidates are the names considered and what became of each.
	candidates []driverCandidate
	// unread: none was selected, and no registry was asked for one. barred is
	// why, empty for a command that never asks, and sudoer the user under sudo.
	unread         bool
	barred, sudoer string
	// said: ready has given the selection line, and what of the report before it.
	said, saidAll bool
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
	if cfg.Drivers.EnvPrefer == "" {
		if err := checkGuestTables(cfg); err != nil {
			return nil, err
		}
	}
	list, place := cfg.Drivers.Prefer, "[drivers] prefer"
	if g := cfg.Drivers.Guest[system]; g.Prefer != nil {
		list, place = g.Prefer, "[drivers.guest."+system+"] prefer"
	}
	place += " in " + driver.EscapeOutside(cfg.File)
	example := `prefer = ["qemu", "podman"]`
	if cfg.Drivers.EnvPrefer != "" {
		list, place = strings.Split(cfg.Drivers.EnvPrefer, ","), envDriverPrefer
		example = envDriverPrefer + "=qemu,podman"
	}
	if list == nil {
		return builtinPrefer, nil
	}
	fix := "name drivers in the order to try them, as " + example
	if len(list) == 0 {
		return nil, driver.Fixable(fix, "%s is empty", place)
	}
	for i, n := range list {
		if n == oldContainer {
			return nil, &retiredDriverError{place: place, list: true}
		}
		if !driverNameRE.MatchString(n) || checkDriverName(n) != nil {
			return nil, driver.Fixable(fix, "%s: %q is not a driver's name", place, n)
		}
		if slices.Contains(list[:i], n) {
			return nil, driver.Fixable(fix, "%s: %q is given twice", place, n)
		}
	}
	return list, nil
}

// checkGuestTables refuses a [drivers.guest.<system>] whose name no guest's
// system can have, as Windows or linux/amd64, which would never be read.
func checkGuestTables(cfg *Config) error {
	for _, system := range slices.Sorted(maps.Keys(cfg.Drivers.Guest)) {
		if !guestSystemForm.MatchString(system) {
			return driver.Fixable("name the table by a guest's system alone, "+
				"in lower case, as [drivers.guest.windows]",
				"[drivers.guest] in %s: %q is not a guest's system",
				driver.EscapeOutside(cfg.File), system)
		}
	}
	return nil
}

// chooseDriver selects the driver cfg asks for (DRV-6, DRV-11, DRV-38): the
// named one, or the first of the preference list that fits the guest, among the
// installed drivers and then, for a command of reach r that may ask, among those
// a registry lists. What needs no driver to be refused is refused first. The
// choice is returned with an error too, holding what was found before it.
func chooseDriver(cfg *Config, r reach) (*driverChoice, error) {
	c := &driverChoice{driverSource: driverFirstThatFit}
	if err := checkDriverKeys(cfg); err != nil {
		return c, err
	}
	if _, err := installSettingOf(cfg); err != nil {
		return c, err
	}
	if sel, ok := namedDriver(cfg); ok {
		return chooseNamed(cfg, sel, r)
	}
	host := thisHost()
	guest, src, err := askedGuest(cfg, platformArch(host.platform))
	if err != nil {
		return c, err
	}
	if src == "" {
		guest, src = statedGuest(kindVM+":"+host.platform), guestMachinesOwn
	}
	c.guest, c.guestSource = guest, src
	names, err := preferenceList(cfg, guest.os)
	if err != nil {
		return c, err
	}
	env, err := hostLookupEnv()
	if err != nil {
		return c, err
	}
	c.sd, c.candidates, err = pickDriver(names, guest, host,
		func(name string) (*metDriver, error) { return meetDriver(name, env) })
	if err != nil {
		return c, err
	}
	if c.sd == nil {
		a, err := newAsker(cfg, r)
		if err != nil {
			return c, err
		}
		defer a.stop()
		if a.asks() {
			return c, c.pickOffer(a, host)
		}
		c.unread, c.barred, c.sudoer = true, a.barred, a.sudoer
		return c, errNoneFits
	}
	c.sd.guest, c.sd.guestSource = guest, src
	c.sd.bin.teardown = cfg.Build.teardown()
	return c, nil
}

// chooseNamed is chooseDriver for the driver sel names. No other driver is tried.
func chooseNamed(cfg *Config, sel selection, r reach) (*driverChoice, error) {
	c := &driverChoice{named: true, driverSource: sel.source, namedAs: sel,
		candidates: []driverCandidate{{Name: sel.value, State: candidatePassedOver}}}
	if sel.source == sourceConfig {
		c.driverSource = "[runtime] driver"
	}
	sel, err := sel.split()
	if err != nil {
		return c, c.refuse(err)
	}
	c.namedAs, c.version, c.candidates[0].Name = sel, sel.version, sel.value
	if r == reachInstall {
		if err := checkOldSettings(cfg, sel.value); err != nil {
			return c, c.refuse(err)
		}
	}
	sd, err := findNamed(cfg, sel)
	var none *notInstalledError
	if errors.As(err, &none) {
		sd, err = offerNamed(cfg, sel, r, none)
	}
	if sd != nil {
		c.candidates[0] = driverCandidate{Name: sd.name(), Path: sd.found.Path,
			Found: sd.found.Found, State: candidateSelected}
		if o := sd.offer; o != nil {
			c.candidates[0].Version = o.entry.Version
			c.candidates[0].Registry = o.reg.String()
		}
	}
	if err != nil {
		return c, c.refuse(err)
	}
	c.sd = sd
	return c, nil
}

// offerNamed is the entry of a named driver that is not installed, or for a
// command that asks no registry the error that says so.
func offerNamed(cfg *Config, sel selection, r reach, none *notInstalledError) (
	*selectedDriver, error) {
	a, err := newAsker(cfg, r)
	if err != nil {
		return nil, err
	}
	defer a.stop()
	if !a.asks() {
		return nil, a.missing(none)
	}
	o, err := a.named(driverRequest{sel.value, sel.version})
	if err != nil {
		return nil, a.ended(driver.Fixable(fixOf(err), "driver %q is not installed: %v",
			sel.value, err))
	}
	return offered(sel.value, o), nil
}

// firstLine is err's first line, for a table and a JSON string: the whole
// error follows them.
func firstLine(err error) string {
	line, _, _ := strings.Cut(err.Error(), "\n")
	return line
}

// findNamed finds the driver sel names and runs its describe once. With an error
// of describe, or a version that is not the one asked for, it returns where the
// driver was found, and nothing else of it.
func findNamed(cfg *Config, sel selection) (*selectedDriver, error) {
	env, err := hostLookupEnv()
	if err != nil {
		return nil, err
	}
	fd, err := findDriver(sel, env)
	if err != nil {
		return nil, err
	}
	sd, err := describeFound(fd)
	if err != nil {
		return &selectedDriver{found: fd}, err
	}
	if sel.version != "" && sd.bin.desc.Version != sel.version {
		return &selectedDriver{found: fd}, otherVersion(sel, sd)
	}
	sd.bin.teardown = cfg.Build.teardown()
	return sd, nil
}

// describeFound is the driver the lookup found, described.
func describeFound(fd *foundDriver) (*selectedDriver, error) {
	bin, err := describeDriver(fd, time.After)
	if err != nil {
		return nil, err
	}
	return &selectedDriver{found: fd, bin: bin}, nil
}

// chooser selects the driver of one invocation: for the scan of the command line,
// which needs the driver's flags, and then for the command, which takes the scan's
// choice when it was made from the same configuration.
type chooser struct {
	// choice is the selection the scan made, choiceErr why it gave no driver,
	// and key what it was made from; choice is nil when none was made.
	choice    *driverChoice
	choiceErr error
	key       string
	// reach is how far the scan went for a driver that is not installed.
	reach reach
	// announced: the config line is said, before a download or by the command.
	announced bool
}

// announce says which config file is read, once.
func (s *chooser) announce(cfg *Config) {
	if !s.announced {
		log.Info(configLine(cfg))
		s.announced = true
	}
}

// scan makes the choice of the scan of the command line.
func (s *chooser) scan(cfg *Config, r reach) error {
	s.key, s.reach = choiceKey(cfg), r
	s.choice, s.choiceErr = chooseDriver(cfg, r)
	return s.choiceErr
}

// ready readies the scan's choice, of a build or of another command.
func (s *chooser) ready(cfg *Config, build bool) error {
	s.choiceErr = s.choice.ready(cfg, build, s.announce)
	return s.choiceErr
}

// notInstalled refuses the scan's choice where its driver is only listed.
func (s *chooser) notInstalled(cfg *Config) error {
	if s.choice.sd.offer != nil {
		s.choiceErr = s.choice.notInstalledDoctor(cfg)
	}
	return s.choiceErr
}

// selectDriver selects the driver for a command that is not a build, of reach r,
// and installs it for one that installs.
func (s *chooser) selectDriver(cfg *Config, r reach) (*driverChoice, error) {
	c, err := s.chosen(cfg, r)
	if err == nil && r == reachInstall {
		err = c.ready(cfg, false, s.announce)
	}
	return c, c.explain(err, sourceGuestEnv)
}

// chosen is chooseDriver, or the scan's choice, when it was made from the same
// configuration. A failure of a scan of another reach is not the command's: it
// may go further.
func (s *chooser) chosen(cfg *Config, r reach) (*driverChoice, error) {
	if s.choice != nil && s.key == choiceKey(cfg) && (s.choiceErr == nil || s.reach == r) {
		return s.choice, s.choiceErr
	}
	return chooseDriver(cfg, r)
}

// choiceKey is what of cfg a choice is made from.
func choiceKey(cfg *Config) string {
	return fmt.Sprintf("%q %q %q", fmt.Sprint(cfg.Runtime), fmt.Sprint(cfg.Drivers),
		cfg.File)
}

// selectForBuild is selectDriver for a build or a shell, or for driver which,
// which says what they would do: a named driver has to fit.
func (s *chooser) selectForBuild(cfg *Config, r reach) (*driverChoice, error) {
	c, err := s.chosen(cfg, r)
	if err == nil && r == reachInstall {
		err = c.ready(cfg, true, s.announce)
	}
	switch {
	case err != nil && c.named:
		return c, c.refuseNamed(cfg, thisHost(), err)
	case err != nil:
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
	if err := c.fitNamed(cfg, host, sd.statement()); err != nil {
		return err
	}
	sd.guest, sd.guestSource = c.guest, c.guestSource
	return nil
}

// refuseNamed is the error of a build of a named driver that the lookup or
// describe gave no usable driver for, by err. The guest asked for is resolved
// first, so that driver which has it. A driver that speaks other contract
// versions only goes through the same rule as one that does not fit, whose
// first reason may be its host or its guests (DRV-5).
func (c *driverChoice) refuseNamed(cfg *Config, host hostFacts, err error) error {
	var other *otherContractError
	if errors.As(err, &other) {
		return c.fitNamed(cfg, host, other.stated)
	}
	if gerr := c.resolveGuest(cfg, host, nil); gerr != nil {
		return c.refuse(gerr)
	}
	return err
}

// fitNamed applies the rule to what the named driver states. A choice that is
// refused holds no driver, and the reason.
func (c *driverChoice) fitNamed(cfg *Config, host hostFacts, stated driverStatement) error {
	if err := c.resolveGuest(cfg, host, stated.guests); err != nil {
		return c.refuse(err)
	}
	why, err := stated.fit(c.guest, host)
	if err != nil {
		return c.refuse(err)
	}
	if why != nil {
		err := c.refuse(driver.Fixable(why.fix, "driver %q: %s", c.candidates[0].Name,
			why.reason))
		c.candidates[0].Reason = why.reason
		return err
	}
	return nil
}

// refuse leaves the choice with no driver, for err, which it returns.
func (c *driverChoice) refuse(err error) error {
	c.sd = nil
	k := &c.candidates[max(0, slices.IndexFunc(c.candidates, func(k driverCandidate) bool {
		return k.State == candidateSelected
	}))]
	k.State, k.Reason = candidatePassedOver, firstLine(err)
	return err
}

// resolveGuest sets the guest a build of a named driver runs: the one asked
// for, else the first of stated, the guests the driver states. With neither
// it stays empty, and so does its source.
func (c *driverChoice) resolveGuest(cfg *Config, host hostFacts, stated []string) error {
	guest, src, err := askedGuest(cfg, platformArch(host.platform))
	if err != nil {
		return err
	}
	if src == "" && len(stated) > 0 {
		guest, src = statedGuest(stated[0]), guestDriversFirst
	}
	c.guest, c.guestSource = guest, src
	return nil
}

// errNoneFits is a list with no driver that fits, which explain words.
var errNoneFits = errors.New("no driver fits")

// explain is err, or for errNoneFits every candidate with its reason and the
// fix, which names what to install where that is known. guestBy is how the
// command takes a guest: --guest, or WARDEN_GUEST for one that has no such flag.
func (c *driverChoice) explain(err error, guestBy string) error {
	var retired *retiredDriverError
	if errors.As(err, &retired) {
		return retired.fixable(guestBy)
	}
	if !errors.Is(err, errNoneFits) {
		return err
	}
	msg := fmt.Sprintf("no driver fits %s (%s)", c.guest, c.guestSource)
	if c.unread {
		msg = "no installed driver" + strings.TrimPrefix(msg, "no driver")
	}
	if c.barred != "" {
		msg += ", and " + c.barred
	}
	msg += ":"
	installs := c.runtimeInstall()
	byNumber := ""
	for _, k := range c.candidates {
		msg += "\n  " + k.Name + ": " + k.Reason
		if k.install != "" {
			installs = append(installs, k.install)
		}
		if k.byNumber != "" {
			byNumber += "`" + k.byNumber + "`, or "
		}
	}
	if fix := c.barredFix(); fix != "" {
		return driver.Fixable(fix, "%s", msg)
	}
	what := "what one of them lacks"
	if len(installs) > 0 {
		what = strings.Join(installs, ", or ")
	}
	fix := byNumber + "install " + what + ", ask for another guest with " + guestBy +
		", or name a driver with --driver"
	// A user who asked for a Linux VM may do with a Linux container, which on
	// some hosts, as x86-64 Windows, is all there is.
	linuxVM := c.guest.kind == kindVM && c.guest.os == "linux"
	if (c.guestSource == guestMachinesOwn || linuxVM) && guestBy == sourceGuestFlag {
		fix += "; a container build is --guest container:linux"
	}
	return driver.Fixable(fix, "%s", msg)
}

// barredFix is the fix where the setting or sudo kept warden from asking a
// registry: what to run so that a driver is installed. It is "" when nothing did,
// or when warden knows no driver of the list that runs the guest here.
func (c *driverChoice) barredFix() string {
	if c.sudoer != "" {
		return "`warden driver which`, without sudo, says which to install"
	}
	if c.barred == "" {
		return ""
	}
	name := c.installHint(thisHost())
	if name == "" {
		return ""
	}
	return "`warden driver install " + name + "`, which runs " + c.guest.String()
}

// linuxContainer says whether the guest is one the container drivers run on h.
// There is none of them for Windows on Arm.
func (c *driverChoice) linuxContainer(h hostFacts) bool {
	return c.guest.kind == kindContainer && c.guest.os == "linux" &&
		h.platform != "windows/arm64"
}

// runtimeInstall is what to install for a Linux container where a driver of the
// three runtimes is not installed and no registry's entry said more, or nil. The
// three are one file for the runtime someone has, so they are named together, once.
func (c *driverChoice) runtimeInstall() []string {
	var files []string
	for _, k := range c.candidates {
		if c.linuxContainer(thisHost()) && k.Path == "" && k.install == "" &&
			contains(runtimeDrivers, k.Name) {
			files = append(files, driverPrefix+k.Name)
		}
	}
	if files == nil {
		return nil
	}
	return []string{"the driver of the runtime you have: " + driver.OrList(files) + " (" +
		runtimeDriversURL + ")"}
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
		if verbose && !c.saidAll && k.State == candidatePassedOver {
			say("passed over " + k.Name + ": " + k.Reason)
		}
	}
	if !c.said {
		say(c.line())
	}
	// ready reports before a download, and the command after it: once is enough.
	c.said, c.saidAll = true, c.saidAll || verbose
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
	// InstalledFrom is on the build that downloaded the driver alone.
	InstalledFrom *installedFrom `json:"installed_from,omitempty"`
}

// newDriverJSON is the driver.json of a build of s.
func newDriverJSON(s *selectedDriver) (*driverJSON, error) {
	dj := &driverJSON{Name: s.name(), Version: s.bin.desc.Version, Contract: s.bin.contract,
		Path: s.found.Path, Found: s.found.Found,
		Shadowed: append([]driverCopy{}, s.found.Shadowed...), InstalledFrom: s.fetched}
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
