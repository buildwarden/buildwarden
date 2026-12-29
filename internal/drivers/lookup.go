package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/registry"
)

// Finding a driver binary (specs/driver-contract/v1.md, Finding a driver; the
// design's Discovery and trust). A selection is a name or a path. A path is used as
// given. A name is looked up on PATH in order, then in the folder warden installs
// drivers in, then in warden's own directory; the first match wins, and nothing
// runs in the place of a driver that is not installed. Nothing compares owners or
// modes: what is on PATH is the user's to arrange. The one input that may not be
// the user's, the config file, may name a driver but not a file.

// driverPrefix is the start of a driver binary's file name (DRV-2).
const driverPrefix = "warden-driver-"

// Where a driver was found, as driver list and driver.json say it.
const (
	foundPath      = "path"
	foundPATH      = "PATH"
	foundInstalled = "installed"
	foundBeside    = "beside-warden"
	// foundRegistry is a driver that is only listed: a build would download it.
	foundRegistry = "registry"
)

// bundledDrivers are BuildWarden's own drivers, in the order driver list prints
// them, before every other driver it finds.
var bundledDrivers = append(append([]string{}, runtimeDrivers...), "qemu", "vz", "hyperv",
	"firecracker")

// wardenCommands are warden's commands, the names no driver may take (DRV-1).
var wardenCommands = []string{"build", "shell", "doctor", "setup", "image", "clean",
	"inspect", "driver", "help", "completion"}

var driverNameRE = regexp.MustCompile(`^[a-z][a-z0-9]{0,31}$`)

// selection is the driver a command line selects, and where it came from:
// sourceFlag, sourceEnv or sourceConfig.
type selection struct {
	value  string
	source string
	// file is the config file that set it, for sourceConfig.
	file string
	// version is what followed the name's @, once split; empty for none.
	version string
}

// split separates name@version, and refuses the retired name. A path is taken as
// it is given.
func (s selection) split() (selection, error) {
	if isPathSelection(s.value, isWindows) {
		return s, nil
	}
	name, version, given := strings.Cut(s.value, "@")
	if name == oldContainer {
		return s, retiredSelection(s)
	}
	if !given {
		return s, nil
	}
	if err := checkDriverName(name); err != nil {
		return s, err
	}
	if !registry.ValidVersion(version) {
		return s, badVersion(name, version)
	}
	s.value, s.version = name, version
	return s, nil
}

func badVersion(name, version string) error {
	return driver.Fixable("give the version in full, as "+name+"@1.0.0",
		"%q is not a version", version)
}

// lookupEnv is what a lookup reads from the process: PATH, the folder drivers
// are installed in, warden's own directory, and whether this is Windows.
type lookupEnv struct {
	path string
	// installDir is an absolute path, or empty on a host where none can be
	// formed.
	installDir string
	selfDir    string
	windows    bool
}

// hostLookupEnv is the lookup environment of this process. The error is a
// WARDEN_DRIVER_DIR that cannot be used.
func hostLookupEnv() (lookupEnv, error) {
	folder, err := hostDriverFolder()
	if err != nil {
		return lookupEnv{}, err
	}
	self, _ := os.Executable()
	if r, err := filepath.EvalSymlinks(self); err == nil {
		self = r
	}
	return lookupEnv{path: os.Getenv("PATH"), installDir: folder.dir,
		selfDir: filepath.Dir(self), windows: isWindows}, nil
}

// driverCopy is a file of a driver's name the lookup met, and where.
type driverCopy struct {
	Path  string `json:"path"`
	Found string `json:"found"`
}

// skippedCopy is a file of a driver's name the lookup passed over because it
// cannot be run, with the reason (DRV-8).
type skippedCopy struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// foundDriver is the outcome of a lookup: the file that runs for a name, and
// every other copy.
type foundDriver struct {
	Name string
	// Path is the driver's absolute path.
	Path  string
	Found string
	// Source names the flag or variable behind a path.
	Source   string
	Shadowed []driverCopy
	Skipped  []skippedCopy
}

