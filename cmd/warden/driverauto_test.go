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
	"time"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/registry"
)

// The tests of a driver that a command installs by itself. The drivers are copies
// of the test binary, which are 0.1.0 and take their names from their files, and
// the registry is a directory or an https server of the test's own.

// newAutoBox is an installBox in which downloads are not turned off.
func newAutoBox(t *testing.T) *installBox {
	t.Helper()
	b := newInstallBox(t)
	t.Setenv(envDriverInstall, "")
	return b
}

// offer lists the stand-in driver name, which runs guests and needs the programs
// needs, both separated by commas, with its entry changed by change.
func (b *installBox) offer(name, guests, needs string, change map[string]any) {
	b.t.Helper()
	b.t.Setenv("WARDEN_TEST_GUESTS_"+name, guests)
	b.t.Setenv("WARDEN_TEST_NEEDS_"+name, needs)
	src := b.put(filepath.Join(b.t.TempDir(), driverFileName(name, isWindows)),
		testDriverPath)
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
		if e.Name() != lockName {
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
	b.t.Setenv(envRegistries, s.URL)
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
	t.Setenv("SSL_CERT_FILE", write(t, t.TempDir(), "ca.pem", string(pem.EncodeToMemory(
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
		inConfigFiles(t, conf)
		t.Setenv(envDriverInstall, tc.env)
		at := func(s string) string {
			if strings.HasSuffix(s, " in ") {
				s += configPath(t)
			}
			return s
		}
		cfg, err := LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		set, err := installSettingOf(cfg)
		if tc.bad != "" {
			wantFixable(t, err, at(tc.bad), tc.fix)
			for _, args := range [][]string{{"build"}, {"doctor"}, {"clean"},
				{"driver", "which"}, {"setup", "--driver", "qemu"}} {
				_, err := runWarden(t, args...)
				wantFixable(t, err, at(tc.bad), tc.fix)
			}
			continue
		}
		if err != nil || set.never != (tc.never != "") || set.says != at(tc.never) {
			t.Errorf("%+v: %+v, %v", tc, set, err)
		}
	}
}

// The registries: BuildWarden's when the variable is not set, none when it is set
// and empty.
func TestDefaultRegistry(t *testing.T) {
	t.Setenv(envRegistries, "") // restored when the test ends
	m := &driverManager{}
	if err := m.withRegistries(); err == nil || err.Error() !=
		"no driver registry is configured" {
		t.Errorf("set and empty: %v", err)
	}
	if err := os.Unsetenv(envRegistries); err != nil {
		t.Fatal(err)
	}
	if err := m.withRegistries(); err != nil || len(m.regs) != 1 ||
		m.regs[0].String() != "https://buildwarden.github.io/buildwarden-registry" {
		t.Errorf("not set: %v, %v", m.regs, err)
	}
}

// The default registry has a valid file of qemu. No driver is fetched.
func TestLiveDefaultRegistry(t *testing.T) {
	if os.Getenv("WARDEN_LIVE_TESTS") != "1" {
		t.Skip("set WARDEN_LIVE_TESTS=1 to read BuildWarden's registry")
	}
	regs, err := registry.ParseList(defaultRegistries)
	if err != nil {
		t.Fatal(err)
	}
	f, err := regs[0].Read(context.Background(), "qemu")
	if err != nil || f == nil || len(f.Entries) == 0 {
		t.Fatalf("%+v, %v", f, err)
	}
	for _, e := range f.Entries {
		if e.Digest() == "" {
			t.Errorf("%s for %s has no digest", e.Version, e.Host)
		}
	}
}

// A first build says each step, in this order, and installs; the next one reads no
// registry and says only its own lines.
func TestFirstBuildInstallsItsDriver(t *testing.T) {
	b := newAutoBox(t)
	b.offer("one", linuxVM, "", nil)
	t.Setenv(envDriverPrefer, "one")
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
	t.Setenv(envDriverPrefer, "one")
	t.Setenv(sourceGuestEnv, "linux")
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
	path := putTestDriver(t, b.onPATH, "two", linuxVM)
	t.Setenv(envDriverPrefer, "one,two")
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
	t.Setenv(envRegistries, "") // no registry at all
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
	putTestDriver(t, b.onPATH, "there", otherVM)
	b.offer("lacks", linuxVM, "qemu-img", nil)
	b.offer("other", otherVM, "", nil)
	b.offer("away", linuxVM, "", map[string]any{"host": "plan9/mips"})
	b.offer("early", linuxVM, "", map[string]any{"version": "1.0.0-dev.1"})
	b.offer("fits", linuxVM, "", nil)
	t.Setenv(envDriverPrefer, "none,there,lacks,other,away,early,fits,later")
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
	if c, want := got.Candidates[6], (driverCandidate{Name: "fits", Found: "registry",
		State: candidateSelected, Version: "0.1.0", Registry: b.reg}); c != want {
		t.Errorf("%+v, want %+v", c, want)
	}
	for _, c := range slices.Delete(got.Candidates, 6, 7) {
		if c.Version != "" || c.Registry != "" {
			t.Errorf("%+v has a version or a registry", c)
		}
	}
	b.empty("driver which")

	// Nothing fits: what to install, a pre-release that would fit by its number.
	t.Setenv(envDriverPrefer, "none,lacks,early")
	_, _, err = b.line("build", "--guest", "linux")
	wantFixable(t, err, "no driver fits "+linuxVM+" (--guest):\n  none: no registry has it\n"+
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
	putTestDriver(t, b.onPATH, "there", otherVM)
	b.offer("good", linuxVM, "", nil)
	bad := filepath.Join(b.reg, "drivers", "bad.json")
	write(t, filepath.Dir(bad), "bad.json", "{")
	const fix = "connect this machine to the network, set WARDEN_REGISTRIES to a registry it " +
		"can reach, which can be a directory, or install the driver ahead of time with " +
		"`warden driver install`"
	t.Setenv(envDriverPrefer, "there,bad,good")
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
	t.Setenv(envRegistries, "https://registry.invalid")
	_, _, err = b.line("build", "--driver", "good")
	if err == nil || !strings.HasPrefix(err.Error(), `driver "good" is not installed: `+
		"https://registry.invalid/drivers/good.json: ") {
		t.Errorf("a registry that is not there: %v", err)
	}
	t.Setenv(envRegistries, "")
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
		wantFixable(t, err, `driver "lacks": qemu-img is not on PATH`, see)
	}
	_, _, err := b.line("build", "--driver", "lacks", "--guest", "plan9")
	wantFixable(t, err, `driver "lacks": runs `+linuxVM+", not "+otherVM,
		"ask for a guest it runs with --guest, or name another driver with --driver")
	_, _, err = b.line("doctor", "--driver", "lacks")
	wantFixable(t, err, "doctor checks an installed driver, and lacks is not installed: a "+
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
	wantFixable(t, err, "doctor checks an installed driver, and one is not installed: a build "+
		"here would download one 0.1.0", "`warden driver install one`, then `warden doctor`")
	_, _, err = b.line("clean", "--driver", "one")
	var fe *driver.FixableError
	if !errors.As(err, &fe) || !strings.HasPrefix(fe.Msg, `driver "one" is not installed (`) ||
		fe.Fix != "`warden driver install one`, then clean again" {
		t.Errorf("clean: %v", err)
	}
	_, _, err = b.line("build", "--driver", "gone")
	wantFixable(t, err, `driver "gone" is not installed: no registry has a driver "gone" (read: `+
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
		wantFixable(t, err, msg, "give the version in full, as one@1.0.0")
	}
	t.Setenv(envDriverPrefer, "one@0.1.0")
	_, _, err := b.line("build", "--guest", "linux")
	wantFixable(t, err, `WARDEN_DRIVER_PREFER: "one@0.1.0" is not a driver's name`,
		"name drivers in the order to try them, as WARDEN_DRIVER_PREFER=qemu,podman")
	t.Setenv(envDriverPrefer, "")

	_, _, err = b.line("build", "--driver", "one@2.0.0")
	wantFixable(t, err, `driver "one" is not installed: `+b.reg+" has no one 2.0.0 for "+
		thisPlatform+"; it has 0.1.0", "name one of them")
	inConfigFiles(t, "[runtime]\ndriver = \"one@0.1.0\"\n")
	if _, _, err := b.line("build"); !past(err) {
		t.Errorf("a version in the file: %v", err)
	}
	b.holds(map[string]string{"one": "0.1.0"})
	conf := configPath(t)

	installed := b.installedFile("one")
	const other = "remove that file, or leave out the version"
	for _, tc := range []struct{ source, place string }{{sourceFlag, "--driver"},
		{sourceEnv, "WARDEN_DRIVER"}} {
		args := []string{"build"}
		if tc.source == sourceFlag {
			args = append(args, "--driver=one@0.2.0")
		} else {
			t.Setenv(sourceEnv, "one@0.2.0")
		}
		_, _, err := b.line(args...)
		wantFixable(t, err, tc.place+" one@0.2.0: "+installed+" is one 0.1.0",
			"`warden driver install one@0.2.0` replaces it")
	}
	t.Setenv(sourceEnv, "")
	onPATH := putTestDriver(t, b.onPATH, "one", linuxVM)
	inConfigFiles(t, "[runtime]\ndriver = \"one@0.2.0\"\n")
	_, _, err = b.line("doctor")
	wantFixable(t, err, "[runtime] driver in "+configPath(t)+" one@0.2.0: "+onPATH+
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
	inConfigFiles(t, "[drivers]\ninstall = \"never\"\n")
	key := `[drivers] install is "never" in ` + configPath(t)
	for _, says := range []string{key, `WARDEN_DRIVER_INSTALL is "never"`} {
		if says != key {
			inConfigFiles(t, "[drivers]\ninstall = \"auto\"\n")
			t.Setenv(envDriverInstall, installNever)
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

// The driver to install, on each host, where no registry was read: the first of
// the list that runs the guest and has what it needs.
func TestInstallHint(t *testing.T) {
	for _, tc := range []struct {
		platform, guest, want string
		missing               []string
	}{
		{"darwin/arm64", "vm:darwin/arm64", "vz", nil},
		{"darwin/arm64", "vm:linux/arm64", "qemu", nil},
		{"windows/amd64", "vm:windows/amd64", "hyperv", nil},
		{"linux/amd64", "vm:linux/amd64", "firecracker", nil},
		{"linux/amd64", "vm:linux/amd64", "qemu", []string{"firecracker"}},
		{"linux/amd64", "vm:linux/amd64", "firecracker", []string{"firecracker", "qemu-system-x86_64"}},
		{"linux/amd64", "vm:windows/amd64", "qemu", nil},
		{"linux/arm64", "container:linux/arm64", "podman", []string{"finch"}},
		{"windows/arm64", "vm:windows/arm64", "", nil},
		{"windows/arm64", "container:linux/arm64", "", nil},
	} {
		c := &driverChoice{guest: statedGuest(tc.guest)}
		for _, n := range builtinPrefer {
			c.candidates = append(c.candidates, driverCandidate{Name: n})
		}
		if got := c.installHint(facts(tc.platform, tc.missing...)); got != tc.want {
			t.Errorf("%+v: %q", tc, got)
		}
	}
	// What it says of a driver agrees with what the driver states.
	for _, h := range installHints {
		st, ok := shipped(h.host)[h.name]
		if !ok || !slices.Contains(st.guests, h.guest) {
			t.Errorf("%+v: %+v", h, st)
		}
		for _, n := range h.needs {
			if !slices.Contains(st.external.Executables, n) {
				t.Errorf("%s does not need %s", h.name, n)
			}
		}
	}
}

// Under sudo nothing is read or downloaded; the errors name the user. With the
// folder given to sudo it is like anyone's.
func TestSudoInstallsNothing(t *testing.T) {
	b := newAutoBox(t)
	b.offer("one", linuxVM, "", nil)
	t.Setenv(envDriverPrefer, "one")
	_, asked := b.overHTTPS()
	was := thisFolderHost
	t.Cleanup(func() { thisFolderHost = was })
	home := t.TempDir()
	env := map[string]string{"HOME": home, "SUDO_USER": "ana"}
	thisFolderHost = func() folderHost {
		return folderHost{goos: "linux", getenv: func(k string) string { return env[k] },
			homeOf: func(string) (string, error) { return home, nil }}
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
	wantFixable(t, err, "no installed driver fits "+linuxVM+" (--guest), and warden downloads no "+
		"driver under sudo:\n  one: not installed",
		"`warden driver which`, without sudo, says which to install")
	if entries, _ := os.ReadDir(home); len(entries) > 0 {
		t.Errorf("root left %v in the user's home", entries)
	}
	if got := asked(); len(got) > 0 {
		t.Errorf("asked for %v", got)
	}
	env[envDriverDir] = b.folder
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
	t.Setenv(envDriverPrefer, "bad,good")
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
	t.Setenv(envOldRuntime, "docker")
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
	putTestDriver(t, b.onPATH, "container", "container:linux/"+runtime.GOARCH)
	b.put(b.installedFile("container"), testDriverPath)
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
		inConfigFiles(t, "")
		for _, v := range []string{"container", "container@1.0.0"} {
			_, _, err := b.line(append(args, "--driver", v)...)
			wantFixable(t, err, "--driver is "+now, named("--driver docker", guest))
		}
		t.Setenv(sourceEnv, "container")
		_, _, err := b.line(args...)
		wantFixable(t, err, "WARDEN_DRIVER is "+now, named("WARDEN_DRIVER=docker", guest))
		t.Setenv(sourceEnv, "")

		inConfigFiles(t, "[runtime]\ndriver = \"container\"\n")
		_, _, err = b.line(args...)
		wantFixable(t, err, "[runtime] driver in "+configPath(t)+" is "+now,
			named(`driver = "docker"`, guest))
		inConfigFiles(t, "[drivers]\nprefer = [\"qemu\", \"container\"]\n")
		_, _, err = b.line(args...)
		wantFixable(t, err, "[drivers] prefer in "+configPath(t)+" names "+now, list)
		inConfigFiles(t, "[drivers.guest.plan9]\nprefer = [\"container\"]\n")
		// After inConfigFiles, which clears it, and no host's own system, so that
		// the table is read for the guest asked for wherever the test runs.
		t.Setenv(sourceGuestEnv, "plan9")
		_, _, err = b.line(args...)
		wantFixable(t, err, "[drivers.guest.plan9] prefer in "+configPath(t)+" names "+now, list)
		t.Setenv(sourceGuestEnv, "")
		t.Setenv(envDriverPrefer, "container,docker")
		_, _, err = b.line(args...)
		wantFixable(t, err, "WARDEN_DRIVER_PREFER names "+now, list)
		t.Setenv(envDriverPrefer, "")
	}
	inConfigFiles(t, "")
	// Before the error for a flag that none of the three has.
	_, _, err := b.line("build", "--driver", "container", "--runtime", "docker")
	wantFixable(t, err, "--driver is "+now, named("--driver docker", flag))
	_, _, err = b.line("image", "verify", "--driver", "container")
	wantFixable(t, err, "--driver is "+now, named("--driver docker", variable))
	for _, c := range []string{"install", "upgrade"} {
		_, _, err := b.run(c, "container")
		wantFixable(t, err, "the driver to "+c+" is "+now,
			"name the runtime you have, as warden driver "+c+" docker")
	}
	_, _, err = b.line("container", "version")
	wantFixable(t, err, "the driver of this command is "+now,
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
	path := filepath.Join(b.onPATH, driverFileName("container", isWindows))
	out, _, err = b.line("driver", "which", "--driver", path)
	if err != nil || !strings.HasPrefix(out, "driver: container for ") {
		t.Errorf("by path: %v\n%s", err, out)
	}
	// The one that is left is on PATH: warden says that no build uses it.
	unused := "warden does not use " + path + ", which is on PATH, and it can be deleted"
	b.says([]string{"uninstall", "container"},
		"removed container: "+b.installedFile("container"), unused)
	_, _, err = b.run("uninstall", "container")
	wantFixable(t, err, "container is not installed in "+b.folder+"; "+unused, "")
}

// clean with no driver installed that fits, and none named, has none to call: it
// says so, does --cache, and succeeds.
func TestCleanWithNoDriver(t *testing.T) {
	b := newAutoBox(t)
	b.offer("one", linuxVM, "", nil)
	t.Setenv(envDriverPrefer, "one")
	t.Setenv(sourceGuestEnv, "linux")
	kept := filepath.Join(driver.CacheDir(), "images", "x")
	if err := os.MkdirAll(filepath.Dir(kept), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Dir(kept), "x", "image")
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
	putTestDriver(t, dir, "one", linuxVM)
	inLocks(t)
	tmp := t.TempDir()
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("WARDEN_TEST_LOG", log)
	dead := deadBuild(t, "container", "aaaaaaaa", tmp, false)
	live, err := startBuildRecord(buildRecord{Driver: "container", ID: "bbbbbbbb",
		Contract: contractVersion})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = live.end() }()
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
	if got, want := lockDirFiles(t), []string{"build-container-bbbbbbbb.json",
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
	made := func() *asker {
		t.Helper()
		m, err := folderManager(ctx, driverFolder{dir: b.folder})
		if err == nil {
			err = m.withRegistries()
		}
		if err != nil {
			t.Fatal(err)
		}
		return &asker{driverManager: m}
	}
	m := made()
	o, err := m.named(driverRequest{name: "one"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(b.folder, 0o755); err != nil {
		t.Fatal(err)
	}
	unlock, err := m.lockFolder()
	if err != nil {
		t.Fatal(err)
	}
	waiting := &lockedLines{}
	log.out = waiting
	type outcome struct {
		from *installedFrom
		err  error
	}
	done := make(chan outcome, 1)
	install := func() {
		from, err := made().place(o.reg, o.entry, driverRequest{name: "one"}, true)
		done <- outcome{from, err}
	}
	go install()
	waiting.waitFor(t, "another warden is changing "+b.folder+": waiting for it")
	b.put(b.installedFile("one"), testDriverPath) // the first's install
	unlock()
	if got := <-done; got.err != nil || got.from != nil {
		t.Errorf("the second: %+v", got)
	}
	waiting.waitFor(t, "one 0.1.0 is installed now, by another warden: using it")

	unlock, err = m.lockFolder()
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

// A rename that Windows denies for a moment is tried again, once said; any other
// failure, and one that lasts, is the rename's.
func TestRenamePatiently(t *testing.T) {
	held, other := errors.New("held"), errors.New("other")
	busy := func(err error) bool { return errors.Is(err, held) }
	for _, tc := range []struct {
		name         string
		fails        []error // one for each try; none left is a success
		limit        time.Duration
		want         error
		tries, waits int
	}{
		{"at once", nil, time.Minute, nil, 1, 0},
		{"held twice", []error{held, held}, time.Minute, nil, 3, 1},
		{"another failure", []error{other}, time.Minute, other, 1, 0},
		{"held, then another failure", []error{held, other}, time.Minute, other, 2, 1},
		{"held too long", []error{held}, -1, held, 1, 0},
	} {
		tries, waits := 0, 0
		err := renamePatiently(context.Background(), func() error {
			tries++
			if tries > len(tc.fails) {
				return nil
			}
			return tc.fails[tries-1]
		}, busy, tc.limit, time.Microsecond, func() { waits++ })
		if !errors.Is(err, tc.want) || tries != tc.tries || waits != tc.waits {
			t.Errorf("%s: %v after %d tries, said %d times", tc.name, err, tries, waits)
		}
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if err := renamePatiently(ctx, func() error { return held }, busy, time.Minute,
		time.Minute, func() {}); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped: %v", err)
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
		if err := copyFile(filepath.Join(e.bin, exeName(to)), filepath.Join(dir, exeName(to)),
			0o755); err != nil {
			t.Fatal(err)
		}
	}
	e.bin = bin
	return e, append(env, envDriverInstall+"="), folder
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
	file := filepath.Join(folder, driverFileName("fake", isWindows))
	reg := strings.TrimPrefix(env[0], envRegistries+"=")
	built := func(args ...string) (string, driverJSON, string) {
		out := t.TempDir()
		_, stderr, code := e.run("", env, append(append(append([]string{}, "build", "--driver",
			"fake", "--quiet", "--tmpdir", e.tmp, "--output", out), args...), e.ctx)...)
		var dj driverJSON
		data, err := os.ReadFile(filepath.Join(out, "driver.json"))
		if code != 0 || err != nil || json.Unmarshal(data, &dj) != nil {
			t.Errorf("exit %d, %v\n%s", code, err, stderr)
		}
		return stderr, dj, string(data)
	}
	stderr, dj, _ := built()
	sum, err := fileSHA256(file)
	if err != nil {
		t.Fatal(err)
	}
	want := installedFrom{Registry: reg, Location: filepath.Join(reg, "files", "fake-1.1.0"),
		Digest: "sha256:" + sum}
	if dj.InstalledFrom == nil || *dj.InstalledFrom != want || dj.Found != foundInstalled ||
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

// No old copy stands in for a driver that is not installed: neither one compiled
// into warden nor one make build leaves in old/ beside it.
func TestE2ENoOldCopyRuns(t *testing.T) {
	e := newE2E(t)
	bin := filepath.Join(e.root, "bin")
	if err := os.CopyFS(filepath.Join(bin, "old"), os.DirFS(filepath.Join(e.bin, "old"))); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{exeName("warden"),
		filepath.Join("old", driverFileName("vz", isWindows))} {
		from := filepath.Join(e.bin, f)
		if strings.HasPrefix(f, "old") {
			from = filepath.Join(e.bin, driverFileName("vz", isWindows))
		}
		if err := copyFile(from, filepath.Join(bin, f), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	e.bin = bin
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
