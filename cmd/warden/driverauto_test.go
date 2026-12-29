package main

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/console"
	"github.com/buildwarden/buildwarden/internal/drivers"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// The tests of a driver that a command installs by itself. The drivers are copies
// of the test binary, which are 0.1.0 and take their names from their files, and
// the registry is a directory or an https server of the test's own.

// newAutoBox is an installBox in which downloads are not turned off.
func newAutoBox(t *testing.T) *installBox {
	t.Helper()
	b := newInstallBox(t)
	t.Setenv(config.EnvDriverInstall, "")
	return b
}

// offer lists the stand-in driver name, which runs guests and needs the programs
// needs, both separated by commas, with its entry changed by change.
func (b *installBox) offer(name, guests, needs string, change map[string]any) {
	b.t.Helper()
	b.t.Setenv("WARDEN_TEST_GUESTS_"+name, guests)
	b.t.Setenv("WARDEN_TEST_NEEDS_"+name, needs)
	src := b.put(filepath.Join(b.t.TempDir(), drivers.FileName(name, drivers.IsWindows)),
		wardentest.DriverPath)
	b.list(b.reg, name, b.entry(b.reg, src, change))
}

// line runs a whole command line and returns its stdout, what warden said, and
// its error.
func (b *installBox) line(args ...string) (string, string, error) {
	b.t.Helper()
	b.log.Reset()
	out, err := runWarden(b.t, args...)
	return out, b.log.String(), err
}

// empty checks that nothing of warden's is in the folder, or beside it.
func (b *installBox) empty(what string) {
	b.t.Helper()
	entries, err := os.ReadDir(b.folder)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		b.t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != ".lock" {
			b.t.Errorf("%s left %s in the drivers' folder", what, e.Name())
		}
	}
}

// overHTTPS serves the registry's directory and names it in the environment. It
// returns the address, and a function that gives the paths asked for since it was
// last called.
func (b *installBox) overHTTPS() (string, func() []string) {
	b.t.Helper()
	var mu sync.Mutex
	var asked []string
	files := http.FileServer(http.Dir(b.reg))
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.Path)
		mu.Unlock()
		files.ServeHTTP(w, r)
	}))
	b.t.Cleanup(s.Close)
	trustServer(b.t, s)
	b.t.Setenv("WARDEN_REGISTRIES", s.URL)
	return s.URL, func() []string {
		mu.Lock()
		defer mu.Unlock()
		got := asked
		asked = nil
		return got
	}
}

// trustServer has warden reach s directly and trust its certificate.
func trustServer(t *testing.T, s *httptest.Server) {
	t.Helper()
	t.Setenv("SSL_CERT_FILE", wardentest.Write(t, t.TempDir(), "ca.pem", string(pem.EncodeToMemory(
		&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw}))))
	t.Setenv("SSL_CERT_DIR", "")
	t.Setenv("NO_PROXY", "*")
}

// past reports whether a build or shell got past the selection, to the script that
// these tests do not name.
func past(err error) bool {
	return err != nil && strings.HasPrefix(err.Error(), "nothing names what to build in ")
}

const (
	linuxVM = "vm:linux/" + runtime.GOARCH
	otherVM = "vm:plan9/" + runtime.GOARCH
)

// [drivers] install and the variable, which replaces it: the two values, the
// default, and everything else refused with its place, by every command that
// selects a driver.
func TestInstallSetting(t *testing.T) {
	const orKey, orVar = `write "auto" or "never"`, "set it to auto or never"
	for _, tc := range []struct {
		key, env string
		never    string // what an error says of it; "" is auto
		bad, fix string
	}{
		{},
		{key: `"auto"`},
		{key: `"never"`, never: `[drivers] install is "never" in `},
		{key: `"never"`, env: "auto"},
		{key: `"auto"`, env: "never", never: `WARDEN_DRIVER_INSTALL is "never"`},
		{key: `"later"`, env: "auto"}, // the key is not in effect
		{key: `"later"`, bad: `[drivers] install is "later" in `, fix: orKey},
		{key: `""`, bad: `[drivers] install is "" in `, fix: orKey},
		{key: "false", bad: "[drivers] install is false in ", fix: orKey},
		{env: "no", bad: `WARDEN_DRIVER_INSTALL is "no"`, fix: orVar},
	} {
		conf := ""
		if tc.key != "" {
			conf = "[drivers]\ninstall = " + tc.key + "\n"
		}
		wardentest.InConfigFiles(t, conf)
		t.Setenv(config.EnvDriverInstall, tc.env)
		at := func(s string) string {
			if strings.HasSuffix(s, " in ") {
				s += wardentest.ConfigPath(t)
			}
			return s
		}
		cfg, err := config.Load(wardentest.ConfigFlag())
		if err != nil {
			t.Fatal(err)
		}
		set, err := drivers.InstallSettingOf(cfg)
		if tc.bad != "" {
			wardentest.WantFixable(t, err, at(tc.bad), tc.fix)
			for _, args := range [][]string{{"build"}, {"doctor"}, {"clean"},
				{"driver", "which"}, {"setup", "--driver", "qemu"}} {
				_, err := runWarden(t, args...)
				wardentest.WantFixable(t, err, at(tc.bad), tc.fix)
			}
			continue
		}
		if err != nil || set.Never != (tc.never != "") || set.Says != at(tc.never) {
			t.Errorf("%+v: %+v, %v", tc, set, err)
		}
	}
}

