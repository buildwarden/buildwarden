package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/drivercmd"
)

// TestParseGuest: every form of a guest spec and its default parts, and what
// is malformed. A system no driver runs is not.
func TestParseGuest(t *testing.T) {
	for s, want := range map[string]string{
		"linux":                 "vm:linux/arm64",
		"linux/amd64":           "vm:linux/amd64",
		"vm:windows":            "vm:windows/arm64",
		"vm:darwin/arm64":       "vm:darwin/arm64",
		"container:linux":       "container:linux/arm64",
		"container:linux/amd64": "container:linux/amd64",
		"plan9":                 "vm:plan9/arm64",
	} {
		g, err := parseGuest(s, sourceGuestFlag, "arm64")
		if err != nil || g.String() != want {
			t.Errorf("%q is %s, %v; want %s", s, g, err, want)
		}
	}
	for _, s := range []string{"", "vm:", ":linux", "linux/", "/amd64", "Linux", "jail:linux",
		"linux/amd64/v2", "vm:linux:amd64", "a b", "linux\n"} {
		_, err := parseGuest(s, sourceGuestFlag, "arm64")
		wantFixable(t, err, fmt.Sprintf("--guest: %q is not a guest", s),
			"write it as [vm:|container:]<os>[/<arch>], such as linux, vm:windows or "+
				"container:linux")
	}
}

// A malformed guest is refused at each of the three places, which the error
// names; an empty variable is not set, and an empty flag is an error.
func TestMalformedGuestNamesItsPlace(t *testing.T) {
	inConfigFiles(t, "[runtime]\nguest = \"Linux\"\n")
	for _, tc := range []struct {
		env, flag, want string
	}{
		{"", "", "[runtime] guest in " + configPath(t) + `: "Linux" is not a guest`},
		{"LINUX", "", `WARDEN_GUEST: "LINUX" is not a guest`},
		{"LINUX", "--guest=", `--guest: "" is not a guest`},
	} {
		t.Setenv(sourceGuestEnv, tc.env)
		for _, line := range [][]string{{"build"}, {"build", "--driver", "container"},
			{"shell"}, {"driver", "which"}} {
			if tc.flag != "" {
				line = append(line, tc.flag)
			}
			if _, err := runWarden(t, line...); err == nil || err.Error() != tc.want {
				t.Errorf("%q: %v, want %q", line, err, tc.want)
			}
		}
	}
}

// facts is a host of platform that lacks the programs and services in
// missing, and has every other.
func facts(platform string, missing ...string) hostFacts {
	return hostFacts{platform: platform,
		onPath:     func(p string) bool { return !contains(missing, p) },
		registered: func(s string) (bool, error) { return !contains(missing, s), nil }}
}

