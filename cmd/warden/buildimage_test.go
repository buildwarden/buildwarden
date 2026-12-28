package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// listing is a driver binary as buildImage sees one: called name, found as found
// says, run as guest, which prepares images of systems and lists images.
func listing(name, found, guest string, systems []string,
	images ...describedImage) *selectedDriver {
	d := &description{Name: name, BugURL: "https://example.com/bugs",
		Commands: []string{"run", "reap", "image-prepare"}}
	d.Capabilities.ImageOS, d.Capabilities.Images = systems, images
	d.Capabilities.DefaultImageOS = systems[0]
	fd := &foundDriver{Name: name, Path: "/opt/warden-driver-" + name, Found: found}
	return &selectedDriver{found: fd, bin: &execDriver{found: fd, desc: d},
		guest: guestSpec{kind: "vm", os: guest, arch: runtime.GOARCH}}
}

// cloudImages are the images of a driver that lists the Linux ones.
var cloudImages = []describedImage{{Name: "alpine:3.21", OS: "linux"},
	{Name: "ubuntu:22.04", OS: "linux"}, {Name: "ubuntu:24.04", OS: "linux"}}

// Which image a build boots, over what its driver lists, its guest and the
// value: a name of the list, a file, a default, none, or a refusal that says
// what to do.
func TestFindBuildImage(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	// Windows has no file name with a colon.
	files := []string{"disk.qcow2", "ubuntu"}
	if !isWindows {
		files = append(files, "ubuntu:24.04")
	}
	for _, f := range files {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	both := []string{"linux", "windows"}
	qemu := listing("qemu", foundPATH, "linux", both, cloudImages...)
	qemuWindows := listing("qemu", foundPATH, "windows", both, cloudImages...)
	mac := listing("vz", foundPATH, "darwin", []string{"macos"},
		describedImage{Name: "macos", OS: "macos", Default: true})
	firecracker := listing("firecracker", foundPATH, "linux", []string{"linux"})
	byPath := listing("firecracker", foundPath, "linux", []string{"linux"})
	noImages := listing("small", foundPATH, "linux", []string{"linux"})
	noImages.bin.desc.Commands = []string{"run", "reap"}
	vz := listing("vz", foundPath, "darwin", []string{"macos"})
	vz.bin.desc.BugURL = bugURL
	separateVZ := listing("vz", foundBeside, "darwin", []string{"macos"})
	linked := func(name, guest string) *selectedDriver {
		return &selectedDriver{found: &foundDriver{Name: name, Found: foundLinked},
			linked: linkedDrivers[name], guest: guestSpec{kind: "vm", os: guest}}
	}

	for _, tc := range []struct {
		name     string
		sd       *selectedDriver
		value    string
		byName   bool
		err, fix string
	}{
		{name: "a listed name", sd: qemu, value: "ubuntu:22.04", byName: true},
		// The directory holds a file of this name on every system but Windows.
		{name: "a listed name that is a file too", sd: qemu, value: "ubuntu:24.04",
			byName: true},
		{name: "that file, by a path", sd: qemu, value: "./ubuntu:24.04"},
		{name: "a file", sd: qemu, value: "disk.qcow2"},
		{name: "a path, there or not, is the driver's to judge", sd: qemu,
			value: "images/none.qcow2"},
		{name: "none, and no default", sd: qemu},
		{name: "none, and a default", sd: mac, byName: true},
		{name: "a name, and a default", sd: mac, value: "macos", byName: true},
		// "ubuntu" is a file here, and so is no vague name.
		{name: "a file called as a vague name", sd: qemu, value: "ubuntu"},

		{name: "too vague", sd: qemu, value: "ubuntu:latest",
			err: `the image "ubuntu:latest" (--image) is not specific enough`,
			fix: "name ubuntu:22.04 or ubuntu:24.04"},
		{name: "too vague, one name", sd: qemu, value: "alpine",
			err: `the image "alpine" (--image) is not specific enough`,
			fix: "name alpine:3.21"},
		{name: "neither", sd: qemu, value: "ubunut:24.04",
			err: `the image "ubunut:24.04" (--image) is not one the qemu driver ` +
				`prepares, and there is no such file`,
			fix: "name alpine:3.21, ubuntu:22.04 or ubuntu:24.04, or correct the path"},
		{name: "another release", sd: qemu, value: "ubuntu:20.04",
			err: `the image "ubuntu:20.04" (--image) is not one the qemu driver ` +
				`prepares, and there is no such file`,
			fix: "name alpine:3.21, ubuntu:22.04 or ubuntu:24.04, or correct the path"},
		{name: "no names for the guest", sd: qemuWindows, value: "windows:11",
			err: `the image "windows:11" (--image) is not one the qemu driver prepares ` +
				`for a windows guest, and there is no such file`,
			fix: "name a file, or leave the image out to use the one prepared with " +
				"warden image prepare --driver qemu --os windows"},
		{name: "a separate driver with no list", sd: firecracker, value: "ubuntu:20.04",
			err: "the firecracker driver (/opt/warden-driver-firecracker) takes an image " +
				"as a file only, and there is no file ubuntu:20.04 (--image)",
			fix: "run warden image prepare --driver firecracker ubuntu:20.04, and name " +
				"the file it prints; or correct the path"},
		{name: "one named by its path", sd: byPath, value: "ubuntu:20.04",
			err: "the firecracker driver (/opt/warden-driver-firecracker) takes an image " +
				"as a file only, and there is no file ubuntu:20.04 (--image)",
			fix: "run warden image prepare --driver /opt/warden-driver-firecracker " +
				"ubuntu:20.04, and name the file it prints; or correct the path"},
		{name: "a driver that prepares nothing", sd: noImages, value: "ubuntu:20.04",
			err: "the small driver (/opt/warden-driver-small) takes an image as a file " +
				"only, and there is no file ubuntu:20.04 (--image)",
			fix: "name a file"},
		// A repository's value is not put into a command to copy.
		{name: "a value that a shell would run", sd: firecracker, value: "x;reboot",
			err: "the firecracker driver (/opt/warden-driver-firecracker) takes an image " +
				"as a file only, and there is no file x;reboot (--image)",
			fix: "name a file"},
		{name: "qemu's old copy", sd: linked("qemu", "linux"), value: "ubuntu:20.04",
			err: "the qemu driver compiled into warden, an old copy, takes an image as a " +
				"file only, and there is no file ubuntu:20.04 (--image)",
			fix: "install the separate qemu driver, which takes names, with `warden " +
				"driver install qemu` or from " +
				"https://github.com/buildwarden/buildwarden-driver-qemu; or run warden " +
				"image prepare --driver qemu ubuntu:20.04, and name the file it prints; " +
				"or correct the path"},
		{name: "qemu's old copy, a windows guest", sd: linked("qemu", "windows"),
			value: "windows:11",
			err: "the qemu driver compiled into warden, an old copy, takes an image as a " +
				"file only, and there is no file windows:11 (--image)",
			fix: "name a file, or leave the image out to use the one the driver has prepared"},
		{name: "firecracker's old copy", sd: linked("firecracker", "linux"),
			value: "ubuntu:20.04",
			err: "the firecracker driver compiled into warden, an old copy, takes an image " +
				"as a file only, and there is no file ubuntu:20.04 (--image)",
			fix: "run warden image prepare --driver firecracker ubuntu:20.04, and name " +
				"the file it prints; or correct the path"},
		{name: "hyperv's old copy", sd: linked("hyperv", "windows"), value: "server",
			err: "the hyperv driver compiled into warden, an old copy, takes an image as " +
				"a file only, and there is no file server (--image)",
			fix: "name a file, or leave the image out to use the one the driver has prepared"},
		{name: "vz's old copy", sd: vz, value: "macos",
			err: "the vz driver (/opt/warden-driver-vz), an old copy, takes an image as a file only, " +
				"and there is no file macos (--image)",
			fix: "name a file, or leave the image out to use the one the driver has prepared"},
		{name: "a separate driver put beside warden", sd: separateVZ, value: "macos",
			err: "the vz driver (/opt/warden-driver-vz) takes an image as a file only, " +
				"and there is no file macos (--image)",
			fix: "name a file, or leave the image out to use the one the driver has prepared"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &buildImage{p: &prepared{sd: tc.sd}, value: tc.value, source: "--image"}
			byName, err := b.find()
			if tc.err != "" {
				wantFixable(t, err, tc.err, tc.fix)
				return
			}
			if err != nil || byName != tc.byName {
				t.Errorf("find = %v, %v; want %v", byName, err, tc.byName)
			}
			if tc.byName && b.name != tc.value {
				t.Errorf("name = %q, want %q", b.name, tc.value)
			}
		})
	}
}

