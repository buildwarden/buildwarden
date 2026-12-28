package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/drivercmd"
	"github.com/buildwarden/buildwarden/driver/registry"
)

// A driver that is not installed (the design's Install). Only when no installed
// driver can take a build does warden ask a registry, in the same order; the
// driver it finds there is an offer, which the four commands that put a driver to
// work turn into an installed one, with warden driver install's own code, before
// they go on.

// defaultRegistries is what WARDEN_REGISTRIES replaces, whole: BuildWarden's own
// registry.
const defaultRegistries = "https://buildwarden.github.io/buildwarden-registry"

const (
	envDriverInstall = "WARDEN_DRIVER_INSTALL"
	installAuto      = "auto"
	installNever     = "never"
)

// reach is how far a command goes for a driver that is not installed: looking at
// a machine does not change it.
type reach int

const (
	// reachInstalled: clean and any --help, which read no registry.
	reachInstalled reach = iota
	// reachRegistry: doctor and driver which, which read one and install nothing.
	reachRegistry
	// reachInstall: build, shell, setup and image prepare.
	reachInstall
)

// installSetting is [drivers] install, or the variable in its place.
type installSetting struct {
	never bool
	// says is the setting and its value, where it is never.
	says string
}

// installSettingOf reads cfg's. The variable replaces the key, so that whoever
// runs warden decides over a repository's file; an empty one is not set.
func installSettingOf(cfg *Config) (installSetting, error) {
	place := "[drivers] install"
	var v any = installAuto
	in := ""
	fix := `write "auto" or "never"`
	switch {
	case cfg.Drivers.EnvInstall != "":
		place, v = envDriverInstall, cfg.Drivers.EnvInstall
		fix = "set it to auto or never"
	case cfg.Drivers.Install != nil:
		v, in = cfg.Drivers.Install, " in "+driver.EscapeOutside(cfg.File)
	}
	switch v {
	case installAuto:
		return installSetting{}, nil
	case installNever:
		return installSetting{never: true, says: place + ` is "never"` + in}, nil
	}
	shown := fmt.Sprint(v)
	if s, ok := v.(string); ok {
		shown = fmt.Sprintf("%q", s)
	}
	return installSetting{}, driver.Fixable(fix, "%s is %s%s", place,
		driver.EscapeOutside(shown), in)
}

// driverOffer is a driver that is not installed and that a registry lists.
type driverOffer struct {
	reg   registry.Registry
	entry registry.Entry
}

func (o *driverOffer) String() string { return o.entry.Name + " " + o.entry.Version }

// statement is what the entry states, by which it is held to the rule before
// anything is downloaded.
func (o *driverOffer) statement() driverStatement {
	st := driverStatement{host: o.entry.Host, guests: o.entry.Guests,
		versions: o.entry.SpecVersion}
	if o.entry.External != nil {
		st.external = *o.entry.External
	}
	return st
}

func offered(name string, o *driverOffer) *selectedDriver {
	return &selectedDriver{found: &foundDriver{Name: name, Found: foundRegistry}, offer: o}
}

// installedFrom is driver.json's record of the download, on the build that made
// it.
type installedFrom struct {
	Registry string `json:"registry"`
	Location string `json:"location"`
	Digest   string `json:"digest"`
}

// asker reads the registries for a selection, where the command, the setting and
// the user let it.
type asker struct {
	*driverManager
	stop context.CancelFunc
	// barred is why no registry is asked, "" when one is: it completes "driver x
	// is not installed" and "no installed driver fits".
	barred string
	// sudoer is the user who ran sudo, when that is what bars it.
	sudoer string
}

