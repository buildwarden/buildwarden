package drivers

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/drivercmd"
	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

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
			g, err := config.ParseGuest(tc.guest, config.SourceGuestFlag, "amd64")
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
	why, err := shipped(h.Platform)["hyperv"].fit(config.StatedGuest("vm:windows/amd64"), h)
	if why != nil || err == nil || !strings.Contains(err.Error(), hypervService+": no answer") {
		t.Errorf("got %v, %v; want the error", why, err)
	}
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
		// list's order.
		{"darwin/arm64", "container:linux", nil, "finch"},
		{"darwin/arm64", "container:linux", []string{"finch"}, "podman"},
		{"darwin/arm64", "container:linux", []string{"finch", "podman"}, "docker"},
		{"darwin/arm64", "container:linux", []string{"finch", "podman", "docker"}, ""},
		{"darwin/amd64", "", nil, ""},
		{"darwin/amd64", "linux", nil, ""},
		{"linux/amd64", "", nil, "firecracker"},
		{"linux/amd64", "", []string{"firecracker"}, "qemu"},
		{"linux/amd64", "", []string{"firecracker", "qemu-system-x86_64"}, ""},
		{"linux/amd64", "windows", nil, "qemu"},
		{"linux/amd64", "container:linux", nil, "finch"},
		{"linux/amd64", "container:linux", []string{"finch"}, "podman"},
		{"linux/amd64", "container:linux", []string{"finch", "podman", "docker"}, ""},
		{"linux/arm64", "", nil, "qemu"},
		{"linux/arm64", "", []string{"qemu-system-aarch64"}, ""},
		{"windows/amd64", "", nil, "hyperv"},
		{"windows/amd64", "", []string{hypervService}, ""},
		{"windows/amd64", "linux", nil, ""},
		{"windows/amd64", "container:linux", nil, "finch"},
		{"windows/amd64", "container:linux", []string{"finch", "podman"}, "docker"},
		{"windows/amd64", "container:linux", []string{"finch", "podman", "docker"}, ""},
		// No driver runs there.
		{"windows/arm64", "", nil, ""},
		{"windows/arm64", "linux", nil, ""},
		{"windows/arm64", "container:linux", nil, ""},
	} {
		t.Run(fmt.Sprint(tc.platform, " ", tc.guest, " ", tc.missing), func(t *testing.T) {
			guest := config.StatedGuest("vm:" + tc.platform)
			if tc.guest != "" {
				var err error
				if guest, err = config.ParseGuest(tc.guest, config.SourceGuestFlag,
					config.PlatformArch(tc.platform)); err != nil {
					t.Fatal(err)
				}
			}
			got, reasons, asked := pickOf(t, config.DefaultPrefer, guest,
				facts(tc.platform, tc.missing...), shipped(tc.platform))
			if got != tc.want {
				t.Errorf("selected %q, want %q: %v", got, tc.want, reasons)
			}
			if want := slices.Index(config.DefaultPrefer, tc.want) + 1; want > 0 &&
				!slices.Equal(asked, config.DefaultPrefer[:want]) {
				t.Errorf("looked up %v, want none after %s", asked, tc.want)
			}
		})
	}
}

