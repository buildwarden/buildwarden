package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/buildwarden/buildwarden/driver"
)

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
		// can be the old driver, which warden runs no more.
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
