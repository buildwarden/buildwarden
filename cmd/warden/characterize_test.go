package main

// Characterization tests (GLOBAL-04): what warden does today, written down
// as goldens before the driver contract moves its code, so that each later
// change is diffed against them. They hold the help of every command, the
// command lines refused before any work, the request a driver of each kind of guest
// is handed, and the output of image list and image verify. A golden is
// rewritten with `go test ./cmd/warden -run Characterize -update`; a change
// to one is a change of behaviour, and the design that makes it names it.

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/buildlink"
)

var update = flag.Bool("update", false, "rewrite the characterization goldens")

// goldenDir is taken before any test changes the working directory.
var goldenDir = func() string {
	wd, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	return filepath.Join(wd, "testdata", "characterize")
}()

// golden compares got with testdata/characterize/<name>.golden, or writes
// the file under -update. The default build link is shown as $DEFAULT_LINK:
// it is written once, in driver/buildlink (TestNoStrayLinkLiterals). The test
// binary's directory, where a driver beside warden is looked for, is shown as
// $WARDEN_DIR, and the folder drivers are installed in as $DRIVER_DIR.
func golden(t *testing.T, name, got string) {
	t.Helper()
	got = strings.ReplaceAll(got, buildlink.DefaultCIDR, "$DEFAULT_LINK")
	env, err := hostLookupEnv()
	if err != nil {
		t.Fatal(err)
	}
	got = strings.ReplaceAll(got, env.selfDir, "$WARDEN_DIR")
	got = strings.ReplaceAll(got, env.installDir, "$DRIVER_DIR")
	got = hostNeutral(got)
	path := filepath.Join(goldenDir, name+".golden")
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to write it)", err)
	}
	if got != string(want) {
		t.Errorf("%s differs from its golden:\n--- got\n%s\n--- want\n%s",
			path, got, want)
	}
}

// resetCommandFlags puts every flag of every command back to its default,
// unset, now and when the test ends, so that a command line run through
// rootCmd sees only its own flags.
func resetCommandFlags(t *testing.T) {
	t.Helper()
	reset := func() {
		var walk func(c *cobra.Command)
		walk = func(c *cobra.Command) {
			for _, fs := range []*pflag.FlagSet{c.Flags(), c.PersistentFlags()} {
				fs.VisitAll(func(f *pflag.Flag) {
					_ = f.Value.Set(f.DefValue)
					f.Changed = false
				})
			}
			for _, sub := range c.Commands() {
				walk(sub)
			}
		}
		walk(rootCmd)
		rootCmd.SetArgs(nil)
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
	}
	reset()
	t.Cleanup(reset)
}

// runWarden runs one command line through rootCmd, as main does, and returns
// what cobra printed and the error it returned.
func runWarden(t *testing.T, args ...string) (string, error) {
	t.Helper()
	resetCommandFlags(t)
	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&out)
	rootCmd.SetFlagErrorFunc(flagError)
	fixableArgs(rootCmd)
	err := execute(args)
	return out.String(), err
}

// helpLines are the command lines whose help is characterized: every command.
var helpLines = [][]string{
	{"--help"},
	{"build", "--help"},
	{"shell", "--help"},
	{"doctor", "--help"},
	{"setup", "--help"},
	{"clean", "--help"},
	{"image", "--help"},
	{"image", "prepare", "--help"},
	{"image", "list", "--help"},
	{"image", "verify", "--help"},
	{"inspect", "--help"},
	{"driver", "--help"},
	{"driver", "list", "--help"},
	{"driver", "which", "--help"},
	{"driver", "install", "--help"},
	{"driver", "uninstall", "--help"},
	{"driver", "refresh", "--help"},
	{"driver", "outdated", "--help"},
	{"driver", "upgrade", "--help"},
	{"hyperv", "--help"},
	{"hyperv", "service", "--help"},
	{"hyperv", "service", "install", "--help"},
	{"hyperv", "service", "uninstall", "--help"},
	{"hyperv", "service", "run", "--help"},
}

