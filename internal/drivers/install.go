package drivers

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

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/drivercmd"
	"github.com/buildwarden/buildwarden/internal/console"
	"github.com/buildwarden/buildwarden/internal/drivers/registry"
)

// warden driver install and uninstall: drivers from a registry, one file for
// each name in the folder of driverdir.go. The folder is the only record of
// what is installed; a driver says its version itself.

// Manager is one run of a command that manages the installed drivers.
type Manager struct {
	ctx context.Context
	// Env is the lookup, whose InstallDir is the folder.
	Env    LookupEnv
	host   hostFacts
	Regs   []registry.Registry
	Copies registry.Copies
	// pre: pre-releases count when the newest version is looked for.
	pre bool
	// readFix is the fix of a registry that fails, where the command has a
	// better one than registryError.
	readFix string
}

// FolderManager manages the drivers in folder.
func FolderManager(ctx context.Context, folder Folder) (*Manager, error) {
	if folder.Dir == "" {
		return nil, driver.Fixable("set "+EnvDir+" to an absolute directory",
			"this system names no directory for a user's programs, so there is no "+
				"folder to keep drivers in")
	}
	env, err := HostLookupEnv()
	if err != nil {
		return nil, err
	}
	return &Manager{ctx: ctx, Env: env, host: ThisHost(),
		Copies: registry.Copies{Dir: filepath.Join(driver.CacheDir(), "registries")},
		pre:    registry.CountsPreReleases(driver.WardenVersion)}, nil
}

// WithRegistries reads WARDEN_REGISTRIES, or the default when it is not set. One
// that is set and empty is no registry, and not the default: a company whose
// variable came out empty is not sent to the public registry without a word.
func (m *Manager) WithRegistries() error {
	list, set := os.LookupEnv(envRegistries)
	if !set {
		list = defaultRegistries
	}
	if list == "" {
		return driver.Fixable("set "+envRegistries+" to a registry's https address or "+
			"directory, such as "+envRegistries+"=/srv/warden-registry; separate "+
			"several by commas; or unset it to use BuildWarden's",
			"no driver registry is configured")
	}
	regs, err := registry.ParseList(list)
	if err != nil {
		return driver.Fixable("give each registry's https address, or its directory as "+
			"an absolute path, once, separated by commas", "%s: %v",
			envRegistries, err)
	}
	m.Regs = regs
	return nil
}

// Ended is err, or for a command that was interrupted its exit.
func (m *Manager) Ended(err error) error {
	if err != nil && m.ctx.Err() != nil {
		console.Log.Info("interrupted: nothing more was changed")
		return console.ExitStatusError(console.ExitInterrupted)
	}
	return err
}

// Request is an argument: a driver, and the version asked for, if any.
type Request struct{ Name, version string }

func (r Request) String() string {
	if r.version == "" {
		return r.Name
	}
	return r.Name + " " + r.version
}

// ParseRequests reads arguments that are each a name or name@version.
func ParseRequests(args []string) ([]Request, error) {
	var out []Request
	for _, a := range args {
		name, version, given := strings.Cut(a, "@")
		if err := CheckName(name); err != nil {
			return nil, err
		}
		if given && !registry.ValidVersion(version) {
			return nil, badVersion(name, version)
		}
		out = append(out, Request{name, version})
	}
	return out, nil
}

// Install installs what r asks for, unless it is installed already.
func (m *Manager) Install(r Request) error {
	cur, err := m.installed(r.Name)
	if err != nil {
		return err
	}
	if cur.satisfies(r) {
		if cur.err != nil {
			return cur.unusable()
		}
		console.Log.Info(alreadyInstalled(cur))
		return nil
	}
	got, err := m.Owner(r.Name, true)
	if err != nil {
		return err
	}
	e, err := m.pick(got, r)
	if err != nil {
		return err
	}
	_, err = m.Place(got.Registry, e, r, false)
	return err
}

// RefuseRetired refuses the name container for warden driver <command>. It is
// still a name to uninstall, for a file that is there.
func RefuseRetired(name, command string) error {
	if name != OldContainer {
		return nil
	}
	e := &RetiredError{place: "the driver to " + command}
	return driver.Fixable("name the runtime you have, as warden driver "+command+" docker",
		"%s", e.Error())
}