// A first build says each step, in this order, and installs; the next one reads no
// registry and says only its own lines.
func TestFirstBuildInstallsItsDriver(t *testing.T) {
	b := newAutoBox(t)
	b.offer("one", linuxVM, "", nil)
	t.Setenv(config.EnvDriverPrefer, "one")
	url, asked := b.overHTTPS()
	first := "[warden] config: none (no --config, no WARDEN_CONFIG, no ./warden.toml): " +
		"defaults apply\n" +
		"[warden] driver: one for " + linuxVM + " (driver: first that fits; guest: --guest)\n"
	_, said, err := b.line("build", "--guest", "linux")
	want := first + `[warden] one is not installed: downloading it ([drivers] install = ` +
		`"never" turns this off)` + "\n" +
		"[warden] registry: " + url + "\n" +
		"[warden] downloading one 0.1.0 for " + thisPlatform + " from " + url +
		"/files/one-0.1.0\n" +
		"[warden] installed one 0.1.0: " + b.installedFile("one") + "\n"
	if !past(err) || said != want {
		t.Errorf("%v\n%swant\n%s", err, said, want)
	}
	b.holds(map[string]string{"one": "0.1.0"})
	if got := asked(); !slices.Equal(got, []string{"/drivers/one.json", "/files/one-0.1.0"}) {
		t.Errorf("asked for %v", got)
	}
	_, said, err = b.line("build", "--guest", "linux")
	if !past(err) || said != first {
		t.Errorf("the next build: %v\n%swant\n%s", err, said, first)
	}
	if got := asked(); len(got) > 0 {
		t.Errorf("the next build asked for %v", got)
	}
}

