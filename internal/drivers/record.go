package drivers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/buildwarden/buildwarden/driver"
)

// ContractVersion is the driver contract version warden speaks
// (specs/driver-contract/v1.md).
const ContractVersion = 1

// Record is a build's record, build-<driver>-<id>.json in the lock
// directory, written before anything else of the build is created: what a
// later warden needs to reap the build, and to attach to it, whoever runs
// it and from wherever (DRV-59, DRV-60). It holds no secret: no claim token,
// and no value read from a config file, which it names.
type Record struct {
	Driver string `json:"driver"`
	ID     string `json:"build_id"`
	// Path and SHA256 are the driver binary's.
	Path   string `json:"path"`
	SHA256 string `json:"sha256,omitempty"`
	// Linked is read alone: a warden that had old driver copies compiled in wrote
	// it for a build of one, with its own path. Nothing reaps such a build but the
	// driver's clean.
	Linked   bool   `json:"linked,omitempty"`
	Contract int    `json:"contract"`
	TempDir  string `json:"tmpdir"`
	StageDir string `json:"stage_dir"`
	// ConfigFile and Args are the config_file and args run was started with.
	ConfigFile string   `json:"config_file,omitempty"`
	Args       []string `json:"args"`
}

// buildIDPattern is the form of a build ID (DRV-40).
var buildIDPattern = regexp.MustCompile(`^[a-z0-9]{8}$`)

// LiveBuild is warden's hold on one build: the build lock, and beside it the
// build's record and the driver's state file.
type LiveBuild struct {
	Lock   *driver.BuildLock
	Record Record
}

// BuildFiles is the path, without its extension, of a build's three files.
func BuildFiles(driverName, id string) string {
	return filepath.Join(driver.LockDir(), driver.BuildLockName(driverName, id))
}

// StartRecord takes the build's lock and then writes its record, before
// anything else of the build exists (DRV-56). A record that cannot be written
// removes the lock again.
func StartRecord(rec Record) (*LiveBuild, error) {
	lock, err := driver.TakeBuildLock(rec.Driver, rec.ID)
	if err != nil {
		return nil, err
	}
	if err := writeRecord(BuildFiles(rec.Driver, rec.ID)+".json", rec); err != nil {
		_ = lock.Remove()
		return nil, fmt.Errorf("writing the build record: %w", err)
	}
	return &LiveBuild{Lock: lock, Record: rec}, nil
}

// writeRecord writes rec to path through a temporary file, so a reader never
// sees half a record.
func writeRecord(path string, rec Record) error {
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// StatePath is the driver's state file of the build (DRV-61).
func (b *LiveBuild) StatePath() string {
	return BuildFiles(b.Record.Driver, b.Record.ID) + ".state"
}

// End removes the build's state file, record and lock, the build having
// ended cleanly: its driver tore down what it made.
func (b *LiveBuild) End() error {
	return RemoveBuildFiles(BuildFiles(b.Record.Driver, b.Record.ID), b.Lock)
}

// Keep releases the lock and leaves the three files for warden clean: the
// build's leftovers remain.
func (b *LiveBuild) Keep() { b.Lock.Release() }

// RemoveBuildFiles removes the state file and the record at base, then the
// lock file, which l holds.
func RemoveBuildFiles(base string, l *driver.BuildLock) error {
	var errs []error
	for _, p := range []string{base + ".state", base + ".json"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		l.Release()
		return errors.Join(errs...)
	}
	return l.Remove()
}

// reapFunc runs the driver's reap for a dead build, with the record's values
// and the state file's path (DRV-60).
type reapFunc func(rec Record, stateFile string) error

// buildLocks lists the lock files of the driver's builds, with each build's
// ID.
func buildLocks(driverName string) (map[string]string, error) {
	pattern := filepath.Join(driver.LockDir(), driver.BuildLockName(driverName, "*")+".lock")
	paths, err := filepath.Glob(pattern)
	if err != nil {
		return nil, err
	}
	locks := map[string]string{}
	prefix := driver.BuildLockName(driverName, "")
	for _, p := range paths {
		id := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(p), prefix), ".lock")
		if buildIDPattern.MatchString(id) {
			locks[id] = p
		}
	}
	return locks, nil
}

