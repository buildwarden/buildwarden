package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/drivers"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// The error when nothing fits names every candidate with its reason, and its
// fix how the command takes another guest: a build's flag, or for a command
// without one the variable. Only the default guest's fix points at a container
// build.
func TestNoDriverFits(t *testing.T) {
	dir := inDriverDir(t, "[drivers]\nprefer = [\"gone\", \"one\"]\n")
	arch := runtime.GOARCH
	wardentest.PutTestDriver(t, dir, "one", "container:linux/"+arch)
	own := runtime.GOOS + "/" + arch
	const fix = "install what one of them lacks, ask for another guest with "
	const orName = ", or name a driver with --driver"
	reasons := func(guest string) string {
		return `, and WARDEN_DRIVER_INSTALL is "never"` +
			":\n  gone: not installed\n  one: runs container:linux/" + arch +
			", not " + guest
	}
	for _, tc := range []struct {
		args     []string
		env      string
		msg, fix string
	}{
		{args: []string{"build"},
			msg: "no installed driver fits vm:" + own + " (this machine's own)" + reasons("vm:"+own),
			fix: fix + "--guest" + orName + "; a container build is --guest container:linux"},
		{args: []string{"shell", "--guest", "windows"},
			msg: "no installed driver fits vm:windows/" + arch + " (--guest)" + reasons("vm:windows/"+arch),
			fix: fix + "--guest" + orName},
		{args: []string{"doctor"}, env: "plan9",
			msg: "no installed driver fits vm:plan9/" + arch + " (WARDEN_GUEST)" + reasons("vm:plan9/"+arch),
			fix: fix + "WARDEN_GUEST" + orName},
	} {
		t.Setenv(config.SourceGuestEnv, tc.env)
		_, err := runWarden(t, tc.args...)
		wardentest.WantFixable(t, err, tc.msg, tc.fix)
	}
}

// Help does not fail when nothing fits: one line says so in place of the
// driver's flags.
func TestHelpWhenNoDriverFits(t *testing.T) {
	inDriverDir(t, "[drivers]\nprefer = [\"gone\"]\n")
	out, err := runWarden(t, "build", "--guest", "linux/amd64", "--help")
	if err != nil || !strings.Contains(out, "Flags of the driver: not shown: no installed driver "+
		"fits vm:linux/amd64 (--guest); see 'warden driver which'\n") {
		t.Errorf("%v\n%s", err, out)
	}
}

// driver which --json, for a list and for a named driver, selected and not.
func TestDriverWhichJSON(t *testing.T) {
	arch := runtime.GOARCH
	dir := inDriverDir(t, "")
	two := wardentest.PutTestDriver(t, dir, "two", "vm:linux/"+arch)
	t.Setenv(config.EnvDriverPrefer, "gone,two,vz")
	name := "two"
	at := func(state, reason string) drivers.Candidate {
		return drivers.Candidate{Name: "two", Path: two, Found: drivers.FoundOnPath, State: state,
			Reason: reason}
	}
	gone := drivers.Candidate{Name: "gone", State: drivers.CandidatePassedOver, Reason: "not installed"}
	notRun := "runs vm:linux/" + arch + ", not vm:plan9/" + arch
	for _, tc := range []struct {
		args []string
		want choiceJSON
		err  string // the first words of the error
	}{
		{[]string{"--guest", "linux"}, choiceJSON{Guest: "vm:linux/" + arch,
			GuestSource: "--guest", Driver: &name, DriverSource: "first that fits",
			Candidates: []drivers.Candidate{gone, at(drivers.CandidateSelected, ""),
				{Name: "vz", State: "not-considered"}}}, ""},
		{[]string{"--driver", "two"}, choiceJSON{Guest: "vm:linux/" + arch,
			GuestSource: "the driver's first", Driver: &name, DriverSource: "--driver",
			Candidates: []drivers.Candidate{at(drivers.CandidateSelected, "")}}, ""},
		{[]string{"--driver", "two", "--guest", "plan9"}, choiceJSON{Guest: "vm:plan9/" + arch,
			GuestSource: "--guest", DriverSource: "--driver",
			Candidates: []drivers.Candidate{at(drivers.CandidatePassedOver, notRun)}}, `driver "two": ` + notRun},
	} {
		out, err := runWarden(t, append([]string{"driver", "which", "--json"}, tc.args...)...)
		if (err == nil) != (tc.err == "") || err != nil && err.Error() != tc.err {
			t.Errorf("%q: error %v, want %q", tc.args, err, tc.err)
		}
		var got choiceJSON
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("%q: %v\n%s", tc.args, err, out)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: got\n%swant %+v", tc.args, out, tc.want)
		}
	}
}

