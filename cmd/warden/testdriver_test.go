package main

import (
	"bufio"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/buildwarden/buildwarden/driver/hostroots"
)

// The test binary doubles as a driver binary for the exec transport's
// tests: copied as warden-driver-tst and run with WARDEN_TEST_DRIVER set, it
// plays the variant the WARDEN_TEST_* variables name.
//
//	WARDEN_TEST_DESCRIBE  ok, hang, wrong-name, no-reap, clash, bad-key,
//	                      contract-9, no-shell, images, bare
//	WARDEN_TEST_CALL      ok, blocked, fixable, busy, exit-2, exit-3, exit-4,
//	                      exit-7, no-result, not-json, hang, drift
//	WARDEN_TEST_RUN       ok, failed, noise, early, no-stop, probe-hang
//	WARDEN_TEST_REAP      ok, fail, hang
//	WARDEN_TEST_LOG       a file each request is appended to, as one line
//	WARDEN_TEST_ENVIRONMENT  a file each command appends the image variables
//	                      it was given to, as one line
//
// Copied under another name (putTestDriver), it describes itself by that
// name, and four more apply:
//
//	WARDEN_TEST_DESCRIBE_<name>  its variant, in place of WARDEN_TEST_DESCRIBE
//	WARDEN_TEST_GUESTS_<name>    its guests, separated by commas
//	WARDEN_TEST_NEEDS_<name>     the programs it needs, separated by commas
//	WARDEN_TEST_DESCRIBED        a file its name is appended to by describe

func TestMain(m *testing.M) {
	// Before anything else, so that a test's child process that runs as
	// warden has it too: no test reads this host's own certificates.
	readHostRoots = testHostRoots
	if os.Getenv(envTestAsWarden) != "" {
		main()
		os.Exit(0)
	}
	if os.Getenv("WARDEN_TEST_DRIVER") != "" {
		os.Exit(testDriver(os.Args[1:]))
	}
	dir, err := os.MkdirTemp("", "warden-test-driver-")
	if err != nil {
		panic(err)
	}
	testBinDir = dir
	testDriverPath = filepath.Join(dir, driverFileName("tst", isWindows))
	if err := copyFile(os.Args[0], testDriverPath, 0o755); err != nil {
		panic(err)
	}
	// No test downloads a driver unless it says so, and names its own registry.
	if err := os.Setenv(envDriverInstall, installNever); err != nil {
		panic(err)
	}
	fakeDir = os.Getenv(envTestFakeDir) // a test's child process has its parent's
	if fakeDir == "" {
		fakeDir = filepath.Join(dir, "fake")
		if err := buildFake(fakeDir); err != nil {
			panic(err)
		}
		if err := os.Setenv(envTestFakeDir, fakeDir); err != nil {
			panic(err)
		}
	}
	if err := isolateCache(filepath.Join(dir, "cache")); err != nil {
		panic(err)
	}
	// Nor does one see the drivers installed on this host, or install any.
	if err := os.Setenv(envDriverDir, filepath.Join(dir, "drivers")); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// testHostRoots stands in for the host's own CA certificates in every test,
// so that none depends on this host's, or on Windows' certutil.
func testHostRoots(string, hostroots.Unchecked, hostroots.Malformed) (*hostroots.Roots, error) {
	return &hostroots.Roots{Sent: []hostroots.Root{{From: "the test's host",
		Cert: &x509.Certificate{Raw: []byte("the host's root")}}}}, nil
}

// testHostRootsLine is what --verbose and doctor say of testHostRoots.
const testHostRootsLine = "host CA certificates: 1 to send (1 from the test's host); 0 left out"

// envTestFakeDir tells a test's child process where fakeDir is.
const envTestFakeDir = "WARDEN_TEST_FAKE_DIR"

// fakeDir holds the driver contract's reference fake (conformance/driver/fake), a
// driver warden was not built with, and beside it stubrelay, its relay.
var fakeDir string

// buildFake builds the fake and its relay into dir.
func buildFake(dir string) error {
	for _, b := range []struct{ out, pkg string }{
		{driverFileName("fake", isWindows), "../../conformance/driver/fake"},
		{exeName("stubrelay"), "../../conformance/driver/stubrelay"},
	} {
		cmd := exec.Command(goCommand(), "build", "-o", filepath.Join(dir, b.out), b.pkg)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("building %s: %w\n%s", b.pkg, err, out)
		}
	}
	return nil
}

