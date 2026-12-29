package build

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/spf13/pflag"

	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/drivers"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// Which image a build boots, over what its driver lists, its guest and the
// value: a name of the list, a file, a default, none, or a refusal that says
// what to do.
func TestFindBuildImage(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	// Windows has no file name with a colon.
	files := []string{"disk.qcow2", "ubuntu"}
	if !drivers.IsWindows {
		files = append(files, "ubuntu:24.04")
	}
	for _, f := range files {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	both := []string{"linux", "windows"}
	qemu := listing("qemu", drivers.FoundOnPath, "linux", both, cloudImages...)
	qemuWindows := listing("qemu", drivers.FoundOnPath, "windows", both, cloudImages...)
	mac := listing("vz", drivers.FoundOnPath, "darwin", []string{"macos"},
		drivers.Image{Name: "macos", OS: "macos", Default: true})
	firecracker := listing("firecracker", drivers.FoundOnPath, "linux", []string{"linux"})
	byPath := listing("firecracker", drivers.FoundByPath, "linux", []string{"linux"})
	noImages := listing("small", drivers.FoundOnPath, "linux", []string{"linux"})
	noImages.Bin.Desc.Commands = []string{"run", "reap"}
	vz := listing("vz", drivers.FoundBeside, "darwin", []string{"macos"})

	for _, tc := range []struct {
		name     string
		sd       *drivers.Selected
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
		{name: "a driver of files alone, beside warden", sd: vz, value: "macos",
			err: "the vz driver (/opt/warden-driver-vz) takes an image as a file only, " +
				"and there is no file macos (--image)",
			fix: "name a file, or leave the image out to use the one the driver has prepared"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &buildImage{p: &Prepared{sd: tc.sd}, value: tc.value, source: "--image"}
			byName, err := b.find()
			if tc.err != "" {
				wardentest.WantFixable(t, err, tc.err, tc.fix)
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
	if drivers.IsWindows {
		quote = `"`
	}
	for path, named := range map[string]string{
		"/my drivers/warden-driver-qemu": quote + "/my drivers/warden-driver-qemu" + quote,
		"/a\nb/warden-driver-qemu":       "<the driver's file>",
	} {
		sd := listing("qemu", drivers.FoundByPath, "linux", []string{"linux"}, cloudImages...)
		sd.Found.Path = path
		b := &buildImage{p: &Prepared{sd: sd}, name: "alpine:3.21", source: "--image",
			set: imageSettings{noPrepare: "--no-auto-prepare is set",
				prepareFix: "drop --no-auto-prepare"}}
		wardentest.WantFixable(t, b.notPrepared(), "the image alpine:3.21 (--image) is not prepared on "+
			"this machine, and --no-auto-prepare is set", "run warden image prepare --driver "+
			named+" alpine:3.21, or drop --no-auto-prepare")
		b.value = "alpine:3.21"
		if got, want := b.filesOnlyFix(), "run warden image prepare --driver "+named+
			" alpine:3.21, and name the file it prints; or correct the path"; got != want {
			t.Errorf("fix = %q, want %q", got, want)
		}
	}
}

// --auto-update has something to update, or is refused.
func TestNothingToUpdate(t *testing.T) {
	sd := listing("qemu", drivers.FoundOnPath, "linux", []string{"linux"}, cloudImages...)
	b := &buildImage{p: &Prepared{sd: sd}, value: "disk.qcow2"}
	wardentest.WantFixable(t, b.nothingToUpdate(), "--auto-update looks for a newer named image, and "+
		"this build's image is a file", "drop --auto-update, or name an image, such as "+
		"ubuntu:24.04")
	b = &buildImage{p: &Prepared{sd: listing("fc", drivers.FoundOnPath, "linux", []string{"linux"})}}
	wardentest.WantFixable(t, b.nothingToUpdate(), "--auto-update looks for a newer named image, and "+
		"this build names no image", "drop --auto-update")
}

// listing is a driver binary as buildImage sees one: called name, found as found
// says, run as guest, which prepares images of systems and lists images.
func listing(name, found, guest string, systems []string,
	images ...drivers.Image) *drivers.Selected {
	d := &drivers.Description{Name: name, BugURL: "https://example.com/bugs",
		Commands: []string{"run", "reap", "image-prepare"}}
	d.Capabilities.ImageOS, d.Capabilities.Images = systems, images
	d.Capabilities.DefaultImageOS = systems[0]
	fd := &drivers.Found{Name: name, Path: "/opt/warden-driver-" + name, Found: found}
	return &drivers.Selected{Found: fd, Bin: &drivers.Exec{Found: fd, Desc: d},
		Guest: config.GuestSpec{Kind: "vm", OS: guest, Arch: runtime.GOARCH}}
}

// cloudImages are the images of a driver that lists the Linux ones.
var cloudImages = []drivers.Image{{Name: "alpine:3.21", OS: "linux"},
	{Name: "ubuntu:22.04", OS: "linux"}, {Name: "ubuntu:24.04", OS: "linux"}}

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
			dir := wardentest.InConfigFiles(t, "[vm]\n"+tc.keys)
			f, line := unflagged(), pflag.NewFlagSet("build", pflag.ContinueOnError)
			line.BoolVar(&f.NoAutoPrepare, FlagNoPrepare, false, "")
			line.BoolVar(&f.AutoUpdate, FlagUpdate, false, "")
			f.Changed = line.Changed
			if err := line.Parse(tc.args); err != nil {
				t.Fatal(err)
			}
			cfg, err := config.Load(wardentest.ConfigFlag())
			if err != nil {
				t.Fatal(err)
			}
			s, err := f.resolveImageSettings(cfg)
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
				p := &Prepared{sd: listing("qemu", drivers.FoundOnPath, "linux", []string{"linux"},
					cloudImages...)}
				b := &buildImage{p: p, set: s, name: "ubuntu:24.04", source: "[build]"}
				wardentest.WantFixable(t, b.notPrepared(), "the image ubuntu:24.04 ([build]) is not "+
					"prepared on this machine, and [vm] auto_prepare is false in "+
					filepath.Join(dir, "warden.toml"), "run warden image prepare --driver "+
					"qemu ubuntu:24.04, or pass --no-auto-prepare=false")
			}
		})
	}
}