// TestFitReasons: the four things a driver has to hold, in their order: each
// statement breaks one and every later one, and the reason is the first's.
func TestFitReasons(t *testing.T) {
	needs := drivercmd.External{Executables: []string{"qemu-img", "qemu-system-x86_64"},
		Services: []string{"vmms"}, Instructions: "https://example.com/get"}
	bare := needs
	bare.Instructions = ""
	stated := func(host string, external drivercmd.External, versions ...int) driverStatement {
		return driverStatement{host: host, guests: []string{"vm:linux/amd64", "vm:windows/amd64"},
			versions: versions, external: external}
	}
	for _, tc := range []struct {
		name        string
		stated      driverStatement
		guest       string
		missing     []string
		reason, fix string
		install     string // for the error when nothing fits; checked where given
	}{
		{name: "fits", stated: stated("linux/amd64", needs, 2, 1),
			guest: "windows"},
		{name: "another host", stated: stated("windows/amd64", needs, 2),
			guest: "darwin", missing: needs.Executables,
			reason: "runs on windows/amd64, not linux/amd64",
			fix:    "install the driver's file for linux/amd64" + orName},
		{name: "another guest", stated: stated("linux/amd64", needs, 2),
			guest: "darwin", missing: needs.Executables,
			reason: "runs vm:linux/amd64, vm:windows/amd64, not vm:darwin/amd64",
			fix:    "ask for a guest it runs with --guest" + orName},
		{name: "another kind", stated: stated("linux/amd64", needs, 1),
			guest:  "container:linux",
			reason: "runs vm:linux/amd64, vm:windows/amd64, not container:linux/amd64",
			fix:    "ask for a guest it runs with --guest" + orName},
		{name: "another architecture", stated: stated("linux/amd64", needs, 1),
			guest:  "linux/arm64",
			reason: "runs vm:linux/amd64, vm:windows/amd64, not vm:linux/arm64",
			fix:    "ask for a guest it runs with --guest" + orName},
		{name: "another contract", stated: stated("linux/amd64", needs, 2, 3),
			guest: "linux", missing: needs.Executables,
			reason: "speaks driver contract 2, 3, and warden speaks 1",
			fix:    "update the driver, or warden, so they share a contract version"},
		{name: "another contract, whose form is not read",
			stated: driverStatement{versions: []int{2}}, guest: "linux",
			reason: "speaks driver contract 2, and warden speaks 1",
			fix:    "update the driver, or warden, so they share a contract version"},
		{name: "one program missing", stated: stated("linux/amd64", bare, 1),
			guest: "linux", missing: []string{"qemu-img"},
			reason: "qemu-img is not on PATH", fix: "install qemu-img"},
		{name: "everything missing, each named",
			stated: stated("linux/amd64", bare, 1), guest: "linux",
			missing: []string{"qemu-img", "qemu-system-x86_64", "vmms"},
			reason: "qemu-img is not on PATH; qemu-system-x86_64 is not on PATH; the Windows " +
				"service vmms is not registered",
			fix: "install qemu-img and qemu-system-x86_64 and the Windows service vmms"},
		{name: "a service missing, with instructions",
			stated: stated("linux/amd64", needs, 1), guest: "linux",
			missing: []string{"vmms"}, reason: "the Windows service vmms is not registered",
			fix:     "see https://example.com/get",
			install: "the Windows service vmms (see https://example.com/get)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, err := parseGuest(tc.guest, sourceGuestFlag, "amd64")
			if err != nil {
				t.Fatal(err)
			}
			why, err := tc.stated.fit(g, facts("linux/amd64", tc.missing...))
			if err != nil {
				t.Fatal(err)
			}
			if why == nil {
				why = &misfit{}
			}
			if why.reason != tc.reason || why.fix != tc.fix {
				t.Errorf("got  %q\nwant %q, %q", *why, tc.reason, tc.fix)
			}
			if tc.install != "" && why.install != tc.install {
				t.Errorf("install %q, want %q", why.install, tc.install)
			}
		})
	}
}

// A service manager that cannot be asked is an error, not a driver to pass
// over.
func TestFitUnreadableServices(t *testing.T) {
	h := facts("windows/amd64")
	h.registered = func(string) (bool, error) { return false, errors.New("no answer") }
	why, err := linkedStatement("hyperv", h.platform).fit(statedGuest("vm:windows/amd64"), h)
	if why != nil || err == nil || !strings.Contains(err.Error(), "vmms: no answer") {
		t.Errorf("got %v, %v; want the error", why, err)
	}
}

