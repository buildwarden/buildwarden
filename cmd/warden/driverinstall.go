package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/drivercmd"
	"github.com/buildwarden/buildwarden/driver/registry"
)

// warden driver install and uninstall: drivers from a registry, one file for
// each name in the folder of driverdir.go. The folder is the only record of
// what is installed; a driver says its version itself.

var driverInstallCmd = &cobra.Command{
	Use:   "install <name>[@<version>]...",
	Args:  cobra.MinimumNArgs(1),
	Short: "Install drivers from the configured registries",
	Long: `Install each named driver from the first registry of WARDEN_REGISTRIES
that has it: the newest version for this machine, or the one given. From then on
builds use it in place of the old copy warden ships, if there is one.

A driver that is installed already is left as it is. A version given by number
replaces it, and so does warden driver upgrade; neither does while a build of
yours uses the driver, or while warden clean still needs it. The builds of other
users, root's included, are not checked: in a folder that several users share,
see first that nobody's build needs the driver.

The driver's file is compared with the digest its registry lists, when it lists
one, and is then run once, to compare what it says of itself with what the
registry says. A file that differs is removed and is not installed. Installing a
driver is trusting its registry: a driver runs on this machine with your rights.

A released warden installs a pre-release only when it is given by number.`,
	Example: `  WARDEN_REGISTRIES=https://example.com/drivers warden driver install qemu
  warden driver install qemu@1.2.0 container`,
	RunE: runDriverInstall,
}

var driverUninstallCmd = &cobra.Command{
	Use:   "uninstall <name>[@<version>]",
	Args:  cobra.ExactArgs(1),
	Short: "Remove an installed driver",
	Long: `Remove a driver that warden driver install installed. With a version it is
removed only if that version is the one installed.

It is not removed while a build of yours uses it, or while warden clean still
needs it. The builds of other users, root's included, are not checked: in a
folder that several users share, see first that nobody's build needs the driver.

It says what builds use for the name from then on, which can be the old copy
warden ships. It does not remove that copy, nor a driver on PATH.`,
	RunE: runDriverUninstall,
}

func init() {
	driverCmd.AddCommand(driverInstallCmd, driverUninstallCmd)
}

// driverManager is one run of a command that manages the installed drivers.
type driverManager struct {
	ctx context.Context
	// env is the lookup, whose installDir is the folder.
	env    lookupEnv
	host   hostFacts
	regs   []registry.Registry
	copies registry.Copies
	// pre: pre-releases count when the newest version is looked for.
	pre bool
}

// newDriverManager checks what the five commands have in common, before any of
// them reads or changes a thing.
func newDriverManager(ctx context.Context, command string) (*driverManager, error) {
	cfg, err := announcedConfig()
	if err != nil {
		return nil, err
	}
	if flagDriver != "" {
		return nil, driver.Fixable("give the driver's name as an argument",
			"warden driver %s takes no --driver", command)
	}
	if err := checkDriverKeys(cfg); err != nil {
		return nil, err
	}
	folder, err := hostDriverFolder()
	if err != nil {
		return nil, err
	}
	if folder.sudo {
		return nil, driver.Fixable("run it without sudo: sudo warden finds your drivers; "+
			"for a folder of the whole machine give sudo "+envDriverDir+"=<directory>",
			"drivers are installed for one user, and this is sudo")
	}
	if folder.dir == "" {
		return nil, driver.Fixable("set "+envDriverDir+" to an absolute directory",
			"this system names no directory for a user's programs, so there is no "+
				"folder to keep drivers in")
	}
	env, err := hostLookupEnv()
	if err != nil {
		return nil, err
	}
	return &driverManager{ctx: ctx, env: env, host: thisHost(),
		copies: registry.Copies{Dir: filepath.Join(driver.CacheDir(), "registries")},
		pre:    registry.CountsPreReleases(version)}, nil
}

// withRegistries reads WARDEN_REGISTRIES, which has no default.
func (m *driverManager) withRegistries() error {
	list := os.Getenv(envRegistries)
	if list == "" {
		return driver.Fixable("set "+envRegistries+" to a registry's https address or "+
			"directory, such as "+envRegistries+"=/srv/warden-registry; separate "+
			"several by commas", "no driver registry is configured")
	}
	regs, err := registry.ParseList(list)
	if err != nil {
		return driver.Fixable("give each registry's https address, or its directory as "+
			"an absolute path, once, separated by commas", "%s: %v",
			envRegistries, err)
	}
	m.regs = regs
	return nil
}

