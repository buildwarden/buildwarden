package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/spf13/cobra"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/internal/build"
	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/console"
	"github.com/buildwarden/buildwarden/internal/drivers"
)

var cleanCmd = &cobra.Command{
	Use:   "clean",
	Short: "Remove orphaned warden containers, networks, and images",
	Long: `Remove containers, networks, and per-build images left behind by
interrupted or crashed warden builds. Only removes resources that are not
associated with a currently running warden process.

What is removed is the selected driver's: the one named (--driver,
WARDEN_DRIVER or the config file), else the installed one a build would use. Name
a driver to clean up after its builds. No driver is downloaded: with none
installed that fits and none named, there is only --cache to do. The driver of a
container runtime also removes what warden kept of the builds of the old
container driver. A build of yours that is still running is kept, whatever its
driver.

Nothing that a later build would reuse is removed: prepared and downloaded
VM images and the support images stay. --cache also
removes warden's whole cache directory, so the next VM build downloads and
prepares its images again. The copies of what driver registries said go with it;
the drivers that warden driver install installed stay.

See "warden clean --driver <name> --help" for what a driver does and takes.`,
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
	c, err := driverFlags.Chosen(cfg, drivers.ReachInstalled)
	if errors.Is(err, drivers.ErrNoneFits) {
		// No driver could have run a build here, or it was removed since: there
		// is none to call, and the cache is warden's own.
		console.Log.Info(fmt.Sprintf("no installed driver fits %s (%s), so there are no "+
			"builds to clean up after; name a driver to clean up after its builds",
			c.Guest, c.GuestSource))
		finishClean(0)
		return nil
	}
	var missing *drivers.NotInstalledError
	if errors.As(err, &missing) {
		return driver.Fixable("`warden driver install "+missing.Name+"`, then clean again",
			"%s", missing.Error())
	}
	if err != nil {
		return c.Explain(err, config.SourceGuestEnv)
	}
	c.ReportUnnamed(cfg.Output.Verbose, console.Log.Info)
	sd := c.Driver
	if err := drivers.CheckOldSettings(cfg, sd.Name()); err != nil {
		return err
	}
	tempDir, err := build.ResolveTempDir(cfg, "")
	if err != nil {
		return err
	}
	removed, err := drivers.Clean(cfg, sd, map[string]any{"cache": flagCleanCache,
		"tmpdir": tempDir, "args": driverFlags.ArgsFor("clean")})
	var dead *drivers.DeadBuildsError
	if err != nil && !errors.As(err, &dead) {
		return err
	}
	finishClean(removed)
	return err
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
	h := drivers.ThisFolderHost()
	if f, err := h.Folder(); err == nil && f.Dir != "" {
		keep = append(keep, f.Dir)
	}
	if f := h.DefaultFolder(); f.Dir != "" {
		keep = append(keep, f.Dir)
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