// shipped is what each driver of the built-in list states on a host of
// platform, all of them installed: a linked one by its row and warden's table
// of needs, and the binaries as they describe themselves: vz, which has none but
// the Mac's, a container driver for each runtime, and the old copy of theirs.
func shipped(platform string) map[string]driverStatement {
	arch := platformArch(platform)
	out := map[string]driverStatement{"container": {host: platform,
		guests: []string{"container:linux/" + arch}, versions: []int{1}}}
	if platform == "darwin/arm64" {
		out["vz"] = driverStatement{host: platform, guests: []string{"vm:darwin/arm64"},
			versions: []int{1}}
	}
	for _, name := range runtimeDrivers {
		st := out[oldContainer]
		st.external = drivercmd.External{Executables: []string{name}}
		out[name] = st
	}
	for name := range linkedDrivers {
		st := linkedStatement(name, platform)
		if name != "hyperv" {
			// The row's guests are of the architecture this test was built for.
			var of []string
			for _, g := range st.guests {
				spec := statedGuest(g)
				spec.arch = arch
				of = append(of, spec.String())
			}
			st.guests = of
		}
		out[name] = st
	}
	return out
}

// pickOf runs the rule over statements, and returns the selected name, or
// "", the reasons, and the names that were looked up.
func pickOf(t *testing.T, names []string, guest guestSpec, h hostFacts,
	stated map[string]driverStatement) (string, map[string]string, []string) {
	t.Helper()
	var asked []string
	sd, cands, err := pickDriver(names, guest, h, func(n string) (*metDriver, error) {
		asked = append(asked, n)
		st, ok := stated[n]
		if !ok {
			return &metDriver{absent: "not installed"}, nil
		}
		return &metDriver{sd: &selectedDriver{found: &foundDriver{Name: n}}, stated: st}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	reasons := map[string]string{}
	for _, c := range cands {
		reasons[c.Name] = c.Reason
	}
	if sd == nil {
		return "", reasons, asked
	}
	return sd.name(), reasons, asked
}

// The built-in list on every host, with everything installed and with each
// need missing: the default guest, the host's own platform as a VM, and the
// guests a user asks for. want "" is that no driver fits.
func TestBuiltinListOnEveryHost(t *testing.T) {
	for _, tc := range []struct {
		platform, guest string // guest "" is the default one
		missing         []string
		want            string
	}{
		{"darwin/arm64", "", nil, "vz"},
		{"darwin/arm64", "linux", nil, "qemu"},
		{"darwin/arm64", "linux", []string{"qemu-img"}, ""},
		{"darwin/arm64", "windows", []string{"qemu-system-aarch64"}, ""},
		// Every host gives a container build the driver of a runtime it has, in the
		// list's order, and never the old copy, which is only ever named.
		{"darwin/arm64", "container:linux", nil, "finch"},
		{"darwin/arm64", "container:linux", []string{"finch"}, "podman"},
		{"darwin/arm64", "container:linux", []string{"finch", "podman"}, "docker"},
		{"darwin/arm64", "container:linux", []string{"finch", "podman", "docker"}, ""},
		{"darwin/amd64", "", nil, ""},
		{"darwin/amd64", "linux", nil, ""},
		{"linux/amd64", "", nil, "firecracker"},
		// The linked qemu copy boots nothing on x86-64, so it is not offered there
		// with every program of QEMU's installed.
		{"linux/amd64", "", []string{"firecracker"}, ""},
		{"linux/amd64", "windows", nil, ""},
		{"linux/amd64", "container:linux", nil, "finch"},
		{"linux/amd64", "container:linux", []string{"finch"}, "podman"},
		{"linux/amd64", "container:linux", []string{"finch", "podman", "docker"}, ""},
		{"linux/arm64", "", nil, "qemu"},
		{"linux/arm64", "", []string{"qemu-system-aarch64"}, ""},
		{"windows/amd64", "", nil, "hyperv"},
		{"windows/amd64", "", []string{"vmms"}, ""},
		{"windows/amd64", "linux", nil, ""},
		{"windows/amd64", "container:linux", nil, "finch"},
		{"windows/amd64", "container:linux", []string{"finch", "podman"}, "docker"},
		{"windows/amd64", "container:linux", []string{"finch", "podman", "docker"}, ""},
		{"windows/arm64", "", nil, "qemu"},
		{"windows/arm64", "", []string{"qemu-img"}, ""},
	} {
		t.Run(fmt.Sprint(tc.platform, " ", tc.guest, " ", tc.missing), func(t *testing.T) {
			guest := statedGuest("vm:" + tc.platform)
			if tc.guest != "" {
				var err error
				if guest, err = parseGuest(tc.guest, sourceGuestFlag,
					platformArch(tc.platform)); err != nil {
					t.Fatal(err)
				}
			}
			got, reasons, asked := pickOf(t, builtinPrefer, guest,
				facts(tc.platform, tc.missing...), shipped(tc.platform))
			if got != tc.want {
				t.Errorf("selected %q, want %q: %v", got, tc.want, reasons)
			}
			if want := slices.Index(builtinPrefer, tc.want) + 1; want > 0 &&
				!slices.Equal(asked, builtinPrefer[:want]) {
				t.Errorf("looked up %v, want none after %s", asked, tc.want)
			}
		})
	}
}

// On x86-64 Linux the qemu driver from its own repository takes the linked
// copy's turn in the list, after firecracker, and holds to what it states
// itself.
func TestInstalledQemuOnX86(t *testing.T) {
	const platform, system = "linux/amd64", "qemu-system-x86_64"
	stated := shipped(platform)
	stated["qemu"] = driverStatement{host: platform, versions: []int{1},
		guests:   []string{"vm:linux/amd64", "vm:windows/amd64"},
		external: drivercmd.External{Executables: []string{"qemu-img", system}}}
	for _, tc := range []struct {
		guest   string
		missing []string
		want    string
	}{
		{"vm:linux/amd64", nil, "firecracker"},
		{"vm:linux/amd64", []string{"firecracker"}, "qemu"},
		{"vm:linux/amd64", []string{"firecracker", system}, ""},
		{"vm:windows/amd64", nil, "qemu"},
	} {
		got, reasons, _ := pickOf(t, builtinPrefer, statedGuest(tc.guest),
			facts(platform, tc.missing...), stated)
		if got != tc.want {
			t.Errorf("%s without %v selected %q, want %q: %v", tc.guest, tc.missing, got,
				tc.want, reasons)
		}
	}
}

// When nothing fits, the fix says what to install on this machine for the guest
// asked for: the qemu driver's own file where the linked copy cannot boot, and
// nothing that would not run there. qemu's reason on x86-64 is that of a driver
// for another host, and says that it is the linked copy's: the qemu driver's own
// file runs on x86-64 Linux.
func TestNothingFitsSaysWhatToInstall(t *testing.T) {
	const qemuFile = "warden-driver-qemu (https://github.com/buildwarden/buildwarden-driver-qemu)"
	const container = "; a container build is --guest container:linux"
	const elsewhere = "the copy linked into warden runs on darwin/arm64, linux/arm64, windows/arm64, not "
	for _, tc := range []struct {
		platform, guest string // guest "" is the default one
		missing         []string
		install, hint   string
		qemu            string // its reason
	}{
		{"linux/amd64", "", []string{"firecracker"}, "firecracker, or " + qemuFile, container,
			elsewhere + "linux/amd64"},
		{"linux/amd64", "windows", nil, qemuFile, "", elsewhere + "linux/amd64"},
		// The qemu driver runs no darwin guest, so its file is no help.
		{"linux/amd64", "darwin", nil, "what one of them lacks", "", elsewhere + "linux/amd64"},
		// The qemu driver refuses a Windows host, so it is not named there.
		{"windows/amd64", "", []string{"vmms"},
			"Hyper-V, a Windows feature, with its management tools", container,
			elsewhere + "windows/amd64"},
		{"windows/amd64", "linux", nil, "what one of them lacks", container,
			elsewhere + "windows/amd64"},
		{"darwin/amd64", "linux", nil, "what one of them lacks", container,
			elsewhere + "darwin/amd64"},
		{"linux/arm64", "", []string{"qemu-img"}, "qemu-img", container,
			"qemu-img is not on PATH"},
	} {
		t.Run(tc.platform+" "+tc.guest, func(t *testing.T) {
			c := &driverChoice{guest: statedGuest("vm:" + tc.platform),
				guestSource: guestMachinesOwn}
			if tc.guest != "" {
				c.guest = statedGuest("vm:" + tc.guest + "/" + platformArch(tc.platform))
				c.guestSource = sourceGuestFlag
			}
			h, stated := facts(tc.platform, tc.missing...), shipped(tc.platform)
			var err error
			c.sd, c.candidates, err = pickDriver(builtinPrefer, c.guest, h,
				func(n string) (*metDriver, error) {
					st, ok := stated[n]
					if !ok {
						return &metDriver{absent: "not installed"}, nil
					}
					return &metDriver{stated: st,
						sd: &selectedDriver{found: &foundDriver{Name: n}}}, nil
				})
			if err != nil || c.sd != nil {
				t.Fatalf("selected %v, %v; want none", c.sd, err)
			}
			var fe *driver.FixableError
			if err := c.explain(errNoneFits, sourceGuestFlag); !errors.As(err, &fe) {
				t.Fatalf("%v has no fix", err)
			}
			want := "install " + tc.install + ", ask for another guest with --guest, or name a " +
				"driver with --driver" + tc.hint
			if fe.Fix != want {
				t.Errorf("fix  %s\nwant %s", fe.Fix, want)
			}
			if !strings.Contains(fe.Msg, "\n  qemu: "+tc.qemu+"\n") {
				t.Errorf("want qemu passed over since it %s:\n%s", tc.qemu, fe.Msg)
			}
		})
	}
}

// A linked copy named on a host it does not run on: the fix names the driver's
// own file only where that file runs and takes the guest, and never sends a
// user after one that does not exist or refuses the host.
func TestNamedLinkedCopyOnAnotherHost(t *testing.T) {
	const qemuFile = "install warden-driver-qemu " +
		"(https://github.com/buildwarden/buildwarden-driver-qemu), or "
	const qemuHosts = "darwin/arm64, linux/arm64, windows/arm64"
	for _, tc := range []struct{ name, platform, guest, hosts, install string }{
		{"qemu", "linux/amd64", "vm:linux/amd64", qemuHosts, qemuFile},
		{"qemu", "linux/amd64", "vm:windows/amd64", qemuHosts, qemuFile},
		{"qemu", "linux/amd64", "vm:darwin/amd64", qemuHosts, ""},
		{"qemu", "windows/amd64", "vm:linux/amd64", qemuHosts, ""},
		{"qemu", "darwin/amd64", "vm:linux/amd64", qemuHosts, ""},
		{"firecracker", "darwin/arm64", "vm:linux/arm64", "linux/amd64", ""},
		{"hyperv", "linux/amd64", "vm:windows/amd64", "windows/amd64", ""},
	} {
		t.Run(tc.name+" "+tc.platform+" "+tc.guest, func(t *testing.T) {
			why, err := shipped(tc.platform)[tc.name].fit(statedGuest(tc.guest),
				facts(tc.platform))
			if err != nil || why == nil {
				t.Fatalf("got %v, %v; want a misfit", why, err)
			}
			reason := "the copy linked into warden runs on " + tc.hosts + ", not " + tc.platform
			fix := tc.install + "name another driver with --driver"
			if why.reason != reason || why.fix != fix {
				t.Errorf("got  %q\nwant %q, %q", *why, reason, fix)
			}
		})
	}
}

// The linked Hyper-V copy states Windows guests alone, so a Linux guest on
// Windows passes it over for that.
func TestLinkedHypervRunsWindowsAlone(t *testing.T) {
	_, reasons, _ := pickOf(t, builtinPrefer, statedGuest("vm:linux/amd64"),
		facts("windows/amd64"), shipped("windows/amd64"))
	if want := "runs vm:windows/amd64, not vm:linux/amd64"; reasons["hyperv"] != want {
		t.Errorf("hyperv was passed over since %q, want %q", reasons["hyperv"], want)
	}
}

// The list's three places, each replacing the one before it whole, and a
// list for another system not read.
func TestPreferenceList(t *testing.T) {
	const both = "[drivers]\nprefer = [\"qemu\", \"container\"]\n" +
		"[drivers.guest.windows]\nprefer = [\"hyperv\"]\n"
	for _, tc := range []struct {
		name, conf, env, system string
		want                    []string
	}{
		{"built in", "", "", "linux", []string{"vz", "hyperv", "firecracker", "qemu",
			"finch", "podman", "docker"}},
		{"[drivers] prefer", both, "", "linux", []string{"qemu", "container"}},
		{"[drivers.guest.windows] prefer", both, "", "windows", []string{"hyperv"}},
		{"WARDEN_DRIVER_PREFER", both, "nomad,vz", "windows", []string{"nomad", "vz"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inConfigFiles(t, tc.conf)
			t.Setenv(envDriverPrefer, tc.env)
			cfg, err := LoadConfig()
			if err != nil {
				t.Fatal(err)
			}
			if got, err := preferenceList(cfg, tc.system); err != nil ||
				!slices.Equal(got, tc.want) {
				t.Errorf("got %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}

// A list that cannot be used is an error that names its place, when it is
// used: a named driver, or a list for another system, does not read it
// (UX-08).
func TestPreferenceListRefused(t *testing.T) {
	for _, tc := range []struct {
		list, env, want string // list is the array of [drivers.guest.linux]
	}{
		{"[]", "", "%s is empty"},
		{`["/x/warden-driver-qemu"]`, "", `%s: "/x/warden-driver-qemu" is not a driver's name`},
		{`["build"]`, "", `%s: "build" is not a driver's name`},
		{`["qemu", "vz", "qemu"]`, "", `%s: "qemu" is given twice`},
		{"[]", "qemu, vz", `WARDEN_DRIVER_PREFER: " vz" is not a driver's name`},
		{"[]", ",", `WARDEN_DRIVER_PREFER: "" is not a driver's name`},
	} {
		inConfigFiles(t, "[drivers.guest.linux]\nprefer = "+tc.list+"\n")
		t.Setenv(envDriverPrefer, tc.env)
		want, fix := tc.want, "WARDEN_DRIVER_PREFER=qemu,podman"
		if tc.env == "" {
			want = fmt.Sprintf(tc.want, "[drivers.guest.linux] prefer in "+configPath(t))
			fix = `prefer = ["qemu", "podman"]`
		}
		_, err := runWarden(t, "driver", "which", "--guest", "linux")
		wantFixable(t, err, want, "name drivers in the order to try them, as "+fix)
		if _, err := runWarden(t, "driver", "which", "--driver", "container"); err != nil {
			t.Errorf("%s with a driver named: %v", tc.list, err)
		}
	}
}

// A list under a name no guest's system can have would never be read, so it is
// refused, unless the variable replaces every list of the file.
func TestGuestTableOfNoSystemRefused(t *testing.T) {
	for _, system := range []string{"Windows", "linux/arm64"} {
		inConfigFiles(t, fmt.Sprintf("[drivers.guest.%q]\nprefer = [\"container\"]\n", system))
		_, err := runWarden(t, "driver", "which", "--guest", "container:linux")
		wantFixable(t, err, fmt.Sprintf("[drivers.guest] in %s: %q is not a guest's system",
			configPath(t), system), "name the table by a guest's system alone, in lower case, "+
			"as [drivers.guest.windows]")
		t.Setenv(envDriverPrefer, "container")
		if _, err := runWarden(t, "driver", "which", "--guest", "container:linux"); err != nil {
			t.Errorf("%s with the variable set: %v", system, err)
		}
		t.Setenv(envDriverPrefer, "")
	}
}

// inDriverDir makes PATH one directory with nothing but what the test puts
// there, and the test binary act as the drivers in it.
func inDriverDir(t *testing.T, conf string) string {
	t.Helper()
	inConfigFiles(t, conf)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	useTestDriver(t)
	return dir
}

// describedDrivers has the drivers say in a file that they were described,
// and returns a function that reads it, in order, and empties it.
func describedDrivers(t *testing.T) func() []string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "described")
	t.Setenv("WARDEN_TEST_DESCRIBED", path)
	return func() []string {
		data, _ := os.ReadFile(path)
		_ = os.Remove(path)
		return strings.Fields(string(data))
	}
}

// Over drivers that are really there: a binary on PATH, warden's own copy
// beside it and a linked one are one list; each is described once, in order,
// and none after the selected one (DRV-38).
func TestSelectionOverInstalledDrivers(t *testing.T) {
	dir := inDriverDir(t, "")
	hostFor(t, "qemu") // the linked copy is stated here, and lacks its programs
	arch := platformArch(thisHost().platform)
	described := describedDrivers(t)
	putTestDriver(t, dir, "one", "vm:plan9/"+arch)
	two := putTestDriver(t, dir, "two", "vm:linux/"+arch+",vm:plan9/"+arch)
	putTestDriver(t, dir, "three", "vm:linux/"+arch)
	t.Setenv(envDriverPrefer, "gone,one,qemu,two,three")

	out, err := runWarden(t, "driver", "which", "--guest", "linux")
	if err != nil {
		t.Fatal(err)
	}
	const system = "qemu-system-aarch64"
	want := "driver: two for vm:linux/" + arch + " (driver: first that fits; guest: --guest)\n" +
		"  gone   not installed\n" +
		"  one    runs vm:plan9/" + arch + ", not vm:linux/" + arch + "\n" +
		"  qemu   qemu-img is not on PATH; " + system + " is not on PATH\n" +
		"  two    fits (" + two + ")\n" +
		"  three  not considered\n"
	if out != want {
		t.Errorf("got\n%swant\n%s", out, want)
	}
	if got := described(); !slices.Equal(got, []string{"one", "two"}) {
		t.Errorf("described %v, want one and two", got)
	}
	// A build describes them once each as well: its scan's selection is used.
	stderr := captureLog(t)
	_, err = runWarden(t, "build", "--guest", "linux", "--verbose", t.TempDir())
	if err == nil || !strings.HasPrefix(err.Error(), "nothing names what to build in ") {
		t.Fatalf("a build: %v, want it past the selection", err)
	}
	if got := described(); !slices.Equal(got, []string{"one", "two"}) {
		t.Errorf("a build described %v, want one and two", got)
	}
	_, lines, _ := strings.Cut(stderr.String(), "\n") // after the config: line
	wantLines := "[warden] passed over gone: not installed\n" +
		"[warden] passed over one: runs vm:plan9/" + arch + ", not vm:linux/" + arch + "\n" +
		"[warden] passed over qemu: qemu-img is not on PATH; " + system + " is not on PATH\n" +
		"[warden] driver: two for vm:linux/" + arch + " (driver: first that fits; guest: --guest)\n"
	if lines != wantLines {
		t.Errorf("a build with --verbose printed\n%swant\n%s", lines, wantLines)
	}
	stderr.Reset()
	_, _ = runWarden(t, "build", "--guest", "linux", t.TempDir())
	if strings.Contains(stderr.String(), "passed over") {
		t.Errorf("a build without --verbose printed\n%s", stderr)
	}
}

// warden's own directory is where a bundled driver is found: container, built
// beside this test's binary, takes its turn in a list that names it. The
// built-in one does not (TestOldCopyIsNeverPickedByItself).
func TestSelectionOfABundledDriver(t *testing.T) {
	inDriverDir(t, "")
	t.Setenv(envDriverPrefer, "vz,container")
	out, err := runWarden(t, "driver", "which", "--guest", "container:linux")
	if err != nil || !strings.HasPrefix(out, "driver: container for container:linux/") {
		t.Errorf("%v\n%s", err, out)
	}
}

// A candidate that is there and broken stops the selection, and no later one
// is tried; one that speaks another contract version is passed over.
func TestBrokenCandidateStopsTheSelection(t *testing.T) {
	arch := platformArch(thisHost().platform)
	for _, variant := range []string{"wrong-name", "no-reap", "old-fields"} {
		t.Run(variant, func(t *testing.T) {
			dir := inDriverDir(t, "")
			putTestDriver(t, dir, "bad", "vm:linux/"+arch)
			putTestDriver(t, dir, "good", "vm:linux/"+arch)
			t.Setenv("WARDEN_TEST_DESCRIBE_bad", variant)
			t.Setenv(envDriverPrefer, "bad,good")
			described := describedDrivers(t)
			out, err := runWarden(t, "driver", "which", "--guest", "linux")
			var de *driverError
			if !errors.As(err, &de) || !de.bug {
				t.Errorf("got %v, want a defect of the driver", err)
			}
			if got := described(); !slices.Equal(got, []string{"bad"}) {
				t.Errorf("described %v, want the broken one alone", got)
			}
			if !strings.HasPrefix(out, "driver: none for ") ||
				!strings.Contains(out, "  good  not considered") {
				t.Errorf("driver which printed\n%s", out)
			}
		})
	}
	t.Run("a relative PATH entry", func(t *testing.T) {
		dir := inDriverDir(t, "")
		putTestDriver(t, dir, "bad", "vm:linux/"+arch)
		t.Chdir(filepath.Dir(dir))
		t.Setenv("PATH", filepath.Base(dir))
		t.Setenv(envDriverPrefer, "bad,container")
		_, err := runWarden(t, "driver", "which", "--guest", "container:linux")
		if err == nil || !strings.Contains(err.Error(), "relative PATH entry") {
			t.Errorf("got %v, want the entry refused", err)
		}
	})
	t.Run("another contract version", func(t *testing.T) {
		dir := inDriverDir(t, "")
		putTestDriver(t, dir, "old", "vm:linux/"+arch)
		putTestDriver(t, dir, "good", "vm:linux/"+arch)
		t.Setenv("WARDEN_TEST_DESCRIBE_old", "contract-9")
		t.Setenv(envDriverPrefer, "old,good")
		out, err := runWarden(t, "driver", "which", "--guest", "linux")
		if err != nil || !strings.HasPrefix(out, "driver: good for ") ||
			!strings.Contains(out, "speaks driver contract 9, and warden speaks 1") {
			t.Errorf("%v\n%s", err, out)
		}
	})
}

// A describe of another version is not held to this one's form: its versions
// are read first, and its host and guests only where they have the form.
func TestOtherContractIsReadLoosely(t *testing.T) {
	for out, want := range map[string]*driverStatement{
		`{"spec_version": [2], "host": "linux/amd64", "guests": ["vm:linux/amd64"]}`: {
			host: "linux/amd64", guests: []string{"vm:linux/amd64"}, versions: []int{2}},
		`{"spec_version": [2], "host": {"os": "linux"}, "guests": [{"os": "linux"}]}`: {
			versions: []int{2}},
		// A guest with a part left out is not one this version can compare.
		`{"spec_version": [2], "host": "linux", "guests": ["linux"]}`: {
			versions: []int{2}},
		`{"spec_version": [2, 1]}`: nil,
		`{"spec_version": []}`:     nil,
		`{"spec_version": "2"}`:    nil,
		`{"name": "x"}`:            nil,
		`not json`:                 nil,
	} {
		got := otherContract([]byte(out), "x")
		if (got == nil) != (want == nil) ||
			got != nil && fmt.Sprint(got.stated) != fmt.Sprint(*want) {
			t.Errorf("%s: got %+v, want %+v", out, got, want)
		}
	}
}