// ended is err, or for a command that was interrupted its exit.
func (m *driverManager) ended(err error) error {
	if err != nil && m.ctx.Err() != nil {
		log.Info("interrupted: nothing more was changed")
		return exitStatusError(exitInterrupted)
	}
	return err
}

// driverRequest is an argument: a driver, and the version asked for, if any.
type driverRequest struct{ name, version string }

func (r driverRequest) String() string {
	if r.version == "" {
		return r.name
	}
	return r.name + " " + r.version
}

func parseDriverRequests(args []string) ([]driverRequest, error) {
	var out []driverRequest
	for _, a := range args {
		name, version, given := strings.Cut(a, "@")
		if err := checkDriverName(name); err != nil {
			return nil, err
		}
		if given && !registry.ValidVersion(version) {
			return nil, driver.Fixable("give the version in full, as "+name+"@1.0.0",
				"%q is not a version", version)
		}
		out = append(out, driverRequest{name, version})
	}
	return out, nil
}

func runDriverInstall(cmd *cobra.Command, args []string) error {
	ctx, stop := interruptible(cmd)
	defer stop()
	m, err := newDriverManager(ctx, "install")
	if err != nil {
		return err
	}
	reqs, err := parseDriverRequests(args)
	if err != nil {
		return err
	}
	if err := m.withRegistries(); err != nil {
		return err
	}
	for _, r := range reqs {
		if err := m.install(r); err != nil {
			return m.ended(err)
		}
	}
	return nil
}

// install installs what r asks for, unless it is installed already.
func (m *driverManager) install(r driverRequest) error {
	cur, err := m.installed(r.name)
	if err != nil {
		return err
	}
	if cur.satisfies(r) {
		if cur.err != nil {
			return cur.unusable()
		}
		log.Info(alreadyInstalled(cur))
		return nil
	}
	got, err := m.owner(r.name, true)
	if err != nil {
		return err
	}
	e, err := m.pick(got, r)
	if err != nil {
		return err
	}
	return m.place(got.Registry, e, r)
}

func alreadyInstalled(cur installedDriver) string {
	return fmt.Sprintf("%s is already installed: warden driver upgrade %s installs a "+
		"newer one", cur, cur.name)
}

// installedDriver is what the folder has for a name.
type installedDriver struct {
	name, path string
	there      bool
	// desc is what it says of itself, and err why it does not.
	desc *description
	err  error
}

// installed asks the installed driver called name what it is.
func (m *driverManager) installed(name string) (installedDriver, error) {
	d := installedDriver{name: name,
		path: filepath.Join(m.env.installDir, driverFileName(name, m.env.windows))}
	switch _, err := os.Lstat(d.path); {
	case errors.Is(err, fs.ErrNotExist):
		return d, nil
	case err != nil:
		return d, folderError(m.env.installDir, err)
	}
	d.there = true
	if reason := unrunnable(d.path, m.env.windows); reason != "" {
		d.err = errors.New(reason)
		return d, nil
	}
	bin, err := describeDriver(&foundDriver{Name: name, Path: d.path}, time.After)
	if err != nil {
		d.err = err
		return d, nil
	}
	d.desc = bin.desc
	return d, nil
}

// String is the driver with its version, when it said one.
func (d installedDriver) String() string {
	if d.desc == nil {
		return d.name
	}
	return d.name + " " + driver.EscapeOutside(d.desc.Version)
}

// satisfies reports whether nothing is to be installed for r: the driver is
// there, and no other version was asked for.
func (d installedDriver) satisfies(r driverRequest) bool {
	return d.there && (r.version == "" || d.desc != nil && d.desc.Version == r.version)
}

// unusable is the error of an installed driver that does not say what it is.
func (d installedDriver) unusable() error {
	return driver.Fixable("warden driver uninstall "+d.name+", then install it again",
		"the installed driver %s cannot be used: %s: %s", d.name,
		driver.EscapeOutside(d.path), firstLine(d.err))
}

