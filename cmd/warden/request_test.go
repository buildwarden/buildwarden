package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// scriptIn is the input of a build of a script in the context dir, for a test of
// something else of the request.
func scriptIn(dir string) *buildInput {
	return &buildInput{contextDir: dir, script: filepath.Join(dir, "build.sh")}
}

func TestValidateFlagsForDriver(t *testing.T) {
	defer func() { flagCPUs, flagKeepVMs, flagTimeout = 0, false, "" }()

	flagTimeout = "10m"
	if err := validateFlagsForDriver(isVMDriver("")); err != nil {
		t.Fatalf("--timeout must be accepted by every driver: %v", err)
	}
	flagCPUs = 8
	if err := validateFlagsForDriver(isVMDriver("container")); err == nil {
		t.Fatal("--cpus accepted by the container driver")
	}
	for _, d := range []string{"qemu", "vz", "hyperv"} {
		if err := validateFlagsForDriver(isVMDriver(d)); err != nil {
			t.Fatalf("--cpus refused by %s: %v", d, err)
		}
	}
}

// Behaviour 2 and 3: --network is hyperv's flag; another driver refuses it as
// a flag it does not take, naming itself.
func TestNetworkIsHypervs(t *testing.T) {
	for _, d := range []string{"qemu", "firecracker", "vz", "container"} {
		inConfigFiles(t, "")
		_, err := runOldCopy(t, "build", "--driver", d, "--network", "warden-dev")
		want := `unknown flag --network for driver "` + d + `"`
		if err == nil || err.Error() != want {
			t.Errorf("--network on %s: %v, want %q", d, err, want)
		}
	}
	inConfigFiles(t, "")
	if _, err := runOldCopy(t, "build", "--driver", "hyperv", "--network", "warden-ci",
		"--help"); err != nil {
		t.Fatal(err)
	}
	if got := driverFlags.argsFor("run"); len(got) != 1 || got[0] != "--network=warden-ci" {
		t.Errorf("hyperv's args = %q, want [--network=warden-ci]", got)
	}
}

func TestFirecrackerIsAVMDriver(t *testing.T) {
	defer func() { flagCPUs, flagKeepVMs = 0, false }()
	if err := checkDriverName("firecracker"); err != nil {
		t.Fatalf("checkDriverName(firecracker) = %v", err)
	}
	flagCPUs, flagKeepVMs = 2, true
	if err := validateFlagsForDriver(isVMDriver("firecracker")); err != nil {
		t.Fatalf("VM flags refused by firecracker: %v", err)
	}
	if err := validateFlagsForDriver(isVMDriver("container")); err == nil ||
		!strings.Contains(err.Error(), "firecracker") {
		t.Fatalf("the VM-driver hint does not name firecracker: %v", err)
	}
	flagCPUs, flagKeepVMs = 0, false
	c := namedChoice("firecracker")
	if err := c.requireFit(&Config{Runtime: RuntimeConfig{Guest: "windows"}},
		hostFor(t, "firecracker")); err == nil {
		t.Fatal("--guest windows accepted by firecracker")
	}
}

// foundLinked is where the old copy of a driver linked into warden is found: by
// the tests alone, as no lookup finds one.
const foundLinked = "linked"

// linkedSel is the old copy of the driver cfg names, the container driver when it
// names none: one linked into warden, or the binary the tests build (TestMain).
// Its guest is its first, as a build with none asked for has.
func linkedSel(cfg *Config) *selectedDriver {
	named := *cfg
	if named.Runtime.Driver == "" {
		named.Runtime.Driver = "container"
	}
	n := named.Runtime.Driver
	var sd *selectedDriver
	if l := linkedDrivers[n]; l != nil {
		sd = &selectedDriver{found: &foundDriver{Name: n, Path: os.Args[0],
			Found: foundLinked}, linked: l}
	} else {
		if n == "container" || n == "vz" {
			named.Runtime.Driver, named.Runtime.DriverSource = oldCopyPath(n), sourceFlag
		}
		sel, _ := namedDriver(&named)
		var err error
		if sd, err = findNamed(&named, sel); err != nil {
			panic(fmt.Sprintf("the driver %s: %v", n, err))
		}
	}
	sd.guest = statedGuest(sd.statement().guests[0])
	return sd
}

// namedChoice is the choice of the driver d, named.
func namedChoice(d string) *driverChoice {
	return &driverChoice{named: true, driverSource: sourceFlag,
		candidates: []driverCandidate{{Name: d, State: candidateSelected}},
		sd:         linkedSel(&Config{Runtime: RuntimeConfig{Driver: d}})}
}

// testCaps is the capabilities of the driver named d, as linkedSel finds it.
func testCaps(d string) capabilities {
	return linkedSel(&Config{Runtime: RuntimeConfig{Driver: d}}).caps()
}

// hostFor is a host on which the driver named d has all it needs: its own
// platform, every program and every service. A test of what follows the
// selection uses it, so that its result is the same on every host. The linked
// qemu copy is stated for arm64 hosts alone, and its guests are of the
// architecture the test was built for, so until the test ends it is stated for
// the platform the test runs on as well.
func hostFor(t *testing.T, d string) hostFacts {
	t.Helper()
	if d == "qemu" {
		was := linkedNeeds[d]
		here := was
		here.hosts = []string{runtime.GOOS + "/" + runtime.GOARCH}
		linkedNeeds[d] = here
		t.Cleanup(func() { linkedNeeds[d] = was })
	}
	st := linkedSel(&Config{Runtime: RuntimeConfig{Driver: d}}).statement()
	return hostFacts{platform: st.host, onPath: func(string) bool { return true },
		registered: func(string) (bool, error) { return true, nil }}
}

// useHostFor makes warden run on hostFor(d) until the test ends.
func useHostFor(t *testing.T, d string) {
	t.Helper()
	was := thisHost
	h := hostFor(t, d)
	thisHost = func() hostFacts { return h }
	t.Cleanup(func() { thisHost = was })
}