// isPathSelection reports whether a selection names a file (DRV-4).
func isPathSelection(v string, windows bool) bool {
	return strings.Contains(v, "/") || (windows && strings.Contains(v, `\`))
}

// driverFileName is the file name of the driver name.
func driverFileName(name string, windows bool) string {
	if windows {
		return driverPrefix + name + ".exe"
	}
	return driverPrefix + name
}

// checkDriverName refuses a name a driver cannot have (DRV-1).
func checkDriverName(name string) error {
	if !driverNameRE.MatchString(name) {
		return driver.Fixable("a driver's name is a lower-case letter followed by "+
			"up to 31 lower-case letters and digits; `warden driver list` shows "+
			"the drivers warden can find",
			"%q is not a driver name", name)
	}
	if contains(wardenCommands, name) {
		return driver.Fixable("choose a driver by another name",
			"%q is a warden command, not a driver", name)
	}
	return nil
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// findDriver resolves a selection to the driver that runs for it (DRV-6).
func findDriver(sel selection, env lookupEnv) (*foundDriver, error) {
	if isPathSelection(sel.value, env.windows) {
		return findByPath(sel, env)
	}
	if err := checkDriverName(sel.value); err != nil {
		return nil, err
	}
	fd, err := findByName(sel.value, env)
	if err != nil {
		return nil, err
	}
	return fd, nil
}

// isWindows is whether warden runs on Windows, where a driver's file ends in
// .exe and a backslash separates a path.
const isWindows = runtime.GOOS == "windows"

// findByPath checks a file named by path (DRV-4, DRV-7): it must come from
// the flag or the variable, exist, be a regular file once links are followed,
// be executable, and have a driver's file name.
func findByPath(sel selection, env lookupEnv) (*foundDriver, error) {
	if sel.source == sourceConfig {
		return nil, driver.Fixable("name the driver by its name in the config file, "+
			"or give its file with --driver or WARDEN_DRIVER",
			"[runtime] driver in %s is %q: a config file names a driver, not a file",
			driver.EscapeOutside(sel.file), sel.value)
	}
	abs, err := filepath.Abs(sel.value)
	if err != nil {
		return nil, err
	}
	shown := driver.EscapeOutside(abs)
	base := filepath.Base(abs)
	name := strings.TrimPrefix(base, driverPrefix)
	if env.windows {
		name = strings.TrimSuffix(name, ".exe")
	}
	fix := fmt.Sprintf("name a driver's file, warden-driver-<name>%s, with %s",
		map[bool]string{true: ".exe"}[env.windows], sel.source)
	if !strings.HasPrefix(base, driverPrefix) || base != driverFileName(name, env.windows) ||
		checkDriverName(name) != nil {
		return nil, driver.Fixable(fix, "%s (%s) is not a driver's file: its name "+
			"is not warden-driver-<name>", shown, sel.source)
	}
	if reason := unrunnable(abs, env.windows); reason != "" {
		return nil, driver.Fixable(fix, "driver %s (%s) %s", shown, sel.source, reason)
	}
	fd := &foundDriver{Name: name, Path: abs, Found: foundPath, Source: sel.source}
	if byName, err := findByName(name, env); err == nil {
		fd.Shadowed = append(fd.Shadowed, driverCopy{Path: byName.Path,
			Found: byName.Found})
		fd.Shadowed = append(fd.Shadowed, byName.Shadowed...)
		fd.Skipped = byName.Skipped
	}
	return fd, nil
}

// unrunnable says why the file at path cannot be run as a driver, or "".
func unrunnable(path string, windows bool) string {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "does not exist"
	case err != nil:
		return "cannot be examined: " + osReason(err)
	case info.IsDir():
		return "is a directory"
	case !info.Mode().IsRegular():
		return "is not a regular file"
	case !windows && info.Mode().Perm()&0o111 == 0:
		return "is not executable"
	}
	return ""
}

// candidates collects the files a lookup meets, compared by identity after
// links are resolved: two that are one file are one candidate (DRV-10).
type candidates struct {
	paths []string
	infos []os.FileInfo
}

func (c *candidates) add(path string) {
	info, err := os.Stat(path)
	if err != nil {
		return
	}
	for _, mi := range c.infos {
		if os.SameFile(mi, info) {
			return
		}
	}
	c.paths, c.infos = append(c.paths, path), append(c.infos, info)
}

// findByName looks a name up (DRV-6, DRV-8, DRV-9, DRV-10). When the name is
// not found, it returns the error with the lookup's skipped files.
func findByName(name string, env lookupEnv) (*foundDriver, error) {
	file := driverFileName(name, env.windows)
	fd := &foundDriver{Name: name}
	var met candidates
	if err := searchPATH(name, env, fd, &met); err != nil {
		return nil, err
	}
	installed := inDir(env.installDir, file, env, fd, &met)
	bundled := inDir(env.selfDir, file, env, fd, &met)
	var copies []driverCopy
	for i, p := range met.paths {
		found := foundPATH
		switch {
		case bundled != nil && os.SameFile(met.infos[i], bundled):
			found = foundBeside
		case installed != nil && os.SameFile(met.infos[i], installed):
			found = foundInstalled
		}
		copies = append(copies, driverCopy{Path: p, Found: found})
	}
	if len(copies) == 0 {
		return fd, notInstalledNow(name, env, fd.Skipped)
	}
	fd.Path, fd.Found = copies[0].Path, copies[0].Found
	fd.Shadowed = copies[1:]
	return fd, nil
}

// inDir meets the driver's file in dir, one directory of the lookup, or
// records why it is passed over. It returns the file's identity, nil when
// there is none or dir is empty.
func inDir(dir, file string, env lookupEnv, fd *foundDriver, met *candidates) os.FileInfo {
	if dir == "" {
		return nil
	}
	cand := filepath.Join(dir, file)
	switch reason := unrunnable(cand, env.windows); reason {
	case "":
		met.add(cand)
	case "does not exist":
	default:
		fd.Skipped = appendSkipped(fd.Skipped, cand, reason)
	}
	info, _ := os.Stat(cand)
	return info
}

// searchPATH meets the name's candidates on PATH, in order, and records the
// files it passes over. A candidate through a relative entry, or on Unix an
// empty one, stops the lookup with an error (DRV-9); on Windows an empty
// entry is skipped.
func searchPATH(name string, env lookupEnv, fd *foundDriver, met *candidates) error {
	file := driverFileName(name, env.windows)
	for _, entry := range filepath.SplitList(env.path) {
		if entry == "" && env.windows {
			continue
		}
		cand := filepath.Join(entry, file)
		if entry == "" {
			cand = "." + string(filepath.Separator) + file
		}
		if reason := unrunnable(cand, env.windows); reason != "" {
			if reason != "does not exist" {
				fd.Skipped = appendSkipped(fd.Skipped, cand, reason)
			}
			continue
		}
		if entry != "" && filepath.IsAbs(entry) {
			met.add(cand)
			continue
		}
		shownEntry := entry
		if entry == "" {
			shownEntry = "an empty entry (the current directory)"
		}
		return driver.Fixable(fmt.Sprintf("make the PATH entry absolute, or name the "+
			"file: --driver %s", driver.EscapeOutside(cand)),
			"driver %q was found through the relative PATH entry %s, as %s, which "+
				"warden does not run", name, driver.EscapeOutside(shownEntry),
			driver.EscapeOutside(cand))
	}
	return nil
}

func appendSkipped(s []skippedCopy, path, reason string) []skippedCopy {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	for _, k := range s {
		if k.Path == abs {
			return s
		}
	}
	return append(s, skippedCopy{Path: abs, Reason: reason})
}

// notInstalledError is a name the lookup did not find. A command that installs
// drivers goes on from it; for every other it is the end.
type notInstalledError struct {
	name string
	// searched is where the lookup looked, with each file it passed over
	// (DRV-5, DRV-8), as an error ends with it.
	searched string
	// barred is why no registry was asked, as the error goes on with it, and fix
	// what to do about it.
	barred, fix string
}

func (e *notInstalledError) Error() string {
	return fmt.Sprintf("driver %q is not installed%s%s", e.name, e.barred, e.searched)
}

func (e *notInstalledError) Unwrap() error { return driver.Fixable(e.fix, "%s", e.Error()) }

func notInstalledNow(name string, env lookupEnv, skipped []skippedCopy) error {
	where := "PATH"
	if env.installDir != "" {
		where += ", then " + driver.EscapeOutside(env.installDir) +
			", where warden installs drivers"
	}
	if env.selfDir != "" {
		where += ", then " + driver.EscapeOutside(env.selfDir) +
			", where warden is installed"
	}
	file := driverFileName(name, env.windows)
	return &notInstalledError{name: name,
		searched: " (searched " + where + ")" + passedOver(skipped),
		fix: fmt.Sprintf("install it with `warden driver install %s`, put %s on PATH or "+
			"beside warden, or name its file: --driver /path/to/%s. `warden driver "+
			"list` shows the drivers warden can find", name, file, file)}
}

