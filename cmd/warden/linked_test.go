package main

import (
	"context"
	"encoding/json"
	"runtime"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/drivercmd"
)

// DRV-36, DRV-38, DRV-C1, DRV-C4, DRV-C11: each linked driver's describe,
// built by the kit from its package's declarations, is one warden accepts
// from a driver binary: it matches the schema, uses no flag of warden's on
// the same command and puts every key in its place. A clash is found here,
// by make test, and not by a user.
func TestLinkedDescriptions(t *testing.T) {
	for name, l := range linkedDrivers {
		t.Run(name, func(t *testing.T) {
			d, err := l.description(name)
			if err != nil {
				t.Fatal(err)
			}
			out, err := json.Marshal(d)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := parseDescription(out, name); err != nil {
				t.Fatalf("warden refuses %s's describe: %v\n%s", name, err, out)
			}
		})
	}
}

// DRV-84: the kit refuses a guest the driver does not list before it calls
// the driver. Each linked row lists every value warden can send it: a probe
// through callLinkedRun with each system the row's guests have reaches the
// driver's preflight. A build always asks for one: the selected guest's.
func TestLinkedGuestsPassTheKit(t *testing.T) {
	for name, row := range linkedDrivers {
		for _, guest := range drivercmd.GuestSystems(row.Capabilities.Guests) {
			t.Run(name+" "+guest, func(t *testing.T) {
				inConfigFiles(t, "")
				reached := false
				l := *row
				l.Preflight = func(context.Context, *Config, *driver.BuildRequest,
					*driver.Start) error {
					reached = true
					return nil
				}
				req := &driver.BuildRequest{GuestOS: guest}
				probe := newStart(&Config{}, req, l.Capabilities, "", "", "")
				probe.Probe = true
				if _, err := callLinkedRun(context.Background(), &l, name, &Config{},
					req, probe, nil); err != nil || !reached {
					t.Errorf("the probe = %v, the preflight reached: %v", err, reached)
				}
			})
		}
	}
}

// warden checks the guest of a named driver by one rule for every driver, the
// guests it states: vz takes darwin alone, and one off a driver's list is
// refused by name with the list, its fix a guest it runs or another driver.
func TestNamedGuests(t *testing.T) {
	arch := runtime.GOARCH
	vz := linkedSel(&Config{Runtime: RuntimeConfig{Driver: "vz"}}).statement().guests[0]
	vzArch := platformArch(vz)
	for _, tc := range []struct {
		driver, guest, want string // want is "" when the guest is accepted
	}{
		{"vz", "", ""},
		{"vz", "darwin/" + vzArch, ""},
		{"vz", "linux/arm64", "runs " + vz + ", not vm:linux/arm64"},
		{"vz", "windows/arm64", "runs " + vz + ", not vm:windows/arm64"},
		{"container", "", ""},
		{"container", "container:linux", ""},
		// A guest with no kind is a VM, which the container driver does not run.
		{"container", "linux", "runs container:linux/" + arch + ", not vm:linux/" + arch},
		{"container", "container:windows",
			"runs container:linux/" + arch + ", not container:windows/" + arch},
		{"qemu", "windows", ""},
		{"qemu", "plan9", "runs vm:linux/" + arch + ", vm:windows/" + arch +
			", not vm:plan9/" + arch},
		{"hyperv", "", ""},
		{"hyperv", "windows", ""},
		{"hyperv", "linux", "runs vm:windows/amd64, not vm:linux/amd64"},
		{"hyperv", "darwin", "runs vm:windows/amd64, not vm:darwin/amd64"},
		{"firecracker", "linux/" + arch, ""},
		{"firecracker", "windows/" + arch,
			"runs vm:linux/" + arch + ", not vm:windows/" + arch},
	} {
		t.Run(tc.driver+" "+tc.guest, func(t *testing.T) {
			err := namedChoice(tc.driver).requireFit(
				&Config{Runtime: RuntimeConfig{Guest: tc.guest}}, hostFor(t, tc.driver))
			if tc.want == "" {
				if err != nil {
					t.Errorf("refused: %v", err)
				}
				return
			}
			wantFixable(t, err, "driver \""+tc.driver+"\": "+tc.want,
				"ask for a guest it runs with --guest, or name another driver with "+
					"--driver")
		})
	}
}

// A vz build asks for the guest vz lists, darwin, with no --guest.
func TestVZStartCarriesDarwin(t *testing.T) {
	c := namedChoice("vz")
	if err := c.requireFit(&Config{}, hostFor(t, "vz")); err != nil {
		t.Fatal(err)
	}
	st := newStart(&Config{}, &driver.BuildRequest{GuestOS: c.sd.guest.os}, c.sd.caps(),
		"k3v9x2ab", "tok", "/s")
	if st.GuestOS != "darwin" {
		t.Errorf("vz's start carries guest_os %q, want darwin", st.GuestOS)
	}
}
