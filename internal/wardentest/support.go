package main

import (
	"bytes"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fatih/color"

	"github.com/buildwarden/buildwarden/driver"
)

// inConfigFiles runs the test from a fresh working directory, with body as
// its warden.toml when body is not empty, and returns that directory. The
// home directory is a fresh one, so that no test meets the transitional
// error for a ~/.config/warden/config.toml of whoever runs the tests. The
// variables that name the config file, the build's input, the runtime, the relay
// image, the driver and the CA paths start unset, and --config and the flags a case sets for the runtime,
// the driver and --tmpdir are cleared when the test ends, so a case sees only
// the levels it sets. It enters the directory as a shell does, setting PWD,
// so the paths warden prints are the directory as t.TempDir named it, not
// the one the kernel gives with every symbolic link resolved (macOS's
// $TMPDIR is under /var, a link to /private/var).
func inConfigFiles(t *testing.T, body string) string {
	t.Helper()
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, name := range []string{"WARDEN_CONFIG", "WARDEN_CTR_CLI", "WARDEN_RELAY_IMAGE",
		"WARDEN_DOCKERFILE", "WARDEN_SCRIPT", "WARDEN_IMAGE", "WARDEN_DRIVER", "WARDEN_GUEST",
		"WARDEN_DRIVER_PREFER", "WARDEN_UPSTREAM_CA_CERTS"} {
		t.Setenv(name, "")
	}
	noFlags()
	t.Cleanup(noFlags)
	if body != "" {
		write(t, dir, "warden.toml", body)
	}
	t.Chdir(dir)
	return dir
}

// theConfigFlag is --config, as giveConfigFlag gave it.
var theConfigFlag struct {
	given bool
	path  string
}

// configFlag are LoadConfig's arguments for --config.
func configFlag() (given bool, path string) { return theConfigFlag.given, theConfigFlag.path }

// giveConfigFlag passes --config on the command line; an empty path is given too.
func giveConfigFlag(t *testing.T, path string) {
	t.Helper()
	theConfigFlag.given, theConfigFlag.path = true, path
	onConfigFlag(path)
}

// onConfigFlag gives cmd/warden's own flag what giveConfigFlag gives, and
// clearLine clears what a command line set: a package that has either replaces it.
var (
	onConfigFlag = func(path string) {}
	clearLine    = func() {}
)

// noFlags is a command line that gave nothing.
func noFlags() {
	theConfigFlag.given, theConfigFlag.path = false, ""
	clearLine()
}

// configPath is the path a message gives the working directory's
// warden.toml: absolute, as the working directory names itself.
func configPath(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(wd, "warden.toml")
}

// giveConfigEnv names the config file with WARDEN_CONFIG.
func giveConfigEnv(t *testing.T, path string) { t.Setenv("WARDEN_CONFIG", path) }

// notTOML is a config file body no decoder takes. A test that loads with it
// in a file passes only when that file is never decoded.
const notTOML = "this is = = not TOML\n"

func outputDirFile(dir string) string { return "[build]\noutput_dir = \"" + dir + "\"\n" }

// tomlString writes v as a TOML basic string.
func tomlString(v string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range v {
		switch {
		case r == '"' || r == '\\':
			b.WriteRune('\\')
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func vmDNSFile(entries string) string { return "[vm]\ndns = [" + entries + "]\n" }

func trailingFile(value string) string {
	return "[relay]\ntrailing_download_timeout_seconds = " + value + "\n"
}

func upstreamAllowFile(entries string) string {
	return "[vm]\nupstream_allow = [" + entries + "]\n"
}

func wantUpstreamAllowError(t *testing.T, err error, file, entry, reason string) {
	t.Helper()
	msg := fmt.Sprintf("[vm] upstream_allow in %s: %q %s", file, entry, reason)
	const fix = "list private IPv4 addresses or networks, e.g. " +
		`upstream_allow = ["10.20.0.80"], or remove it`
	var fe *driver.FixableError
	if !errors.As(err, &fe) || fe.Msg != msg || fe.Fix != fix {
		t.Errorf("err = %#v\nwant %q\nfix %q", err, msg, fix)
	}
}

func caKeyFile(paths ...string) string {
	return "[relay]\nupstream_ca_certs = [" + strings.Join(quoteAll(paths), ", ") + "]\n"
}

func quoteAll(ss []string) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = tomlString(s)
	}
	return out
}

func addrList(ss ...string) []netip.Addr {
	out := make([]netip.Addr, len(ss))
	for i, s := range ss {
		out[i] = netip.MustParseAddr(s)
	}
	return out
}

const (
	formerMsg = " is no longer read: warden reads one config file, " +
		"./warden.toml or the one --config or WARDEN_CONFIG names"
	formerFix = "move its settings into the warden.toml you build with, or " +
		"into the environment (WARDEN_DRIVER, WARDEN_RELAY_IMAGE, " +
		"WARDEN_UPSTREAM_CA_CERTS), and delete it; or name it as the config " +
		"file with --config or WARDEN_CONFIG (it is then the only one read: " +
		"./warden.toml is not)"
	formerSudoFix = formerFix + ". Under sudo, WARDEN_CONFIG is dropped unless " +
		"sudo is told to keep it: pass --config, or run sudo " +
		"--preserve-env=WARDEN_CONFIG"
)

// formerFile writes ~/.config/warden/config.toml under the test's home and
// returns its path. Its body is not TOML, so a load that decoded it would
// fail with the syntax error, not the error under test; where the process is
// not root it cannot be opened at all.
func formerFile(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".config", "warden")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := write(t, dir, "config.toml", notTOML)
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func write(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// put creates driver name's file in dir, executable unless mode says not.
func put(t *testing.T, dir, name string, mode os.FileMode) string {
	t.Helper()
	p := filepath.Join(dir, driverFile(name))
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), mode); err != nil {
		t.Fatal(err)
	}
	return p
}

