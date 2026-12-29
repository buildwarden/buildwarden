package wardentest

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
	"github.com/buildwarden/buildwarden/internal/console"
)

// InConfigFiles runs the test from a fresh working directory, with body as its
// warden.toml when body is not empty, and returns that directory. The home
// directory is a fresh one, so that no test meets the transitional error for a
// ~/.config/warden/config.toml of whoever runs the tests. The variables that name
// the config file, the build's input, the runtime, the relay image, the driver and
// the CA paths start unset, and --config and the flags a case sets for the runtime,
// the driver and --tmpdir are cleared when the test ends, so a case sees only the
// levels it sets. It enters the directory as a shell does, setting PWD, so the
// paths warden prints are the directory as t.TempDir named it, not the one the
// kernel gives with every symbolic link resolved (macOS's $TMPDIR is under /var, a
// link to /private/var).
func InConfigFiles(t *testing.T, body string) string {
	t.Helper()
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, name := range []string{"WARDEN_CONFIG", "WARDEN_CTR_CLI", "WARDEN_RELAY_IMAGE",
		"WARDEN_DOCKERFILE", "WARDEN_SCRIPT", "WARDEN_IMAGE", "WARDEN_DRIVER",
		"WARDEN_GUEST", "WARDEN_DRIVER_PREFER", "WARDEN_UPSTREAM_CA_CERTS"} {
		t.Setenv(name, "")
	}
	noFlags()
	t.Cleanup(noFlags)
	if body != "" {
		Write(t, dir, "warden.toml", body)
	}
	t.Chdir(dir)
	return dir
}

// theConfigFlag is --config, as GiveConfigFlag gave it.
var theConfigFlag struct {
	given bool
	path  string
}

// ConfigFlag are Load's arguments for --config.
func ConfigFlag() (given bool, path string) { return theConfigFlag.given, theConfigFlag.path }

// GiveConfigFlag passes --config on the command line; an empty path is given too.
func GiveConfigFlag(t *testing.T, path string) {
	t.Helper()
	theConfigFlag.given, theConfigFlag.path = true, path
	OnConfigFlag(path)
}

// OnConfigFlag gives cmd/warden's own flag what GiveConfigFlag gives, and
// ClearLine clears what a command line set: a package that has either replaces it.
var (
	OnConfigFlag = func(path string) {}
	ClearLine    = func() {}
)

// noFlags is a command line that gave nothing.
func noFlags() {
	theConfigFlag.given, theConfigFlag.path = false, ""
	ClearLine()
}

// ConfigPath is the path a message gives the working directory's
// warden.toml: absolute, as the working directory names itself.
func ConfigPath(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(wd, "warden.toml")
}

// GiveConfigEnv names the config file with WARDEN_CONFIG.
func GiveConfigEnv(t *testing.T, path string) { t.Setenv("WARDEN_CONFIG", path) }

// NotTOML is a config file body no decoder takes. A test that loads with it
// in a file passes only when that file is never decoded.
const NotTOML = "this is = = not TOML\n"

// OutputDirFile is a config file that sets [build] output_dir.
func OutputDirFile(dir string) string { return "[build]\noutput_dir = \"" + dir + "\"\n" }

// TOMLString writes v as a TOML basic string.
func TOMLString(v string) string {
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

// VMDNSFile is a config file that sets [vm] dns.
func VMDNSFile(entries string) string { return "[vm]\ndns = [" + entries + "]\n" }

// TrailingFile is a config file that sets [relay] trailing_download_timeout_seconds.
func TrailingFile(value string) string {
	return "[relay]\ntrailing_download_timeout_seconds = " + value + "\n"
}

// UpstreamAllowFile is a config file that sets [vm] upstream_allow.
func UpstreamAllowFile(entries string) string {
	return "[vm]\nupstream_allow = [" + entries + "]\n"
}

// WantUpstreamAllowError checks that err refuses entry of file's upstream_allow for reason.
func WantUpstreamAllowError(t *testing.T, err error, file, entry, reason string) {
	t.Helper()
	msg := fmt.Sprintf("[vm] upstream_allow in %s: %q %s", file, entry, reason)
	const fix = "list private IPv4 addresses or networks, e.g. " +
		`upstream_allow = ["10.20.0.80"], or remove it`
	var fe *driver.FixableError
	if !errors.As(err, &fe) || fe.Msg != msg || fe.Fix != fix {
		t.Errorf("err = %#v\nwant %q\nfix %q", err, msg, fix)
	}
}

// CAKeyFile is a config file that sets [relay] upstream_ca_certs.
func CAKeyFile(paths ...string) string {
	return "[relay]\nupstream_ca_certs = [" + strings.Join(quoteAll(paths), ", ") + "]\n"
}

func quoteAll(ss []string) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = TOMLString(s)
	}
	return out
}

// AddrList parses addresses.
func AddrList(ss ...string) []netip.Addr {
	out := make([]netip.Addr, len(ss))
	for i, s := range ss {
		out[i] = netip.MustParseAddr(s)
	}
	return out
}

