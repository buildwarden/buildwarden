package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/spf13/cobra"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/firecracker"
	"github.com/buildwarden/buildwarden/driver/hyperv"
)

var cleanCmd = &cobra.Command{
	Use:   "clean",
	Short: "Remove orphaned warden containers, networks, and images",
	Long: `Remove containers, networks, and per-build images left behind by
interrupted or crashed warden builds. Only removes resources that are not
associated with a currently running warden process.

What is removed is the selected driver's: the one named (--driver,
WARDEN_DRIVER or the config file), else the installed one a build would use. Name
the driver to clean up after its builds: --driver podman removes what container
builds left in Podman. No driver is downloaded: with none installed that fits and
none named, there is only --cache to do. finch, podman and docker also remove what
warden kept of the builds of the old container driver. A build of yours that is
still running is kept, whatever its driver.

With --driver firecracker it needs no container runtime: it kills VMMs left
on a network slot by a warden that did not exit cleanly (or by --keep-vms)
and removes the work dirs and per-build rootfs copies of builds that are no
longer running. With --driver hyperv it likewise needs no container runtime:
it removes the build and relay VMs, ephemeral build switch and work dir of
each build that is no longer running (including VMs kept with --keep-vms).

Nothing that a later build would reuse is removed: prepared and downloaded
VM images and the support images stay. --cache also
removes warden's whole cache directory, so the next VM build downloads and
prepares its images again. The copies of what driver registries said go with it;
the drivers that warden driver install installed stay.`,
	RunE: runClean,
}

var flagCleanCache bool

func init() {
	cleanCmd.Flags().BoolVar(&flagCleanCache, "cache", false,
		"also remove the whole cache (prepared and downloaded VM images)")
	rootCmd.AddCommand(cleanCmd)
}

func runClean(cmd *cobra.Command, args []string) error {
	cfg, err := announcedConfig()
	if err != nil {
		return err
	}
	c, err := chosenDriver(cfg, reachInstalled)
	if errors.Is(err, errNoneFits) {
		// No driver could have run a build here, or it was removed since: there
		// is none to call, and the cache is warden's own.
		log.Info(fmt.Sprintf("no installed driver fits %s (%s), so there are no "+
			"builds to clean up after; name a driver to clean up after its builds",
			c.guest, c.guestSource))
		finishClean(0)
		return nil
	}
	var missing *notInstalledError
	if errors.As(err, &missing) {
		return driver.Fixable("`warden driver install "+missing.name+"`, then clean again",
			"%s", missing.Error())
	}
	if err != nil {
		return c.explain(err, sourceGuestEnv)
	}
	c.reportUnnamed(cfg.Output.Verbose, log.Info)
	sd := c.sd
	if err := checkOldSettings(cfg, sd.name()); err != nil {
		return err
	}
	if sd.bin != nil {
		return cleanBinary(cfg, sd)
	}
	// The driver's settings are resolved, and refused, before anything is
	// removed, where a driver binary's clean is probed.
	if _, err := linkedSettings(cfg, sd, "clean"); err != nil {
		return err
	}
	removed := cleanAfterLinkedBuilds(sd.name())
	var clean func(io.Writer, string) int
	switch sd.name() {
	case "firecracker":
		clean = firecracker.Clean
	case "hyperv":
		clean = hyperv.Clean
	}
	// qemu has no clean of its own beyond dead builds; the container
	// runtime is not a linked driver's to clean (Decision 16).
	if clean != nil {
		tempDir, err := resolveTempDir(cfg)
		if err != nil {
			return err
		}
		removed += clean(os.Stderr, tempDir)
	}
	finishClean(removed)
	return nil
}

// cleanAfterLinkedBuilds removes the stage directory, record and lock of each
// dead build of the driver drv. The drivers are linked into warden and have
// no reap: what a dead build's driver left is found by the driver's own
// cleanup, which follows. A file that cannot be removed is reported and does
// not stop the rest.
func cleanAfterLinkedBuilds(drv string) int {
	n, err := cleanDeadBuilds(drv, nil, os.Stderr)
	if err != nil {
		log.Error(fmt.Sprintf("cleaning up after dead builds: %v", err))
	}
	return n
}

// finishClean handles the cache (removed with --cache, else its size noted)
// and reports the count.
func finishClean(removed int) {
	if flagCleanCache {
		if cleanCache() {
			removed++
		}
	} else if size := dirSize(driver.CacheDir(), installedFolders()); size > 0 {
		fmt.Fprintf(os.Stderr, "Kept the cache (%d MB, %s); --cache removes it\n",
			size/(1024*1024), driver.CacheDir())
	}

	if removed == 0 {
		fmt.Println("Nothing to clean.")
	} else {
		fmt.Printf("Removed %d resource(s).\n", removed)
	}
}

// installedFolders are the folders of installed drivers, which are not cache:
// the one in use, and the default one, which on Windows lies in the cache's
// directory whether or not WARDEN_DRIVER_DIR names another.
func installedFolders() []string {
	var keep []string
	h := thisFolderHost()
	if f, err := h.folder(); err == nil && f.dir != "" {
		keep = append(keep, f.dir)
	}
	if f := h.defaultFolder(); f.dir != "" {
		keep = append(keep, f.dir)
	}
	return keep
}