// lookupDirs are the directories of a lookup test: three PATH directories
// and warden's own.
type lookupDirs struct {
	a, b, c, self string
}

func newLookupDirs(t *testing.T) lookupDirs {
	t.Helper()
	root := t.TempDir()
	d := lookupDirs{a: filepath.Join(root, "a"), b: filepath.Join(root, "b"),
		c: filepath.Join(root, "c"), self: filepath.Join(root, "self")}
	for _, p := range []string{d.a, d.b, d.c, d.self} {
		if err := os.Mkdir(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

// inLocks gives the test a user cache, and so a lock directory, of its own.
func inLocks(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
}

// files lists the lock directory's names.
func lockDirFiles(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(driver.LockDir())
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

// wantFixable checks that err is a FixableError, which main exits 1 on
// (UX-09), with exactly this message and fix.
func wantFixable(t *testing.T, err error, msg, fix string) {
	t.Helper()
	var fe *driver.FixableError
	if !errors.As(err, &fe) {
		t.Fatalf("got %v, want a FixableError saying %q", err, msg)
	}
	var es exitStatusError
	if errors.As(err, &es) {
		t.Errorf("the error carries exit status %d, want main's exit 1", int(es))
	}
	if fe.Msg != msg || fe.Fix != fix {
		t.Errorf("got  %q\n     %q\nwant %q\n     %q", fe.Msg, fe.Fix, msg, fix)
	}
}

// captureLog collects what warden prints through its logger, which is its
// own lines on stderr, until the test ends. Colors are off, so the prefix is
// the plain "[warden]".
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	out, noColor := log.out, color.NoColor
	prefix := prefixWarden
	log.out, color.NoColor, prefixWarden = &buf, true, "[warden]"
	t.Cleanup(func() { log.out, color.NoColor, prefixWarden = out, noColor, prefix })
	return &buf
}

// captureStdout runs fn with the process's stdout going to a file, and
// returns what was written there.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	f, err := os.Create(filepath.Join(t.TempDir(), "stdout"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	orig := os.Stdout
	os.Stdout = f
	defer func() { os.Stdout = orig }()
	fn()
	os.Stdout = orig
	data, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// placeholders shows the per-test directory as $CTX, the same on every run.
func placeholders(s, dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil && real != dir {
		s = strings.ReplaceAll(s, real, "$CTX")
	}
	return strings.ReplaceAll(s, dir, "$CTX")
}

// placeholderPath matches a path under a placeholder directory, up to the
// first space, quote or end of line.
var placeholderPath = regexp.MustCompile(`\$(CTX|WARDEN_DIR|DRIVER_DIR)\\[^\s"'` + "`" + `]*`)

// driverExe matches a driver binary's Windows file name.
var driverExe = regexp.MustCompile(`(warden-driver-[a-z0-9-]+)\.exe\b`)

// hostNeutral writes what differs on a Windows host the way the goldens
// hold it: a path under $CTX or $WARDEN_DIR with forward slashes, and a
// driver's file name without .exe. Elsewhere it returns s unchanged.
func hostNeutral(s string) string {
	if runtime.GOOS != "windows" {
		return s
	}
	s = placeholderPath.ReplaceAllStringFunc(s, func(p string) string {
		return strings.ReplaceAll(p, `\`, "/")
	})
	return driverExe.ReplaceAllString(s, "$1")
}

// fakeClock hands out timers the test fires.
type fakeClock struct {
	mu     sync.Mutex
	timers map[time.Duration]chan time.Time
	asked  chan time.Duration
}

func newFakeClock() *fakeClock {
	return &fakeClock{timers: map[time.Duration]chan time.Time{},
		asked: make(chan time.Duration, 4)}
}

func (c *fakeClock) after(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	ch := make(chan time.Time, 1)
	c.timers[d] = ch
	c.mu.Unlock()
	c.asked <- d
	return ch
}

func (c *fakeClock) fire(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case got := <-c.asked:
		if got != d {
			t.Fatalf("timer of %s asked for, want %s", got, d)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("no timer of %s was asked for", d)
	}
	c.mu.Lock()
	ch := c.timers[d]
	c.mu.Unlock()
	ch <- time.Now()
}

func exeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// goCommand is the go command on PATH, which make test runs under.
func goCommand() string {
	if p, err := exec.LookPath("go"); err == nil {
		return p
	}
	return "go"
}

func copyFile(from, to string, mode os.FileMode) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, data, mode)
}

// driverFile is the file name of the driver called name on this system.
func driverFile(name string) string { return exeName("warden-driver-" + name) }