// The four commands that put a driver to work install it, named or not, also when
// a flag is mistyped; every other leaves the folder as it was.
func TestWhichCommandsInstall(t *testing.T) {
	b := newAutoBox(t)
	b.offer("one", linuxVM, "", nil)
	t.Setenv(config.EnvDriverPrefer, "one")
	t.Setenv(config.SourceGuestEnv, "linux")
	url, asked := b.overHTTPS()
	for _, args := range [][]string{{"doctor"}, {"clean"}, {"driver", "which"},
		{"driver", "list"}, {"image", "list"}, {"image", "verify"}, {"one", "greet"},
		{"build", "--help"}, {"shell", "-h"}, {"setup", "--help"},
		{"image", "prepare", "--help"}, {"doctor", "--help"}, {"help", "build"},
		{"clean", "--driver", "one"}, {"doctor", "--driver", "one"},
		{"image", "verify", "--driver", "one"}, {"build", "--driver", "one", "--help"},
		// Every spelling the parse takes for help or the version, on both sides of the
		// command, also beside a flag that may be the driver's.
		{"build", "-vh"}, {"build", "-qvh"}, {"build", "-hv"}, {"build", "--help=true"},
		{"shell", "--help=1"}, {"setup", "-h=true"}, {"build", "--help=false", "-h"},
		{"build", "--mistyped", "x", "-vh"}, {"image", "-vh", "prepare"},
		{"--help", "build"}, {"-h", "build"}, {"-vh", "build"}, {"--help=true", "setup"},
		{"--version", "build"}, {"--version=true", "setup"}, {"-v", "--version", "shell"},
		{"build", "--version"}, {"build", "--version=true"}} {
		asked()
		_, _, _ = b.line(args...)
		b.empty(strings.Join(args, " "))
		reads := args[0] == "doctor" && !slices.Contains(args, "--help") || args[len(args)-1] == "which"
		if got := asked(); (len(got) > 0) != reads {
			t.Errorf("%q asked for %v", args, got)
		}
	}
	for _, args := range [][]string{{"build"}, {"shell"}, {"setup"}, {"image", "prepare"},
		{"setup", "--driver", "one"}, {"image", "prepare", "--driver=one"},
		// None of these asks for help or the version: one is off, one is another
		// flag's value, and one an argument.
		{"build", "--help=false"}, {"build", "-h", "--help=false"},
		{"build", "--output", "--help"}, {"build", "-o", "-h"}, {"build", "--", "--help"},
		{"build", "--mistyped"}, {"--verbose", "build", "--driver", "one@0.1.0"},
		// The command stands behind a flag of its own, which the scan does not know:
		// it installs once the line is parsed.
		{"--output", "o", "build"}} {
		_, said, err := b.line(args...)
		b.holds(map[string]string{"one": "0.1.0"})
		if n := strings.Count(said, "config: "); n != 1 {
			t.Errorf("%q: %v; %d config lines:\n%s", args, err, n, said)
		}
		if n := strings.Count(said, "downloading one 0.1.0 for "); n != 1 {
			t.Errorf("%q downloads %d times:\n%s", args, n, said)
		}
		if err := os.RemoveAll(b.folder); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := b.line("build", "--mistyped"); err == nil ||
		err.Error() != `unknown flag --mistyped for driver "one"` {
		t.Errorf("a mistyped flag: %v (%s)", err, url)
	}
}

// Installed drivers first: one that fits is used though an earlier name is listed,
// and no registry is asked, not even one that would fail.
func TestInstalledDriversComeFirst(t *testing.T) {
	b := newAutoBox(t)
	b.offer("one", linuxVM, "", nil)
	path := wardentest.PutTestDriver(t, b.onPATH, "two", linuxVM)
	t.Setenv(config.EnvDriverPrefer, "one,two")
	_, asked := b.overHTTPS()
	out, _, err := b.line("driver", "which", "--guest", "linux")
	want := "driver: two for " + linuxVM + " (driver: first that fits; guest: --guest)\n" +
		"  one  not installed\n  two  fits (" + path + ")\n"
	if err != nil || out != want {
		t.Errorf("%v\n%swant\n%s", err, out, want)
	}
	if got := asked(); len(got) > 0 {
		t.Errorf("asked for %v", got)
	}
	t.Setenv("WARDEN_REGISTRIES", "") // no registry at all
	if _, _, err := b.line("build", "--guest", "linux"); !past(err) {
		t.Errorf("a build: %v", err)
	}
	b.empty("a build with an installed driver")
}

// When no installed driver fits, the list is gone through again: each reason of
// one that is listed and not taken, then the first that fits, and none after it.
func TestSelectionFromTheRegistry(t *testing.T) {
	b := newAutoBox(t)
	b.as("1.0.0")
	wardentest.PutTestDriver(t, b.onPATH, "there", otherVM)
	b.offer("lacks", linuxVM, "qemu-img", nil)
	b.offer("other", otherVM, "", nil)
	b.offer("away", linuxVM, "", map[string]any{"host": "plan9/mips"})
	b.offer("early", linuxVM, "", map[string]any{"version": "1.0.0-dev.1"})
	b.offer("fits", linuxVM, "", nil)
	t.Setenv(config.EnvDriverPrefer, "none,there,lacks,other,away,early,fits,later")
	out, _, err := b.line("driver", "which", "--guest", "linux")
	want := "driver: fits for " + linuxVM + " (driver: first that fits; guest: --guest)\n" +
		"  none   no registry has it\n" +
		"  there  runs " + otherVM + ", not " + linuxVM + "\n" +
		"  lacks  qemu-img is not on PATH\n" +
		"  other  runs " + otherVM + ", not " + linuxVM + "\n" +
		"  away   runs on plan9/mips, not " + thisPlatform + "\n" +
		"  early  " + b.reg + " has none this warden can install here\n" +
		"  fits   fits (would download 0.1.0 from " + b.reg + ")\n" +
		"  later  not considered\n"
	if err != nil || out != want {
		t.Errorf("%v\n%swant\n%s", err, out, want)
	}
	out, _, err = b.line("driver", "which", "--guest", "linux", "--json")
	var got choiceJSON
	if jerr := json.Unmarshal([]byte(out), &got); err != nil || jerr != nil ||
		len(got.Candidates) != 8 {
		t.Fatalf("%v, %v\n%s", err, jerr, out)
	}
	if c, want := got.Candidates[6], (drivers.Candidate{Name: "fits", Found: "registry",
		State: drivers.CandidateSelected, Version: "0.1.0", Registry: b.reg}); c != want {
		t.Errorf("%+v, want %+v", c, want)
	}
	for _, c := range slices.Delete(got.Candidates, 6, 7) {
		if c.Version != "" || c.Registry != "" {
			t.Errorf("%+v has a version or a registry", c)
		}
	}
	b.empty("driver which")

	// Nothing fits: what to install, a pre-release that would fit by its number.
	t.Setenv(config.EnvDriverPrefer, "none,lacks,early")
	_, _, err = b.line("build", "--guest", "linux")
	wardentest.WantFixable(t, err, "no driver fits "+linuxVM+" (--guest):\n  none: no registry has it\n"+
		"  lacks: qemu-img is not on PATH\n  early: "+b.reg+
		" has none this warden can install here",
		"`warden driver install early@1.0.0-dev.1`, or install qemu-img (see "+
			"https://example.com/lacks), ask for another guest with --guest, or name a driver "+
			"with --driver; a container build is --guest container:linux")
	b.empty("a build that nothing fits")
}

// A registry that fails ends the selection at that name: the next is not asked
// for. The error has its file, and what an installed driver lacks.
func TestRegistryFailureStopsTheSelection(t *testing.T) {
	b := newAutoBox(t)
	wardentest.PutTestDriver(t, b.onPATH, "there", otherVM)
	b.offer("good", linuxVM, "", nil)
	bad := filepath.Join(b.reg, "drivers", "bad.json")
	wardentest.Write(t, filepath.Dir(bad), "bad.json", "{")
	const fix = "connect this machine to the network, set WARDEN_REGISTRIES to a registry it " +
		"can reach, which can be a directory, or install the driver ahead of time with " +
		"`warden driver install`"
	t.Setenv(config.EnvDriverPrefer, "there,bad,good")
	for _, args := range [][]string{{"build"}, {"driver", "which"}} {
		out, _, err := b.line(append(args, "--guest", "linux")...)
		var fe *driver.FixableError
		if !errors.As(err, &fe) || fe.Fix != fix ||
			!strings.HasPrefix(fe.Msg, "no installed driver fits "+linuxVM+" (--guest): "+bad+": ") ||
			!strings.HasSuffix(fe.Msg, "\n  there: runs "+otherVM+", not "+linuxVM) {
			t.Errorf("%q: %v\n%+v", args, err, fe)
		}
		if strings.Contains(out, "good  fits") {
			t.Errorf("went on:\n%s", out)
		}
	}
	_, _, err := b.line("build", "--driver", "bad")
	if err == nil || !strings.HasPrefix(err.Error(), `driver "bad" is not installed: `+bad+": ") {
		t.Errorf("a named driver: %v", err)
	}
	t.Setenv("WARDEN_REGISTRIES", "https://registry.invalid")
	_, _, err = b.line("build", "--driver", "good")
	if err == nil || !strings.HasPrefix(err.Error(), `driver "good" is not installed: `+
		"https://registry.invalid/drivers/good.json: ") {
		t.Errorf("a registry that is not there: %v", err)
	}
	t.Setenv("WARDEN_REGISTRIES", "")
	for _, args := range [][]string{{"build", "--guest", "linux"}, {"build", "--driver", "good"}} {
		_, _, err := b.line(args...)
		var fe *driver.FixableError
		if !errors.As(err, &fe) || fe.Msg != "no driver registry is configured" ||
			!strings.HasSuffix(fe.Fix, "unset it to use BuildWarden's") {
			t.Errorf("%q with no registry: %v", args, err)
		}
	}
	b.empty("a build whose registry failed")
}

// A named driver is held to its entry before it is downloaded, for a build; setup
// and image prepare run it whatever the machine has.
func TestNamedDriverFromTheRegistry(t *testing.T) {
	b := newAutoBox(t)
	b.offer("lacks", linuxVM, "qemu-img", nil)
	const see = "see https://example.com/lacks"
	for _, args := range [][]string{{"build"}, {"shell"}, {"driver", "which"}} {
		_, _, err := b.line(append(args, "--driver", "lacks")...)
		wardentest.WantFixable(t, err, `driver "lacks": qemu-img is not on PATH`, see)
	}
	_, _, err := b.line("build", "--driver", "lacks", "--guest", "plan9")
	wardentest.WantFixable(t, err, `driver "lacks": runs `+linuxVM+", not "+otherVM,
		"ask for a guest it runs with --guest, or name another driver with --driver")
	_, _, err = b.line("doctor", "--driver", "lacks")
	wardentest.WantFixable(t, err, "doctor checks an installed driver, and lacks is not installed: a "+
		"build here would stop, as qemu-img is not on PATH",
		"`warden driver install lacks`, then `warden doctor`")
	b.empty("a driver that does not fit")
	if _, _, err := b.line("setup", "--driver", "lacks"); err != nil {
		t.Errorf("setup: %v", err)
	}
	b.holds(map[string]string{"lacks": "0.1.0"})

	b.offer("one", linuxVM, "", nil)
	out, _, err := b.line("driver", "which", "--driver", "one")
	want := "driver: one for " + linuxVM + " (driver: --driver; guest: the driver's first)\n" +
		"  one  fits (would download 0.1.0 from " + b.reg + ")\n"
	if err != nil || out != want {
		t.Errorf("driver which: %v\n%swant\n%s", err, out, want)
	}
	_, _, err = b.line("doctor", "--driver", "one")
	wardentest.WantFixable(t, err, "doctor checks an installed driver, and one is not installed: a build "+
		"here would download one 0.1.0", "`warden driver install one`, then `warden doctor`")
	_, _, err = b.line("clean", "--driver", "one")
	var fe *driver.FixableError
	if !errors.As(err, &fe) || !strings.HasPrefix(fe.Msg, `driver "one" is not installed (`) ||
		fe.Fix != "`warden driver install one`, then clean again" {
		t.Errorf("clean: %v", err)
	}
	_, _, err = b.line("build", "--driver", "gone")
	wardentest.WantFixable(t, err, `driver "gone" is not installed: no registry has a driver "gone" (read: `+
		b.reg+")", "check the name, and WARDEN_REGISTRIES")
}

// name@version: that version or an error, wherever the driver is named, and the
// fix is what to do about the file that is there.
func TestDriverOfAVersion(t *testing.T) {
	b := newAutoBox(t)
	b.as("1.0.0")
	b.offer("one", linuxVM, "", nil)
	for given, msg := range map[string]string{"one@1": `"1" is not a version`,
		"one@": `"" is not a version`} {
		_, _, err := b.line("build", "--driver", given)
		wardentest.WantFixable(t, err, msg, "give the version in full, as one@1.0.0")
	}
	t.Setenv(config.EnvDriverPrefer, "one@0.1.0")
	_, _, err := b.line("build", "--guest", "linux")
	wardentest.WantFixable(t, err, `WARDEN_DRIVER_PREFER: "one@0.1.0" is not a driver's name`,
		"name drivers in the order to try them, as WARDEN_DRIVER_PREFER=qemu,podman")
	t.Setenv(config.EnvDriverPrefer, "")

	_, _, err = b.line("build", "--driver", "one@2.0.0")
	wardentest.WantFixable(t, err, `driver "one" is not installed: `+b.reg+" has no one 2.0.0 for "+
		thisPlatform+"; it has 0.1.0", "name one of them")
	wardentest.InConfigFiles(t, "[runtime]\ndriver = \"one@0.1.0\"\n")
	if _, _, err := b.line("build"); !past(err) {
		t.Errorf("a version in the file: %v", err)
	}
	b.holds(map[string]string{"one": "0.1.0"})
	conf := wardentest.ConfigPath(t)

	installed := b.installedFile("one")
	const other = "remove that file, or leave out the version"
	for _, tc := range []struct{ source, place string }{{config.SourceFlag, "--driver"},
		{config.SourceEnv, "WARDEN_DRIVER"}} {
		args := []string{"build"}
		if tc.source == config.SourceFlag {
			args = append(args, "--driver=one@0.2.0")
		} else {
			t.Setenv(config.SourceEnv, "one@0.2.0")
		}
		_, _, err := b.line(args...)
		wardentest.WantFixable(t, err, tc.place+" one@0.2.0: "+installed+" is one 0.1.0",
			"`warden driver install one@0.2.0` replaces it")
	}
	t.Setenv(config.SourceEnv, "")
	onPATH := wardentest.PutTestDriver(t, b.onPATH, "one", linuxVM)
	wardentest.InConfigFiles(t, "[runtime]\ndriver = \"one@0.2.0\"\n")
	_, _, err = b.line("doctor")
	wardentest.WantFixable(t, err, "[runtime] driver in "+wardentest.ConfigPath(t)+" one@0.2.0: "+onPATH+
		" is one 0.1.0", other)
	if conf == "" {
		t.Error("no config file")
	}

	// A pre-release only by its number: a released warden says so, with the command.
	b.offer("early", linuxVM, "", map[string]any{"version": "1.0.0-dev.1"})
	_, _, err = b.line("build", "--driver", "early")
	var fe *driver.FixableError
	if !errors.As(err, &fe) || !strings.Contains(fe.Msg,
		"1.0.0-dev.1 for "+thisPlatform+": a pre-release, which is installed only by its number") ||
		fe.Fix != "`warden driver install early@1.0.0-dev.1`" {
		t.Errorf("a pre-release: %v", err)
	}
	// A withdrawn version is taken when it is asked for, and its reason shown.
	b.offer("old", linuxVM, "", map[string]any{"yanked": "it leaks"})
	if _, said, err := b.line("build", "--driver", "old@0.1.0"); !past(err) ||
		!strings.Contains(said, "] old 0.1.0 is withdrawn: it leaks\n") {
		t.Errorf("a withdrawn version: %v\n%s", err, said)
	}
}

// install = "never", at each of its places: nothing is read or downloaded, and the
// error has the setting and a command that can be run as it is.
func TestNeverInstalls(t *testing.T) {
	b := newAutoBox(t)
	b.offer("docker", "container:linux/"+runtime.GOARCH, "", nil)
	_, asked := b.overHTTPS()
	wardentest.InConfigFiles(t, "[drivers]\ninstall = \"never\"\n")
	key := `[drivers] install is "never" in ` + wardentest.ConfigPath(t)
	for _, says := range []string{key, `WARDEN_DRIVER_INSTALL is "never"`} {
		if says != key {
			wardentest.InConfigFiles(t, "[drivers]\ninstall = \"auto\"\n")
			t.Setenv(config.EnvDriverInstall, "never")
		}
		_, _, err := b.line("build", "--driver", "docker")
		var fe *driver.FixableError
		if !errors.As(err, &fe) || !strings.HasPrefix(fe.Msg,
			`driver "docker" is not installed, and `+says+" (searched PATH, then "+b.folder) ||
			fe.Fix != "`warden driver install docker`" {
			t.Errorf("named: %v", err)
		}
		_, _, err = b.line("build", "--guest", "container:linux")
		if !errors.As(err, &fe) || !strings.HasPrefix(fe.Msg, "no installed driver fits container:"+
			"linux/"+runtime.GOARCH+" (--guest), and "+says+":\n  vz: not installed\n") {
			t.Errorf("not named: %v", err)
		} else if fe.Fix != "`warden driver install finch`, which runs container:linux/"+runtime.GOARCH {
			t.Errorf("fix: %s", fe.Fix)
		}
		// With a runtime here, its driver is the one to install.
		writeScript(t, filepath.Join(b.onPATH, "docker"), "#!/bin/sh\n")
		if runtime.GOOS != "windows" {
			_, _, err = b.line("build", "--guest", "container:linux")
			if !errors.As(err, &fe) || !strings.HasPrefix(fe.Fix, "`warden driver install docker`") {
				t.Errorf("fix with docker here: %v", err)
			}
		}
		if err := os.Remove(filepath.Join(b.onPATH, "docker")); err != nil {
			t.Fatal(err)
		}
	}
	if got := asked(); len(got) > 0 {
		t.Errorf("asked for %v", got)
	}
	b.empty("never")
	// The command in the fix works, whatever the setting: someone typed it.
	if _, _, err := b.run("install", "docker"); err != nil {
		t.Error(err)
	}
	if _, _, err := b.line("build", "--guest", "container:linux"); !past(err) {
		t.Errorf("a build once it is installed: %v", err)
	}
}

// Under sudo nothing is read or downloaded; the errors name the user. With the
// folder given to sudo it is like anyone's.
func TestSudoInstallsNothing(t *testing.T) {
	b := newAutoBox(t)
	b.offer("one", linuxVM, "", nil)
	t.Setenv(config.EnvDriverPrefer, "one")
	_, asked := b.overHTTPS()
	was := drivers.ThisFolderHost
	t.Cleanup(func() { drivers.ThisFolderHost = was })
	home := t.TempDir()
	env := map[string]string{"HOME": home, "SUDO_USER": "ana"}
	drivers.ThisFolderHost = func() drivers.FolderHost {
		return drivers.FolderHost{GOOS: "linux", Getenv: func(k string) string { return env[k] },
			HomeOf: func(string) (string, error) { return home, nil }}
	}
	for _, args := range [][]string{{"build"}, {"setup"}, {"doctor"}} {
		_, _, err := b.line(append(args, "--driver", "one")...)
		var fe *driver.FixableError
		if !errors.As(err, &fe) || !strings.HasPrefix(fe.Msg, `driver "one" is not installed for `+
			"ana, and warden downloads no driver under sudo (searched ") ||
			fe.Fix != "`warden driver install one`, without sudo, then this command again" {
			t.Errorf("%q: %v", args, err)
		}
	}
	_, _, err := b.line("build", "--guest", "linux")
	wardentest.WantFixable(t, err, "no installed driver fits "+linuxVM+" (--guest), and warden downloads no "+
		"driver under sudo:\n  one: not installed",
		"`warden driver which`, without sudo, says which to install")
	if entries, _ := os.ReadDir(home); len(entries) > 0 {
		t.Errorf("root left %v in the user's home", entries)
	}
	if got := asked(); len(got) > 0 {
		t.Errorf("asked for %v", got)
	}
	env[drivers.EnvDir] = b.folder
	if _, _, err := b.line("build", "--guest", "linux"); !past(err) {
		t.Errorf("with the folder given: %v", err)
	}
	b.holds(map[string]string{"one": "0.1.0"})
}

// A download that is not what the entry says stops the build and leaves nothing,
// and no other driver is tried.
func TestBadDownloadStopsTheBuild(t *testing.T) {
	b := newAutoBox(t)
	b.offer("bad", linuxVM, "", map[string]any{"location": "../files/bad-0.1.0#sha256:" +
		strings.Repeat("0", 64)})
	b.offer("good", linuxVM, "", nil)
	t.Setenv(config.EnvDriverPrefer, "bad,good")
	_, _, err := b.line("build", "--guest", "linux")
	var fe *driver.FixableError
	if !errors.As(err, &fe) || !strings.Contains(fe.Msg, "its SHA-256 is ") ||
		fe.Fix != "tell the registry's operator; nothing was installed" {
		t.Errorf("the digest: %v", err)
	}
	b.empty("a digest that differs")
	b.offer("bad", otherVM, "", map[string]any{"guests": []string{linuxVM}})
	_, _, err = b.line("build", "--guest", "linux")
	if err == nil || !strings.Contains(err.Error(), "the driver says its guests is "+otherVM) {
		t.Errorf("the describe: %v", err)
	}
	b.empty("a describe that differs")
}

// The old container settings are refused before a driver that does not read them
// is downloaded.
func TestOldSettingsBeforeADownload(t *testing.T) {
	b := newAutoBox(t)
	b.offer("docker", "container:linux/"+runtime.GOARCH, "", nil)
	t.Setenv("WARDEN_CTR_CLI", "docker")
	for _, args := range [][]string{{"build", "--driver", "docker"},
		{"build", "--guest", "container:linux"}, {"setup", "--driver", "docker"}} {
		_, _, err := b.line(args...)
		if err == nil || !strings.HasPrefix(err.Error(),
			"docker does not read the settings of the old container driver:") {
			t.Errorf("%q: %v", args, err)
		}
	}
	b.empty("a refused setting")
}

// The name container is refused at each place that can hold it, with that place in
// the error and its form in the fix, by every command, whatever file has the name;
// nothing is run and no registry is read.
func TestContainerIsRetired(t *testing.T) {
	b := newAutoBox(t)
	wardentest.PutTestDriver(t, b.onPATH, "container", "container:linux/"+runtime.GOARCH)
	b.put(b.installedFile("container"), wardentest.DriverPath)
	described := describedDrivers(t)
	b.list(b.reg, "container")
	_, asked := b.overHTTPS()
	const now = `"container", which warden no longer runs: it is now three drivers, finch, ` +
		"podman and docker, each named for its container runtime"
	named := func(example, guest string) string {
		return "name the runtime you have, as " + example + "; or name no driver and ask for a " +
			"Linux container with " + guest
	}
	const flag, variable = "--guest container:linux", "WARDEN_GUEST=container:linux"
	commands := map[string]string{"build": flag, "shell": flag, "driver which": flag,
		"doctor": variable, "clean": variable, "setup": variable, "image prepare": variable}
	const list = "write the ones you have of finch, podman and docker in its place"
	for command, guest := range commands {
		args := strings.Fields(command)
		wardentest.InConfigFiles(t, "")
		for _, v := range []string{"container", "container@1.0.0"} {
			_, _, err := b.line(append(args, "--driver", v)...)
			wardentest.WantFixable(t, err, "--driver is "+now, named("--driver docker", guest))
		}
		t.Setenv(config.SourceEnv, "container")
		_, _, err := b.line(args...)
		wardentest.WantFixable(t, err, "WARDEN_DRIVER is "+now, named("WARDEN_DRIVER=docker", guest))
		t.Setenv(config.SourceEnv, "")

		wardentest.InConfigFiles(t, "[runtime]\ndriver = \"container\"\n")
		_, _, err = b.line(args...)
		wardentest.WantFixable(t, err, "[runtime] driver in "+wardentest.ConfigPath(t)+" is "+now,
			named(`driver = "docker"`, guest))
		wardentest.InConfigFiles(t, "[drivers]\nprefer = [\"qemu\", \"container\"]\n")
		_, _, err = b.line(args...)
		wardentest.WantFixable(t, err, "[drivers] prefer in "+wardentest.ConfigPath(t)+" names "+now, list)
		wardentest.InConfigFiles(t, "[drivers.guest.plan9]\nprefer = [\"container\"]\n")
		// After InConfigFiles, which clears it, and no host's own system, so that
		// the table is read for the guest asked for wherever the test runs.
		t.Setenv(config.SourceGuestEnv, "plan9")
		_, _, err = b.line(args...)
		wardentest.WantFixable(t, err, "[drivers.guest.plan9] prefer in "+wardentest.ConfigPath(t)+" names "+now, list)
		t.Setenv(config.SourceGuestEnv, "")
		t.Setenv(config.EnvDriverPrefer, "container,docker")
		_, _, err = b.line(args...)
		wardentest.WantFixable(t, err, "WARDEN_DRIVER_PREFER names "+now, list)
		t.Setenv(config.EnvDriverPrefer, "")
	}
	wardentest.InConfigFiles(t, "")
	// Before the error for a flag that none of the three has.
	_, _, err := b.line("build", "--driver", "container", "--runtime", "docker")
	wardentest.WantFixable(t, err, "--driver is "+now, named("--driver docker", flag))
	_, _, err = b.line("image", "verify", "--driver", "container")
	wardentest.WantFixable(t, err, "--driver is "+now, named("--driver docker", variable))
	for _, c := range []string{"install", "upgrade"} {
		_, _, err := b.run(c, "container")
		wardentest.WantFixable(t, err, "the driver to "+c+" is "+now,
			"name the runtime you have, as warden driver "+c+" docker")
	}
	_, _, err = b.line("container", "version")
	wardentest.WantFixable(t, err, "the driver of this command is "+now,
		"name the runtime you have, as warden docker")
	if got := described(); len(got) > 0 {
		t.Errorf("ran %v", got)
	}
	if got := asked(); len(got) > 0 {
		t.Errorf("asked for %v", got)
	}

	// driver list shows no row of the name, and says why it cannot be used.
	out, _, err := b.line("driver", "list", "--driver", "container")
	if err != nil || !strings.Contains(out, "the selected driver cannot be used: --driver is "+now) ||
		strings.Contains(out, "\ncontainer ") || strings.Contains(out, "*") {
		t.Errorf("driver list: %v\n%s", err, out)
	}
	// A path is used as it is given, and a file that is there can be removed.
	path := filepath.Join(b.onPATH, drivers.FileName("container", drivers.IsWindows))
	out, _, err = b.line("driver", "which", "--driver", path)
	if err != nil || !strings.HasPrefix(out, "driver: container for ") {
		t.Errorf("by path: %v\n%s", err, out)
	}
	// The one that is left is on PATH: warden says that no build uses it.
	unused := "warden does not use " + path + ", which is on PATH, and it can be deleted"
	b.says([]string{"uninstall", "container"},
		"removed container: "+b.installedFile("container"), unused)
	_, _, err = b.run("uninstall", "container")
	wardentest.WantFixable(t, err, "container is not installed in "+b.folder+"; "+unused, "")
}

// clean with no driver installed that fits, and none named, has none to call: it
// says so, does --cache, and succeeds.
func TestCleanWithNoDriver(t *testing.T) {
	b := newAutoBox(t)
	b.offer("one", linuxVM, "", nil)
	t.Setenv(config.EnvDriverPrefer, "one")
	t.Setenv(config.SourceGuestEnv, "linux")
	kept := filepath.Join(driver.CacheDir(), "images", "x")
	if err := os.MkdirAll(filepath.Dir(kept), 0o755); err != nil {
		t.Fatal(err)
	}
	wardentest.Write(t, filepath.Dir(kept), "x", "image")
	for _, cache := range []bool{false, true} {
		args := []string{"clean"}
		if cache {
			args = append(args, "--cache")
		}
		_, said, err := b.line(args...)
		if err != nil || !strings.Contains(said, "no installed driver fits "+linuxVM+
			" (WARDEN_GUEST), so there are no builds to clean up after") {
			t.Errorf("%v\n%s", err, said)
		}
		if _, err := os.Stat(kept); (err != nil) != cache {
			t.Errorf("--cache %v: %v", cache, err)
		}
	}
	b.empty("clean")
}

// clean with one of the three drivers that took the container driver's place
// removes warden's own files of that driver's dead builds, runs nothing for them,
// and leaves a live one's; with another driver it leaves them all.
func TestCleanAfterTheOldContainerDriver(t *testing.T) {
	dir := inRuntimeDrivers(t, "")
	wardentest.PutTestDriver(t, dir, "one", linuxVM)
	wardentest.InLocks(t)
	tmp := t.TempDir()
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("WARDEN_TEST_LOG", log)
	dead := deadBuild(t, "container", "aaaaaaaa", tmp, false)
	live, err := drivers.StartRecord(drivers.Record{Driver: "container", ID: "bbbbbbbb",
		Contract: drivers.ContractVersion})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = live.End() }()
	if _, err := runWarden(t, "clean", "--driver", "one"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dead.StageDir); err != nil {
		t.Errorf("clean with another driver: %v", err)
	}
	if _, err := runWarden(t, "clean", "--driver", "podman"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dead.StageDir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the dead build's stage directory: %v", err)
	}
	if got, want := wardentest.LockDirFiles(t), []string{"build-container-bbbbbbbb.json",
		"build-container-bbbbbbbb.lock"}; !slices.Equal(got, want) {
		t.Errorf("left %v, want %v", got, want)
	}
	data, err := os.ReadFile(log)
	if err != nil || strings.Contains(string(data), "reap") {
		t.Errorf("%v; the driver was asked\n%s", err, data)
	}
}

