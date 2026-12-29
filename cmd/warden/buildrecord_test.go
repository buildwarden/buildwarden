package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
)

// A build takes its lock before anything of it is created: when the lock
// cannot be taken, no output directory and no stage directory exist
// (DRV-56).
func TestBuildLockTakenBeforeAnythingIsCreated(t *testing.T) {
	dir := inConfigFiles(t, "")
	write(t, dir, "build.sh", "true\n")
	cache := filepath.Join(t.TempDir(), "not-a-directory")
	write(t, filepath.Dir(cache), filepath.Base(cache), "")
	t.Setenv("XDG_CACHE_HOME", cache) // Linux
	t.Setenv("LocalAppData", cache)   // Windows
	if runtime.GOOS == "darwin" {
		t.Setenv("HOME", cache)
	}
	tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
	path := useFake(t, kindVM)
	args := parseBuildLine(t, "build", "--driver", "fake", "--tmpdir", tmp,
		"--output", out, "--script", "build.sh", dir)
	if _, err := prepareLine(buildCmd, args, driver.ModeBuild); err == nil {
		t.Fatal("prepare went on without the build's lock")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("output directory created without the lock: %v", err)
	}
	if entries, _ := os.ReadDir(tmp); len(entries) > 0 {
		t.Errorf("stage directory created without the lock: %v", entries)
	}

	// With a lock directory, the lock is held and the record names the stage
	// directory the script was staged in, until the build ends.
	inLocks(t)
	args = parseBuildLine(t, "build", "--driver", "fake", "--tmpdir", tmp,
		"--output", out, "--script", "build.sh", dir)
	p, err := prepareLine(buildCmd, args, driver.ModeBuild)
	if err != nil {
		t.Fatal(err)
	}
	req, done := p.req, p.done
	ids, err := heldBuildIDs()
	if err != nil || len(ids) != 1 {
		t.Fatalf("held builds %v, %v; want the one being prepared", ids, err)
	}
	rec, err := readRecord(buildFiles("fake", ids[0])+".json", "fake", ids[0])
	if err != nil {
		t.Fatal(err)
	}
	if rec.StageDir != filepath.Dir(req.BuildScript) || rec.Path != path ||
		rec.TempDir != tmp || rec.Contract != contractVersion {
		t.Errorf("record %+v for a build staged at %s", rec, req.BuildScript)
	}
	done(false)
	if names := lockDirFiles(t); len(names) != 0 {
		t.Errorf("a build that ended left %v", names)
	}
	if _, err := os.Stat(rec.StageDir); !os.IsNotExist(err) {
		t.Errorf("stage directory left: %v", err)
	}
}

// parseBuildLine parses a command line's flags into warden's flag variables,
// as rootCmd does, and returns its positional arguments.
func parseBuildLine(t *testing.T, args ...string) []string {
	t.Helper()
	resetCommandFlags(t)
	prepareDriverFlags(args)
	c, rest, err := rootCmd.Find(args)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.ParseFlags(rest); err != nil {
		t.Fatal(err)
	}
	return c.Flags().Args()
}