func TestCharacterizeHelp(t *testing.T) {
	for _, line := range helpLines {
		name := "help-" + strings.Join(line[:len(line)-1], "-")
		if len(line) == 1 {
			name = "help-root"
		}
		t.Run(name, func(t *testing.T) {
			inConfigFiles(t, "")
			// Named, so that the driver's own flags in the help are the same
			// on every host.
			t.Setenv(sourceEnv, useFake(t, kindContainer))
			out, err := runWarden(t, line...)
			if err != nil {
				t.Fatalf("%v: %v", line, err)
			}
			golden(t, name, out)
		})
	}
}

// refusals are command lines warden refuses before it creates, stages or
// runs anything. A build's input is named in the environment, unless the case
// has files, the directory's content, and names it or not itself. The fake runs a
// Linux container, or with vm a virtual machine.
var refusals = []struct {
	args  []string
	vm    bool
	files map[string]string
	conf  string
}{
	{args: []string{"build", "--driver", "fake", "--cpus", "2"}},
	{args: []string{"build", "--driver", "fake", "--memory", "512"}},
	{args: []string{"build", "--driver", "fake", "--script", "x.sh"}},
	{args: []string{"build", "--driver", "fake", "--script", "build.sh"},
		files: fourNames},
	{args: []string{"build", "--driver", "fake", "--image", "alpine:3.21"}},
	{args: []string{"build", "--driver", "fake", "--script="}},
	{args: []string{"build", "--driver", "fake", "--dockerfile", "Dockerfile",
		"--script", "build.sh"}, files: fourNames},
	{args: []string{"build", "--driver", "fake", "Dockerfile"}, files: fourNames},
	{args: []string{"shell", "--driver", "fake", "build.sh"}, files: fourNames},
	{args: []string{"build", "--driver", "fake", "--dockerfile", "Dockerfile"}, vm: true,
		files: fourNames},
	{args: []string{"build", "--driver", "fake", "--keep-vms"}},
	{args: []string{"build", "--driver", "fake", "--build-link", "10.9.0.0/30"}},
	{args: []string{"build", "--driver", "fake", "--network", "x"}},
	{args: []string{"build", "--driver", "fake", "--guest", "windows"}, vm: true},
	{args: []string{"build", "--driver", "fake", "--guest", "plan9"}},
	{args: []string{"build", "--driver", "fake", "--guest", "a guest"}},
	{args: []string{"build", "--driver", "fake", "--guest="}},
	{args: []string{"build", "--guest-os", "windows"}},
	{args: []string{"build", "--guest-os="}},
	{args: []string{"build", "--driver", "nomad"}},
	{args: []string{"build", "--driver", "container"}},
	{args: []string{"build", "--driver", "fake", "--timeout", "soon"}},
	{args: []string{"build", "--driver", "fake", "--capture", "everything"}},
	{args: []string{"build", "--driver", "fake", "--build-link", "10.9.0.0/24"}, vm: true},
	{args: []string{"build", "--driver", "fake", "--regoin", "eu"}},
	{args: []string{"build", "--driver", "fake", "a", "b"}},
	{args: []string{"build", "--driver", "fake"}, files: fourNames},
	{args: []string{"build", "--driver", "fake"}, vm: true, files: fourNames},
	{args: []string{"build"}, conf: "[runtime]\ndriver = \"nomad\"\n"},
	{args: []string{"build", "--driver", "fake"}, vm: true,
		conf: "[vm]\nbuild_link = \"10.9.0.0/24\"\n"},
	{args: []string{"build", "--driver", "fake"}, conf: "[build]\ncapture = \"everything\"\n"},
	{args: []string{"build", "--driver", "fake"}, conf: "not toml ["},
	{args: []string{"shell", "--driver", "fake", "--cpus", "2"}},
	{args: []string{"image", "prepare", "--driver", "fake", "--update"}},
	{args: []string{"image", "list", "extra"}},
	{args: []string{"frobnicate"}},
}