// owner is what the first registry that has the driver called name says of it
// (REG-35), read now or, unless fresh is set, from warden's copy. The File is
// never nil without an error. A registry that fails is the end, and no later
// one is asked (REG-36).
func (m *driverManager) owner(name string, fresh bool) (registry.Reading, error) {
	var asked []string
	for _, r := range m.regs {
		if !fresh {
			if got, ok := m.copies.Kept(r, name); ok {
				if got.File != nil {
					return got, nil
				}
				asked = append(asked, r.String())
				continue
			}
		}
		got, saved, err := m.copies.Read(m.ctx, r, name)
		if err != nil {
			return registry.Reading{}, registryError(err)
		}
		if saved != nil {
			log.Info(driver.EscapeOutside(fmt.Sprintf("cannot keep a copy of what %s "+
				"says of %s: %v", r, name, saved)))
		}
		if got.File != nil {
			return got, nil
		}
		asked = append(asked, r.String())
	}
	return registry.Reading{}, &noRegistryHasError{driver.Fixable("check the name, and "+
		envRegistries, "no registry has a driver %q (read: %s)", name,
		driver.EscapeOutside(strings.Join(asked, ", ")))}
}

// noRegistryHasError is a name that no registry has.
type noRegistryHasError struct{ error }

func (e *noRegistryHasError) Unwrap() error { return e.error }

// registryError is an error of a registry's file with its fix, unless it has
// one already.
func registryError(err error) error {
	var fe *driver.FixableError
	if errors.As(err, &fe) {
		return err
	}
	return driver.Fixable("try again later, or tell the registry's operator", "%v", err)
}

// platform is the host a driver has to be for.
func (m *driverManager) platform() string { return m.host.platform }

// pick is the entry r asks for: the one of its version, or the newest that
// qualifies.
func (m *driverManager) pick(got registry.Reading, r driverRequest) (registry.Entry, error) {
	if r.version == "" {
		e, ok := got.File.Newest(m.platform(), []int{contractVersion}, m.pre)
		if !ok {
			return e, m.noneQualifies(got)
		}
		return e, nil
	}
	e, ok := got.File.Version(r.version, m.platform())
	if !ok {
		return e, m.noSuchVersion(got, r)
	}
	if !e.Speaks([]int{contractVersion}) {
		return e, driver.Fixable("name another version, or update warden", "%s of %s %s",
			r, got.Registry, driverStatement{versions: e.SpecVersion}.otherVersions())
	}
	if e.Yanked != "" {
		log.Info(fmt.Sprintf("%s is withdrawn: %s", r, driver.EscapeOutside(e.Yanked)))
	}
	return e, nil
}

// newestFirst are the entries of f, the newest first.
func newestFirst(f *registry.File) []registry.Entry {
	out := slices.Clone(f.Entries)
	slices.SortStableFunc(out, func(a, b registry.Entry) int {
		if c := registry.CompareVersions(b.Version, a.Version); c != 0 {
			return c
		}
		return strings.Compare(a.Host, b.Host)
	})
	return out
}

// maxShown is how many entries an error lists: a registry may have any number.
const maxShown = 20

// listed joins the lines of an error's list, of maxShown at most.
func listed(lines []string, sep string) string {
	if more := len(lines) - maxShown; more > 0 {
		lines = append(slices.Clone(lines[:maxShown]), fmt.Sprintf("and %d more", more))
	}
	return strings.Join(lines, sep)
}

func (m *driverManager) noSuchVersion(got registry.Reading, r driverRequest) error {
	var here, elsewhere []string
	for _, e := range newestFirst(got.File) {
		switch {
		case e.Host == m.platform():
			here = append(here, e.Version)
		case e.Version == r.version:
			elsewhere = append(elsewhere, e.Host)
		}
	}
	msg := fmt.Sprintf("%s has no %s for %s", got.Registry, r, m.platform())
	if len(elsewhere) > 0 {
		msg += ", but for " + listed(elsewhere, ", ")
	}
	if len(here) == 0 {
		return driver.Fixable("use another driver on this machine", "%s; it has no "+
			"version of %s for %s", msg, r.name, m.platform())
	}
	return driver.Fixable("name one of them", "%s; it has %s", msg, listed(here, ", "))
}