func alreadyInstalled(cur installedDriver) string {
	return fmt.Sprintf("%s is already installed: warden driver upgrade %s installs a "+
		"newer one", cur, cur.Name)
}

// installedDriver is what the folder has for a name.
type installedDriver struct {
	Name, path string
	there      bool
	// Desc is what it says of itself, and err why it does not.
	Desc *Description
	err  error
}

// installed asks the installed driver called name what it is.
func (m *Manager) installed(name string) (installedDriver, error) {
	d := installedDriver{Name: name,
		path: filepath.Join(m.Env.InstallDir, FileName(name, m.Env.Windows))}
	switch _, err := os.Lstat(d.path); {
	case errors.Is(err, fs.ErrNotExist):
		return d, nil
	case err != nil:
		return d, folderError(m.Env.InstallDir, err)
	}
	d.there = true
	if reason := unrunnable(d.path, m.Env.Windows); reason != "" {
		d.err = errors.New(reason)
		return d, nil
	}
	bin, err := Describe(&Found{Name: name, Path: d.path}, time.After)
	if err != nil {
		d.err = err
		return d, nil
	}
	d.Desc = bin.Desc
	return d, nil
}

// String is the driver with its version, when it said one.
func (d installedDriver) String() string {
	if d.Desc == nil {
		return d.Name
	}
	return d.Name + " " + driver.EscapeOutside(d.Desc.Version)
}

// satisfies reports whether nothing is to be installed for r: the driver is
// there, and no other version was asked for.
func (d installedDriver) satisfies(r Request) bool {
	return d.there && (r.version == "" || d.Desc != nil && d.Desc.Version == r.version)
}

// unusable is the error of an installed driver that does not say what it is.
func (d installedDriver) unusable() error {
	return driver.Fixable("warden driver uninstall "+d.Name+", then install it again",
		"the installed driver %s cannot be used: %s: %s", d.Name,
		driver.EscapeOutside(d.path), firstLine(d.err))
}

// Owner is what the first registry that has the driver called name says of it
// (REG-35), read now or, unless fresh is set, from warden's copy. The File is
// never nil without an error. A registry that fails is the end, and no later
// one is asked (REG-36).
func (m *Manager) Owner(name string, fresh bool) (registry.Reading, error) {
	var asked []string
	for _, r := range m.Regs {
		if !fresh {
			if got, ok := m.Copies.Kept(r, name); ok {
				if got.File != nil {
					return got, nil
				}
				asked = append(asked, r.String())
				continue
			}
		}
		got, saved, err := m.Copies.Read(m.ctx, r, name)
		if err != nil {
			return registry.Reading{}, registryError(err, m.readFix)
		}
		if saved != nil {
			console.Log.Info(
				driver.EscapeOutside(fmt.Sprintf("cannot keep a copy of what %s "+
					"says of %s: %v", r, name, saved)),
			)
		}
		if got.File != nil {
			return got, nil
		}
		asked = append(asked, r.String())
	}
	return registry.Reading{}, &NoRegistryHasError{driver.Fixable("check the name, and "+
		envRegistries, "no registry has a driver %q (read: %s)", name,
		driver.EscapeOutside(strings.Join(asked, ", ")))}
}

// NoRegistryHasError is a name that no registry has.
type NoRegistryHasError struct{ error }

func (e *NoRegistryHasError) Unwrap() error { return e.error }

// registryError is an error of a registry's file with its fix, unless it has
// one already: fix, or when that is empty what helps a command about drivers.
func registryError(err error, fix string) error {
	var fe *driver.FixableError
	if errors.As(err, &fe) {
		return err
	}
	return driver.Fixable(cmp.Or(fix, "try again later, or tell the registry's operator"),
		"%v", err)
}

// platform is the host a driver has to be for.
func (m *Manager) platform() string { return m.host.Platform }