// A named driver is the only candidate, whatever else would fit, and its line
// says who named it and whose guest it runs.
func TestNamedDriverIsTheOnlyCandidate(t *testing.T) {
	arch := runtime.GOARCH
	dir := inDriverDir(t, "[runtime]\ndriver = \"one\"\nguest = \"linux\"\n")
	wardentest.PutTestDriver(t, dir, "one", "vm:linux/"+arch+",vm:plan9/"+arch)
	wardentest.PutTestDriver(t, dir, "two", "vm:linux/"+arch)
	t.Setenv(config.EnvDriverPrefer, "two")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "driver: one for vm:linux/" + arch +
			" (driver: [runtime] driver; guest: [runtime] guest)\n"},
		{[]string{"--driver", "two"}, "driver: two for vm:linux/" + arch +
			" (driver: --driver; guest: [runtime] guest)\n"},
		{[]string{"--guest=plan9"}, "driver: one for vm:plan9/" + arch +
			" (driver: [runtime] driver; guest: --guest)\n"},
	} {
		if out, err := runWarden(t, append([]string{"driver", "which"}, tc.args...)...); err !=
			nil || out != tc.want {
			t.Errorf("%q: %v\n%swant\n%s", tc.args, err, out, tc.want)
		}
	}
	_, err := runWarden(t, "build", "--driver", "two", "--guest", "plan9")
	wardentest.WantFixable(t, err, `driver "two": runs vm:linux/`+arch+", not vm:plan9/"+arch,
		"ask for a guest it runs with --guest, or name another driver with --driver")
}

// A named driver that gives no usable describe is refused as one that does not
// fit is: by the first of the four that does not hold, its versions after its
// guests (DRV-5), with where it was found and the guest asked for.
func TestNamedDriverOfAnotherContract(t *testing.T) {
	arch := runtime.GOARCH
	dir := inDriverDir(t, "")
	old := wardentest.PutTestDriver(t, dir, "old", "vm:linux/"+arch)
	t.Setenv("WARDEN_TEST_DESCRIBE_old", "contract-9")
	bad := wardentest.PutTestDriver(t, dir, "bad", "vm:linux/"+arch)
	t.Setenv("WARDEN_TEST_DESCRIBE_bad", "wrong-name")
	const versions = "speaks driver contract 9, and warden speaks 1"
	notRun := "runs vm:linux/" + arch + ", not vm:plan9/" + arch
	for _, tc := range []struct {
		name, guest        string
		path, wantGuest    string
		wantSource, reason string // reason is a part of it
	}{
		{"old", "", old, "vm:linux/" + arch, "the driver's first", versions},
		{"old", "plan9", old, "vm:plan9/" + arch, "--guest", notRun},
		{"bad", "plan9", bad, "vm:plan9/" + arch, "--guest", "name: the driver reports"},
		{"gone", "plan9", "", "vm:plan9/" + arch, "--guest", "gone"},
		{"gone", "", "", "", "", "gone"},
	} {
		args := []string{"driver", "which", "--json", "--driver", tc.name}
		if tc.guest != "" {
			args = append(args, "--guest", tc.guest)
		}
		out, err := runWarden(t, args...)
		if err == nil {
			t.Errorf("%q: no error", args)
		}
		var got choiceJSON
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("%q: %v\n%s", args, err, out)
		}
		k := got.Candidates[0]
		if got.Driver != nil || got.Guest != tc.wantGuest || got.GuestSource != tc.wantSource ||
			k.Path != tc.path || (k.Found == drivers.FoundOnPath) != (tc.path != "") ||
			k.State != drivers.CandidatePassedOver || !strings.Contains(k.Reason, tc.reason) {
			t.Errorf("%q printed\n%swant %+v", args, out, tc)
		}
	}
	for _, command := range []string{"build", "shell"} {
		_, err := runWarden(t, command, "--driver", "old")
		wardentest.WantFixable(t, err, `driver "old": `+versions,
			"update the driver, or warden, so they share a contract version")
		_, err = runWarden(t, command, "--driver", "old", "--guest", "plan9")
		wardentest.WantFixable(t, err, `driver "old": `+notRun,
			"ask for a guest it runs with --guest, or name another driver with --driver")
	}
}