// The words that refuse the config file warden read before ./warden.toml, after its path.
const (
	FormerMsg = " is no longer read: warden reads one config file, " +
		"./warden.toml or the one --config or WARDEN_CONFIG names"
	FormerFix = "move its settings into the warden.toml you build with, or " +
		"into the environment (WARDEN_DRIVER, WARDEN_RELAY_IMAGE, " +
		"WARDEN_UPSTREAM_CA_CERTS), and delete it; or name it as the config " +
		"file with --config or WARDEN_CONFIG (it is then the only one read: " +
		"./warden.toml is not)"
	FormerSudoFix = FormerFix + ". Under sudo, WARDEN_CONFIG is dropped unless " +
		"sudo is told to keep it: pass --config, or run sudo " +
		"--preserve-env=WARDEN_CONFIG"
)

// FormerFile writes ~/.config/warden/config.toml under the test's home and
// returns its path. Its body is not TOML, so a load that decoded it would
// fail with the syntax error, not the error under test; where the process is
// not root it cannot be opened at all.
func FormerFile(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".config", "warden")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := Write(t, dir, "config.toml", NotTOML)
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

// Write writes the file name in dir and returns its path.
func Write(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// Put creates driver name's file in dir, executable unless mode says not.
func Put(t *testing.T, dir, name string, mode os.FileMode) string {
	t.Helper()
	p := filepath.Join(dir, driverFile(name))
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), mode); err != nil {
		t.Fatal(err)
	}
	return p
}

// LookupDirs are the directories of a lookup test: three PATH directories
// and warden's own.
type LookupDirs struct {
	A, B, C, Self string
}

// NewLookupDirs makes the directories.
func NewLookupDirs(t *testing.T) LookupDirs {
	t.Helper()
	root := t.TempDir()
	d := LookupDirs{A: filepath.Join(root, "a"), B: filepath.Join(root, "b"),
		C: filepath.Join(root, "c"), Self: filepath.Join(root, "self")}
	for _, p := range []string{d.A, d.B, d.C, d.Self} {
		if err := os.Mkdir(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

// InLocks gives the test a user cache, and so a lock directory, of its own.
func InLocks(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
}

// LockDirFiles lists the lock directory's names.
func LockDirFiles(t *testing.T) []string {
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

// WantFixable checks that err is a FixableError, which main exits 1 on
// (UX-09), with exactly this message and fix.
func WantFixable(t *testing.T, err error, msg, fix string) {
	t.Helper()
	var fe *driver.FixableError
	if !errors.As(err, &fe) {
		t.Fatalf("got %v, want a FixableError saying %q", err, msg)
	}
	var es console.ExitStatusError
	if errors.As(err, &es) {
		t.Errorf("the error carries exit status %d, want main's exit 1", int(es))
	}
	if fe.Msg != msg || fe.Fix != fix {
		t.Errorf("got  %q\n     %q\nwant %q\n     %q", fe.Msg, fe.Fix, msg, fix)
	}
}

// CaptureLog collects what warden prints through its logger, which is its
// own lines on stderr, until the test ends. Colors are off, so the prefix is
// the plain "[warden]".
func CaptureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	out, noColor := console.Log.Out, color.NoColor
	prefix := console.Prefix
	console.Log.Out, color.NoColor, console.Prefix = &buf, true, "[warden]"
	t.Cleanup(func() { console.Log.Out, color.NoColor, console.Prefix = out, noColor, prefix })
	return &buf
}

// CaptureStdout runs fn with the process's stdout going to a file, and
// returns what was written there.
func CaptureStdout(t *testing.T, fn func()) string {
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

// Placeholders shows the per-test directory as $CTX, the same on every run.
func Placeholders(s, dir string) string {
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

// HostNeutral writes what differs on a Windows host the way the goldens
// hold it: a path under $CTX or $WARDEN_DIR with forward slashes, and a
// driver's file name without .exe. Elsewhere it returns s unchanged.
func HostNeutral(s string) string {
	if runtime.GOOS != "windows" {
		return s
	}
	s = placeholderPath.ReplaceAllStringFunc(s, func(p string) string {
		return strings.ReplaceAll(p, `\`, "/")
	})
	return driverExe.ReplaceAllString(s, "$1")
}

// FakeClock hands out timers the test fires.
type FakeClock struct {
	mu     sync.Mutex
	timers map[time.Duration]chan time.Time
	Asked  chan time.Duration
}

// NewFakeClock is a clock no one has asked for a timer.
func NewFakeClock() *FakeClock {
	return &FakeClock{timers: map[time.Duration]chan time.Time{},
		Asked: make(chan time.Duration, 4)}
}

// After is time.After, for a timer the test fires.
func (c *FakeClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	ch := make(chan time.Time, 1)
	c.timers[d] = ch
	c.mu.Unlock()
	c.Asked <- d
	return ch
}

// Fire waits until a timer of d is asked for, and fires it.
func (c *FakeClock) Fire(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case got := <-c.Asked:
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

// ExeName is a program's file name on this system.
func ExeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// GoCommand is the go command on PATH, which make test runs under.
func GoCommand() string {
	if p, err := exec.LookPath("go"); err == nil {
		return p
	}
	return "go"
}

// CopyFile copies a file, with mode.
func CopyFile(from, to string, mode os.FileMode) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, data, mode)
}

// driverFile is the file name of the driver called name on this system.
func driverFile(name string) string { return ExeName("warden-driver-" + name) }