// noneQualifies is the error of a registry that has the name and nothing for
// this warden: every entry, with the first thing that rules it out.
func (m *driverManager) noneQualifies(got registry.Reading) error {
	var lines, fixes []string
	name := got.File.Name
	update, byNumber := "", ""
	for _, e := range newestFirst(got.File) {
		why := ""
		switch {
		case e.Host != m.platform():
			why = "for another host"
		case !e.Speaks([]int{contractVersion}):
			why = driverStatement{versions: e.SpecVersion}.otherVersions()
			update = "update warden"
		case e.Yanked != "":
			why = "withdrawn: " + driver.EscapeOutside(e.Yanked)
			byNumber = cmp.Or(byNumber, "name a version, as "+name+"@"+e.Version)
		default:
			why = "a pre-release, which is installed only by its number"
			byNumber = cmp.Or(byNumber, "name a version, as "+name+"@"+e.Version)
		}
		lines = append(lines, fmt.Sprintf("%s for %s: %s", e.Version, e.Host, why))
	}
	if len(lines) == 0 {
		lines = []string{"it lists no version"}
	}
	for _, f := range []string{update, byNumber} {
		if f != "" {
			fixes = append(fixes, f)
		}
	}
	if len(fixes) == 0 {
		fixes = []string{"use another driver on this machine"}
	}
	return driver.Fixable(strings.Join(fixes, ", or "), "%s has no %s that this warden can "+
		"install on %s:\n  %s", got.Registry, name, m.platform(), listed(lines, "\n  "))
}

// place fetches the driver of e, checks it, and puts it in the folder in place
// of what is there. After a failure the folder is as it was. r is the request
// it is for: when another warden met it meanwhile, nothing is left to do.
func (m *driverManager) place(reg registry.Registry, e registry.Entry,
	r driverRequest) error {
	entry := fmt.Sprintf("%s %s for %s", e.Name, e.Version, e.Host)
	address, err := reg.Address(e)
	if err != nil {
		return driver.Fixable(nothingInstalled,
			"%s lists %s: %v", reg, entry, err)
	}
	dir := m.env.installDir
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return folderError(dir, err)
	}
	unlock, err := m.lockFolder()
	if err != nil {
		return err
	}
	defer unlock()
	cur, err := m.installed(e.Name)
	if err != nil {
		return err
	}
	if cur.satisfies(r) && cur.err == nil {
		log.Info(alreadyInstalled(cur))
		return nil
	}
	if cur.there {
		if err := checkUnused(e.Name, cur.path, cur.String()); err != nil {
			return err
		}
	}
	log.Info("registry: " + reg.String())
	verb := "downloading"
	if reg.FromDirectory(e) {
		verb = "copying"
	}
	log.Info(fmt.Sprintf("%s %s from %s", verb, entry, address))
	scratch, err := os.MkdirTemp(dir, scratchPrefix)
	if err != nil {
		return folderError(dir, err)
	}
	defer removeScratch(scratch)
	file := filepath.Join(scratch, driverFileName(e.Name, m.env.windows))
	if err := reg.Fetch(m.ctx, e, file); err != nil {
		var fe *driver.FixableError
		if errors.As(err, &fe) {
			return err
		}
		return driver.Fixable(nothingInstalled,
			"%s: %v", entry, err)
	}
	if err := checkFetched(reg, e, entry+" at "+address, file); err != nil {
		return err
	}
	if err := m.ctx.Err(); err != nil {
		return err
	}
	return m.moveIn(e, cur, file)
}

// moveIn puts the checked file in the place of cur and says what changed.
func (m *driverManager) moveIn(e registry.Entry, cur installedDriver, file string) error {
	if cur.there { // a build may have started since the first look
		if err := checkUnused(e.Name, cur.path, cur.String()); err != nil {
			return err
		}
	}
	if err := os.Rename(file, cur.path); err != nil {
		if fileHeld(cur.path) {
			return heldError(cur.path)
		}
		return folderError(m.env.installDir, err)
	}
	log.Info(fmt.Sprintf("installed %s %s: %s", e.Name, e.Version,
		driver.EscapeOutside(cur.path)))
	m.sayUse(e.Name, cur)
	m.sayLacks(e)
	return nil
}

