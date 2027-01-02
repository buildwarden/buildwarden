package drivers

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// The record holds what a later warden needs and nothing else: no secret and
// no value of the config file, which it names (DRV-59).
func TestBuildRecordHoldsNoSecret(t *testing.T) {
	wardentest.InLocks(t)
	live, err := StartRecord(Record{Driver: "fake", ID: "k3v9x2ab",
		Path: "/opt/warden-driver-fake", SHA256: "9f2c", Contract: 1, TempDir: "/t",
		StageDir: "/t/warden-stage-k3v9x2ab", ConfigFile: "/p/warden.toml",
		Args: []string{"--greeting=hi"}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = live.End() }()
	data, err := os.ReadFile(BuildFiles("fake", "k3v9x2ab") + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	var names []string
	for k := range fields {
		names = append(names, k)
	}
	sort.Strings(names)
	want := []string{"args", "build_id", "config_file", "contract", "driver",
		"path", "sha256", "stage_dir", "tmpdir"}
	if !slices.Equal(names, want) {
		t.Errorf("record fields %v, want %v", names, want)
	}
	// linked is read alone: it is of the old copies once compiled into warden.
	if got := reflect.TypeOf(Record{}).NumField(); got != len(want)+1 {
		t.Errorf("buildRecord has %d fields, the record %d and linked", got, len(want))
	}
}

// reap is given the record's values and the state file's path, not the
// invocation's; a failed reap keeps the state file, the record and the lock
// for the next clean, and a successful one lets clean remove them. The stage
// directory goes either way (DRV-57, DRV-60).
func TestCleanDeadBuildReap(t *testing.T) {
	wardentest.InLocks(t)
	rec := deadBuild(t, "fake", "aaaaaaaa", t.TempDir(), false)
	var got Record
	var gotState string
	failing := func(r Record, state string) error {
		got, gotState = r, state
		return errors.New("the runtime does not answer")
	}
	n, err := cleanDeadBuilds("fake", failing, io.Discard)
	if err == nil || n != 0 {
		t.Fatalf("a failed reap: cleaned %d, err %v", n, err)
	}
	if !reflect.DeepEqual(got, rec) ||
		gotState != BuildFiles("fake", "aaaaaaaa")+".state" {
		t.Errorf("reap given %+v, %s; want the record %+v", got, gotState, rec)
	}
	want := []string{"build-fake-aaaaaaaa.json", "build-fake-aaaaaaaa.lock",
		"build-fake-aaaaaaaa.state"}
	if names := wardentest.LockDirFiles(t); !slices.Equal(names, want) {
		t.Errorf("after a failed reap the lock directory holds %v, want %v", names, want)
	}
	if _, err := os.Stat(rec.StageDir); !os.IsNotExist(err) {
		t.Errorf("stage directory kept: %v", err)
	}

	n, err = cleanDeadBuilds("fake", func(Record, string) error { return nil },
		io.Discard)
	if err != nil || n != 1 {
		t.Fatalf("a successful reap: cleaned %d, err %v", n, err)
	}
	if names := wardentest.LockDirFiles(t); len(names) != 0 {
		t.Errorf("after a successful reap the lock directory holds %v", names)
	}
}

// A dead build of an old copy, which an earlier warden had linked in, has no reap;
// clean removes its stage directory, record and lock all the same. A live build, another driver's
// build and a lock with no record are handled as each needs.
func TestCleanDeadBuildsLinked(t *testing.T) {
	wardentest.InLocks(t)
	tmp := t.TempDir()
	dead := deadBuild(t, "qemu", "bbbbbbbb", tmp, true)
	deadBuild(t, "vz", "cccccccc", tmp, true)
	live, err := StartRecord(Record{Driver: "qemu", ID: "dddddddd",
		Linked: true, StageDir: StageDir(tmp, "dddddddd")})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = live.End() }()
	orphan, err := driver.TakeBuildLock("qemu", "eeeeeeee")
	if err != nil {
		t.Fatal(err)
	}
	orphan.Release()

	reaped := false
	n, err := cleanDeadBuilds("qemu", func(Record, string) error {
		reaped = true
		return nil
	}, io.Discard)
	if err != nil || n != 1 || reaped {
		t.Fatalf("cleaned %d, err %v, reap run %v; want 1, nil, false", n, err, reaped)
	}
	if _, err := os.Stat(dead.StageDir); !os.IsNotExist(err) {
		t.Errorf("a linked build's stage directory kept: %v", err)
	}
	want := []string{"build-qemu-dddddddd.json", "build-qemu-dddddddd.lock",
		"build-vz-cccccccc.json", "build-vz-cccccccc.lock", "build-vz-cccccccc.state"}
	if names := wardentest.LockDirFiles(t); !slices.Equal(names, want) {
		t.Errorf("lock directory holds %v, want %v", names, want)
	}
	ids, err := HeldBuildIDs()
	if err != nil || !slices.Equal(ids, []string{"dddddddd"}) {
		t.Errorf("held builds %v, %v; want the live one", ids, err)
	}
}

// A record that names a stage directory not of its build's name is not
// followed: nothing there is removed, and clean reports it.
func TestCleanDeadBuildStageDirMustBeTheBuilds(t *testing.T) {
	wardentest.InLocks(t)
	precious := t.TempDir()
	wardentest.Write(t, precious, "keep", "x")
	rec := deadBuild(t, "qemu", "ffffffff", t.TempDir(), true)
	rec.StageDir = precious
	if err := writeRecord(BuildFiles("qemu", "ffffffff")+".json", rec); err != nil {
		t.Fatal(err)
	}
	if _, err := cleanDeadBuilds("qemu", nil, io.Discard); err == nil {
		t.Error("a record naming another directory was cleaned without an error")
	}
	if _, err := os.Stat(filepath.Join(precious, "keep")); err != nil {
		t.Errorf("a directory the record named was removed: %v", err)
	}
}

// deadBuild leaves the files of a build of drv whose warden died: a record,
// a state file, a stage directory under tmp and a lock nobody holds.
func deadBuild(t *testing.T, drv, id, tmp string, linked bool) Record {
	t.Helper()
	rec := Record{Driver: drv, ID: id, Path: "/opt/warden-driver-" + drv,
		Linked: linked, Contract: ContractVersion, TempDir: tmp,
		StageDir:   StageDir(tmp, id),
		ConfigFile: filepath.Join(tmp, "warden.toml"), Args: []string{"--runtime=podman"}}
	if !linked {
		rec.SHA256 = "9f2c"
	}
	live, err := StartRecord(rec)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(rec.StageDir, 0o700); err != nil {
		t.Fatal(err)
	}
	wardentest.Write(t, rec.StageDir, "build.sh", "true\n")
	state := []byte(`{"runtime":"podman"}`)
	if err := os.WriteFile(live.StatePath(), state, 0o600); err != nil {
		t.Fatal(err)
	}
	live.Keep()
	return rec
}