// useFake puts the fake on PATH, so that the name fake is found, and makes its
// guest a Linux container or virtual machine, by kind. It returns the fake's path.
func useFake(t *testing.T, kind string) string {
	t.Helper()
	t.Setenv("PATH", fakeDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	vm := ""
	if kind == kindVM {
		vm = "1"
	}
	t.Setenv("WARDEN_FAKE_VM", vm)
	return filepath.Join(fakeDir, driverFileName("fake", isWindows))
}

// fakeSel is the fake, selected for a build of its first guest, of kind.
func fakeSel(t *testing.T, kind string) *selectedDriver {
	t.Helper()
	sd, err := findNamed(&Config{}, selection{value: useFake(t, kind), source: sourceFlag})
	if err != nil {
		t.Fatal(err)
	}
	sd.guest = statedGuest(sd.statement().guests[0])
	return sd
}

// guestKinds are the two kinds of guest a driver's guests are of.
var guestKinds = []string{kindContainer, kindVM}

// testDriverPath is the test binary's copy as warden-driver-tst.
var testDriverPath string

// testBinDir is the directory of the test binary's copies, removed when the
// tests end.
var testBinDir string

// envTestAsWarden makes the test binary run warden's main: the end-to-end
// tests run its copy as warden (e2e_test.go).
const envTestAsWarden = "WARDEN_TEST_AS_WARDEN"

func copyFile(from, to string, mode os.FileMode) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, data, mode)
}

// useTestDriver makes the test binary act as a driver in the processes the
// test starts, with the variants vars name.
func useTestDriver(t *testing.T, vars ...string) {
	t.Helper()
	t.Setenv("WARDEN_TEST_DRIVER", "1")
	for _, k := range []string{"WARDEN_TEST_DESCRIBE", "WARDEN_TEST_CALL", "WARDEN_TEST_RUN",
		"WARDEN_TEST_REAP"} {
		t.Setenv(k, "ok")
	}
	for i := 0; i+1 < len(vars); i += 2 {
		t.Setenv(vars[i], vars[i+1])
	}
}

// testDescription is the test driver's describe, less what a variant
// changes.
func testDescription(variant string) map[string]any {
	commands := []string{"run", "reap", "doctor", "setup", "clean", "attach"}
	if variant == "no-reap" {
		commands = []string{"run"}
	}
	if variant == "bare" { // no command but the two that every driver has
		commands = []string{"run", "reap"}
	}
	if variant == "images" {
		commands = []string{"run", "reap", "image-prepare", "image-verify"}
	}
	flags := []map[string]any{{"name": "greeting", "value": true,
		"commands": []string{"run"}, "usage": "a greeting"}}
	if variant == "clash" {
		flags[0]["name"] = "timeout"
	}
	keys := []map[string]any{{"key": "driver.tst.greeting", "type": "string",
		"commands": []string{"run"}, "usage": "a greeting"}}
	if variant == "bad-key" {
		keys[0]["key"] = "vm.greeting"
	}
	name, versions := "tst", []int{1}
	switch variant {
	case "wrong-name":
		name = "other"
	case "contract-9":
		versions = []int{9}
	}
	caps := map[string]any{"shell": true, "keep": "none", "exited": true}
	if variant == "no-shell" {
		caps["shell"] = false
	}
	d := map[string]any{"spec_version": versions, "name": name, "version": "0.1.0",
		"vendor": "test", "bug_url": "https://example.com/tst/bugs",
		"host":     runtime.GOOS + "/" + runtime.GOARCH,
		"guests":   []string{"container:linux/" + runtime.GOARCH},
		"commands": commands, "capabilities": caps,
		"flags": flags, "keys": keys, "ext": []any{}, "help": map[string]string{}}
	if variant == "old-fields" {
		// What a driver built before the statement reports.
		for _, f := range []string{"spec_version", "host", "guests"} {
			delete(d, f)
		}
		d["contract"], caps["vm"], caps["guest_os"] = versions, false, []string{"linux"}
	}
	return d
}

// describeAs makes d the describe of the test binary's copy called name.
func describeAs(d map[string]any, name string) {
	if d["name"] == "tst" { // and not the name of the variant wrong-name
		d["name"] = name
	}
	d["flags"], d["keys"] = []any{}, []any{}
	if g := os.Getenv("WARDEN_TEST_GUESTS_" + name); g != "" {
		d["guests"] = strings.Split(g, ",")
	}
	if n := os.Getenv("WARDEN_TEST_NEEDS_" + name); n != "" {
		d["external"] = map[string]any{"executables": strings.Split(n, ","),
			"instructions": "https://example.com/" + name}
	}
	if path := os.Getenv("WARDEN_TEST_DESCRIBED"); path != "" {
		appendLine(path, name)
	}
}

