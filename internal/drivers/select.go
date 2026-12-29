package drivers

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
	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/console"
)

// Selected is the driver an invocation runs: a binary reached through the
// exec transport, or one that can be installed: one of bin and offer is set.
type Selected struct {
	Found *Found
	Bin   *Exec
	// Offer is a driver that is not installed and that a registry lists. It can
	// be stated and installed (Choice.ready), and nothing else.
	Offer *driverOffer
	// fetched is where this command downloaded it from, nil when it was there.
	fetched *InstalledFrom
	// Guest is the guest a build of it runs, set once it is known to fit.
	// GuestSource says who asked for it.
	Guest       config.GuestSpec
	GuestSource string
}

// Name is the driver's name, as the lookup found it.
func (s *Selected) Name() string { return s.Found.Name }

// Lists reports whether the driver lists command.
func (s *Selected) Lists(command string) bool {
	return s.Bin.Desc.Lists(command)
}

// Caps is what the driver's describe reports under capabilities, and its guests.
func (s *Selected) Caps() Capabilities {
	return s.Bin.Desc.Caps()
}

// statement is what the driver states: its describe's, or for one that is only
// listed its entry's.
func (s *Selected) statement() driverStatement {
	if s.Offer != nil {
		return s.Offer.statement()
	}
	return s.Bin.Desc.statement()
}

// The guest's and the driver's sources, as the selection line and driver
// which say them, beside the flags' and the variables' own names.
const (
	guestMachinesOwn   = "this machine's own"
	guestDriversFirst  = "the driver's first"
	driverFirstThatFit = "first that fits"
)

// Choice is the driver a command runs and how it was selected.
type Choice struct {
	// Driver is the driver, nil when none was selected.
	Driver *Selected
	// Named: it was named, by DriverSource. Otherwise the preference list
	// gave it.
	Named        bool
	DriverSource string
	// namedAs is the selection that named it, and version the version asked for
	// with it, empty for none.
	namedAs Selection
	version string
	// Guest is the guest a build runs. For a named driver it is set by
	// RequireFit, since only a build asks for one.
	Guest       config.GuestSpec
	GuestSource string
	// Candidates are the names considered and what became of each.
	Candidates []Candidate
	// unread: none was selected, and no registry was asked for one. barred is
	// why, empty for a command that never asks, and sudoer the user under sudo.
	unread         bool
	barred, sudoer string
	// said: ready has given the selection line, and what of the report before it.
	said, saidAll bool
}

// Named is the driver cfg's sources name, by --driver, else
// WARDEN_DRIVER, else [runtime] driver; false when none does (DRV-11).
func Named(cfg *config.Config) (Selection, bool) {
	if cfg.Runtime.Driver == "" {
		return Selection{}, false
	}
	src := cfg.Runtime.DriverSource
	if src == "" {
		src = config.SourceFile
	}
	return Selection{Value: cfg.Runtime.Driver, Source: src, file: cfg.File}, true
}

// AskedGuest is the guest cfg's sources ask for, by --guest, else
// WARDEN_GUEST, else [runtime] guest, and which; the source is empty when
// none does.
func AskedGuest(cfg *config.Config, arch string) (config.GuestSpec, string, error) {
	src := cfg.Runtime.GuestSource
	if src == "" && cfg.Runtime.Guest == "" {
		return config.GuestSpec{}, "", nil
	}
	place := src
	if src == "" {
		src = config.SourceGuestConfig
		place = src + " in " + driver.EscapeOutside(cfg.File)
	}
	g, err := config.ParseGuest(cfg.Runtime.Guest, place, arch)
	return g, src, err
}