// sayUse says what the installed driver called name runs in place of, or what
// still runs in place of it. was is what the folder had before.
func (m *driverManager) sayUse(name string, was installedDriver) {
	fd, err := findByName(name, m.env)
	switch {
	case err != nil:
		log.Info("builds cannot use it: " + driver.EscapeOutside(firstLine(err)))
	case !sameFile(fd.Path, was.path):
		log.Info("builds still use " + usedCopy(name, driverCopy{Path: fd.Path,
			Found: fd.Found}))
	case !was.there && len(fd.Shadowed) > 0:
		log.Info("builds now use it in place of " + usedCopy(name, fd.Shadowed[0]))
	}
}

// usedCopy names a copy of a driver that builds use without warden driver
// install.
func usedCopy(name string, c driverCopy) string {
	path := driver.EscapeOutside(c.Path)
	switch {
	case c.Found == foundLinked:
		return "the old copy of " + name + " compiled into warden"
	case c.Found == foundBeside && contains(bundledDrivers, name):
		return "the old copy of " + name + " beside warden, " + path
	case c.Found == foundBeside:
		return path + ", which is beside warden"
	}
	return path + ", which is on PATH"
}

// sayLacks names what the driver of e needs and this machine does not have. It
// is no error: it can be installed after the driver.
func (m *driverManager) sayLacks(e registry.Entry) {
	if e.External == nil {
		return
	}
	missing, _, err := m.host.lacks(*e.External)
	if err != nil {
		log.Info(driver.EscapeOutside(fmt.Sprintf("cannot tell whether this machine has "+
			"what %s needs: %v", e.Name, err)))
	}
	if len(missing) == 0 {
		return
	}
	line := strings.Join(missing, ", ") + ", and " + e.Name + " needs it"
	if len(missing) > 1 {
		line = strings.Join(missing, ", ") + "; " + e.Name + " needs them"
	}
	if url := e.External.Instructions; url != "" {
		line += ": see " + driver.EscapeOutside(url)
	}
	log.Info(line)
}

// nothingInstalled is the fix of a driver that is not what its entry says.
const nothingInstalled = "tell the registry's operator; nothing was installed"

// checkFetched runs the describe of the fetched file and holds what it says to
// what the registry says of it, member by member (REG-28). relay is not
// compared: describe does not give it.
func checkFetched(reg registry.Registry, e registry.Entry, entry, file string) error {
	bin, err := describeDriver(&foundDriver{Name: e.Name, Path: file}, time.After)
	var other *otherContractError
	if errors.As(err, &other) { // the entry speaks warden's version, so they differ
		return differs(reg, entry, "spec_version", numbers(other.stated.versions),
			numbers(e.SpecVersion))
	}
	if err != nil {
		return driver.Fixable(nothingInstalled, "%s is not a driver this warden can "+
			"use: %v", entry, err)
	}
	d := bin.desc
	var external drivercmd.External
	if e.External != nil {
		external = *e.External
	}
	for _, c := range []struct {
		member       string
		says, listed []string
	}{
		{"name", []string{d.Name}, []string{e.Name}},
		{"version", []string{d.Version}, []string{e.Version}},
		{"spec_version", numbers(d.SpecVersion), numbers(e.SpecVersion)},
		{"host", []string{d.Host}, []string{e.Host}},
		{"guests", d.Guests, e.Guests},
		{"external.executables", d.External.Executables, external.Executables},
		{"external.services", d.External.Services, external.Services},
		{"external.instructions", []string{d.External.Instructions},
			[]string{external.Instructions}},
	} {
		if !slices.Equal(c.says, c.listed) {
			return differs(reg, entry, c.member, c.says, c.listed)
		}
	}
	return nil
}

func differs(reg registry.Registry, entry, member string, says, listed []string) error {
	return driver.Fixable(nothingInstalled, "%s: the driver says its %s is %s, and %s "+
		"lists %s", entry, member, valueList(says), reg, valueList(listed))
}

func numbers(ns []int) []string {
	var out []string
	for _, n := range ns {
		out = append(out, fmt.Sprint(n))
	}
	return out
}

// valueList is a member's value as a message shows it.
func valueList(values []string) string {
	if s := strings.Join(values, ", "); s != "" {
		return driver.EscapeOutside(s)
	}
	return "nothing"
}