// newAsker is the asker of a command of reach r. The caller calls its stop.
func newAsker(cfg *Config, r reach) (*asker, error) {
	a := &asker{stop: func() {}}
	folder, err := hostDriverFolder()
	if err != nil {
		return nil, err
	}
	set, err := installSettingOf(cfg)
	switch {
	case err != nil:
		return nil, err
	case r == reachInstalled:
		return a, nil
	case folder.sudo:
		a.barred = "warden downloads no driver under sudo"
		a.sudoer = thisFolderHost().getenv("SUDO_USER")
		return a, nil
	case set.never:
		a.barred = set.says
		return a, nil
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	if a.driverManager, err = folderManager(ctx, folder); err == nil {
		a.readFix = "connect this machine to the network, set " + envRegistries +
			" to a registry it can reach, which can be a directory, or install the " +
			"driver ahead of time with `warden driver install`"
		err = a.withRegistries()
	}
	if err != nil {
		stop()
		return nil, err
	}
	a.stop = stop
	return a, nil
}

// asks reports whether registries are read.
func (a *asker) asks() bool { return a.driverManager != nil }

// named is the entry of the driver r names, which is not installed.
func (a *asker) named(r driverRequest) (*driverOffer, error) {
	got, err := a.owner(r.name, true)
	if err != nil {
		return nil, err
	}
	e, err := a.pick(got, r)
	if err != nil {
		return nil, err
	}
	return &driverOffer{got.Registry, e}, nil
}

// meet is what the registries say of name, for pickDriver: the newest entry that
// qualifies, or why there is none. byNumber is set to the command that installs a
// pre-release a released warden passes over, when it would fit fits.
func (a *asker) meet(name string, fits func(driverStatement) bool) (*metDriver, error) {
	got, err := a.owner(name, true)
	var none *noRegistryHasError
	if errors.As(err, &none) {
		return &metDriver{absent: "no registry has it"}, nil
	}
	if err != nil {
		return nil, err
	}
	if e, ok := got.File.Newest(a.platform(), []int{contractVersion}, a.pre); ok {
		o := &driverOffer{got.Registry, e}
		return &metDriver{sd: offered(name, o), stated: o.statement()}, nil
	}
	var hosts []string
	here := false
	met := &metDriver{}
	for _, e := range newestFirst(got.File) {
		if e.Host != a.platform() {
			if !slices.Contains(hosts, e.Host) {
				hosts = append(hosts, e.Host)
			}
			continue
		}
		here = true
		o := &driverOffer{got.Registry, e}
		if met.byNumber == "" && e.Yanked == "" && e.Speaks([]int{contractVersion}) &&
			fits(o.statement()) {
			met.byNumber = "warden driver install " + name + "@" + e.Version
		}
	}
	met.absent = got.Registry.String() + " has none this warden can install here"
	if !here && len(hosts) > 0 {
		met.absent = fmt.Sprintf("runs on %s, not %s", listed(hosts, ", "), a.platform())
	}
	return met, nil
}

// pickOffer goes through c's names again, after no installed driver fitted: for
// each that is not installed it reads the registries, and the first entry that
// fits is c's driver. A registry that fails stops it there.
func (c *driverChoice) pickOffer(a *asker, host hostFacts) error {
	for i := range c.candidates {
		k := &c.candidates[i]
		if k.Path != "" {
			continue
		}
		met, err := a.meet(k.Name, func(st driverStatement) bool {
			why, err := st.fit(c.guest, host)
			return err == nil && why == nil
		})
		if err != nil {
			return a.ended(c.registryFailed(err))
		}
		if met.absent != "" {
			k.Reason, k.byNumber = met.absent+k.skipped, met.byNumber
			continue
		}
		why, err := met.stated.fit(c.guest, host)
		if err != nil {
			return err
		}
		if why != nil {
			k.Reason, k.install = why.reason+k.skipped, why.install
			continue
		}
		o := met.sd.offer
		c.sd = met.sd
		c.sd.guest, c.sd.guestSource = c.guest, c.guestSource
		*k = driverCandidate{Name: k.Name, Found: foundRegistry, State: candidateSelected,
			Version: o.entry.Version, Registry: o.reg.String()}
		for j := i + 1; j < len(c.candidates); j++ {
			// Not reached this time, whatever the first pass said of it.
			if c.candidates[j].Path == "" {
				c.candidates[j].Reason = ""
				c.candidates[j].State = candidateNotConsidered
			}
		}
		return nil
	}
	return errNoneFits
}

// registryFailed is err, of a registry, as the end of a selection from a list,
// with what the installed drivers lack, since one of them may be the way out.
func (c *driverChoice) registryFailed(err error) error {
	msg := fmt.Sprintf("no installed driver fits %s (%s): %v", c.guest, c.guestSource, err)
	for _, k := range c.candidates {
		if k.Path != "" {
			msg += "\n  " + k.Name + ": " + k.Reason
		}
	}
	return driver.Fixable(fixOf(err), "%s", msg)
}

// fixOf is err's fix, "" when it has none.
func fixOf(err error) string {
	var fe *driver.FixableError
	if errors.As(err, &fe) {
		return fe.Fix
	}
	return ""
}

// missing is the error of a named driver that is not installed and that a does
// not look for in a registry.
func (a *asker) missing(e *notInstalledError) error {
	install := "`warden driver install " + e.name + "`"
	switch {
	case a.sudoer != "":
		return &notInstalledError{name: e.name, searched: e.searched,
			barred: " for " + driver.EscapeOutside(a.sudoer) + ", and " + a.barred,
			fix:    install + ", without sudo, then this command again"}
	case a.barred != "":
		return &notInstalledError{name: e.name, searched: e.searched,
			barred: ", and " + a.barred, fix: install}
	}
	return e
}

// ready installs the driver of a choice that is only listed, for a command that
// runs it, and says each step. What the driver would be refused for afterwards
// and is known before is refused first, so that nothing is downloaded for it. A
// choice whose driver is installed is left as it is.
func (c *driverChoice) ready(cfg *Config, build bool) error {
	if c.sd == nil || c.sd.offer == nil {
		return nil
	}
	name, o := c.sd.name(), c.sd.offer
	if err := checkOldSettings(cfg, name); err != nil {
		return c.refuse(err)
	}
	if build {
		if err := c.requireFit(cfg, thisHost()); err != nil {
			return err
		}
	}
	a, err := newAsker(cfg, reachInstall)
	if err != nil {
		return c.refuse(err)
	}
	defer a.stop()
	if !driverFlags.announced {
		log.Info(configLine(cfg))
		driverFlags.announced = true
	}
	if build {
		c.report(cfg.Output.Verbose, log.Info)
	} else {
		c.reportUnnamed(cfg.Output.Verbose, log.Info)
	}
	log.Info(name + ` is not installed: downloading it ([drivers] install = "never" ` +
		"turns this off)")
	from, err := a.place(o.reg, o.entry, driverRequest{name: name, version: c.version},
		true)
	if err == nil {
		err = c.useInstalled(cfg, a, from)
	}
	if err != nil {
		return c.refuse(a.ended(err))
	}
	return nil
}

// useInstalled looks the driver up again, now that it is in the folder, and holds
// it to what the choice was made by: another warden may have put a different
// version there meanwhile.
func (c *driverChoice) useInstalled(cfg *Config, a *asker, from *installedFrom) error {
	was := c.sd
	fd, err := findByName(was.name(), a.env)
	if err != nil {
		return err
	}
	sd, err := describeFound(fd)
	if err != nil {
		return err
	}
	if c.version != "" && sd.bin.desc.Version != c.version {
		return otherVersion(c.namedAs, sd)
	}
	sd.bin.teardown = cfg.Build.teardown()
	sd.fetched = from
	if was.guestSource != "" {
		why, err := sd.statement().fit(was.guest, thisHost())
		if err != nil {
			return err
		}
		if why != nil {
			return driver.Fixable(why.fix, "driver %q: %s", sd.name(), why.reason)
		}
		sd.guest, sd.guestSource = was.guest, was.guestSource
	}
	c.sd = sd
	for i := range c.candidates {
		if k := &c.candidates[i]; k.State == candidateSelected {
			*k = driverCandidate{Name: sd.name(), Path: fd.Path, Found: fd.Found,
				State: candidateSelected}
		}
	}
	return nil
}

// otherVersion is the error of a driver that is found and is not of the version
// asked for: which file to change depends on where it is.
func otherVersion(sel selection, sd *selectedDriver) error {
	fix := "remove that file, or leave out the version"
	if sd.found.Found == foundInstalled {
		fix = fmt.Sprintf("`warden driver install %s@%s` replaces it", sel.value,
			sel.version)
	}
	place := sel.source
	if sel.source == sourceConfig {
		place = "[runtime] driver in " + driver.EscapeOutside(sel.file)
	}
	return driver.Fixable(fix, "%s %s@%s: %s is %s %s", place, sel.value, sel.version,
		driver.EscapeOutside(sd.found.Path), sd.name(),
		driver.EscapeOutside(sd.bin.desc.Version))
}

// notInstalledDoctor is doctor's error for a choice that is only listed: it
// checks a driver, and installs none.
func (c *driverChoice) notInstalledDoctor(cfg *Config) error {
	name, o := c.sd.name(), c.sd.offer
	would := "would download " + o.String()
	if err := c.requireFit(cfg, thisHost()); err != nil {
		would = "would stop, as " + strings.TrimPrefix(firstLine(err),
			fmt.Sprintf("driver %q: ", name))
	}
	return driver.Fixable("`warden driver install "+name+"`, then `warden doctor`",
		"doctor checks an installed driver, and %s is not installed: a build here %s",
		name, would)
}

// installHints are BuildWarden's drivers by what they run where, for the one
// message that names a driver to install without having read a registry. Nothing
// is selected by it.
var installHints = []struct {
	name, host, guest string
	needs             []string
}{
	{"vz", "darwin/arm64", "vm:darwin/arm64", nil},
	{"hyperv", "windows/amd64", "vm:windows/amd64", nil},
	{"firecracker", "linux/amd64", "vm:linux/amd64", []string{"firecracker"}},
	{"qemu", "darwin/arm64", "vm:linux/arm64", []string{"qemu-system-aarch64"}},
	{"qemu", "darwin/arm64", "vm:windows/arm64", []string{"qemu-system-aarch64"}},
	{"qemu", "linux/arm64", "vm:linux/arm64", []string{"qemu-system-aarch64"}},
	{"qemu", "linux/arm64", "vm:windows/arm64", []string{"qemu-system-aarch64"}},
	{"qemu", "linux/amd64", "vm:linux/amd64", []string{"qemu-system-x86_64"}},
	{"qemu", "linux/amd64", "vm:windows/amd64", []string{"qemu-system-x86_64"}},
}

// installHint is the driver to install for c's guest on h: the first of the list
// that runs it and has what it needs here, or else the first that runs it; ""
// when none of BuildWarden's does.
func (c *driverChoice) installHint(h hostFacts) string {
	first := ""
	for _, k := range c.candidates {
		if k.Path != "" {
			continue
		}
		if c.linuxContainer(h) && contains(runtimeDrivers, k.Name) {
			first = cmp.Or(first, k.Name)
			if h.onPath(k.Name) {
				return k.Name
			}
		}
		for _, t := range installHints {
			if t.name != k.Name || t.host != h.platform ||
				t.guest != c.guest.String() {
				continue
			}
			first = cmp.Or(first, k.Name)
			needs := drivercmd.External{Executables: t.needs}
			if missing, _, err := h.lacks(needs); err == nil && len(missing) == 0 {
				return k.Name
			}
		}
	}
	return first
}

// renameTime is how long a rename into place is tried where Windows denies it.
const renameTime = 5 * time.Second

// renamePatiently moves from to to with rename, trying again while busy says the
// failure is a file that is still held: Windows denies the rename of a program
// that ran a moment before, and warden has just run the driver's describe, or a
// scanner reads the new file.
func renamePatiently(ctx context.Context, rename func() error, busy func(error) bool,
	limit, pause time.Duration, say func()) error {
	end := time.Now().Add(limit)
	for tried := false; ; tried = true {
		err := rename()
		if err == nil || !busy(err) || time.Now().After(end) {
			return err
		}
		if !tried {
			say()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pause):
		}
	}
}
