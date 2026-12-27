package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/buildwarden/buildwarden/driver"
)

// inputCase is a build whose input is resolved in a directory that holds
// inputFiles.
type inputCase struct {
	name string
	// driver and guest are what the build runs on; empty is qemu's VM.
	driver, guest string
	// flags, env and conf are the levels; conf is warden.toml.
	flags, env InputCfg
	conf       string
	// named is how the driver was named: sourceFlag, sourceEnv or sourceConfig.
	named string
	// line is the input line, without "input: "; script, containerfile and image
	// are what is resolved, the files by name.
	line, script, containerfile, image string
	// msg and fix are the refusal instead. $CTX is the directory.
	msg, fix string
}

const (
	vmGuest  = "vm:linux/amd64"
	ctrGuest = "container:linux/amd64"
)

// inputFiles are what the directory of every case holds: the four names that
// were once looked for among them, so that a case that names nothing, or
// names another file, shows that they are not.
var inputFiles = map[string]string{
	"Dockerfile": "FROM alpine:3.21\n", "Containerfile": "FROM debian:12\n",
	"build.sh": "true\n", "build.ps1": "exit 0\r\n", "ci.sh": "true\n",
	"prod.df": "FROM alpine:3.21\nRUN true\n", "scratch.df": "FROM scratch\n",
	"nofrom.df": "RUN true\n", "flag.df": "FROM --platform=linux/arm64 alpine\n",
	"user.df": "FROM alpine\nUSER me\n",
}