// pick is the entry r asks for: the one of its version, or the newest that
// qualifies.
func (m *Manager) pick(got registry.Reading, r Request) (registry.Entry, error) {
	if r.version == "" {
		e, ok := got.File.Newest(m.platform(), []int{ContractVersion}, m.pre)
		if !ok {
			return e, m.noneQualifies(got)
		}
		return e, nil
	}
	e, ok := got.File.Version(r.version, m.platform())
	if !ok {
		return e, m.noSuchVersion(got, r)
	}
	if !e.Speaks([]int{ContractVersion}) {
		return e, driver.Fixable("name another version, or update warden", "%s of %s %s",
			r, got.Registry, driverStatement{versions: e.SpecVersion}.otherVersions())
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

func (m *Manager) noSuchVersion(got registry.Reading, r Request) error {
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
			"version of %s for %s", msg, r.Name, m.platform())
	}
	return driver.Fixable("name one of them", "%s; it has %s", msg, listed(here, ", "))
}

// noneQualifies is the error of a registry that has the name and nothing for
// this warden: every entry, with the first thing that rules it out.
func (m *Manager) noneQualifies(got registry.Reading) error {
	var lines, fixes []string
	name := got.File.Name
	update, byNumber := "", ""
	for _, e := range newestFirst(got.File) {
		why := ""
		switch {
		case e.Host != m.platform():
			why = "for another host"
		case !e.Speaks([]int{ContractVersion}):
			why = driverStatement{versions: e.SpecVersion}.otherVersions()
			update = "update warden"
		case e.Yanked != "":
			why = "withdrawn: " + driver.EscapeOutside(e.Yanked)
			byNumber = cmp.Or(byNumber, m.byNumber(e))
		default:
			why = "a pre-release, which is installed only by its number"
			byNumber = cmp.Or(byNumber, m.byNumber(e))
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

// byNumber is the fix of a registry that has e and nothing that is installed
// without its number: for a build, whose manager has a readFix, the command.
func (m *Manager) byNumber(e registry.Entry) string {
	if m.readFix != "" {
		return "`warden driver install " + e.Name + "@" + e.Version + "`"
	}
	return "name a version, as " + e.Name + "@" + e.Version
}

// Place fetches the driver of e, checks it, and puts it in the folder in place
// of what is there. After a failure the folder is as it was. r is the request
// it is for: when another warden met it meanwhile, nothing is left to do. With
// onlyMissing, a build's, a driver that is there now is left whatever it is, for
// the caller to look at. It returns where the driver came from, nil when nothing
// was fetched.
func (m *Manager) Place(reg registry.Registry, e registry.Entry,
	r Request, onlyMissing bool) (*InstalledFrom, error) {
	entry := fmt.Sprintf("%s %s for %s", e.Name, e.Version, e.Host)
	address, err := reg.Address(e)
	if err != nil {
		return nil, driver.Fixable(nothingInstalled,
			"%s lists %s: %v", reg, entry, err)
	}
	dir := m.Env.InstallDir
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, folderError(dir, err)
	}
	unlock, err := m.LockFolder()
	if err != nil {
		return nil, err
	}
	defer unlock()
	cur, err := m.installed(e.Name)
	if err != nil {
		return nil, err
	}
	if done, err := cur.meets(r, onlyMissing); done || err != nil {
		return nil, err
	}
	if cur.there {
		if err := checkUnused(e.Name, cur.path, cur.String()); err != nil {
			return nil, err
		}
	}
	if err := m.fetchIn(reg, e, entry, address, cur); err != nil {
		return nil, err
	}
	from := &InstalledFrom{Registry: reg.String(), Location: address}
	if d := e.Digest(); d != "" {
		from.Digest = "sha256:" + d
	}
	return from, nil
}

// meets reports whether what is installed now is what place is asked for, and
// says so.
func (cur installedDriver) meets(r Request, onlyMissing bool) (bool, error) {
	switch {
	case onlyMissing && cur.there && cur.err != nil:
		return false, cur.unusable()
	case onlyMissing && cur.there:
		console.Log.Info(cur.String() + " is installed now, by another warden: using it")
		return true, nil
	case cur.satisfies(r) && cur.err == nil:
		console.Log.Info(alreadyInstalled(cur))
		return true, nil
	}
	return false, nil
}

// fetchIn downloads entry, which is at address, beside its place, checks it, and
// moves it in the place of cur. The folder is locked.
func (m *Manager) fetchIn(reg registry.Registry, e registry.Entry,
	entry, address string, cur installedDriver) error {
	dir := m.Env.InstallDir
	if e.Yanked != "" {
		console.Log.Info(fmt.Sprintf("%s %s is withdrawn: %s", e.Name, e.Version,
			driver.EscapeOutside(e.Yanked)))
	}
	console.Log.Info("registry: " + reg.String())
	verb := "downloading"
	if reg.FromDirectory(e) {
		verb = "copying"
	}
	console.Log.Info(fmt.Sprintf("%s %s from %s", verb, entry, address))
	scratch, err := os.MkdirTemp(dir, scratchPrefix)
	if err != nil {
		return folderError(dir, err)
	}
	defer removeScratch(scratch)
	file := filepath.Join(scratch, FileName(e.Name, m.Env.Windows))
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
func (m *Manager) moveIn(e registry.Entry, cur installedDriver, file string) error {
	if cur.there { // a build may have started since the first look
		if err := checkUnused(e.Name, cur.path, cur.String()); err != nil {
			return err
		}
	}
	again := func() {
		console.Log.Info(
			"the driver's file is still in use: trying again for a few seconds",
		)
	}
	err := renamePatiently(m.ctx, func() error { return os.Rename(file, cur.path) },
		renameBusy, renameTime, renameTime/50, again)
	if err != nil && m.ctx.Err() != nil {
		return err
	}
	if err != nil {
		if fileHeld(cur.path) {
			return heldError(cur.path)
		}
		return folderError(m.Env.InstallDir, err)
	}
	console.Log.Info(fmt.Sprintf("installed %s %s: %s", e.Name, e.Version,
		driver.EscapeOutside(cur.path)))
	m.sayUse(e.Name, cur)
	m.sayLacks(e)
	return nil
}

// sayUse says what the installed driver called name runs in place of, or what
// still runs in place of it. was is what the folder had before.
func (m *Manager) sayUse(name string, was installedDriver) {
	fd, err := findByName(name, m.Env)
	switch {
	case err != nil:
		console.Log.Info("builds cannot use it: " + driver.EscapeOutside(firstLine(err)))
	case !sameFile(fd.Path, was.path):
		console.Log.Info("builds still use " + usedCopy(Copy{Path: fd.Path,
			Found: fd.Found}))
	case !was.there && len(fd.Shadowed) > 0:
		console.Log.Info("builds now use it in place of " + usedCopy(fd.Shadowed[0]))
	}
}

// usedCopy names a copy of a driver that builds use without warden driver
// install.
func usedCopy(c Copy) string {
	path := driver.EscapeOutside(c.Path)
	if c.Found == FoundBeside {
		return path + ", which is beside warden"
	}
	return path + ", which is on PATH"
}

// unusedCopy says of a file of the retired driver container that it does nothing:
// uninstall takes that name, so that the file can be removed, and no build does.
func unusedCopy(c Copy) string {
	return "warden does not use " + usedCopy(c) + ", and it can be deleted"
}

// sayLacks names what the driver of e needs and this machine does not have. It
// is no error: it can be installed after the driver.
func (m *Manager) sayLacks(e registry.Entry) {
	if e.External == nil {
		return
	}
	missing, _, err := m.host.lacks(*e.External)
	if err != nil {
		console.Log.Info(
			driver.EscapeOutside(fmt.Sprintf("cannot tell whether this machine has "+
				"what %s needs: %v", e.Name, err)),
		)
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
	console.Log.Info(line)
}

// nothingInstalled is the fix of a driver that is not what its entry says.
const nothingInstalled = "tell the registry's operator; nothing was installed"

// checkFetched runs the describe of the fetched file and holds what it says to
// what the registry says of it, member by member (REG-28). relay is not
// compared: describe does not give it.
func checkFetched(reg registry.Registry, e registry.Entry, entry, file string) error {
	bin, err := Describe(&Found{Name: e.Name, Path: file}, time.After)
	var other *otherContractError
	if errors.As(err, &other) { // the entry speaks warden's version, so they differ
		return differs(reg, entry, "spec_version", numbers(other.stated.versions),
			numbers(e.SpecVersion))
	}
	if err != nil {
		return driver.Fixable(nothingInstalled, "%s is not a driver this warden can "+
			"use: %v", entry, err)
	}
	d := bin.Desc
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

// LockFolder takes the folder's lock, waiting for another warden that has it,
// and removes what one that was killed left.
func (m *Manager) LockFolder() (func(), error) {
	dir := m.Env.InstallDir
	path := filepath.Join(dir, lockName)
	unlock, ok, err := driver.TryLockFile(path)
	if err == nil && !ok {
		console.Log.Info("another warden is changing " + driver.EscapeOutside(dir) +
			": waiting for it")
		unlock, err = waitForLock(m.ctx, path)
	}
	if err != nil && m.ctx.Err() != nil {
		return nil, err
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

// waitForLock takes the lock file at path when its holder releases it. It asks
// again and again, since a wait in the lock call itself could not be interrupted.
func waitForLock(ctx context.Context, path string) (func(), error) {
	for {
		unlock, ok, err := driver.TryLockFile(path)
		if err != nil || ok {
			return unlock, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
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

// Uninstall removes the installed driver r names. It runs the driver only to
// compare a version, so that a broken one can be removed.
func (m *Manager) Uninstall(r Request) error {
	path := filepath.Join(m.Env.InstallDir, FileName(r.Name, m.Env.Windows))
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return m.NotInFolder(r.Name, "")
	}
	unlock, err := m.LockFolder()
	if err != nil {
		return err
	}
	defer unlock()
	if r.version != "" {
		cur, err := m.installed(r.Name)
		if err != nil {
			return err
		}
		if cur.err != nil {
			return driver.Fixable("warden driver uninstall "+r.Name+" removes it "+
				"whatever its version", "%s does not say its version: %s",
				driver.EscapeOutside(path), firstLine(cur.err))
		}
		if cur.there && !cur.satisfies(r) {
			return driver.Fixable("warden driver uninstall "+r.Name+" removes it",
				"%s is installed, not %s", cur, r.version)
		}
	}
	if err := checkUnused(r.Name, path, r.String()); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		switch {
		case errors.Is(err, fs.ErrNotExist): // another warden's uninstall
			return m.NotInFolder(r.Name, "")
		case fileHeld(path):
			return heldError(path)
		}
		return folderError(m.Env.InstallDir, err)
	}
	if r.version == "" {
		console.Log.Info("removed " + r.Name + ": " + driver.EscapeOutside(path))
	} else {
		console.Log.Info("removed " + r.String())
	}
	m.sayLeft(r.Name)
	return nil
}

// sayLeft says what builds use for name now that it is not installed.
func (m *Manager) sayLeft(name string) {
	fd, err := findByName(name, m.Env)
	switch {
	case err != nil && fd != nil: // not found
		console.Log.Info("no driver " + name + " is left")
	case err != nil:
		console.Log.Info(
			"builds cannot use " + name + ": " + driver.EscapeOutside(firstLine(err)),
		)
	case name == OldContainer:
		console.Log.Info(unusedCopy(Copy{fd.Path, fd.Found}))
	case fd.Found == FoundOnPath:
		console.Log.Info("builds still use " + usedCopy(Copy{fd.Path, fd.Found}))
	default:
		console.Log.Info("builds now use " + usedCopy(Copy{fd.Path, fd.Found}))
	}
}

// NotInFolder is the error of a name that is not installed, with what builds
// use for it, which these commands do not touch.
func (m *Manager) NotInFolder(name, fix string) error {
	msg := name + " is not installed in " + driver.EscapeOutside(m.Env.InstallDir)
	fd, err := findByName(name, m.Env)
	switch {
	case err != nil: // none, or none that can be used
	case name == OldContainer:
		msg += "; " + unusedCopy(Copy{fd.Path, fd.Found})
	default:
		msg += "; builds use " + usedCopy(Copy{fd.Path, fd.Found}) +
			", and `warden driver` does not manage that"
	}
	return driver.Fixable(fix, "%s", msg)
}