// Two builds at once need the driver: the second waits for the first's install,
// and uses it. The wait ends when the user stops warden.
func TestInstallWaitsForAnother(t *testing.T) {
	b := newAutoBox(t)
	b.offer("one", linuxVM, "", nil)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	made := func() *drivers.Asker {
		t.Helper()
		m, err := drivers.FolderManager(ctx, drivers.Folder{Dir: b.folder})
		if err == nil {
			err = m.WithRegistries()
		}
		if err != nil {
			t.Fatal(err)
		}
		return &drivers.Asker{Manager: m}
	}
	m := made()
	o, err := m.Named(drivers.Request{Name: "one"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(b.folder, 0o755); err != nil {
		t.Fatal(err)
	}
	unlock, err := m.LockFolder()
	if err != nil {
		t.Fatal(err)
	}
	waiting := &lockedLines{}
	console.Log.Out = waiting
	type outcome struct {
		from *drivers.InstalledFrom
		err  error
	}
	done := make(chan outcome, 1)
	install := func() {
		from, err := made().Place(o.Reg, o.Entry, drivers.Request{Name: "one"}, true)
		done <- outcome{from, err}
	}
	go install()
	waiting.waitFor(t, "another warden is changing "+b.folder+": waiting for it")
	b.put(b.installedFile("one"), wardentest.DriverPath) // the first's install
	unlock()
	if got := <-done; got.err != nil || got.from != nil {
		t.Errorf("the second: %+v", got)
	}
	waiting.waitFor(t, "one 0.1.0 is installed now, by another warden: using it")

	unlock, err = m.LockFolder()
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	go install()
	stop()
	if got := <-done; !errors.Is(got.err, context.Canceled) {
		t.Errorf("stopped: %+v", got)
	}
}

// alone is an end-to-end sandbox whose warden has no driver beside it, or on
// PATH, and downloads: fake 1.1.0 is in the registry, and the folder has the relay
// that the fake starts, which a real driver carries.
func alone(t *testing.T) (e *e2e, env []string, folder string) {
	t.Helper()
	e, env, folder = installSandbox(t)
	bin := filepath.Join(e.root, "bin")
	for to, dir := range map[string]string{"warden": bin, "stubrelay": folder} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := wardentest.CopyFile(filepath.Join(e.bin, wardentest.ExeName(to)), filepath.Join(dir, wardentest.ExeName(to)),
			0o755); err != nil {
			t.Fatal(err)
		}
	}
	e.bin = bin
	return e, append(env, config.EnvDriverInstall+"="), folder
}

// Help and the version leave a fresh machine as it was. In a process of its own, as
// cobra knows --help and --version before the command word only once it has run one:
// TestWhichCommandsInstall, whose lines share a process, reads those lines otherwise.
func TestE2EHelpDownloadsNothing(t *testing.T) {
	e, env, folder := alone(t)
	for _, c := range []struct {
		line, says string
		code       int
	}{
		{"build -vh", "warden build [directory]", 0},
		{"build --help=true", "warden build [directory]", 0},
		{"-vh build", "warden build [directory]", 0},
		{"--help build", "warden [command]", 0},
		{"--version build", "warden version ", 0},
		{"--version=true setup", "unknown flag: --version", 1},
		{"build --version", "unknown flag: --version", 1},
	} {
		stdout, stderr, code := e.run("", append(env, "WARDEN_DRIVER=fake"),
			strings.Fields(c.line)...)
		wantExit(t, code, c.code, stderr)
		wantIn(t, c.line, stdout+stderr, c.says)
		left, err := os.ReadDir(folder)
		if err != nil || len(left) != 1 { // the relay that alone put there
			t.Errorf("%q: the folder has %v, %v", c.line, left, err)
		}
	}
}

// A whole first build: driver.json says where the driver came from, on that build
// alone. Two at once make one download, and both pass.
func TestE2EFirstBuilds(t *testing.T) {
	e, env, folder := alone(t)
	file := filepath.Join(folder, drivers.FileName("fake", drivers.IsWindows))
	reg := strings.TrimPrefix(env[0], "WARDEN_REGISTRIES"+"=")
	built := func(args ...string) (string, drivers.JSON, string) {
		out := t.TempDir()
		_, stderr, code := e.run("", env, append(append(append([]string{}, "build", "--driver",
			"fake", "--quiet", "--tmpdir", e.tmp, "--output", out), args...), e.ctx)...)
		var dj drivers.JSON
		data, err := os.ReadFile(filepath.Join(out, "driver.json"))
		if code != 0 || err != nil || json.Unmarshal(data, &dj) != nil {
			t.Errorf("exit %d, %v\n%s", code, err, stderr)
		}
		return stderr, dj, string(data)
	}
	stderr, dj, _ := built()
	sum, err := drivers.FileSHA256(file)
	if err != nil {
		t.Fatal(err)
	}
	want := drivers.InstalledFrom{Registry: reg, Location: filepath.Join(reg, "files", "fake-1.1.0"),
		Digest: "sha256:" + sum}
	if dj.InstalledFrom == nil || *dj.InstalledFrom != want || dj.Found != drivers.FoundInstalled ||
		dj.Path != file || dj.SHA256 != sum {
		t.Errorf("driver.json %+v, from %+v, want %+v", dj, dj.InstalledFrom, want)
	}
	// With --quiet too: that is about the build's output.
	wantIn(t, "the first build", stderr, "[warden] fake is not installed: downloading it",
		"[warden] installed fake 1.1.0: "+file)
	stderr, _, text := built()
	if strings.Contains(text, "installed_from") || strings.Contains(stderr, "registry: ") {
		t.Errorf("the next build:\n%s\n%s", text, stderr)
	}

	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	said := make(chan string, 2)
	for range 2 {
		go func() {
			stderr, _, _ := built()
			said <- stderr
		}()
	}
	if both := <-said + <-said; strings.Count(both, "] copying fake ") != 1 {
		t.Errorf("two builds at once said\n%s", both)
	}
	entries, err := os.ReadDir(folder)
	if err != nil || len(entries) != 3 { // the driver, its relay and the lock
		t.Errorf("the folder has %v, %v", entries, err)
	}
}

// Nothing stands in for a driver that is not installed: each command that needs
// one says how to install it.
func TestE2ENothingStandsInForADriver(t *testing.T) {
	e := newE2E(t)
	env := []string{"PATH=" + t.TempDir()}
	for _, name := range []string{"qemu", "hyperv", "firecracker", "vz"} {
		for _, command := range []string{"build", "doctor", "setup"} {
			_, stderr, code := e.run("", env, command, "--driver", name)
			wantExit(t, code, 1, stderr)
			wantIn(t, command, stderr, fmt.Sprintf("driver %q is not installed, and "+
				"WARDEN_DRIVER_INSTALL is \"never\"", name), "`warden driver install "+name+"`")
		}
	}
}
