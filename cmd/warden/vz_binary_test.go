package main

import (
	"encoding/json"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/firecracker"
	"github.com/buildwarden/buildwarden/driver/qemu"
	"github.com/buildwarden/buildwarden/ledger"
)

// The vz driver is a binary: warden links none of its code, so warden needs
// neither cgo nor the virtualization entitlement.
func TestWardenLinksNoVZ(t *testing.T) {
	out, err := exec.Command(goCommand(), "list", "-deps", ".").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	for _, p := range strings.Fields(string(out)) {
		if strings.Contains(p, "/driver/vz") {
			t.Errorf("cmd/warden depends on %s", p)
		}
	}
	if linkedDrivers["vz"] != nil {
		t.Error("vz is still a driver linked into warden")
	}
}

// warden sends the vz driver's commands to its binary, found beside warden:
// driver list and driver.json's found, setup's line, image prepare's --os
// refusal, image list, image verify, clean, and doctor, whose report the
// driver prints before it refuses a host or a build that cannot run vz (the
// test's driver is unsigned, and off an Apple Silicon Mac has no bindings).
func TestE2EVZBinary(t *testing.T) {
	e := newE2E(t)
	file := filepath.Join(e.bin, driverFileName("vz", isWindows))

	stdout, stderr, code := e.run("", nil, "driver", "list", "--json")
	wantExit(t, code, 0, stderr)
	var list struct {
		Drivers []struct{ Name, Path, Found string } `json:"drivers"`
	}
	if err := json.Unmarshal([]byte(stdout), &list); err != nil {
		t.Fatalf("%v: %s", err, stdout)
	}
	listed := false
	for _, d := range list.Drivers {
		if d.Name == "vz" {
			listed = d.Path == file && d.Found == foundBeside
		}
	}
	if !listed {
		t.Errorf("driver list --json does not find vz beside warden: %s", stdout)
	}

	stdout, stderr, code = e.run("", nil, "setup", "--driver", "vz")
	wantExit(t, code, 0, stderr)
	if want := "--driver vz needs no host setup; prepare a base image with " +
		"'warden image prepare'\n"; stdout != want {
		t.Errorf("setup printed %q, want %q", stdout, want)
	}

	_, stderr, code = e.run("", nil, "image", "prepare", "--driver", "vz", "--os", "linux")
	wantExit(t, code, 1, stderr)
	wantIn(t, "image prepare --os linux", stderr, `no linux image for --driver "vz" `+
		"(vz: macos; qemu: linux, windows; hyperv: windows; firecracker: linux)")

	stdout, stderr, code = e.run("", nil, "image", "list")
	wantExit(t, code, 0, stderr)
	if want := "No prepared images. Run 'warden image prepare --driver <driver>'.\n"; stdout != want {
		t.Errorf("image list printed %q, want %q", stdout, want)
	}

	stdout, stderr, code = e.run("", nil, "image", "verify", "--driver", "vz")
	wantExit(t, code, 0, stderr)
	if stdout != "" {
		t.Errorf("image verify of an empty cache printed %q", stdout)
	}

	stdout, stderr, code = e.run("", nil, "clean", "--driver", "vz")
	wantExit(t, code, 0, stderr)
	wantIn(t, "clean", stdout, "Nothing to clean.")

	stdout, stderr, code = e.run("", nil, "doctor", "--driver", "vz", "--build-link",
		"198.51.100.40/30")
	wantExit(t, code, 1, stderr)
	lines := strings.Split(stdout, "\n")
	// warden's own lines come first, its count of the host's certificates
	// among them.
	if len(lines) < 3 || !strings.HasPrefix(lines[0], "config: ") ||
		lines[1] != testHostRootsLine ||
		lines[2] != "build link 198.51.100.40/30 (--build-link)" ||
		strings.Contains(stdout, "relay resolvers") || strings.HasSuffix(stdout, "ok\n") {
		t.Errorf("doctor printed %q: want warden's own lines, the driver's build "+
			"link, and nothing after its platform check", stdout)
	}
	wantIn(t, "doctor's refusal", stderr, "[warden] driver vz: ")
	wantIn(t, "doctor's refusal", stderr, "To fix:")
}

// image verify with no --driver asks the drivers that are installed, here vz's
// alone: what the old copies linked into warden recorded is not read. It exits 1,
// with the count, when a recorded layer changed or is missing.
func TestE2EImageVerifyInstalled(t *testing.T) {
	e := newE2E(t)
	home, cache := filepath.Join(e.root, "home"), filepath.Join(e.root, "cache")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("LOCALAPPDATA", cache)
	record := func(c *driver.LayerCache, name string) string {
		t.Helper()
		layer := filepath.Join(e.root, name)
		if err := os.WriteFile(layer, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		sum, err := driver.HashFileSHA256(layer)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(c.Path), 0o700); err != nil {
			t.Fatal(err)
		}
		src := ledger.LayerSource{Kind: ledger.SourceLocal}
		if err := c.Record(layer, sum, "", src); err != nil {
			t.Fatal(err)
		}
		return layer
	}
	// The vz driver's cache is under the user's home on every system
	// (vz.DefaultCacheDir).
	vzCache := &driver.LayerCache{Path: filepath.Join(home, ".cache", "warden", "images",
		driver.LayerCacheFile)}
	record(qemu.LayerCache(), "qemu.img")
	record(firecracker.LayerCache(), "firecracker.img")
	kept, changed, gone := record(vzCache, "vz.img"), record(vzCache, "changed.img"),
		record(vzCache, "gone.img")
	verify := func(wantCode int, want ...string) string {
		t.Helper()
		stdout, stderr, code := e.run("", nil, "image", "verify")
		wantExit(t, code, wantCode, stderr)
		var got []string
		for _, line := range strings.Split(strings.TrimSpace(stdout), "\n") {
			got = append(got, strings.Join(strings.Fields(line), " "))
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("image verify reported %q, want %q", got, want)
		}
		return stderr
	}
	verify(0, "vz ok "+kept, "vz ok "+changed, "vz ok "+gone)
	if err := os.WriteFile(changed, []byte("other content"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	stderr := verify(1, "vz ok "+kept, "vz changed "+changed, "vz missing "+gone)
	wantIn(t, "image verify", stderr, "2 cached layer(s) changed or missing")
}

// A doctor request of a VM driver's binary carries [vm] dns, so that its
// doctor reports the resolvers a build would use.
func TestHostRequestCarriesVMDNS(t *testing.T) {
	inConfigFiles(t, "")
	cfg := &Config{Runtime: RuntimeConfig{Driver: "vz"}}
	cfg.VM.DNSAddrs = []netip.Addr{netip.MustParseAddr("10.20.0.53")}
	sd := linkedSel(cfg)
	req, err := hostRequest(cfg, sd, "doctor")
	if err != nil {
		t.Fatal(err)
	}
	vm, _ := req["vm"].(map[string]any)
	if dns, _ := vm["dns"].([]string); !slices.Equal(dns, []string{"10.20.0.53"}) {
		t.Errorf("the doctor request's vm is %v, want dns 10.20.0.53", vm)
	}
}
