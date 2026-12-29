package drivers

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/console"
)

// Clean is warden clean for a driver (the design's warden clean): it probes
// the driver's clean with this invocation's flags and config file, so a value the
// driver refuses stops it before anything is removed; then it reaps every dead
// build from its record; then it runs the driver's clean with every held build, of
// any driver, as keep_ids. A failed reap keeps that build's files, and clean exits
// 1 at the end.
//
// It returns how many resources went. A *DeadBuildsError is of the reaping alone:
// the rest was done. more is what the command line and the config file say of the
// driver's clean, in its request's terms.
func Clean(cfg *config.Config, sd *Selected, more map[string]any) (int, error) {
	bin := sd.Bin
	cleanReq := func(keep []string, probe bool) map[string]any {
		req := WithConfig(map[string]any{"contract": bin.Contract,
			"keep_ids": NonNil(keep)}, config.AbsFile(cfg))
		maps.Copy(req, more)
		if probe {
			req["probe"] = true
		}
		return req
	}
	if bin.Desc.Lists("clean") {
		if _, err := bin.Call("clean", cleanReq(nil, true),
			CallOptions{Limit: ProbeLimit}); err != nil {
			return 0, err
		}
	}
	removed := 0
	reap := func(rec Record, stateFile string) error {
		rb, err := recordDriver(rec, sd)
		if err != nil {
			return err
		}
		res, err := rb.Call("reap", reapRequest(rec, stateFile, rb.Contract),
			CallOptions{Argv: []string{rec.ID}})
		removed += ResultInt(res, "removed")
		return err
	}
	n, reapErr := cleanDeadBuilds(sd.Name(), reap, os.Stderr)
	removed += n
	if slices.Contains(config.RuntimeDrivers, sd.Name()) {
		// What the old container driver's builds left in the runtime is in the
		// clean of the driver that took its place, below. The files warden made
		// for them go here, and nothing is reaped: the file such a record names
		// can be the old driver, which warden runs no more.
		n, err := cleanDeadBuilds(OldContainer, nil, os.Stderr)
		removed += n
		reapErr = errors.Join(reapErr, err)
	}
	if bin.Desc.Lists("clean") {
		keep, err := HeldBuildIDs()
		if err != nil {
			return removed, err
		}
		res, err := bin.Call("clean", cleanReq(keep, false), CallOptions{})
		if err != nil {
			return removed, err
		}
		removed += ResultInt(res, "removed")
	}
	if reapErr != nil {
		return removed, &DeadBuildsError{reapErr}
	}
	return removed, nil
}

// DeadBuildsError is why some dead builds are not cleaned up after.
type DeadBuildsError struct{ err error }

func (e *DeadBuildsError) Error() string {
	return "cleaning up after dead builds: " + e.err.Error()
}
func (e *DeadBuildsError) Unwrap() error { return e.err }

// recordDriver is the driver binary that reaps the dead build rec: the file
// its record names, or the one named with --driver for this clean. A file
// that is gone or cannot be run is an error with the fix; one that changed
// since the build is run, with a line that says so.
func recordDriver(rec Record, sd *Selected) (*Exec, error) {
	if sd.Found.Found == FoundByPath {
		return sd.Bin, nil
	}
	if reason := unrunnable(rec.Path, IsWindows); reason != "" {
		fix := fmt.Sprintf("reap it with the driver's file named: warden clean "+
			"--driver /path/to/%s", FileName(rec.Driver, IsWindows))
		return nil, driver.Fixable(fix, "the driver %s that ran build %s %s",
			driver.EscapeOutside(rec.Path), rec.ID, reason)
	}
	if sum, err := FileSHA256(rec.Path); err == nil && rec.SHA256 != "" && sum != rec.SHA256 {
		console.Log.Info(
			fmt.Sprintf("the driver %s has changed since build %s; reaping with it",
				driver.EscapeOutside(rec.Path), rec.ID),
		)
	}
	return &Exec{Found: &Found{Name: rec.Driver, Path: rec.Path},
		Desc: sd.Bin.Desc, Contract: rec.Contract, after: sd.Bin.after,
		teardown: sd.Bin.teardown}, nil
}