// The command of a fix is copied into a shell, so the path of a driver given by
// --driver or WARDEN_DRIVER is quoted there when a shell would not read it as one
// word, or left for the user to fill in when no quoting is right for each shell.
func TestPrepareCommandDriverPath(t *testing.T) {
	for _, tc := range []struct {
		path    string
		windows bool
		want    string
	}{
		{path: "/opt/drivers-1.0/warden-driver-qemu", want: "/opt/drivers-1.0/warden-driver-qemu"},
		{path: "/home/ana/my drivers/warden-driver-qemu",
			want: "'/home/ana/my drivers/warden-driver-qemu'"},
		{path: "/tmp/$(reboot);x/warden-driver-qemu", want: "'/tmp/$(reboot);x/warden-driver-qemu'"},
		{path: "/tmp/ana's/warden-driver-qemu", want: `'/tmp/ana'\''s/warden-driver-qemu'`},
		{path: "/tmp/a\nb/warden-driver-qemu"},
		{path: `C:\drivers\warden-driver-qemu.exe`, windows: true,
			want: `C:\drivers\warden-driver-qemu.exe`},
		{path: `C:\Program Files (x86)\warden-driver-qemu.exe`, windows: true,
			want: `"C:\Program Files (x86)\warden-driver-qemu.exe"`},
		{path: `C:\$(reboot)\warden-driver-qemu.exe`, windows: true},
		{path: `C:\%TEMP%\warden-driver-qemu.exe`, windows: true},
	} {
		if got := shellPath(tc.path, tc.windows); got != tc.want {
			t.Errorf("shellPath(%q, windows %v) = %q, want %q", tc.path, tc.windows, got, tc.want)
		}
	}
	// Both commands name the driver so: that of a missing image, and that of a
	// driver that takes files only.
	quote := "'"
	if isWindows {
		quote = `"`
	}
	for path, named := range map[string]string{
		"/my drivers/warden-driver-qemu": quote + "/my drivers/warden-driver-qemu" + quote,
		"/a\nb/warden-driver-qemu":       "<the driver's file>",
	} {
		sd := listing("qemu", foundPath, "linux", []string{"linux"}, cloudImages...)
		sd.found.Path = path
		b := &buildImage{p: &prepared{sd: sd}, name: "alpine:3.21", source: "--image",
			set: imageSettings{noPrepare: "--no-auto-prepare is set",
				prepareFix: "drop --no-auto-prepare"}}
		wantFixable(t, b.notPrepared(), "the image alpine:3.21 (--image) is not prepared on "+
			"this machine, and --no-auto-prepare is set", "run warden image prepare --driver "+
			named+" alpine:3.21, or drop --no-auto-prepare")
		b.value = "alpine:3.21"
		if got, want := b.filesOnlyFix(), "run warden image prepare --driver "+named+
			" alpine:3.21, and name the file it prints; or correct the path"; got != want {
			t.Errorf("fix = %q, want %q", got, want)
		}
	}
}