// preferenceList is the names a driver for a guest of system is selected
// from, in order: WARDEN_DRIVER_PREFER's, else [drivers.guest.<system>]
// prefer, else [drivers] prefer, else the built-in list. Each replaces the
// ones after it whole.
func preferenceList(cfg *config.Config, system string) ([]string, error) {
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
	example := fmt.Sprintf("prefer = [%q, %q]", config.ExampleDriver,
		config.ExampleRuntimeDriver)
	if cfg.Drivers.EnvPrefer != "" {
		list, place = strings.Split(cfg.Drivers.EnvPrefer, ","), config.EnvDriverPrefer
		example = config.EnvDriverPrefer + "=" + config.ExampleDriver + "," +
			config.ExampleRuntimeDriver
	}
	if list == nil {
		return config.DefaultPrefer, nil
	}
	fix := "name drivers in the order to try them, as " + example
	if len(list) == 0 {
		return nil, driver.Fixable(fix, "%s is empty", place)
	}
	for i, n := range list {
		if n == OldContainer {
			return nil, &RetiredError{place: place, list: true}
		}
		if !NameRE.MatchString(n) || CheckName(n) != nil {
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
func checkGuestTables(cfg *config.Config) error {
	for _, system := range slices.Sorted(maps.Keys(cfg.Drivers.Guest)) {
		if !config.GuestSystemForm.MatchString(system) {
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
func chooseDriver(cfg *config.Config, r Reach) (*Choice, error) {
	c := &Choice{DriverSource: driverFirstThatFit}
	if err := CheckKeys(cfg); err != nil {
		return c, err
	}
	if _, err := InstallSettingOf(cfg); err != nil {
		return c, err
	}
	if sel, ok := Named(cfg); ok {
		return chooseNamed(cfg, sel, r)
	}
	host := ThisHost()
	guest, src, err := AskedGuest(cfg, config.PlatformArch(host.Platform))
	if err != nil {
		return c, err
	}
	if src == "" {
		guest, src = config.StatedGuest(config.KindVM+":"+host.Platform), guestMachinesOwn
	}
	c.Guest, c.GuestSource = guest, src
	names, err := preferenceList(cfg, guest.OS)
	if err != nil {
		return c, err
	}
	env, err := HostLookupEnv()
	if err != nil {
		return c, err
	}
	c.Driver, c.Candidates, err = pickDriver(names, guest, host,
		func(name string) (*metDriver, error) { return meetDriver(name, env) })
	if err != nil {
		return c, err
	}
	if c.Driver == nil {
		a, err := newAsker(cfg, r)
		if err != nil {
			return c, err
		}
		defer a.stop()
		if a.asks() {
			return c, c.pickOffer(a, host)
		}
		c.unread, c.barred, c.sudoer = true, a.barred, a.sudoer
		return c, ErrNoneFits
	}
	c.Driver.Guest, c.Driver.GuestSource = guest, src
	c.Driver.Bin.teardown = cfg.Build.Teardown()
	return c, nil
}

// chooseNamed is chooseDriver for the driver sel names. No other driver is tried.
func chooseNamed(cfg *config.Config, sel Selection, r Reach) (*Choice, error) {
	c := &Choice{Named: true, DriverSource: sel.Source, namedAs: sel,
		Candidates: []Candidate{{Name: sel.Value, State: CandidatePassedOver}}}
	if sel.Source == config.SourceFile {
		c.DriverSource = "[runtime] driver"
	}
	sel, err := sel.Split()
	if err != nil {
		return c, c.refuse(err)
	}
	c.namedAs, c.version, c.Candidates[0].Name = sel, sel.Version, sel.Value
	if r == ReachInstall {
		if err := CheckOldSettings(cfg, sel.Value); err != nil {
			return c, c.refuse(err)
		}
	}
	sd, err := findNamed(cfg, sel)
	var none *NotInstalledError
	if errors.As(err, &none) {
		sd, err = offerNamed(cfg, sel, r, none)
	}
	if sd != nil {
		c.Candidates[0] = Candidate{Name: sd.Name(), Path: sd.Found.Path,
			Found: sd.Found.Found, State: CandidateSelected}
		if o := sd.Offer; o != nil {
			c.Candidates[0].Version = o.Entry.Version
			c.Candidates[0].Registry = o.Reg.String()
		}
	}
	if err != nil {
		return c, c.refuse(err)
	}
	c.Driver = sd
	return c, nil
}

// offerNamed is the entry of a named driver that is not installed, or for a
// command that asks no registry the error that says so.
func offerNamed(cfg *config.Config, sel Selection, r Reach, none *NotInstalledError) (
	*Selected, error) {
	a, err := newAsker(cfg, r)
	if err != nil {
		return nil, err
	}
	defer a.stop()
	if !a.asks() {
		return nil, a.missing(none)
	}
	o, err := a.Named(Request{sel.Value, sel.Version})
	if err != nil {
		return nil, a.Ended(driver.Fixable(fixOf(err), "driver %q is not installed: %v",
			sel.Value, err))
	}
	return offered(sel.Value, o), nil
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
func findNamed(cfg *config.Config, sel Selection) (*Selected, error) {
	env, err := HostLookupEnv()
	if err != nil {
		return nil, err
	}
	fd, err := Find(sel, env)
	if err != nil {
		return nil, err
	}
	sd, err := DescribeFound(fd)
	if err != nil {
		return &Selected{Found: fd}, err
	}
	if sel.Version != "" && sd.Bin.Desc.Version != sel.Version {
		return &Selected{Found: fd}, OtherVersion(sel, sd)
	}
	sd.Bin.teardown = cfg.Build.Teardown()
	return sd, nil
}

// DescribeFound is the driver the lookup found, described.
func DescribeFound(fd *Found) (*Selected, error) {
	bin, err := Describe(fd, time.After)
	if err != nil {
		return nil, err
	}
	return &Selected{Found: fd, Bin: bin}, nil
}

// Chooser selects the driver of one invocation: for the scan of the command line,
// which needs the driver's flags, and then for the command, which takes the scan's
// choice when it was made from the same configuration.
type Chooser struct {
	// Choice is the selection the scan made, choiceErr why it gave no driver,
	// and key what it was made from; choice is nil when none was made.
	Choice    *Choice
	choiceErr error
	key       string
	// reach is how far the scan went for a driver that is not installed.
	reach Reach
	// announced: the config line is said, before a download or by the command.
	announced bool
}

// Announce says which config file is read, once.
func (s *Chooser) Announce(cfg *config.Config) {
	if !s.announced {
		console.Log.Info(config.FileLine(cfg))
		s.announced = true
	}
}

// Scan makes the choice of the scan of the command line.
func (s *Chooser) Scan(cfg *config.Config, r Reach) error {
	s.key, s.reach = choiceKey(cfg), r
	s.Choice, s.choiceErr = chooseDriver(cfg, r)
	return s.choiceErr
}

// Ready readies the scan's choice, of a build or of another command.
func (s *Chooser) Ready(cfg *config.Config, build bool) error {
	s.choiceErr = s.Choice.ready(cfg, build, s.Announce)
	return s.choiceErr
}

// NotInstalled refuses the scan's choice where its driver is only listed.
func (s *Chooser) NotInstalled(cfg *config.Config) error {
	if s.Choice.Driver.Offer != nil {
		s.choiceErr = s.Choice.NotInstalledDoctor(cfg)
	}
	return s.choiceErr
}

// SelectDriver selects the driver for a command that is not a build, of reach r,
// and installs it for one that installs.
func (s *Chooser) SelectDriver(cfg *config.Config, r Reach) (*Choice, error) {
	c, err := s.Chosen(cfg, r)
	if err == nil && r == ReachInstall {
		err = c.ready(cfg, false, s.Announce)
	}
	return c, c.Explain(err, config.SourceGuestEnv)
}

// Chosen is chooseDriver, or the scan's choice, when it was made from the same
// configuration. A failure of a scan of another reach is not the command's: it
// may go further.
func (s *Chooser) Chosen(cfg *config.Config, r Reach) (*Choice, error) {
	if s.Choice != nil && s.key == choiceKey(cfg) && (s.choiceErr == nil || s.reach == r) {
		return s.Choice, s.choiceErr
	}
	return chooseDriver(cfg, r)
}

// choiceKey is what of cfg a choice is made from.
func choiceKey(cfg *config.Config) string {
	return fmt.Sprintf("%q %q %q", fmt.Sprint(cfg.Runtime), fmt.Sprint(cfg.Drivers),
		cfg.File)
}

// SelectForBuild is SelectDriver for a build or a shell, or for driver which,
// which says what they would do: a named driver has to fit.
func (s *Chooser) SelectForBuild(cfg *config.Config, r Reach) (*Choice, error) {
	c, err := s.Chosen(cfg, r)
	if err == nil && r == ReachInstall {
		err = c.ready(cfg, true, s.Announce)
	}
	switch {
	case err != nil && c.Named:
		return c, c.refuseNamed(cfg, ThisHost(), err)
	case err != nil:
		return c, c.Explain(err, config.SourceGuestFlag)
	}
	return c, c.RequireFit(cfg, ThisHost())
}

// RequireFit holds a named driver to the guest asked for, or its first when
// none is, and to the host. No other driver is tried. A driver the preference
// list gave fits already.
func (c *Choice) RequireFit(cfg *config.Config, host hostFacts) error {
	if !c.Named {
		return nil
	}
	sd := c.Driver
	if err := c.fitNamed(cfg, host, sd.statement()); err != nil {
		return err
	}
	sd.Guest, sd.GuestSource = c.Guest, c.GuestSource
	return nil
}

// refuseNamed is the error of a build of a named driver that the lookup or
// describe gave no usable driver for, by err. The guest asked for is resolved
// first, so that driver which has it. A driver that speaks other contract
// versions only goes through the same rule as one that does not fit, whose
// first reason may be its host or its guests (DRV-5).
func (c *Choice) refuseNamed(cfg *config.Config, host hostFacts, err error) error {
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
func (c *Choice) fitNamed(cfg *config.Config, host hostFacts, stated driverStatement) error {
	if err := c.resolveGuest(cfg, host, stated.guests); err != nil {
		return c.refuse(err)
	}
	why, err := stated.fit(c.Guest, host)
	if err != nil {
		return c.refuse(err)
	}
	if why != nil {
		err := c.refuse(driver.Fixable(why.fix, "driver %q: %s", c.Candidates[0].Name,
			why.reason))
		c.Candidates[0].Reason = why.reason
		return err
	}
	return nil
}

// refuse leaves the choice with no driver, for err, which it returns.
func (c *Choice) refuse(err error) error {
	c.Driver = nil
	k := &c.Candidates[max(0, slices.IndexFunc(c.Candidates, func(k Candidate) bool {
		return k.State == CandidateSelected
	}))]
	k.State, k.Reason = CandidatePassedOver, firstLine(err)
	return err
}

// resolveGuest sets the guest a build of a named driver runs: the one asked
// for, else the first of stated, the guests the driver states. With neither
// it stays empty, and so does its source.
func (c *Choice) resolveGuest(cfg *config.Config, host hostFacts, stated []string) error {
	guest, src, err := AskedGuest(cfg, config.PlatformArch(host.Platform))
	if err != nil {
		return err
	}
	if src == "" && len(stated) > 0 {
		guest, src = config.StatedGuest(stated[0]), guestDriversFirst
	}
	c.Guest, c.GuestSource = guest, src
	return nil
}

// ErrNoneFits is a list with no driver that fits, which explain words.
var ErrNoneFits = errors.New("no driver fits")

// Explain is err, or for ErrNoneFits every candidate with its reason and the
// fix, which names what to install where that is known. guestBy is how the
// command takes a guest: --guest, or WARDEN_GUEST for one that has no such flag.
func (c *Choice) Explain(err error, guestBy string) error {
	var retired *RetiredError
	if errors.As(err, &retired) {
		return retired.Fixable(guestBy)
	}
	if !errors.Is(err, ErrNoneFits) {
		return err
	}
	msg := fmt.Sprintf("no driver fits %s (%s)", c.Guest, c.GuestSource)
	if c.unread {
		msg = "no installed driver" + strings.TrimPrefix(msg, "no driver")
	}
	if c.barred != "" {
		msg += ", and " + c.barred
	}
	msg += ":"
	installs := c.runtimeInstall()
	byNumber := ""
	for _, k := range c.Candidates {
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
	linuxVM := c.Guest.Kind == config.KindVM && c.Guest.OS == "linux"
	if (c.GuestSource == guestMachinesOwn || linuxVM) && guestBy == config.SourceGuestFlag {
		fix += "; a container build is --guest container:linux"
	}
	return driver.Fixable(fix, "%s", msg)
}

// barredFix is the fix where the setting or sudo kept warden from asking a
// registry: what to run so that a driver is installed. It is "" when nothing did,
// or when warden knows no driver of the list that runs the guest here.
func (c *Choice) barredFix() string {
	if c.sudoer != "" {
		return "`warden driver which`, without sudo, says which to install"
	}
	if c.barred == "" {
		return ""
	}
	name := c.installHint(ThisHost())
	if name == "" {
		return ""
	}
	return "`warden driver install " + name + "`, which runs " + c.Guest.String()
}

// linuxContainer says whether the guest is one the container drivers run on h.
// There is none of them for Windows on Arm.
func (c *Choice) linuxContainer(h hostFacts) bool {
	return c.Guest.Kind == config.KindContainer && c.Guest.OS == "linux" &&
		h.Platform != "windows/arm64"
}

// runtimeInstall is what to install for a Linux container where a driver of the
// three runtimes is not installed and no registry's entry said more, or nil. The
// three are one file for the runtime someone has, so they are named together, once.
func (c *Choice) runtimeInstall() []string {
	var files []string
	for _, k := range c.Candidates {
		if c.linuxContainer(ThisHost()) && k.Path == "" && k.install == "" &&
			slices.Contains(config.RuntimeDrivers, k.Name) {
			files = append(files, filePrefix+k.Name)
		}
	}
	if files == nil {
		return nil
	}
	return []string{"the driver of the runtime you have: " + driver.OrList(files) + " (" +
		config.RuntimeDriversURL + ")"}
}

// Line is the selection line: the driver, the guest, and where each came
// from.
func (c *Choice) Line() string {
	name := "none"
	if c.Driver != nil {
		name = c.Driver.Name()
	}
	return fmt.Sprintf("driver: %s for %s (driver: %s; guest: %s)", name, c.Guest,
		c.DriverSource, c.GuestSource)
}

// Report gives say the selection line and, with verbose, a line before it for
// each candidate passed over.
func (c *Choice) Report(verbose bool, say func(string)) {
	for _, k := range c.Candidates {
		if verbose && !c.saidAll && k.State == CandidatePassedOver {
			say("passed over " + k.Name + ": " + k.Reason)
		}
	}
	if !c.said {
		say(c.Line())
	}
	// ready reports before a download, and the command after it: once is enough.
	c.said, c.saidAll = true, c.saidAll || verbose
}

// ReportUnnamed is report for a command that is not a build: it runs a named
// driver whatever the guest, and has nothing to say of one.
func (c *Choice) ReportUnnamed(verbose bool, say func(string)) {
	if !c.Named {
		c.Report(verbose, say)
	}
}

// JSON is <output>/driver.json: which driver ran a build, where it was
// found, and the copies its lookup passed over. It is unsigned and not part
// of the ledger.
type JSON struct {
	Name     string `json:"name"`
	Version  string `json:"version"`
	Contract int    `json:"contract"`
	Path     string `json:"path"`
	SHA256   string `json:"sha256"`
	Found    string `json:"found"`
	Shadowed []Copy `json:"shadowed"`
	// InstalledFrom is on the build that downloaded the driver alone.
	InstalledFrom *InstalledFrom `json:"installed_from,omitempty"`
}

// NewJSON is the driver.json of a build of s.
func NewJSON(s *Selected) (*JSON, error) {
	dj := &JSON{Name: s.Name(), Version: s.Bin.Desc.Version, Contract: s.Bin.Contract,
		Path: s.Found.Path, Found: s.Found.Found,
		Shadowed: append([]Copy{}, s.Found.Shadowed...), InstalledFrom: s.fetched}
	sum, err := FileSHA256(s.Found.Path)
	if err != nil {
		return nil, fmt.Errorf("the digest of driver %s: %w",
			driver.EscapeOutside(s.Found.Path), err)
	}
	dj.SHA256 = sum
	return dj, nil
}

// Write writes driver.json into the output directory dir.
func (dj *JSON) Write(dir string) error {
	data, err := json.MarshalIndent(dj, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "driver.json"), append(data, '\n'), 0o644)
}

// FileSHA256 is the hex SHA-256 digest of the file at path.
func FileSHA256(path string) (string, error) {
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