// passedOver names each file a lookup passed over, with the reason.
func passedOver(skipped []skippedCopy) string {
	msg := ""
	for _, s := range skipped {
		msg += fmt.Sprintf("; passed over %s (%s)", driver.EscapeOutside(s.Path), s.Reason)
	}
	return msg
}

// listedDriver is one entry of driver list.
type listedDriver struct {
	Name string `json:"name"`
	// Version is what the driver says of itself, empty when it did not, with
	// Error the reason.
	Version  string        `json:"version"`
	Error    string        `json:"error"`
	Path     string        `json:"path"`
	Found    string        `json:"found"`
	Source   string        `json:"source,omitempty"`
	Selected bool          `json:"selected"`
	Shadowed []driverCopy  `json:"shadowed"`
	Skipped  []skippedCopy `json:"skipped"`
	// err is why the name cannot be used, for the line under the table.
	err error
}

// listDrivers is driver list's entries: the bundled names, every other
// warden-driver-* on PATH, installed or beside warden, by name. It reads
// directories only and runs no driver. sel, when set, is the selected driver, marked; a
// path selection is listed under its name with the file named. The error is
// why the selection cannot be used.
func listDrivers(env lookupEnv, sel *selection) ([]listedDriver, error) {
	var selFound *foundDriver
	var selErr error
	selName := ""
	if sel != nil && isPathSelection(sel.value, env.windows) {
		if selFound, selErr = findByPath(*sel, env); selFound != nil {
			selName = selFound.Name
		}
	} else if sel != nil {
		selName = sel.value
	}
	var out []listedDriver
	for _, n := range listedNames(env, selFound) {
		fd, err := selFound, error(nil)
		if selFound == nil || n != selFound.Name {
			fd, err = findByName(n, env)
		}
		unlisted := !contains(bundledDrivers, n) && (fd == nil || len(fd.Skipped) == 0)
		if err != nil && unlisted {
			continue
		}
		out = append(out, newListed(n, fd, err, n == selName && selErr == nil))
	}
	return out, selErr
}