// The two settings at each level. A flag replaces its key, given as false too;
// both at one level is an error, and between levels the command line's stands.
func TestImageSettings(t *testing.T) {
	const bothKeys = "auto_prepare = false\nauto_update = true\n"
	for _, tc := range []struct {
		name, keys      string
		args            []string
		prepare, update bool
		aside           bool
		err             string
	}{
		{name: "nothing set", prepare: true},
		{name: "auto_prepare off", keys: "auto_prepare = false\n"},
		{name: "auto_update on", keys: "auto_update = true\n", prepare: true, update: true},
		{name: "the keys' defaults", keys: "auto_prepare = true\nauto_update = false\n",
			prepare: true},
		{name: "--no-auto-prepare", args: []string{"--no-auto-prepare"}},
		{name: "--auto-update", args: []string{"--auto-update"}, prepare: true, update: true},
		{name: "--no-auto-prepare=false over its key", keys: "auto_prepare = false\n",
			args: []string{"--no-auto-prepare=false"}, prepare: true},
		{name: "--auto-update=false over its key", keys: "auto_update = true\n",
			args: []string{"--auto-update=false"}, prepare: true},
		{name: "--no-auto-prepare over auto_update", keys: "auto_update = true\n",
			args: []string{"--no-auto-prepare"}, aside: true},
		{name: "--auto-update over auto_prepare", keys: "auto_prepare = false\n",
			args: []string{"--auto-update"}, prepare: true, update: true},
		{name: "both flags", args: []string{"--no-auto-prepare", "--auto-update"},
			err: "--no-auto-prepare and --auto-update are both set"},
		{name: "both keys", keys: bothKeys, err: "auto_prepare = false and auto_update = " +
			"true are both set in [vm] of "},
		{name: "both keys, one replaced", keys: bothKeys,
			args: []string{"--auto-update=false"}},
		{name: "both keys, the other replaced", keys: bothKeys,
			args: []string{"--no-auto-prepare=false"}, prepare: true, update: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := inConfigFiles(t, "[vm]\n"+tc.keys)
			resetCommandFlags(t)
			if err := buildCmd.ParseFlags(tc.args); err != nil {
				t.Fatal(err)
			}
			cfg, err := LoadConfig()
			if err != nil {
				t.Fatal(err)
			}
			s, err := resolveImageSettings(cfg, buildCmd)
			if tc.err != "" {
				if err == nil || !strings.HasPrefix(err.Error(), tc.err) {
					t.Errorf("err = %v, want %q", err, tc.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if s.prepare != tc.prepare || s.update != tc.update || s.updateAside != tc.aside {
				t.Errorf("prepare %v, update %v, aside %v; want %v, %v, %v", s.prepare,
					s.update, s.updateAside, tc.prepare, tc.update, tc.aside)
			}
			// The refusal says which of the two to change, and where.
			if tc.name == "auto_prepare off" {
				p := &prepared{sd: listing("qemu", foundPATH, "linux", []string{"linux"},
					cloudImages...)}
				b := &buildImage{p: p, set: s, name: "ubuntu:24.04", source: "[build]"}
				wantFixable(t, b.notPrepared(), "the image ubuntu:24.04 ([build]) is not "+
					"prepared on this machine, and [vm] auto_prepare is false in "+
					filepath.Join(dir, projectConfig), "run warden image prepare --driver "+
					"qemu ubuntu:24.04, or pass --no-auto-prepare=false")
			}
		})
	}
}

// --auto-update has something to update, or is refused.
func TestNothingToUpdate(t *testing.T) {
	sd := listing("qemu", foundPATH, "linux", []string{"linux"}, cloudImages...)
	b := &buildImage{p: &prepared{sd: sd}, value: "disk.qcow2"}
	wantFixable(t, b.nothingToUpdate(), "--auto-update looks for a newer named image, and "+
		"this build's image is a file", "drop --auto-update, or name an image, such as "+
		"ubuntu:24.04")
	b = &buildImage{p: &prepared{sd: listing("fc", foundPATH, "linux", []string{"linux"})}}
	wantFixable(t, b.nothingToUpdate(), "--auto-update looks for a newer named image, and "+
		"this build names no image", "drop --auto-update")
}

// DRV-87: a describe whose images the schema passes and the contract does not
// is refused.
func TestDescribedImagesRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		images []describedImage
		noCmd  bool
		want   string
	}{
		"a good list": {images: []describedImage{{Name: "a:1", OS: "linux"},
			{Name: "b", OS: "linux", Default: true},
			{Name: "c", OS: "windows", Default: true}}},
		"no image-prepare": {images: cloudImages, noCmd: true,
			want: "image-prepare is not listed"},
		"another system": {images: []describedImage{{Name: "a", OS: "macos"}},
			want: `a is for "macos", which is not in image_os`},
		"a name twice": {images: []describedImage{{Name: "a", OS: "linux"},
			{Name: "a", OS: "windows"}}, want: "a is given twice"},
		"two defaults": {images: []describedImage{{Name: "a", OS: "linux", Default: true},
			{Name: "b", OS: "linux", Default: true}},
			want: "b is a second default for linux"},
	} {
		d := listing("x", foundPATH, "linux", []string{"linux", "windows"},
			tc.images...).bin.desc
		if tc.noCmd {
			d.Commands = []string{"run", "reap"}
		}
		err := d.checkImages()
		if tc.want == "" && err != nil || tc.want != "" && (err == nil ||
			err.Error() != tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
}

// vmEnv makes the fake's guests virtual machines, and a build's input the
// script the sandbox's scriptFile writes.
func (e *e2e) vmEnv(more ...string) []string {
	return append([]string{"WARDEN_FAKE_VM=1", "WARDEN_DOCKERFILE=",
		"WARDEN_SCRIPT=" + e.scriptFile()}, more...)
}

func (e *e2e) scriptFile() string {
	e.t.Helper()
	path := filepath.Join(e.ctx, "build.sh")
	if err := os.WriteFile(path, []byte("# stub: output started\n"), 0o600); err != nil {
		e.t.Fatal(err)
	}
	return path
}

// fakeImage is where the fake prepares its image name.
func (e *e2e) fakeImage(name string) string {
	return filepath.Join(e.tmp, "warden-fake", "images",
		strings.ReplaceAll(name, ":", "_")+".img")
}

// imageLines are the image's lines among warden's and the fake's, in order.
func imageLines(stderr string) string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(stderr, "\r\n", "\n"), "\n") {
		for _, p := range []string{"[warden] image: ", "fake: preparing ", "fake: probe: ",
			"fake: image ", "fake: fake:"} {
			if strings.HasPrefix(l, p) {
				out = append(out, l)
			}
		}
	}
	return strings.Join(out, "\n")
}