// When nothing fits, the fix says what to install on this machine for the guest
// asked for, and nothing that would not run there.
func TestNothingFitsSaysWhatToInstall(t *testing.T) {
	const container = "; a container build is --guest container:linux"
	for _, tc := range []struct {
		platform, guest string // guest "" is the default one
		missing         []string
		install, hint   string
		qemu            string // its reason
	}{
		{"linux/amd64", "", []string{"firecracker", "qemu-img"}, "firecracker, or qemu-img",
			container, "qemu-img is not on PATH"},
		{"linux/amd64", "darwin", nil, "what one of them lacks", "",
			"runs vm:linux/amd64, vm:windows/amd64, not vm:darwin/amd64"},
		{"windows/amd64", "", []string{hypervService}, "the Windows service " + hypervService +
			" (see https://example.com/service)", container, "not installed"},
		{"windows/amd64", "linux", nil, "what one of them lacks", container, "not installed"},
		{"darwin/amd64", "linux", nil, "what one of them lacks", container, "not installed"},
		{"linux/arm64", "", []string{"qemu-img"}, "qemu-img", container,
			"qemu-img is not on PATH"},
	} {
		t.Run(tc.platform+" "+tc.guest, func(t *testing.T) {
			c := &Choice{Guest: config.StatedGuest("vm:" + tc.platform),
				GuestSource: guestMachinesOwn}
			if tc.guest != "" {
				c.Guest = config.StatedGuest("vm:" + tc.guest + "/" + config.PlatformArch(tc.platform))
				c.GuestSource = config.SourceGuestFlag
			}
			h, stated := facts(tc.platform, tc.missing...), shipped(tc.platform)
			var err error
			c.Driver, c.Candidates, err = pickDriver(config.DefaultPrefer, c.Guest, h,
				func(n string) (*metDriver, error) {
					st, ok := stated[n]
					if !ok {
						return &metDriver{absent: "not installed"}, nil
					}
					return &metDriver{stated: st,
						sd: &Selected{Found: &Found{Name: n}}}, nil
				})
			if err != nil || c.Driver != nil {
				t.Fatalf("selected %v, %v; want none", c.Driver, err)
			}
			var fe *driver.FixableError
			if err := c.Explain(ErrNoneFits, config.SourceGuestFlag); !errors.As(err, &fe) {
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

// The list's three places, each replacing the one before it whole, and a
// list for another system not read.
func TestPreferenceList(t *testing.T) {
	const both = "[drivers]\nprefer = [\"qemu\", \"docker\"]\n" +
		"[drivers.guest.windows]\nprefer = [\"hyperv\"]\n"
	for _, tc := range []struct {
		name, conf, env, system string
		want                    []string
	}{
		{"built in", "", "", "linux", []string{"vz", "hyperv", "firecracker", "qemu",
			"finch", "podman", "docker"}},
		{"[drivers] prefer", both, "", "linux", []string{"qemu", "docker"}},
		{"[drivers.guest.windows] prefer", both, "", "windows", []string{"hyperv"}},
		{"WARDEN_DRIVER_PREFER", both, "nomad,vz", "windows", []string{"nomad", "vz"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wardentest.InConfigFiles(t, tc.conf)
			t.Setenv(config.EnvDriverPrefer, tc.env)
			cfg, err := config.Load(wardentest.ConfigFlag())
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

// facts is a host of platform that lacks the programs and services in
// missing, and has every other.
func facts(platform string, missing ...string) hostFacts {
	return hostFacts{Platform: platform,
		onPath:     func(p string) bool { return !slices.Contains(missing, p) },
		registered: func(s string) (bool, error) { return !slices.Contains(missing, s), nil }}
}

// shipped is what each driver of the built-in list states on a host of platform,
// all of them installed: the drivers of their own repositories, as BuildWarden's
// registry lists them. One that has no file for the platform is not in it.
func shipped(platform string) map[string]driverStatement {
	arch := config.PlatformArch(platform)
	state := func(external drivercmd.External, guests ...string) driverStatement {
		return driverStatement{host: platform, guests: guests, versions: []int{1},
			external: external}
	}
	needs := func(programs ...string) drivercmd.External {
		return drivercmd.External{Executables: programs}
	}
	out := map[string]driverStatement{}
	if platform != "windows/arm64" {
		for _, name := range config.RuntimeDrivers {
			out[name] = state(needs(name), "container:linux/"+arch)
		}
	}
	vms := []string{"vm:linux/" + arch, "vm:windows/" + arch}
	switch platform {
	case "darwin/arm64":
		out["vz"] = state(drivercmd.External{}, "vm:darwin/arm64")
		out["qemu"] = state(needs("qemu-system-aarch64", "qemu-img"), vms...)
	case "linux/arm64":
		out["qemu"] = state(needs("qemu-system-aarch64", "qemu-img"), vms...)
	case "linux/amd64":
		out["qemu"] = state(needs("qemu-system-x86_64", "qemu-img"), vms...)
		out["firecracker"] = state(needs("firecracker"), "vm:linux/amd64")
	case "windows/amd64":
		out["hyperv"] = state(drivercmd.External{Services: []string{hypervService},
			Instructions: "https://example.com/service"}, "vm:windows/amd64")
	}
	return out
}

// hypervService is the service the separate Hyper-V driver needs.
const hypervService = "BuildWardenHyperVService"

// pickOf runs the rule over statements, and returns the selected name, or
// "", the reasons, and the names that were looked up.
func pickOf(t *testing.T, names []string, guest config.GuestSpec, h hostFacts,
	stated map[string]driverStatement) (string, map[string]string, []string) {
	t.Helper()
	var asked []string
	sd, cands, err := pickDriver(names, guest, h, func(n string) (*metDriver, error) {
		asked = append(asked, n)
		st, ok := stated[n]
		if !ok {
			return &metDriver{absent: "not installed"}, nil
		}
		return &metDriver{sd: &Selected{Found: &Found{Name: n}}, stated: st}, nil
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
	return sd.Name(), reasons, asked
}

// warden checks the guest of a named driver by one rule for every driver, the
// guests it states: none asked for is its first, and one it does not state is
// refused by name with its list, the fix a guest it runs or another driver.
func TestNamedGuests(t *testing.T) {
	arch := runtime.GOARCH
	wardentest.InConfigFiles(t, "")
	for _, tc := range []struct {
		kind, second, guest string
		want                string // "" is a guest that is accepted
	}{
		{config.KindVM, "", "", ""},
		{config.KindVM, "", "linux/" + arch, ""},
		{config.KindVM, "windows", "windows", ""},
		{config.KindVM, "", "windows", "runs vm:linux/" + arch + ", not vm:windows/" + arch},
		{config.KindVM, "windows", "plan9", "runs vm:linux/" + arch + ", vm:windows/" + arch +
			", not vm:plan9/" + arch},
		{config.KindContainer, "", "container:linux", ""},
		// A guest with no kind is a VM, which a container driver does not run.
		{config.KindContainer, "", "linux", "runs container:linux/" + arch + ", not vm:linux/" + arch},
		{config.KindContainer, "", "container:windows",
			"runs container:linux/" + arch + ", not container:windows/" + arch},
	} {
		t.Run(tc.kind+" "+tc.second+" "+tc.guest, func(t *testing.T) {
			t.Setenv("WARDEN_FAKE_SECOND_GUEST", tc.second)
			c := namedChoice(fakeSel(t, tc.kind))
			err := c.RequireFit(&config.Config{Runtime: config.RuntimeSettings{Guest: tc.guest}}, ThisHost())
			if tc.want != "" {
				wardentest.WantFixable(t, err, `driver "fake": `+tc.want,
					"ask for a guest it runs with --guest, or name another driver with --driver")
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			system := "linux"
			if tc.guest == "windows" {
				system = tc.guest
			}
			// The driver's start asks for the guest settled here.
			if got := c.Driver.Guest.String(); got != tc.kind+":"+system+"/"+arch {
				t.Errorf("the guest is %s", got)
			}
		})
	}
}