// A build of a named driver asks for what it needs, and doctor and clean of
// it do not: doctor is what explains a missing program, and clean has to work
// once one is removed.
func TestNamedDriverWithItsProgramAbsent(t *testing.T) {
	dir := inDriverDir(t, "")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	wardentest.PutTestDriver(t, dir, "one", "vm:linux/"+runtime.GOARCH)
	t.Setenv("WARDEN_TEST_NEEDS_one", "one-tool")
	_, err := runWarden(t, "build", "--driver", "one")
	if err == nil || !strings.HasPrefix(err.Error(), `driver "one": one-tool is not on PATH`) {
		t.Errorf("build: %v, want the program named", err)
	}
	t.Setenv("WARDEN_TEST_CALL", "fixable")
	if _, err := runWarden(t, "doctor", "--driver", "one"); err == nil ||
		!strings.Contains(err.Error(), "the test driver refused") {
		t.Errorf("doctor: %v, want the driver's own report", err)
	}
	t.Setenv("WARDEN_TEST_CALL", "ok")
	stderr := wardentest.CaptureLog(t)
	if _, err := runWarden(t, "clean", "--driver", "one"); err != nil {
		t.Errorf("clean: %v", err)
	}
	if strings.Contains(stderr.String(), "driver:") {
		t.Errorf("clean of a named driver printed the selection line:\n%s", stderr)
	}
}

// With no driver named, clean, setup, image prepare and doctor use the one a
// build would, and say which: on stderr, and doctor in its report.
func TestOtherCommandsUseTheBuildsDriver(t *testing.T) {
	arch := runtime.GOARCH
	dir := inDriverDir(t, "[runtime]\nguest = \"linux\"\n[drivers]\nprefer = [\"one\"]\n")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	wardentest.PutTestDriver(t, dir, "one", "vm:linux/"+arch)
	line := "driver: one for vm:linux/" + arch +
		" (driver: first that fits; guest: [runtime] guest)\n"
	for _, args := range [][]string{{"clean"}, {"setup"}, {"image", "prepare"}} {
		stderr := wardentest.CaptureLog(t)
		_, _ = runWarden(t, args...)
		if !strings.Contains(stderr.String(), "\n[warden] "+line) {
			t.Errorf("%q printed\n%swant %s", args, stderr, line)
		}
	}
	stderr := wardentest.CaptureLog(t)
	out, err := runWarden(t, "doctor")
	if err != nil || !strings.HasPrefix(out, "config: ") || !strings.Contains(out, "\n"+line) {
		t.Errorf("doctor: %v\n%s", err, out)
	}
	if strings.Contains(stderr.String(), "driver:") {
		t.Errorf("doctor's line is on stderr:\n%s", stderr)
	}
}

// warden shell stays with the driver a build would have, and names the
// command that has a shell.
func TestShellDoesNotMoveToAnotherDriver(t *testing.T) {
	dir := inDriverDir(t, "")
	wardentest.PutTestDriver(t, dir, "one", "vm:linux/"+runtime.GOARCH)
	wardentest.PutTestDriver(t, dir, "two", "vm:linux/"+runtime.GOARCH)
	t.Setenv("WARDEN_TEST_DESCRIBE_one", "no-shell")
	t.Setenv(config.EnvDriverPrefer, "one,two")
	stderr := wardentest.CaptureLog(t)
	_, err := runWarden(t, "shell", "--guest", "linux")
	wardentest.WantFixable(t, err, "warden shell is not supported by --driver one", "use warden build, "+
		"or warden shell --guest container:linux")
	if !strings.Contains(stderr.String(), "driver: one for vm:linux/") {
		t.Errorf("no selection line:\n%s", stderr)
	}
}

