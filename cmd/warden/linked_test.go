package main

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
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
// through callLinkedRun with no guest asked for, and with each value the
// row lists, reaches the driver's preflight.
func TestLinkedGuestsPassTheKit(t *testing.T) {
	for name, row := range linkedDrivers {
		for _, guest := range append([]string{""}, row.Capabilities.guestOS()...) {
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

// warden checks --guest-os by one rule for every driver, its list: vz takes
// darwin alone, and a value off a driver's list is refused by name with the
// list.
func TestValidateGuestOS(t *testing.T) {
	for _, tc := range []struct {
		driver, guest, want string // want is "" when the guest is accepted
	}{
		{"vz", "", ""},
		{"vz", "darwin", ""},
		{"vz", "linux", `invalid --guest-os "linux" (driver "vz" takes darwin)`},
		{"vz", "windows", `invalid --guest-os "windows" (driver "vz" takes darwin)`},
		{"container", "linux", ""},
		{"container", "windows",
			`invalid --guest-os "windows" (driver "container" takes linux)`},
		{"qemu", "windows", ""},
		{"qemu", "plan9", `invalid --guest-os "plan9" (driver "qemu" takes linux, windows)`},
		{"hyperv", "windows", ""},
		{"hyperv", "darwin",
			`invalid --guest-os "darwin" (driver "hyperv" takes linux, windows)`},
		{"firecracker", "linux", ""},
		{"firecracker", "windows",
			`invalid --guest-os "windows" (driver "firecracker" takes linux)`},
	} {
		t.Run(tc.driver+" "+tc.guest, func(t *testing.T) {
			err := validateGuestOS(tc.guest, tc.driver, testCaps(tc.driver))
			switch {
			case tc.want == "" && err != nil:
				t.Errorf("refused: %v", err)
			case tc.want != "" && (err == nil || err.Error() != tc.want):
				t.Errorf("got %v, want %s", err, tc.want)
			}
		})
	}
}

// A vz build asks for the guest vz lists, darwin, with no --guest-os.
func TestVZStartCarriesDarwin(t *testing.T) {
	st := newStart(&Config{}, &driver.BuildRequest{}, testCaps("vz"), "k3v9x2ab", "tok",
		"/s")
	if st.GuestOS != "darwin" {
		t.Errorf("vz's start carries guest_os %q, want darwin", st.GuestOS)
	}
}