// buildLockForm is the file name of a build's lock, of any driver, and the
// build's ID in it.
var buildLockForm = regexp.MustCompile(`^build-[a-z][a-z0-9]{0,31}-([a-z0-9]{8})\.lock$`)

// HeldBuildIDs are the IDs of the builds whose locks are held, whatever their
// driver: the live builds this user's warden can see, which clean is sent as
// keep_ids (DRV-58). Two drivers can share one runtime, as the old container
// driver and podman, and the clean of one finds what the other's builds made.
func HeldBuildIDs() ([]string, error) {
	paths, err := filepath.Glob(filepath.Join(driver.LockDir(), "build-*.lock"))
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, p := range paths {
		m := buildLockForm.FindStringSubmatch(filepath.Base(p))
		if m == nil {
			continue
		}
		id := m[1]
		l, held, err := driver.TryBuildLock(p)
		switch {
		case err != nil:
			return nil, err
		case held:
			ids = append(ids, id)
		case l != nil:
			l.Release()
		}
	}
	return ids, nil
}

// cleanDeadBuilds cleans up after every build of the driver whose lock nobody
// holds. It runs reap, when the driver has one, with the record's values; then it
// removes the build's stage directory, which is warden's own; and when reap
// succeeded, or there is none, it removes the state file, the record and the lock.
// A lock with no record is a build that died before it created anything, and its
// file is removed. A failed reap keeps the three files for the next clean, and its
// error is returned at the end, after every other build was cleaned. It reports how
// many builds it cleaned up after.
func cleanDeadBuilds(driverName string, reap reapFunc, log io.Writer) (int, error) {
	locks, err := buildLocks(driverName)
	if err != nil {
		return 0, err
	}
	cleaned := 0
	var errs []error
	for id, p := range locks {
		l, held, err := driver.TryBuildLock(p)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if held || l == nil {
			continue
		}
		base := strings.TrimSuffix(p, ".lock")
		rec, err := ReadRecord(base+".json", driverName, id)
		if errors.Is(err, os.ErrNotExist) {
			if err := l.Remove(); err != nil {
				errs = append(errs, err)
			}
			continue
		}
		if err != nil {
			l.Release()
			errs = append(errs, err)
			continue
		}
		fmt.Fprintf(log, "Cleaning up after build %s (%s)\n", id, driverName)
		var reapErr error
		if reap != nil && !rec.Linked {
			reapErr = reap(rec, base+".state")
		}
		if err := removeStageDir(rec); err != nil {
			errs = append(errs, err)
		}
		if reapErr != nil {
			l.Release()
			errs = append(errs, fmt.Errorf("build %s: %w", id, reapErr))
			continue
		}
		if err := RemoveBuildFiles(base, l); err != nil {
			errs = append(errs, err)
			continue
		}
		cleaned++
	}
	return cleaned, errors.Join(errs...)
}

// ReadRecord reads the record at path, and checks that it is the record of
// the driver's build id.
func ReadRecord(path, driverName, id string) (Record, error) {
	var rec Record
	data, err := os.ReadFile(path)
	if err != nil {
		return rec, err
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		return rec, fmt.Errorf("build record %s: %w", path, err)
	}
	if rec.Driver != driverName || rec.ID != id {
		return rec, fmt.Errorf("build record %s is of build %s (%s)", path, rec.ID,
			rec.Driver)
	}
	return rec, nil
}

// removeStageDir removes the build's stage directory, and only a directory
// of that build's name: a record is a file in the user's cache, and what it
// names is not removed unless it is the stage directory warden made.
func removeStageDir(rec Record) error {
	if rec.StageDir == "" {
		return nil
	}
	if filepath.Base(rec.StageDir) != stageDirName(rec.ID) || !filepath.IsAbs(rec.StageDir) {
		return fmt.Errorf("build record of %s names %s as its stage directory; "+
			"not removed", rec.ID, rec.StageDir)
	}
	return os.RemoveAll(rec.StageDir)
}

// stageDirName is the base name of the stage directory of the build id.
func stageDirName(id string) string { return "warden-stage-" + id }

// StageDir is the stage directory of the build id under tmpdir, the system's
// temporary directory when tmpdir is empty.
func StageDir(tmpdir, id string) string {
	if tmpdir == "" {
		tmpdir = os.TempDir()
	}
	return filepath.Join(tmpdir, stageDirName(id))
}
