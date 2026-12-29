package drivers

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
	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/console"
	"github.com/buildwarden/buildwarden/internal/drivers/registry"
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
	installAuto  = "auto"
	installNever = "never"
)

// Reach is how far a command goes for a driver that is not installed: looking at
// a machine does not change it.
type Reach int

const (
	// ReachInstalled is for clean and any --help, which read no registry.
	ReachInstalled Reach = iota
	// ReachRegistry is for doctor and driver which, which read one and install nothing.
	ReachRegistry
	// ReachInstall is for build, shell, setup and image prepare.
	ReachInstall
)

// installSetting is [drivers] install, or the variable in its place.
type installSetting struct {
	Never bool
	// Says is the setting and its value, where it is never.
	Says string
}

// InstallSettingOf reads cfg's. The variable replaces the key, so that whoever
// runs warden decides over a repository's file; an empty one is not set.
func InstallSettingOf(cfg *config.Config) (installSetting, error) {
	place := "[drivers] install"
	var v any = installAuto
	in := ""
	fix := `write "auto" or "never"`
	switch {
	case cfg.Drivers.EnvInstall != "":
		place, v = config.EnvDriverInstall, cfg.Drivers.EnvInstall
		fix = "set it to auto or never"
	case cfg.Drivers.Install != nil:
		v, in = cfg.Drivers.Install, " in "+driver.EscapeOutside(cfg.File)
	}
	switch v {
	case installAuto:
		return installSetting{}, nil
	case installNever:
		return installSetting{Never: true, Says: place + ` is "never"` + in}, nil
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
	Reg   registry.Registry
	Entry registry.Entry
}

func (o *driverOffer) String() string { return o.Entry.Name + " " + o.Entry.Version }

// statement is what the entry states, by which it is held to the rule before
// anything is downloaded.
func (o *driverOffer) statement() driverStatement {
	st := driverStatement{host: o.Entry.Host, guests: o.Entry.Guests,
		versions: o.Entry.SpecVersion}
	if o.Entry.External != nil {
		st.external = *o.Entry.External
	}
	return st
}

func offered(name string, o *driverOffer) *Selected {
	return &Selected{Found: &Found{Name: name, Found: FoundRegistry}, Offer: o}
}

// InstalledFrom is driver.json's record of the download, on the build that made
// it.
type InstalledFrom struct {
	Registry string `json:"registry"`
	Location string `json:"location"`
	Digest   string `json:"digest"`
}

// Asker reads the registries for a selection, where the command, the setting and
// the user let it.
type Asker struct {
	*Manager
	stop context.CancelFunc
	// barred is why no registry is asked, "" when one is: it completes "driver x
	// is not installed" and "no installed driver fits".
	barred string
	// sudoer is the user who ran sudo, when that is what bars it.
	sudoer string
}

// newAsker is the asker of a command of reach r. The caller calls its stop.
func newAsker(cfg *config.Config, r Reach) (*Asker, error) {
	a := &Asker{stop: func() {}}
	folder, err := HostFolder()
	if err != nil {
		return nil, err
	}
	set, err := InstallSettingOf(cfg)
	switch {
	case err != nil:
		return nil, err
	case r == ReachInstalled:
		return a, nil
	case folder.Sudo:
		a.barred = "warden downloads no driver under sudo"
		a.sudoer = ThisFolderHost().Getenv("SUDO_USER")
		return a, nil
	case set.Never:
		a.barred = set.Says
		return a, nil
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	if a.Manager, err = FolderManager(ctx, folder); err == nil {
		a.readFix = "connect this machine to the network, set " + envRegistries +
			" to a registry it can reach, which can be a directory, or install the " +
			"driver ahead of time with `warden driver install`"
		err = a.WithRegistries()
	}
	if err != nil {
		stop()
		return nil, err
	}
	a.stop = stop
	return a, nil
}

// asks reports whether registries are read.
func (a *Asker) asks() bool { return a.Manager != nil }

// Named is the entry of the driver r names, which is not installed.
func (a *Asker) Named(r Request) (*driverOffer, error) {
	got, err := a.Owner(r.Name, true)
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
func (a *Asker) meet(name string, fits func(driverStatement) bool) (*metDriver, error) {
	got, err := a.Owner(name, true)
	var none *NoRegistryHasError
	if errors.As(err, &none) {
		return &metDriver{absent: "no registry has it"}, nil
	}
	if err != nil {
		return nil, err
	}
	if e, ok := got.File.Newest(a.platform(), []int{ContractVersion}, a.pre); ok {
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
		if met.byNumber == "" && e.Yanked == "" && e.Speaks([]int{ContractVersion}) &&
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
func (c *Choice) pickOffer(a *Asker, host hostFacts) error {
	for i := range c.Candidates {
		k := &c.Candidates[i]
		if k.Path != "" {
			continue
		}
		met, err := a.meet(k.Name, func(st driverStatement) bool {
			why, err := st.fit(c.Guest, host)
			return err == nil && why == nil
		})
		if err != nil {
			return a.Ended(c.registryFailed(err))
		}
		if met.absent != "" {
			k.Reason, k.byNumber = met.absent+k.skipped, met.byNumber
			continue
		}
		why, err := met.stated.fit(c.Guest, host)
		if err != nil {
			return err
		}
		if why != nil {
			k.Reason, k.install = why.reason+k.skipped, why.install
			continue
		}
		o := met.sd.Offer
		c.Driver = met.sd
		c.Driver.Guest, c.Driver.GuestSource = c.Guest, c.GuestSource
		*k = Candidate{Name: k.Name, Found: FoundRegistry, State: CandidateSelected,
			Version: o.Entry.Version, Registry: o.Reg.String()}
		for j := i + 1; j < len(c.Candidates); j++ {
			// Not reached this time, whatever the first pass said of it.
			if c.Candidates[j].Path == "" {
				c.Candidates[j].Reason = ""
				c.Candidates[j].State = candidateNotConsidered
			}
		}
		return nil
	}
	return ErrNoneFits
}

// registryFailed is err, of a registry, as the end of a selection from a list,
// with what the installed drivers lack, since one of them may be the way out.
func (c *Choice) registryFailed(err error) error {
	msg := fmt.Sprintf("no installed driver fits %s (%s): %v", c.Guest, c.GuestSource, err)
	for _, k := range c.Candidates {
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
func (a *Asker) missing(e *NotInstalledError) error {
	install := "`warden driver install " + e.Name + "`"
	switch {
	case a.sudoer != "":
		return &NotInstalledError{Name: e.Name, searched: e.searched,
			barred: " for " + driver.EscapeOutside(a.sudoer) + ", and " + a.barred,
			fix:    install + ", without sudo, then this command again"}
	case a.barred != "":
		return &NotInstalledError{Name: e.Name, searched: e.searched,
			barred: ", and " + a.barred, fix: install}
	}
	return e
}

// ready installs the driver of a choice that is only listed, for a command that
// runs it, and says each step. What the driver would be refused for afterwards
// and is known before is refused first, so that nothing is downloaded for it. A
// choice whose driver is installed is left as it is. announce says which config
// file was read, before the first of the steps.
func (c *Choice) ready(cfg *config.Config, build bool, announce func(*config.Config)) error {
	if c.Driver == nil || c.Driver.Offer == nil {
		return nil
	}
	name, o := c.Driver.Name(), c.Driver.Offer
	if err := CheckOldSettings(cfg, name); err != nil {
		return c.refuse(err)
	}
	if build {
		if err := c.RequireFit(cfg, ThisHost()); err != nil {
			return err
		}
	}
	a, err := newAsker(cfg, ReachInstall)
	if err != nil {
		return c.refuse(err)
	}
	defer a.stop()
	announce(cfg)
	if build {
		c.Report(cfg.Output.Verbose, console.Log.Info)
	} else {
		c.ReportUnnamed(cfg.Output.Verbose, console.Log.Info)
	}
	console.Log.Info(name + ` is not installed: downloading it ([drivers] install = "never" ` +
		"turns this off)")
	from, err := a.Place(o.Reg, o.Entry, Request{Name: name, version: c.version},
		true)
	if err == nil {
		err = c.useInstalled(cfg, a, from)
	}
	if err != nil {
		return c.refuse(a.Ended(err))
	}
	return nil
}

// useInstalled looks the driver up again, now that it is in the folder, and holds
// it to what the choice was made by: another warden may have put a different
// version there meanwhile.
func (c *Choice) useInstalled(cfg *config.Config, a *Asker, from *InstalledFrom) error {
	was := c.Driver
	fd, err := findByName(was.Name(), a.Env)
	if err != nil {
		return err
	}
	sd, err := DescribeFound(fd)
	if err != nil {
		return err
	}
	if c.version != "" && sd.Bin.Desc.Version != c.version {
		return OtherVersion(c.namedAs, sd)
	}
	sd.Bin.teardown = cfg.Build.Teardown()
	sd.fetched = from
	if was.GuestSource != "" {
		why, err := sd.statement().fit(was.Guest, ThisHost())
		if err != nil {
			return err
		}
		if why != nil {
			return driver.Fixable(why.fix, "driver %q: %s", sd.Name(), why.reason)
		}
		sd.Guest, sd.GuestSource = was.Guest, was.GuestSource
	}
	c.Driver = sd
	for i := range c.Candidates {
		if k := &c.Candidates[i]; k.State == CandidateSelected {
			*k = Candidate{Name: sd.Name(), Path: fd.Path, Found: fd.Found,
				State: CandidateSelected}
		}
	}
	return nil
}

// OtherVersion is the error of a driver that is found and is not of the version
// asked for: which file to change depends on where it is.
func OtherVersion(sel Selection, sd *Selected) error {
	fix := "remove that file, or leave out the version"
	if sd.Found.Found == FoundInstalled {
		fix = fmt.Sprintf("`warden driver install %s@%s` replaces it", sel.Value,
			sel.Version)
	}
	place := sel.Source
	if sel.Source == config.SourceFile {
		place = "[runtime] driver in " + driver.EscapeOutside(sel.file)
	}
	return driver.Fixable(fix, "%s %s@%s: %s is %s %s", place, sel.Value, sel.Version,
		driver.EscapeOutside(sd.Found.Path), sd.Name(),
		driver.EscapeOutside(sd.Bin.Desc.Version))
}

// NotInstalledDoctor is doctor's error for a choice that is only listed: it
// checks a driver, and installs none.
func (c *Choice) NotInstalledDoctor(cfg *config.Config) error {
	name, o := c.Driver.Name(), c.Driver.Offer
	would := "would download " + o.String()
	if err := c.RequireFit(cfg, ThisHost()); err != nil {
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
func (c *Choice) installHint(h hostFacts) string {
	first := ""
	for _, k := range c.Candidates {
		if k.Path != "" {
			continue
		}
		if c.linuxContainer(h) && slices.Contains(RuntimeNames, k.Name) {
			first = cmp.Or(first, k.Name)
			if h.onPath(k.Name) {
				return k.Name
			}
		}
		for _, t := range installHints {
			if t.name != k.Name || t.host != h.Platform ||
				t.guest != c.Guest.String() {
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
