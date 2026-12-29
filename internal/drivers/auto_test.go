package drivers

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/drivers/registry"
)

// The registries: BuildWarden's when the variable is not set, none when it is set
// and empty.
func TestDefaultRegistry(t *testing.T) {
	t.Setenv(envRegistries, "") // restored when the test ends
	m := &Manager{}
	if err := m.WithRegistries(); err == nil || err.Error() !=
		"no driver registry is configured" {
		t.Errorf("set and empty: %v", err)
	}
	if err := os.Unsetenv(envRegistries); err != nil {
		t.Fatal(err)
	}
	if err := m.WithRegistries(); err != nil || len(m.Regs) != 1 ||
		m.Regs[0].String() != "https://buildwarden.github.io/buildwarden-registry" {
		t.Errorf("not set: %v, %v", m.Regs, err)
	}
}

// The default registry has a valid file of qemu. No driver is fetched.
func TestLiveDefaultRegistry(t *testing.T) {
	if os.Getenv("WARDEN_LIVE_TESTS") != "1" {
		t.Skip("set WARDEN_LIVE_TESTS=1 to read BuildWarden's registry")
	}
	regs, err := registry.ParseList(defaultRegistries)
	if err != nil {
		t.Fatal(err)
	}
	f, err := regs[0].Read(context.Background(), "qemu")
	if err != nil || f == nil || len(f.Entries) == 0 {
		t.Fatalf("%+v, %v", f, err)
	}
	for _, e := range f.Entries {
		if e.Digest() == "" {
			t.Errorf("%s for %s has no digest", e.Version, e.Host)
		}
	}
}

// The driver to install, on each host, where no registry was read: the first of
// the list that runs the guest and has what it needs.
func TestInstallHint(t *testing.T) {
	for _, tc := range []struct {
		platform, guest, want string
		missing               []string
	}{
		{"darwin/arm64", "vm:darwin/arm64", "vz", nil},
		{"darwin/arm64", "vm:linux/arm64", "qemu", nil},
		{"windows/amd64", "vm:windows/amd64", "hyperv", nil},
		{"linux/amd64", "vm:linux/amd64", "firecracker", nil},
		{"linux/amd64", "vm:linux/amd64", "qemu", []string{"firecracker"}},
		{"linux/amd64", "vm:linux/amd64", "firecracker", []string{"firecracker", "qemu-system-x86_64"}},
		{"linux/amd64", "vm:windows/amd64", "qemu", nil},
		{"linux/arm64", "container:linux/arm64", "podman", []string{"finch"}},
		{"windows/arm64", "vm:windows/arm64", "", nil},
		{"windows/arm64", "container:linux/arm64", "", nil},
	} {
		c := &Choice{Guest: config.StatedGuest(tc.guest)}
		for _, n := range config.DefaultPrefer {
			c.Candidates = append(c.Candidates, Candidate{Name: n})
		}
		if got := c.installHint(facts(tc.platform, tc.missing...)); got != tc.want {
			t.Errorf("%+v: %q", tc, got)
		}
	}
	// What it says of a driver agrees with what the driver states.
	for _, h := range config.InstallHints {
		st, ok := shipped(h.Host)[h.Driver]
		if !ok || !slices.Contains(st.guests, h.Guest) {
			t.Errorf("%+v: %+v", h, st)
		}
		for _, n := range h.Needs {
			if !slices.Contains(st.external.Executables, n) {
				t.Errorf("%s does not need %s", h.Driver, n)
			}
		}
	}
}

// A rename that Windows denies for a moment is tried again, once said; any other
// failure, and one that lasts, is the rename's.
func TestRenamePatiently(t *testing.T) {
	held, other := errors.New("held"), errors.New("other")
	busy := func(err error) bool { return errors.Is(err, held) }
	for _, tc := range []struct {
		name         string
		fails        []error // one for each try; none left is a success
		limit        time.Duration
		want         error
		tries, waits int
	}{
		{"at once", nil, time.Minute, nil, 1, 0},
		{"held twice", []error{held, held}, time.Minute, nil, 3, 1},
		{"another failure", []error{other}, time.Minute, other, 1, 0},
		{"held, then another failure", []error{held, other}, time.Minute, other, 2, 1},
		{"held too long", []error{held}, -1, held, 1, 0},
	} {
		tries, waits := 0, 0
		err := renamePatiently(context.Background(), func() error {
			tries++
			if tries > len(tc.fails) {
				return nil
			}
			return tc.fails[tries-1]
		}, busy, tc.limit, time.Microsecond, func() { waits++ })
		if !errors.Is(err, tc.want) || tries != tc.tries || waits != tc.waits {
			t.Errorf("%s: %v after %d tries, said %d times", tc.name, err, tries, waits)
		}
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if err := renamePatiently(ctx, func() error { return held }, busy, time.Minute,
		time.Minute, func() {}); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped: %v", err)
	}
}