func TestCharacterizeRefusals(t *testing.T) {
	var b strings.Builder
	for _, r := range refusals {
		dir := inConfigFiles(t, r.conf)
		kind := kindContainer
		if r.vm {
			kind = kindVM
		}
		useFake(t, kind)
		if r.files == nil {
			nameInput(t, dir, kind)
		}
		for name, body := range r.files {
			write(t, dir, name, body)
		}
		_, err := runWarden(t, r.args...)
		fmt.Fprintf(&b, "warden %s", strings.Join(r.args, " "))
		if r.conf != "" {
			fmt.Fprintf(&b, "  (warden.toml: %q)", r.conf)
		}
		if r.vm {
			b.WriteString("  (a VM driver)")
		}
		b.WriteString("\n")
		b.WriteString(hostArch(describeErr(err, dir)))
	}
	golden(t, "refusals", b.String())
}

// hostGuest matches a guest whose architecture is the host's in the errors of
// the cases here.
var hostGuest = regexp.MustCompile(`:(linux|windows|plan9)/(amd64|arm64)`)

// hostArch shows the host's architecture in s, an error, as $ARCH.
func hostArch(s string) string { return hostGuest.ReplaceAllString(s, ":$1/$$ARCH") }

// describeErr writes an error as its message and its fix, with the build
// context's directory shown as $CTX.
func describeErr(err error, dir string) string {
	if err == nil {
		return "  accepted\n"
	}
	msg, fix := err.Error(), ""
	var fe *driver.FixableError
	if errors.As(err, &fe) {
		msg, fix = fe.Msg, fe.Fix
	}
	var b strings.Builder
	fmt.Fprintf(&b, "  error: %s\n", placeholders(msg, dir))
	if fix != "" {
		fmt.Fprintf(&b, "  fix:   %s\n", placeholders(fix, dir))
	}
	return b.String()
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

// placeholders shows the per-test directory as $CTX, the same on every run.
func placeholders(s, dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil && real != dir {
		s = strings.ReplaceAll(s, real, "$CTX")
	}
	return strings.ReplaceAll(s, dir, "$CTX")
}

// requestCases are the build configurations whose requests are
// characterized, for each kind of guest.
var requestCases = []struct {
	name string
	args []string
	conf string
}{
	{name: "defaults"},
	{name: "flags", args: []string{"--capture", "headers", "--output", "out",
		"--no-compress", "--timeout", "10m", "--tmpdir", "tmp", "--quiet"}},
	{name: "vm flags", args: []string{"--image", "base.qcow2", "--cpus", "8",
		"--memory", "16384", "--keep-vms", "--build-link", "10.9.0.0/30",
		"--script", "build.sh"}},
	{name: "config file", conf: "[build]\ncapture = \"bodies\"\noutput_dir = \"o\"\n" +
		"compress = false\ntmpdir = \"t\"\n[relay]\nsystem_ca_bundle = false\n" +
		"[vm]\ncpus = 2\nmemory_mb = 2048\n" +
		"build_link = \"10.9.0.4/30\"\ndns = [\"10.20.0.53\"]\n"},
	{name: "windows guest", args: []string{"--guest", "windows"}},
}

// fourNames are the files a build's input was once looked for by.
var fourNames = map[string]string{"Dockerfile": "FROM alpine\n",
	"Containerfile": "FROM alpine\n", "build.sh": "true\n", "build.ps1": "exit 0\r\n"}

// nameInput names, in the environment, a file in dir as the input of the builds of
// a guest of kind until the next call: a Containerfile for a container, else a
// script. A case that names its own input is not affected.
func nameInput(t *testing.T, dir, kind string) {
	t.Helper()
	dockerfile, script := "", write(t, dir, "build.sh", "true\n")
	if kind == kindContainer {
		dockerfile, script = write(t, dir, "Dockerfile", "FROM alpine\n"), ""
	}
	t.Setenv(inputVars.dockerfile, dockerfile)
	t.Setenv(inputVars.script, script)
}

func TestCharacterizeRequests(t *testing.T) {
	for _, kind := range guestKinds {
		t.Run(kind, func(t *testing.T) {
			var b strings.Builder
			for _, rc := range requestCases {
				dir := inConfigFiles(t, rc.conf)
				useFake(t, kind)
				nameInput(t, dir, kind)
				args := append([]string{"build", "--driver", "fake"}, rc.args...)
				args = append(args, dir)
				fmt.Fprintf(&b, "== %s: warden %s\n", rc.name,
					placeholders(strings.Join(args, " "), dir))
				if rc.conf != "" {
					fmt.Fprintf(&b, "warden.toml:\n%s", indent(rc.conf))
				}
				req, err := parsedRequest(t, args...)
				if err != nil {
					b.WriteString(hostArch(describeErr(err, dir)))
					continue
				}
				b.WriteString(requestTable(req, dir))
			}
			golden(t, "request-"+kind, b.String())
		})
	}
}

// parsedRequest parses a build command line as warden does and returns the
// request it makes of it, without running the build.
func parsedRequest(t *testing.T, args ...string) (*driver.BuildRequest, error) {
	t.Helper()
	resetCommandFlags(t)
	prepareDriverFlags(args)
	c, rest, err := rootCmd.Find(args)
	if err != nil {
		return nil, err
	}
	if err := c.ParseFlags(rest); err != nil {
		return nil, flagError(c, err)
	}
	cfg, err := resolveConfig()
	if err != nil {
		return nil, err
	}
	choice, err := selectForBuild(cfg, reachInstalled)
	if err != nil {
		return nil, err
	}
	in, err := resolveInput(cfg, choice.sd, c, c.Flags().Args())
	if err != nil {
		return nil, err
	}
	return newRequest(cfg, choice.sd, in)
}

func indent(s string) string {
	var b strings.Builder
	for _, l := range strings.Split(strings.TrimRight(s, "\n"), "\n") {
		b.WriteString("    " + l + "\n")
	}
	return b.String()
}

// requestFields are the fields of driver.BuildRequest that warden fills in, in
// their order there. The others are the drivers' own.
var requestFields = []string{"Script", "ContextDir", "Image", "GuestOS",
	"Containerfile", "OutputDir", "CaptureMode", "Compress", "Quiet", "Timeout",
	"CPUs", "MemoryMB", "KeepVMs", "TempDir", "UpstreamCACerts", "UpstreamSystemCA", "BuildLink",
	"DNS", "Env"}

// requestTable prints a request's fields, one per line, with the context
// directory shown as $CTX.
func requestTable(req *driver.BuildRequest, dir string) string {
	var b strings.Builder
	v := reflect.ValueOf(*req)
	for _, name := range requestFields {
		f := v.FieldByName(name)
		val := fmt.Sprintf("%v", f.Interface())
		if name == "UpstreamCACerts" {
			val = fmt.Sprintf("%d bytes", f.Len())
		}
		fmt.Fprintf(&b, "  %-17s %s\n", name, placeholders(val, dir))
	}
	return b.String()
}

// inCache points warden's cache at a new directory and returns warden's
// cache root in it.
func inCache(t *testing.T) string {
	t.Helper()
	inConfigFiles(t, "")
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache) // Linux; macOS reads HOME, which is the test's
	t.Setenv("LocalAppData", cache)   // Windows
	return driver.CacheDir()
}

// The output of image list and image verify with no driver installed.
func TestCharacterizeImageCommands(t *testing.T) {
	var b strings.Builder
	inCache(t)
	for _, args := range [][]string{{"image", "list"}, {"image", "verify"},
		{"image", "verify", "--driver", "qemu"}} {
		out := captureStdout(t, func() {
			if _, err := runWarden(t, args...); err != nil {
				fmt.Fprintf(os.Stdout, "error: %v\n", err)
			}
		})
		fmt.Fprintf(&b, "== warden %s\n%s", strings.Join(args, " "), out)
	}
	golden(t, "image-commands", b.String())
}
