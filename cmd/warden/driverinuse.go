package main

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/buildwarden/buildwarden/driver"
)

// checkUnused refuses to replace or remove the installed driver called name, at
// path, while a build needs it: one that runs, or one that ended early or was
// kept and that warden clean cleans up after with this file. On Windows it
// refuses for any program that runs the file. what is the driver as a message
// names it, with its version when that is known.
//
// It sees the builds of the user who runs warden alone: the records are in each
// user's own cache, and another's cannot be read reliably. The guide and the
// commands' help say so for a folder that several users share, and no command
// prints it.
func checkUnused(name, path, what string) error {
	locks, err := buildLocks(name)
	if err != nil {
		return err
	}
	for _, id := range slices.Sorted(maps.Keys(locks)) {
		lock := locks[id]
		rec, err := readRecord(strings.TrimSuffix(lock, ".lock")+".json", name, id)
		// A build whose record cannot be read is not known to need this file.
		if err != nil || rec.Linked || !sameFile(rec.Path, path) {
			continue
		}
		l, held, err := driver.TryBuildLock(lock)
		if err != nil {
			return err
		}
		if held {
			return driver.Fixable("wait for the build, or stop it", "build %s is "+
				"running with %s", id, what)
		}
		if l == nil { // it ended meanwhile, and its files are gone
			continue
		}
		l.Release()
		return driver.Fixable("warden clean --driver "+name, "build %s, which ended "+
			"early or was kept, still needs %s", id, what)
	}
	if fileHeld(path) {
		return heldError(path)
	}
	return nil
}

func heldError(path string) error {
	return driver.Fixable("end the program that runs it", "%s is in use",
		driver.EscapeOutside(path))
}

// sameFile reports whether two paths name one file, links followed.
func sameFile(a, b string) bool {
	if a == b {
		return true
	}
	ai, aerr := os.Stat(a)
	bi, berr := os.Stat(b)
	return aerr == nil && berr == nil && os.SameFile(ai, bi)
}

// folderError is an error of the folder's own files.
func folderError(dir string, err error) error {
	return driver.Fixable(fmt.Sprintf("check that you may write to %s, or set %s to "+
		"another directory", driver.EscapeOutside(dir), envDriverDir), "%v", err)
}