// listedNames are the names driver list shows, in order. byPath, when set, is the
// driver a path selected, which may be in no directory that is searched.
func listedNames(env lookupEnv, byPath *foundDriver) []string {
	names := append(slices.Clone(bundledDrivers), foundNames(env)...)
	if byPath != nil && !contains(names, byPath.Name) {
		names = append(names, byPath.Name)
	}
	return names
}

// newListed is the entry of name, which the lookup found as fd, or not, with
// err.
func newListed(name string, fd *foundDriver, err error, selected bool) listedDriver {
	ld := listedDriver{Name: name, Selected: selected, Shadowed: []driverCopy{},
		Skipped: []skippedCopy{}, err: err}
	if fd != nil {
		ld.Skipped = append(ld.Skipped, fd.Skipped...)
	}
	if err == nil {
		ld.Path, ld.Found, ld.Source = fd.Path, fd.Found, fd.Source
		ld.Shadowed = append(ld.Shadowed, fd.Shadowed...)
	}
	return ld
}

// foundNames are the names of the warden-driver-* files on PATH's absolute
// entries, installed and beside warden that are not bundled, sorted. A file of
// the retired name container is not one of them, as no name reaches it.
func foundNames(env lookupEnv) []string {
	names := namesIn(append(filepath.SplitList(env.path), env.installDir, env.selfDir),
		env.windows)
	return slices.DeleteFunc(names, func(n string) bool {
		return n == oldContainer || contains(bundledDrivers, n)
	})
}

// namesIn are the names of the warden-driver-* files in those of dirs that are
// absolute, sorted.
func namesIn(dirs []string, windows bool) []string {
	seen := map[string]bool{}
	var names []string
	for _, dir := range dirs {
		if dir == "" || !filepath.IsAbs(dir) {
			continue
		}
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			n, ok := strings.CutPrefix(e.Name(), driverPrefix)
			if windows {
				n, ok = strings.CutSuffix(n, ".exe")
				ok = ok && strings.HasPrefix(e.Name(), driverPrefix)
			}
			if !ok || seen[n] || checkDriverName(n) != nil {
				continue
			}
			seen[n] = true
			names = append(names, n)
		}
	}
	sort.Strings(names)
	return names
}

// selectedNote is the line on a selected name that is not installed, cannot be
// used, or is not of the version asked for; "" when there is nothing to say.
func selectedNote(sel selection, env lookupEnv, list []listedDriver) string {
	_, err := findDriver(sel, env)
	var none *notInstalledError
	if errors.As(err, &none) {
		return none.Error() + ": `warden driver which` shows what a build would do"
	}
	if err != nil {
		return "the selected driver cannot be used: " + err.Error()
	}
	for _, d := range list {
		if d.Name == sel.value && sel.version != "" && d.Version != sel.version {
			return fmt.Sprintf("%s asks for %s@%s, and that is not the version found",
				sel.source, sel.value, sel.version)
		}
	}
	return ""
}

// askVersions gives each driver of list the version its file says, or why it
// does not say one.
func askVersions(list []listedDriver) {
	for i := range list {
		d := &list[i]
		if d.Found == "" {
			continue
		}
		at := &foundDriver{Name: d.Name, Path: d.Path}
		bin, err := describeDriver(at, time.After)
		if err != nil {
			d.Error = firstLine(err)
			continue
		}
		d.Version = bin.desc.Version
	}
}