// putTestDriver puts a copy of the test binary in dir as the driver name,
// which runs guests, and returns its path.
func putTestDriver(t *testing.T, dir, name, guests string) string {
	t.Helper()
	p := filepath.Join(dir, driverFileName(name, isWindows))
	if err := copyFile(testDriverPath, p, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WARDEN_TEST_GUESTS_"+name, guests)
	return p
}

// testDriver is the test binary acting as a driver.
func testDriver(args []string) int {
	if len(args) == 0 {
		return 2
	}
	if path := os.Getenv("WARDEN_TEST_ENVIRONMENT"); path != "" {
		appendLine(path, fmt.Sprintf("%s WARDEN_IMAGE=%q WARDEN_RELAY_IMAGE=%q", args[0],
			os.Getenv("WARDEN_IMAGE"), os.Getenv("WARDEN_RELAY_IMAGE")))
	}
	switch args[0] {
	case "describe":
		v := os.Getenv("WARDEN_TEST_DESCRIBE")
		name := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(os.Args[0]),
			driverPrefix), ".exe")
		if named := os.Getenv("WARDEN_TEST_DESCRIBE_" + name); named != "" {
			v = named
		}
		if v == "hang" {
			time.Sleep(time.Hour)
		}
		d := testDescription(v)
		if name != "tst" {
			describeAs(d, name)
		}
		data, _ := json.Marshal(d)
		fmt.Println(string(data))
		return 0
	case "run":
		return testRun(os.Getenv("WARDEN_TEST_RUN"))
	case "reap":
		return testCall(os.Getenv("WARDEN_TEST_REAP"), `{"removed": 1}`)
	case "attach":
		data, _ := os.ReadFile(os.Getenv(envDriverRequest))
		logRequest("attach", data)
		_ = os.WriteFile(os.Getenv(envDriverResult), []byte(`{}`), 0o600)
		return 5
	}
	return testCall(os.Getenv("WARDEN_TEST_CALL"), `{"blocked": false, "removed": 0}`)
}

func logRequest(command string, data []byte) {
	if path := os.Getenv("WARDEN_TEST_LOG"); path != "" {
		appendLine(path, command+" "+strings.TrimSpace(string(data)))
	}
}

// appendLine adds line to the file at path, which a test reads.
func appendLine(path, line string) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		_, _ = fmt.Fprintln(f, line)
		_ = f.Close()
	}
}

// testCall answers a command with a result file, as variant says.
func testCall(variant, ok string) int {
	data, _ := io.ReadAll(os.Stdin)
	logRequest(os.Args[1], data)
	result := func(s string) { _ = os.WriteFile(os.Getenv(envDriverResult), []byte(s), 0o600) }
	errObj := func(code string) string {
		return `{"error": {"code": "` + code + `", "msg": "the test driver refused",
			"fix": "do what the test says"}}`
	}
	switch variant {
	case "blocked":
		result(`{"blocked": true}`)
		return 0
	case "fixable", "fail":
		result(errObj("fixable"))
		return 1
	case "busy":
		result(errObj("busy"))
		return 1
	case "exit-2":
		result(errObj("invalid-request"))
		return 2
	case "exit-3":
		result(errObj("unsupported-command"))
		return 3
	case "exit-4":
		result(errObj("unsupported-contract"))
		return 4
	case "exit-7":
		result(ok)
		return 7
	case "drift":
		result(`{"checked": 3, "drift": 2}`)
		return 0
	case "no-result":
		return 0
	case "not-json":
		result("[1, 2]")
		return 0
	case "hang":
		time.Sleep(time.Hour)
	}
	result(ok)
	return 0
}

// testRun is the test driver's run.
func testRun(variant string) int {
	in := bufio.NewScanner(os.Stdin)
	if !in.Scan() {
		return 0
	}
	var start map[string]any
	_ = json.Unmarshal(in.Bytes(), &start)
	logRequest("run", in.Bytes())
	say := func(s string) { fmt.Println(s) }
	if start["probe"] == true {
		if variant == "probe-hang" {
			time.Sleep(time.Hour)
		}
		say(`{"type": "stopped"}`)
		return 0
	}
	switch variant {
	case "early":
		return 0
	case "failed":
		say(`{"type": "failed", "error": {"code": "fixable", "msg": "no runtime", ` +
			`"fix": "install one"}}`)
		return 1
	}
	say(`{"type": "relay-started", "claim": {"network": "tcp", ` +
		`"address": "127.0.0.1:41233"}, "claim_values": {}, "guest_os": "linux"}`)
	if variant == "noise" {
		say("hello from the driver")
	}
	for in.Scan() {
		var m map[string]any
		_ = json.Unmarshal(in.Bytes(), &m)
		switch m["type"] {
		case "claimed":
			say(`{"type": "environment-started"}`)
		case "stop":
			if variant == "no-stop" {
				time.Sleep(time.Hour)
			}
			say(`{"type": "stopped"}`)
			return 0
		}
	}
	if variant == "no-stop" {
		time.Sleep(time.Hour)
	}
	say(`{"type": "stopped"}`)
	return 0
}

// isolateCache points the per-user cache, where warden keeps its build
// records, locks and images, at dir for every test and the processes they
// start, so that no test reads or cleans the host's own (warden clean acts
// on every build record it finds). XDG_CACHE_HOME is that cache on Linux and
// LOCALAPPDATA on Windows; macOS reads HOME, which a test that needs it sets.
// GOCACHE is pinned first, since go's own default lives in the same place.
func isolateCache(dir string) error {
	if os.Getenv("GOCACHE") == "" {
		if c, err := os.UserCacheDir(); err == nil {
			if err := os.Setenv("GOCACHE", filepath.Join(c, "go-build")); err != nil {
				return err
			}
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Setenv("XDG_CACHE_HOME", dir); err != nil {
		return err
	}
	return os.Setenv("LOCALAPPDATA", dir)
}