func wantLines(t *testing.T, stderr string, want ...string) {
	t.Helper()
	if got, w := imageLines(stderr), strings.Join(want, "\n"); got != w {
		t.Errorf("the image's lines:\n%s\nwant:\n%s\nstderr:\n%s", got, w, stderr)
	}
}

// A named image is prepared once: the first build's run is probed with an image
// to come before it is prepared, and the next build's with the file, which it
// boots with no second image-prepare.
func TestE2EImageByName(t *testing.T) {
	e := newE2E(t)
	path := e.fakeImage("fake:1")
	env := e.vmEnv("WARDEN_IMAGE=fake:1")
	_, stderr, code := e.run("", env, e.buildArgs()...)
	wantExit(t, code, 0, stderr)
	wantLines(t, stderr,
		`fake: probe: image="" image_pending=true`,
		"[warden] image: fake:1 is not prepared on this machine; preparing it now "+
			"(--no-auto-prepare turns this off)",
		"fake: preparing "+path,
		"[warden] image: fake:1, prepared: "+path,
		"fake: image "+path)
	input := strings.Index(stderr, "[warden] input: script ")
	if input < 0 || input > strings.Index(stderr, "[warden] image: ") {
		t.Errorf("the image's lines do not follow the input's:\n%s", stderr)
	}

	_, stderr, code = e.run("", env, e.buildArgs()...)
	wantExit(t, code, 0, stderr)
	probe := "fake: probe: image=" + quoted(path) + " image_pending=false"
	wantLines(t, stderr, probe,
		"[warden] image: fake:1, already prepared: "+path, "fake: image "+path)

	t.Run("auto-update", func(t *testing.T) {
		_, stderr, code := e.run("", env, e.buildArgs("--auto-update")...)
		wantExit(t, code, 0, stderr)
		wantLines(t, stderr, probe,
			"[warden] image: fake:1: looking for a newer one (--auto-update)",
			"fake: fake:1 is the newest",
			"[warden] image: fake:1, prepared: "+path, "fake: image "+path)
	})
	t.Run("auto_update set aside", func(t *testing.T) {
		conf := filepath.Join(e.root, "warden.toml")
		if err := os.WriteFile(conf, []byte("[vm]\nauto_update = true\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		defer os.Remove(conf)
		_, stderr, code := e.run("", env, e.buildArgs("--no-auto-prepare")...)
		wantExit(t, code, 0, stderr)
		wantLines(t, stderr, probe, "[warden] image: fake:1, already prepared: "+path+
			" (not checked for a newer one: --no-auto-prepare)", "fake: image "+path)
	})
	t.Run("a file", func(t *testing.T) {
		_, stderr, code := e.run("", e.vmEnv("WARDEN_IMAGE="+path), e.buildArgs()...)
		wantExit(t, code, 0, stderr)
		wantLines(t, stderr, probe, "fake: image "+path)
	})
	t.Run("a file, with --auto-update", func(t *testing.T) {
		_, stderr, code := e.run("", e.vmEnv("WARDEN_IMAGE="+path),
			e.buildArgs("--auto-update")...)
		wantExit(t, code, 1, stderr)
		wantIn(t, "stderr", stderr, "this build's image is a file")
	})
	// A container's image is a reference, whatever the driver lists.
	t.Run("a container guest", func(t *testing.T) {
		env := append(e.vmEnv("WARDEN_IMAGE=fake:1"), "WARDEN_FAKE_VM=")
		_, stderr, code := e.run("", env, e.buildArgs()...)
		wantExit(t, code, 0, stderr)
		wantLines(t, stderr, `fake: probe: image="" image_pending=false`)
		_, stderr, code = e.run("", env, e.buildArgs("--no-auto-prepare")...)
		wantExit(t, code, 1, stderr)
		wantIn(t, "stderr", stderr, "--no-auto-prepare requires a VM driver")
	})
}

func quoted(path string) string {
	return `"` + strings.ReplaceAll(path, `\`, `\\`) + `"`
}

// A build that names no image is prepared the driver's default, which the
// driver finds itself: start does not name it.
func TestE2EDefaultImage(t *testing.T) {
	e := newE2E(t)
	path := e.fakeImage("fake:2")
	env := e.vmEnv("WARDEN_FAKE_DEFAULT_IMAGE=fake:2")
	_, stderr, code := e.run("", env, e.buildArgs()...)
	wantExit(t, code, 0, stderr)
	wantLines(t, stderr,
		`fake: probe: image="" image_pending=true`,
		"[warden] image: the fake driver's default image is not prepared on this machine; "+
			"preparing it now (--no-auto-prepare turns this off)",
		"fake: preparing "+path,
		"[warden] image: the fake driver's default image, prepared: "+path)
	_, stderr, code = e.run("", env, e.buildArgs()...)
	wantExit(t, code, 0, stderr)
	wantLines(t, stderr, `fake: probe: image="" image_pending=false`,
		"[warden] image: the fake driver's default image, already prepared: "+path)

	t.Run("none, and no default", func(t *testing.T) {
		_, stderr, code := e.run("", e.vmEnv(), e.buildArgs()...)
		wantExit(t, code, 0, stderr)
		wantLines(t, stderr, `fake: probe: image="" image_pending=false`)
	})
}

// What stops a build before its image is prepared makes nothing: no image and
// no output directory.
func TestE2EImageRefused(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  []string
		args []string
		says []string
	}{
		{"preparing is off", []string{"WARDEN_IMAGE=fake:1"}, []string{"--no-auto-prepare"},
			[]string{"the image fake:1 (WARDEN_IMAGE) is not prepared on this machine, and " +
				"--no-auto-prepare is set", "run warden image prepare --driver fake fake:1, " +
				"or drop --no-auto-prepare"}},
		// The driver's own checks come before the download.
		{"the host cannot run it", []string{"WARDEN_IMAGE=fake:1",
			"WARDEN_FAKE_CANNOT_RUN=linux"}, nil,
			[]string{"this host cannot run a linux guest"}},
		{"a mistyped name", []string{"WARDEN_IMAGE=fkae:1"}, nil,
			[]string{"name fake:1 or fake:2, or correct the path"}},
		{"both flags", []string{"WARDEN_IMAGE=fake:1"},
			[]string{"--no-auto-prepare", "--auto-update"},
			[]string{"--no-auto-prepare and --auto-update are both set"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newE2E(t)
			_, stderr, code := e.run("", e.vmEnv(tc.env...), e.buildArgs(tc.args...)...)
			wantExit(t, code, 1, stderr)
			wantIn(t, "stderr", stderr, tc.says...)
			for _, p := range []string{e.out(), filepath.Dir(e.fakeImage("fake:1"))} {
				if _, err := os.Stat(p); !os.IsNotExist(err) {
					t.Errorf("%s is there (%v)", p, err)
				}
			}
			e.noLeftovers(0)
		})
	}
}

// The command that the refusal of a missing image gives prepares it for the
// build that was refused.
func TestE2EPrepareAsTold(t *testing.T) {
	e := newE2E(t)
	_, stderr, code := e.run("", e.vmEnv(), "image", "prepare", "--driver", "fake", "fake:1")
	wantExit(t, code, 0, stderr)
	_, stderr, code = e.run("", e.vmEnv("WARDEN_IMAGE=fake:1"),
		e.buildArgs("--no-auto-prepare")...)
	wantExit(t, code, 0, stderr)
	wantIn(t, "stderr", stderr, "image: fake:1, already prepared: "+e.fakeImage("fake:1"))
}