// removeAllBut is os.RemoveAll of dir, but for the directories keep and what
// they are in.
func removeAllBut(dir string, keep []string) error {
	holds := func(k string) bool {
		rel, err := filepath.Rel(dir, k)
		return err == nil && filepath.IsLocal(rel)
	}
	if !slices.ContainsFunc(keep, holds) {
		return os.RemoveAll(dir)
	}
	if isOneOf(dir, keep) {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	errs := []error{err}
	for _, e := range entries {
		errs = append(errs, removeAllBut(filepath.Join(dir, e.Name()), keep))
	}
	return errors.Join(errs...)
}

// isOneOf reports whether dir is one of dirs. It compares by filepath.Rel, as
// removeAllBut finds a kept folder: Rel cleans both paths and on Windows
// ignores letter case, as the file system does, where comparing the strings
// would walk into a kept folder and then not know it.
func isOneOf(dir string, dirs []string) bool {
	return slices.ContainsFunc(dirs, func(d string) bool {
		rel, err := filepath.Rel(dir, d)
		return err == nil && rel == "."
	})
}

// cleanCache removes warden's cache directory (clean --cache), but for a folder
// of installed drivers in it.
func cleanCache() bool {
	dir, keep := driver.CacheDir(), installedFolders()
	size := dirSize(dir, keep)
	if size == 0 {
		return false
	}
	if err := removeAllBut(dir, keep); err != nil {
		fmt.Fprintf(os.Stderr, "Removing the cache %s: %v\n", dir, err)
		return false
	}
	fmt.Fprintf(os.Stderr, "Removed the cache (%d MB, %s)\n", size/(1024*1024), dir)
	return true
}

// dirSize is the total size of the files under dir (0 if it does not exist),
// without those of the directories skip.
func dirSize(dir string, skip []string) int64 {
	var size int64
	_ = filepath.Walk(dir, func(path string, fi os.FileInfo, _ error) error {
		if isOneOf(path, skip) {
			return filepath.SkipDir
		}
		if fi != nil && !fi.IsDir() {
			size += fi.Size()
		}
		return nil
	})
	return size
}

// cleanBinary is warden clean for a driver binary (the design's warden
// clean): it probes the driver's clean with this invocation's flags and
// config file, so a value the driver refuses stops it before anything is
// removed; then it reaps every dead build from its record; then it runs the
// driver's clean with every held build, of any driver, as keep_ids. A failed reap keeps that
// build's files, and clean exits 1 at the end.
func cleanBinary(cfg *Config, sd *selectedDriver) error {
	bin := sd.bin
	tempDir, err := resolveTempDir(cfg)
	if err != nil {
		return err
	}
	cleanReq := func(keep []string, probe bool) map[string]any {
		req := withConfig(map[string]any{"contract": bin.contract,
			"keep_ids": nonNil(keep), "cache": flagCleanCache, "tmpdir": tempDir,
			"args": driverFlags.argsFor("clean")}, absConfigFile(cfg))
		if probe {
			req["probe"] = true
		}
		return req
	}
	if bin.desc.lists("clean") {
		if _, err := bin.call("clean", cleanReq(nil, true),
			callOpts{limit: probeLimit}); err != nil {
			return err
		}
	}
	removed := 0
	reap := func(rec buildRecord, stateFile string) error {
		rb, err := recordDriver(rec, sd)
		if err != nil {
			return err
		}
		res, err := rb.call("reap", reapRequest(rec, stateFile, rb.contract),
			callOpts{argv: []string{rec.ID}})
		removed += resultInt(res, "removed")
		return err
	}
	n, reapErr := cleanDeadBuilds(sd.name(), reap, os.Stderr)
	removed += n
	if contains(runtimeDrivers, sd.name()) {
		// What the old container driver's builds left in the runtime is in the
		// clean of the driver that took its place, below. The files warden made
		// for them go here, and nothing is reaped: the file such a record names
		// can be the old copy, which warden runs no more.
		n, err := cleanDeadBuilds(oldContainer, nil, os.Stderr)
		removed += n
		reapErr = errors.Join(reapErr, err)
	}
	if bin.desc.lists("clean") {
		keep, err := heldBuildIDs()
		if err != nil {
			return err
		}
		res, err := bin.call("clean", cleanReq(keep, false), callOpts{})
		if err != nil {
			return err
		}
		removed += resultInt(res, "removed")
	}
	finishClean(removed)
	if reapErr != nil {
		return fmt.Errorf("cleaning up after dead builds: %w", reapErr)
	}
	return nil
}

// recordDriver is the driver binary that reaps the dead build rec: the file
// its record names, or the one named with --driver for this clean. A file
// that is gone or cannot be run is an error with the fix; one that changed
// since the build is run, with a line that says so.
func recordDriver(rec buildRecord, sd *selectedDriver) (*execDriver, error) {
	if sd.found.Found == foundPath {
		return sd.bin, nil
	}
	if reason := unrunnable(rec.Path, isWindows); reason != "" {
		fix := fmt.Sprintf("reap it with the driver's file named: warden clean "+
			"--driver /path/to/%s", driverFileName(rec.Driver, isWindows))
		return nil, driver.Fixable(fix, "the driver %s that ran build %s %s",
			driver.EscapeOutside(rec.Path), rec.ID, reason)
	}
	if sum, err := fileSHA256(rec.Path); err == nil && rec.SHA256 != "" && sum != rec.SHA256 {
		log.Info(fmt.Sprintf("the driver %s has changed since build %s; reaping with it",
			driver.EscapeOutside(rec.Path), rec.ID))
	}
	return &execDriver{found: &foundDriver{Name: rec.Driver, Path: rec.Path},
		desc: sd.bin.desc, contract: rec.Contract, after: sd.bin.after,
		teardown: sd.bin.teardown}, nil
}