func (tc *inputCase) resolve(t *testing.T) (*buildInput, string, error) {
	t.Helper()
	dir := inConfigFiles(t, tc.conf)
	for name, body := range inputFiles {
		write(t, dir, name, body)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	d, g := tc.driver, tc.guest
	if d == "" {
		d = "qemu"
	}
	if g == "" {
		g = vmGuest
	}
	if tc.named != "" {
		cfg.Runtime.Driver = d
		if tc.named != sourceConfig {
			cfg.Runtime.DriverSource = tc.named
		}
	}
	b := inputFor{cfg: cfg, driver: d, guest: statedGuest(g),
		guestSource: guestMachinesOwn, contextDir: dir}
	in, err := b.resolve(tc.flags, tc.env)
	return in, dir, err
}

func (tc *inputCase) run(t *testing.T) {
	t.Helper()
	in, dir, err := tc.resolve(t)
	if tc.msg != "" {
		var fe *driver.FixableError
		if !errors.As(err, &fe) {
			t.Fatalf("got %+v, %v; want the refusal %q", in, err, tc.msg)
		}
		if got := hostNeutral(placeholders(fe.Msg, dir)); got != tc.msg {
			t.Errorf("message\n%s\nwant\n%s", got, tc.msg)
		}
		if got := hostNeutral(placeholders(fe.Fix, dir)); got != tc.fix {
			t.Errorf("fix\n%s\nwant\n%s", got, tc.fix)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if in.line != "input: "+tc.line {
		t.Errorf("line %q, want %q", in.line, "input: "+tc.line)
	}
	path := func(name string) string {
		if name == "" {
			return ""
		}
		return filepath.Join(dir, name)
	}
	if in.script != path(tc.script) || in.containerfile != path(tc.containerfile) ||
		in.image != tc.image || in.contextDir != dir {
		t.Errorf("resolved %+v; want script %q, Containerfile %q, image %q", in, tc.script,
			tc.containerfile, tc.image)
	}
}

// everyTable is a warden.toml that sets all three tables a build of qemu for a
// Linux guest reads, and two it does not.
const everyTable = "[build]\nscript = \"build.sh\"\n" +
	"[build.guest.linux]\nscript = \"ci.sh\"\nimage = \"g.qcow2\"\n" +
	"[build.driver.qemu]\nscript = \"build.sh\"\nimage = \"d.qcow2\"\n" +
	"[build.guest.windows]\nscript = \"gone.ps1\"\n" +
	"[build.driver.container]\ndockerfile = \"gone\"\n"

// The highest level that sets anything is the input, whole: nothing of a
// lower one is added to it, and the input line names every one passed over.
func TestInputLevels(t *testing.T) {
	const noTop = "[build.guest.linux]\nscript = \"ci.sh\"\n[build]\nimage = \"p.qcow2\"\n"
	for _, tc := range []inputCase{
		{name: "the command line", conf: everyTable, flags: InputCfg{Script: "ci.sh"},
			env:    InputCfg{Script: "build.sh", Image: "e.qcow2"},
			script: "ci.sh",
			line: "script ci.sh (--script; not used: WARDEN_SCRIPT, WARDEN_IMAGE, " +
				"[build.driver.qemu], [build.guest.linux], [build])"},
		{name: "the environment", conf: everyTable, env: InputCfg{Script: "ci.sh"},
			script: "ci.sh", line: "script ci.sh (WARDEN_SCRIPT; not used: " +
				"[build.driver.qemu], [build.guest.linux], [build])"},
		{name: "the driver's table", conf: everyTable, script: "build.sh", image: "d.qcow2",
			line: "script build.sh in d.qcow2 ([build.driver.qemu]; not used: " +
				"[build.guest.linux], [build])"},
		{name: "the guest system's table", conf: noTop, script: "ci.sh",
			line: "script ci.sh ([build.guest.linux]; not used: [build])"},
		{name: "the project's table", conf: "[build]\nscript = \"build.sh\"\n",
			script: "build.sh", line: "script build.sh ([build])"},
		{name: "another driver and guest read their own", conf: everyTable, driver: "vz",
			guest: "vm:darwin/arm64", script: "build.sh", line: "script build.sh ([build])"},
		{name: "an empty key is not set", script: "build.sh",
			conf: "[build.driver.qemu]\nscript = \"\"\n[build]\nscript = \"build.sh\"\n",
			line: "script build.sh ([build])"},
		{name: "a Containerfile", driver: "container", guest: ctrGuest,
			flags: InputCfg{Dockerfile: "prod.df"}, env: InputCfg{Image: "old/relay:1"},
			conf:          "[build]\nscript = \"build.sh\"\n",
			containerfile: "prod.df", image: "alpine:3.21",
			line: "prod.df (--dockerfile; not used: WARDEN_IMAGE, [build])"},
		{name: "a script in a container", driver: "container", guest: ctrGuest,
			flags:  InputCfg{Script: "build.sh", Image: "alpine:3.21"},
			script: "build.sh", image: "alpine:3.21",
			line: "script build.sh in alpine:3.21 (--script, --image)"},
	} {
		t.Run(tc.name, tc.run)
	}
}

// Only the level that is used is checked (UX-08): the ones above it set
// nothing, and what is wrong below it is not this build's.
func TestInputLowerLevelsAreNotChecked(t *testing.T) {
	for _, conf := range []string{
		"[build]\ndockerfile = \"gone\"\nscript = \"gone\"\n",
		"[build]\nimage = \"-x\"\n",
		"[build.guest.Windows]\nscript = \"x\"\n",
		"[build.driver.clean]\nscript = \"x\"\n",
	} {
		tc := inputCase{conf: conf, env: InputCfg{Script: "build.sh"}}
		if in, _, err := tc.resolve(t); err != nil || in.image != "" {
			t.Errorf("%q below the environment: %+v, %v", conf, in, err)
		}
	}
}

// Each refusal, in the terms of the level that is wrong, with its fix.
func TestInputRefusals(t *testing.T) {
	const file = "$CTX/warden.toml"
	const vmLevels = "name a script with --script, WARDEN_SCRIPT, or script in [build], " +
		"[build.guest.linux] or [build.driver.qemu] of warden.toml; to build a " +
		"Dockerfile, use --guest container:linux --dockerfile Dockerfile"
	const relayFix = "; for the container driver's relay image, use WARDEN_RELAY_IMAGE"
	const vmContainerfile = " is a Containerfile, which builds only in a container, and " +
		"this build runs in vm:linux/amd64 (this machine's own)"
	const orScript = "or name a script with --script or in [build.driver.qemu] of warden.toml"
	const relative = "correct the path: a relative one is taken from the directory warden " +
		"runs in"
	const nameImage = "name an image, such as alpine:3.21"
	both := InputCfg{Dockerfile: "Dockerfile", Script: "build.sh", Image: "x"}
	withImage := InputCfg{Dockerfile: "Dockerfile", Image: "x"}
	image := InputCfg{Image: "x"}
	inContainer := func(name string, flags InputCfg, msg, fix string) inputCase {
		return inputCase{name: name, driver: "container", guest: ctrGuest, flags: flags,
			msg: msg, fix: fix}
	}
	for _, tc := range []inputCase{
		{name: "nothing, VM", msg: "nothing names what to build in vm:linux/amd64",
			fix: vmLevels},
		{name: "nothing, VM of --driver", named: sourceFlag, fix: vmLevels + " and drop --driver",
			msg: "nothing names what to build in vm:linux/amd64"},
		{name: "nothing, VM of WARDEN_DRIVER", named: sourceEnv,
			msg: "nothing names what to build in vm:linux/amd64",
			fix: vmLevels + " and unset WARDEN_DRIVER"},
		inContainer("nothing, container", InputCfg{},
			"nothing names what to build in container:linux/amd64",
			"name a Containerfile with --dockerfile, WARDEN_DOCKERFILE, or dockerfile in "+
				"[build], [build.guest.linux] or [build.driver.container] of warden.toml; "+
				"or a script and its image, as --script build.sh --image alpine:3.21"),

		{name: "both, flags", flags: both, msg: "--dockerfile and --script are both set",
			fix: "keep one of them"},
		{name: "both, variables", env: both,
			msg: "WARDEN_DOCKERFILE and WARDEN_SCRIPT are both set", fix: "keep one of them"},
		{name: "both, table", conf: "[build]\ndockerfile = \"a\"\nscript = \"b\"\n",
			msg: "[build] in " + file + " sets both dockerfile and script",
			fix: "keep one of them"},

		{name: "Containerfile and image, flags", flags: withImage,
			msg: "--image does not go with --dockerfile: a Containerfile's image is its FROM",
			fix: "drop --image, or name a script with --script in place of --dockerfile"},
		{name: "Containerfile and image, variables", env: withImage,
			msg: "WARDEN_IMAGE does not go with WARDEN_DOCKERFILE: a Containerfile's image " +
				"is its FROM",
			fix: "unset WARDEN_IMAGE, or name a script with WARDEN_SCRIPT in place of " +
				"WARDEN_DOCKERFILE" + relayFix},
		{name: "Containerfile and image, table",
			conf: "[build.guest.linux]\ndockerfile = \"a\"\nimage = \"b\"\n",
			msg: "image in [build.guest.linux] of " + file + " does not go with dockerfile: " +
				"a Containerfile's image is its FROM",
			fix: "remove image, or name a script with script in place of dockerfile"},

		{name: "image alone, flag", flags: image,
			msg: "--image names an image, and --script names no script to run in it",
			fix: "give --script too, or drop --image"},
		{name: "image alone, variable, over a table's script", env: image,
			conf: "[build]\nscript = \"build.sh\"\n",
			msg:  "WARDEN_IMAGE names an image, and WARDEN_SCRIPT names no script to run in it",
			fix:  "set WARDEN_SCRIPT too, or unset WARDEN_IMAGE" + relayFix},
		{name: "image alone, table", conf: "[build]\nimage = \"b\"\n",
			msg: "image in [build] of " + file + " names an image, and script names no " +
				"script to run in it",
			fix: "set script too, or remove image"},

		{name: "Containerfile, VM", flags: InputCfg{Dockerfile: "Dockerfile"},
			msg: "Dockerfile (--dockerfile)" + vmContainerfile,
			fix: "use --guest container:linux, " + orScript},
		{name: "Containerfile, VM of [runtime] driver", named: sourceConfig,
			conf: "[build]\ndockerfile = \"gone\"\n", msg: "gone ([build])" + vmContainerfile,
			fix: "use --guest container:linux and remove [runtime] driver from " + file + ", " +
				orScript},

		inContainer("a script alone, flag", InputCfg{Script: "build.sh"},
			"build.sh (--script) needs an image to run in container:linux/amd64",
			"name one with it, as --image alpine:3.21"),
		{name: "a script alone, variable", driver: "container", guest: ctrGuest,
			env: InputCfg{Script: "build.sh"},
			msg: "build.sh (WARDEN_SCRIPT) needs an image to run in container:linux/amd64",
			fix: "name one with it, as WARDEN_IMAGE=alpine:3.21"},
		{name: "a script alone, table", driver: "container", guest: ctrGuest,
			conf: "[build]\nscript = \"build.sh\"\n",
			msg:  "build.sh ([build]) needs an image to run in container:linux/amd64",
			fix:  "name one with it, as image = \"alpine:3.21\" in [build]"},

		// scratch is refused as a Containerfile's FROM is, naming what set it.
		inContainer("a script in scratch, flag", InputCfg{Script: "build.sh", Image: "scratch"},
			"scratch (--image) is no image to run build.sh in",
			"name one that can run it, as --image alpine:3.21"),
		{name: "a script in scratch, variable", driver: "container", guest: ctrGuest,
			env: InputCfg{Script: "build.sh", Image: "scratch"},
			msg: "scratch (WARDEN_IMAGE) is no image to run build.sh in",
			fix: "name one that can run it, as WARDEN_IMAGE=alpine:3.21"},
		{name: "a script in scratch, table", driver: "container", guest: ctrGuest,
			conf: "[build]\nscript = \"build.sh\"\nimage = \"scratch\"\n",
			msg:  "scratch ([build]) is no image to run build.sh in",
			fix:  "name one that can run it, as image = \"alpine:3.21\" in [build]"},

		inContainer("FROM scratch", InputCfg{Dockerfile: "scratch.df"},
			"scratch.df (--dockerfile) names no image to run its steps in",
			"give it a FROM image"),
		inContainer("no FROM", InputCfg{Dockerfile: "nofrom.df"},
			"nofrom.df (--dockerfile) names no image to run its steps in",
			"give it a FROM image"),
		inContainer("an instruction warden does not translate", InputCfg{Dockerfile: "user.df"},
			"user.df (--dockerfile): USER directive not supported in script mode (build "+
				"runs as root): me",
			"change that instruction, or name a script and its image in place of the "+
				"Containerfile"),
		inContainer("FROM an option", InputCfg{Dockerfile: "flag.df"},
			`the image "--platform=linux/arm64" (flag.df's FROM) is not an image reference`,
			nameImage),
		inContainer("an option as the image", InputCfg{Script: "ci.sh", Image: "-v/:/h"},
			`the image "-v/:/h" (--image) is not an image reference`, nameImage),
		inContainer("a space in the image", InputCfg{Script: "ci.sh", Image: "a b"},
			`the image "a b" (--image) is not an image reference`, nameImage),
		inContainer("an unprintable image", InputCfg{Script: "ci.sh", Image: "a\u202eb"},
			`the image "a\u202eb" (--image) is not an image reference`, nameImage),

		{name: "a missing script", conf: "[build]\nscript = \"gone.sh\"\n", fix: relative,
			msg: "the script gone.sh ([build]) does not exist: $CTX/gone.sh"},
		inContainer("a missing Containerfile", InputCfg{Dockerfile: "gone"},
			"the Containerfile gone (--dockerfile) does not exist: $CTX/gone", relative),
		{name: "a directory", flags: InputCfg{Script: "sub"}, fix: "name the file itself",
			msg: "the script sub (--script) is a directory: $CTX/sub"},

		{name: "a table no guest has", conf: "[build.guest.Windows]\nscript = \"build.ps1\"\n",
			msg: "[build.guest] in " + file + `: "Windows" is not a guest's system`,
			fix: "name the table by a guest's system alone, in lower case, as " +
				"[build.guest.windows]"},
		{name: "a table no driver has", conf: "[build.driver.clean]\nscript = \"build.sh\"\n" +
			"[build]\nscript = \"build.sh\"\n",
			msg: "[build.driver] in " + file + `: "clean" is not a driver's name`,
			fix: "name the table by a driver's name, as [build.driver.container]"},
	} {
		t.Run(tc.name, tc.run)
	}
}

// A script that cannot be read is refused with the rest, before anything is
// made, and not when it is staged.
func TestInputUnreadable(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a file's mode does not keep this user from reading it")
	}
	p := write(t, t.TempDir(), "secret.sh", "true\n")
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	_, err := inputFile("script", p, "--script")
	wantFixable(t, err, "the script "+p+" (--script) cannot be read: "+p+
		": permission denied", "make it readable, or name another file")
}

// The names in the input line are the config file's or a path's, so a control
// character in one cannot forge a line or erase this one.
func TestInputLineEscapes(t *testing.T) {
	l := &inputLevel{InputCfg: InputCfg{Script: "a\nb", Image: "c\x1b[2K"}, names: inputKeys,
		table: "[build]"}
	got := inputLine(l, &buildInput{image: l.Image}, nil)
	if want := `input: script a\nb in c\x1b[2K ([build])`; got != want {
		t.Errorf("line %q, want %q", got, want)
	}
}

// When a config file was named, the fix names it: a warden.toml beside it would
// not be read.
func TestInputFixNamesTheConfigFileInUse(t *testing.T) {
	inConfigFiles(t, "")
	path := write(t, t.TempDir(), "ci.toml", "")
	giveConfigFlag(t, path)
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	b := inputFor{cfg: cfg, driver: "qemu", guest: statedGuest(vmGuest)}
	_, err = b.resolve(InputCfg{}, InputCfg{})
	var fe *driver.FixableError
	if !errors.As(err, &fe) || !strings.Contains(fe.Fix, "[build.driver.qemu] of "+path) {
		t.Errorf("err = %#v, want the fix to name %s", err, path)
	}
}

// Whole builds, up to the driver's probe. The four file names once looked for
// are there and nothing names one: every guest is refused, and no output
// directory is made. With one named, its driver is probed with it.
func TestBuildLooksForNoInput(t *testing.T) {
	arch := runtime.GOARCH
	for name, guest := range map[string]string{"ctr": "container:linux/" + arch,
		"lin": "vm:linux/" + arch, "win": "vm:windows/" + arch, "mac": "vm:darwin/" + arch} {
		for _, command := range []string{"build", "shell"} {
			dir := inDriverDir(t, "")
			putTestDriver(t, dir, name, guest)
			wd, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			for f, body := range fourNames {
				write(t, wd, f, body)
			}
			_, err = runWarden(t, command, "--driver", name)
			if err == nil || err.Error() != "nothing names what to build in "+guest {
				t.Errorf("%s in %s: %v, want no input", command, guest, err)
			}
			if _, err := os.Stat(filepath.Join(wd, "warden-output")); !os.IsNotExist(err) {
				t.Errorf("%s in %s made the output directory: %v", command, guest, err)
			}
		}
	}
}

// A driver named by its path has the table of its own name.
func TestInputOfADriverNamedByPath(t *testing.T) {
	dir := inDriverDir(t, "[build.driver.other]\nscript = \"own.sh\"\n"+
		"[build]\nscript = \"build.sh\"\n")
	path := putTestDriver(t, dir, "other", "vm:linux/"+runtime.GOARCH)
	write(t, ".", "own.sh", "true\n")
	logged := captureLog(t)
	t.Setenv("WARDEN_TEST_RUN", "failed")
	_, _ = runWarden(t, "build", "--driver", path)
	if want := "[warden] input: script own.sh ([build.driver.other]; not used: [build])\n"; !strings.Contains(
		logged.String(), want) {
		t.Errorf("printed\n%swant %q", logged, want)
	}
}

// The start message has one field for the image of each kind of guest, and a
// build's image is in its guest's alone: a VM driver is never sent a FROM, so
// the lookup the frozen copies of qemu and firecracker still have of one is
// not reached (linuxguest.RequestImage).
func TestStartCarriesTheImageOfItsGuest(t *testing.T) {
	for d, want := range map[string]struct{ image, baseImage string }{
		"qemu": {"i:1", ""}, "firecracker": {"i:1", ""}, "container": {"", "i:1"}} {
		inConfigFiles(t, "")
		cfg := &Config{Runtime: RuntimeConfig{Driver: d}}
		sd := linkedSel(cfg)
		in := scriptIn(t.TempDir())
		in.image = "i:1"
		req, err := newRequest(cfg, sd, in)
		if err != nil {
			t.Fatal(err)
		}
		st := newStart(cfg, req, sd.caps(), "", "", "")
		if st.Image != want.image || st.BaseImage != want.baseImage {
			t.Errorf("%s: image %q, base_image %q; want %q, %q", d, st.Image, st.BaseImage,
				want.image, want.baseImage)
		}
	}
}

// A driver reads the relay image under either name and never the build's image:
// the user's WARDEN_IMAGE does not reach it. The test driver reports what it was
// given, for each way warden starts one: describe, a command with its request on
// standard input and one with it in a file, the probe of run, and run. A start
// that passes warden's own environment on fails here.
func TestDriverEnvironment(t *testing.T) {
	for _, tc := range []struct{ name, image, relay, want string }{
		{"neither", "", "", ""}, {"the build's image", "alpine:3.21", "", ""},
		{"the relay's image", "", "r:1", "r:1"}, {"both", "alpine:3.21", "r:1", "r:1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seen := filepath.Join(t.TempDir(), "environment")
			t.Setenv("WARDEN_TEST_ENVIRONMENT", seen)
			for name, value := range map[string]string{inputVars.image: tc.image,
				envRelayImage: tc.relay} {
				t.Setenv(name, value) // which also restores it
				if value == "" {
					_ = os.Unsetenv(name)
				}
			}
			given := func(command string, start func()) {
				t.Helper()
				_ = os.Remove(seen)
				start()
				got, _ := os.ReadFile(seen)
				want := fmt.Sprintf("%s WARDEN_IMAGE=%q WARDEN_RELAY_IMAGE=%q\n",
					command, tc.want, tc.relay)
				if string(got) != want {
					t.Errorf("the driver was given\n%swant\n%s", got, want)
				}
			}
			useTestDriver(t)
			var d *execDriver
			given("describe", func() { d = describedTest(t, time.After) })
			for _, command := range []string{"doctor", "attach"} {
				given(command, func() {
					if _, err := d.call(command, map[string]any{"contract": 1},
						callOpts{}); err != nil {
						t.Errorf("%s: %v", command, err)
					}
				})
			}
			given("run", func() {
				if err := d.probeRun(&driver.Start{Contract: 1, Probe: true}); err != nil {
					t.Errorf("the probe of run: %v", err)
				}
			})
			e := newExecTest(t)
			given("run", func() {
				e.begin()
				e.claimStarted(t)
				e.sess.done <- nil
				if out := e.end(t); out.err != nil {
					t.Errorf("run: %v", out.err)
				}
			})
		})
	}
}

// The start of a directory's path: the working directory by default, and a file
// refused in the terms of the command that was given it.
func TestBuildContext(t *testing.T) {
	dir := inConfigFiles(t, "")
	write(t, dir, "Dockerfile", "FROM alpine\n")
	if got, err := buildContext("warden build", "."); err != nil || got != dir {
		t.Errorf("the working directory: %q, %v; want %q", got, err, dir)
	}
	_, err := buildContext("warden shell", "Dockerfile")
	wantFixable(t, err, "Dockerfile is a file, and warden shell takes a directory",
		"give the directory, and name the file with --dockerfile or --script")
	if _, err := buildContext("warden build", "gone"); err == nil {
		t.Error("a directory that does not exist was accepted")
	}
}