// scratchPrefix starts the name of a directory of the folder that a driver is
// fetched into, which is on the folder's file system so that a rename moves the
// driver into place.
const scratchPrefix = ".install-"

// lockName is the folder's lock: one warden at a time changes the folder.
const lockName = ".lock"

// lockFolder takes the folder's lock, waiting for another warden that has it,
// and removes what one that was killed left.
func (m *driverManager) lockFolder() (func(), error) {
	dir := m.env.installDir
	path := filepath.Join(dir, lockName)
	unlock, ok, err := driver.TryLockFile(path)
	if err == nil && !ok {
		log.Info("another warden is changing " + driver.EscapeOutside(dir) +
			": waiting for it")
		unlock, err = driver.LockFile(path)
	}
	if err != nil {
		return nil, folderError(dir, err)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), scratchPrefix) {
			removeScratch(filepath.Join(dir, e.Name()))
		}
	}
	return unlock, nil
}

// removeScratch removes a scratch directory. One that cannot be removed is no
// driver, and the next install tries again.
func removeScratch(dir string) {
	if os.RemoveAll(dir) == nil || runtime.GOOS != "windows" {
		return
	}
	// Windows can hold the file of a program a moment after it ended.
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		_ = fileHeld(filepath.Join(dir, f.Name()))
	}
	_ = os.RemoveAll(dir)
}

func runDriverUninstall(cmd *cobra.Command, args []string) error {
	ctx, stop := interruptible(cmd)
	defer stop()
	m, err := newDriverManager(ctx, "uninstall")
	if err != nil {
		return err
	}
	reqs, err := parseDriverRequests(args)
	if err != nil {
		return err
	}
	return m.ended(m.uninstall(reqs[0]))
}

// uninstall removes the installed driver r names. It runs the driver only to
// compare a version, so that a broken one can be removed.
func (m *driverManager) uninstall(r driverRequest) error {
	path := filepath.Join(m.env.installDir, driverFileName(r.name, m.env.windows))
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return m.notInFolder(r.name, "")
	}
	unlock, err := m.lockFolder()
	if err != nil {
		return err
	}
	defer unlock()
	if r.version != "" {
		cur, err := m.installed(r.name)
		if err != nil {
			return err
		}
		if cur.err != nil {
			return driver.Fixable("warden driver uninstall "+r.name+" removes it "+
				"whatever its version", "%s does not say its version: %s",
				driver.EscapeOutside(path), firstLine(cur.err))
		}
		if cur.there && !cur.satisfies(r) {
			return driver.Fixable("warden driver uninstall "+r.name+" removes it",
				"%s is installed, not %s", cur, r.version)
		}
	}
	if err := checkUnused(r.name, path, r.String()); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		switch {
		case errors.Is(err, fs.ErrNotExist): // another warden's uninstall
			return m.notInFolder(r.name, "")
		case fileHeld(path):
			return heldError(path)
		}
		return folderError(m.env.installDir, err)
	}
	if r.version == "" {
		log.Info("removed " + r.name + ": " + driver.EscapeOutside(path))
	} else {
		log.Info("removed " + r.String())
	}
	m.sayLeft(r.name)
	return nil
}

// sayLeft says what builds use for name now that it is not installed.
func (m *driverManager) sayLeft(name string) {
	fd, err := findByName(name, m.env)
	switch {
	case err != nil && fd != nil: // not found
		log.Info("no driver " + name + " is left")
	case err != nil:
		log.Info("builds cannot use " + name + ": " + driver.EscapeOutside(firstLine(err)))
	case fd.Found == foundPATH:
		log.Info("builds still use " + usedCopy(name, driverCopy{fd.Path, fd.Found}))
	default:
		log.Info("builds now use " + usedCopy(name, driverCopy{fd.Path, fd.Found}))
	}
}

// notInFolder is the error of a name that is not installed, with what builds
// use for it, which these commands do not touch.
func (m *driverManager) notInFolder(name, fix string) error {
	msg := name + " is not installed in " + driver.EscapeOutside(m.env.installDir)
	if fd, err := findByName(name, m.env); err == nil {
		msg += "; builds use " + usedCopy(name, driverCopy{fd.Path, fd.Found}) +
			", and `warden driver` does not manage that"
	}
	return driver.Fixable(fix, "%s", msg)
}
