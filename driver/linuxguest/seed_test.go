package linuxguest

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver/buildlink"
)

// TestSeedGolden pins the seed's text files, with qemu's poweroff tail and
// the default build link, to golden bytes (TEST-04).
func TestSeedGolden(t *testing.T) {
	dir := t.TempDir()
	seed, err := SeedFrom(dir, []byte("io"), PowerOff, buildlink.Default())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"meta-data", "network-config", "user-data"} {
		got, _ := os.ReadFile(filepath.Join(seed, name))
		want, err := os.ReadFile(filepath.Join("testdata", "seed", name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s differs from the golden fixture:\n%s", name, got)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(seed, "warden-io")); string(b) != "io" {
		t.Errorf("warden-io = %q", b)
	}
}

// The seed made from bytes is the one made from the file the lookup finds:
// the same files, each with the same content and mode, and warden-io 0755
// though the file found is not.
func TestSeedFromEqualsSeed(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	found := filepath.Join(filepath.Dir(exe), "warden-io-linux-riscv64")
	if err := os.WriteFile(found, []byte("io"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(found) })
	link := buildlink.Default()
	fromFile, err := Seed(t.TempDir(), "riscv64", PowerOff, link)
	if err != nil {
		t.Fatal(err)
	}
	fromBytes, err := SeedFrom(t.TempDir(), []byte("io"), PowerOff, link)
	if err != nil {
		t.Fatal(err)
	}
	read := func(dir string) map[string]string {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		files := map[string]string{}
		for _, e := range entries {
			b, err := os.ReadFile(filepath.Join(dir, e.Name()))
			fi, statErr := e.Info()
			if err != nil || statErr != nil {
				t.Fatal(err, statErr)
			}
			files[e.Name()] = fi.Mode().String() + " " + string(b)
		}
		return files
	}
	a, b := read(fromFile), read(fromBytes)
	if len(a) != 4 || !maps.Equal(a, b) {
		t.Errorf("from the file: %v\nfrom bytes: %v", a, b)
	}
	if runtime.GOOS != "windows" && b["warden-io"] != "-rwxr-xr-x io" {
		t.Errorf("warden-io = %q", b["warden-io"])
	}
}

// TestSeedConfiguredLink renders the seed for a configured link: every
// address follows it and none of the default's remains.
func TestSeedConfiguredLink(t *testing.T) {
	link, err := buildlink.Parse("100.126.255.252/30")
	if err != nil {
		t.Fatal(err)
	}
	nc, ud := networkConfig(link), userData(PowerOff, link)
	for _, want := range []string{"- 100.126.255.254/30", "gateway4: 100.126.255.253",
		"        - 100.126.255.253"} {
		if !strings.Contains(nc, want) {
			t.Errorf("network-config lacks %q:\n%s", want, nc)
		}
	}
	if !strings.Contains(ud, "initialize --gateway=100.126.255.253\n") {
		t.Errorf("user-data:\n%s", ud)
	}
	if strings.Contains(nc+ud, "100.127.255.") {
		t.Errorf("the default link leaked into a configured seed:\n%s%s", nc, ud)
	}
}

func TestUserDataTail(t *testing.T) {
	for _, last := range []string{PowerOff, Reboot} {
		ud := userData(last, buildlink.Default())
		if !strings.HasSuffix(ud, "  - "+last+"\n") {
			t.Errorf("user-data does not end with %q:\n%s", last, ud)
		}
	}
}

func TestCloudImageURL(t *testing.T) {
	for ref, want := range map[string]string{
		"ubuntu:24.04":    "noble-server-cloudimg-",
		"ubuntu":          "noble-server-cloudimg-",
		"debian:bookworm": "debian-12-generic-",
		"alpine:3.21":     "generic_alpine-3.21.0-",
		"fedora:40":       "",
	} {
		got := cloudImageURL(ref)
		if (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("cloudImageURL(%q) = %q, want it to contain %q", ref, got, want)
		}
	}
}

func TestBuiltinISOHasVolumeAndFiles(t *testing.T) {
	iso := buildISO9660([]fileEntry{{name: "user-data", data: []byte("hello")}}, "CIDATA")
	if len(iso)%2048 != 0 {
		t.Fatalf("ISO size %d is not a whole number of sectors", len(iso))
	}
	pvd := iso[16*2048:]
	if pvd[0] != 1 || string(pvd[1:6]) != "CD001" {
		t.Fatal("no primary volume descriptor at sector 16")
	}
	if !bytes.HasPrefix(pvd[40:], []byte("CIDATA")) {
		t.Fatalf("volume id = %q", pvd[40:72])
	}
	if !bytes.Contains(iso, []byte("hello")) {
		t.Fatal("file data missing")
	}
}