// --guest-os is refused before a driver is looked up, on every command and in
// both spellings (UX-03).
func TestFormerGuestFlag(t *testing.T) {
	inDriverDir(t, "[runtime]\ndriver = \"gone\"\n")
	for line, fix := range map[string]string{
		"build --guest-os windows":      "write --guest windows",
		"shell --guest-os=darwin":       "write --guest darwin",
		"build --guest-os":              "write --guest <os>",
		"image prepare --guest-os=beos": "write --guest beos",
	} {
		_, err := runWarden(t, strings.Fields(line)...)
		wardentest.WantFixable(t, err, "--guest-os is now --guest", fix)
	}
	if err := formerGuestFlag([]string{"build", "--", "--guest-os"}); err != nil {
		t.Errorf("an argument after --: %v", err)
	}
}

// DRV-12: a --guest that another flag took as its value is refused, since the
// scan selected the driver by it; and a driver's flag called as warden's on a
// command without --guest does not choose a guest.
func TestGuestScanAndParseAgree(t *testing.T) {
	wardentest.InConfigFiles(t, "")
	wardentest.UseFake(t, config.KindContainer)
	_, err := runWarden(t, "build", "--driver", "fake", "--greeting", "--guest", "linux")
	wardentest.WantFixable(t, err, "--guest was read as the value of --greeting",
		"give --greeting its value, or write --greeting=<value>")
	_, err = runWarden(t, "build", "--driver", "fake", "--output", "--guest",
		"container:linux")
	wardentest.WantFixable(t, err, "--guest was not read as warden's --guest", "write --guest=<value>")
	// Behind a flag of the command's own the scan does not find the command,
	// and the parse does: the guest is still the one that chose the driver.
	arch := runtime.GOARCH
	wardentest.UseTestDriver(t)
	t.Setenv("PATH", t.TempDir())
	wardentest.PutTestDriver(t, os.Getenv("PATH"), "one", "vm:plan9/"+arch+",vm:linux/"+arch)
	t.Setenv(config.EnvDriverPrefer, "one")
	empty := t.TempDir()
	for _, args := range [][]string{
		{"--guest=linux", "--driver", "one", "build", empty},
		{"--guest", "linux", "build", empty},
		{"--output", "o", "build", "--guest", "linux", empty},
		{"driver", "--guest", "linux", "which"},
	} {
		stderr := wardentest.CaptureLog(t)
		out, err := runWarden(t, args...)
		if err != nil && !strings.HasPrefix(err.Error(), "nothing names what to build in ") {
			t.Errorf("%q: %v, want it past the selection", args, err)
		}
		if !strings.Contains(stderr.String()+out, "driver: one for vm:linux/"+arch) {
			t.Errorf("%q did not select by --guest:\n%s%s", args, stderr, out)
		}
	}
	prepareDriverFlags([]string{"clean", "--driver", "one", "--guest", "windows"})
	if driverFlags.guestGiven {
		t.Error("clean was given a guest")
	}
	var fe *driver.FixableError
	if _, err = runWarden(t, "clean", "--driver", "one", "--guest", "windows"); !errors.As(err,
		&fe) || !strings.HasPrefix(fe.Msg, "unknown flag --guest") {
		t.Errorf("clean --guest: %v, want an unknown flag", err)
	}
}

// driver list marks a driver only when one is named, by path as by name.
func TestDriverListMarksANamedDriver(t *testing.T) {
	dir := inDriverDir(t, "")
	path := wardentest.PutTestDriver(t, dir, "one", "vm:linux/amd64")
	const pointer = "no driver is named: `warden driver which` shows the one a build would use"
	out, err := runWarden(t, "driver", "list")
	if err != nil || strings.Contains(out, "*") || !strings.HasSuffix(out, pointer+"\n") {
		t.Errorf("none named: %v\n%s", err, out)
	}
	for _, d := range []string{"one", filepath.Clean(path)} {
		out, err = runWarden(t, "driver", "list", "--driver", d)
		if err != nil || strings.Count(out, "*") != 1 || strings.Contains(out, pointer) {
			t.Errorf("%s named: %v\n%s", d, err, out)
		}
	}
}
