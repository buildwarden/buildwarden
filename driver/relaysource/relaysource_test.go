package relaysource

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
)

// bundledPlaces makes the running binary's directory and the source tree two
// directories of the test's, each holding the files named.
func bundledPlaces(t *testing.T, beside, tree []string) (exeDir, root string) {
	t.Helper()
	exeDir, root = t.TempDir(), t.TempDir()
	for _, f := range beside {
		write(t, filepath.Join(exeDir, f), f)
	}
	for _, f := range tree {
		write(t, filepath.Join(root, filepath.FromSlash(f)), f)
	}
	oldExe, oldRoot := executable, moduleRoot
	executable = func() (string, error) {
		return filepath.Join(exeDir, "warden-driver-x"), nil
	}
	moduleRoot = func() (string, error) { return root, nil }
	t.Cleanup(func() { executable, moduleRoot = oldExe, oldRoot })
	return exeDir, root
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// linuxNative is the binary entry of a Linux relay on this host's
// architecture.
const linuxNative = "binary:linux/native"

// testVM is a provisional shape of the test's own, of the VM drivers' kind:
// a kernel and an initramfs.
const testVM Shape = "test-vm/v1"

var applianceFiles = []File{
	{Role: RelayKernel, Release: "relay-vm-vmlinuz", Source: "out/vmlinuz"},
	{Role: RelayInitramfs, Release: "relay-vm-initramfs.cpio.gz", Source: "out/initramfs"},
}

// Bundled takes every file from one place, beside the binary first, and
// never mixes the two: a place that lacks one file is passed over whole
// (GLOBAL-11).
func TestBundledOnePlace(t *testing.T) {
	both := []string{"relay-vm-vmlinuz", "relay-vm-initramfs.cpio.gz"}
	tree := []string{"out/vmlinuz", "out/initramfs"}
	for _, tc := range []struct {
		name         string
		beside, tree []string
		want         string // the origin, or "" for not found
	}{
		{"beside the binary", both, tree, "bundled"},
		{"the source tree", nil, tree, "source tree"},
		{"one file beside, both in the tree", both[:1], tree, "source tree"},
		{"one in each place", both[:1], tree[1:], ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exeDir, root := bundledPlaces(t, tc.beside, tc.tree)
			src := Bundled(testVM, applianceFiles...)
			r, err := src.Relay(context.Background())
			if tc.want == "" {
				if !errors.Is(err, ErrNotFound) {
					t.Fatalf("Relay = %+v, %v; want ErrNotFound", r, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			dir := exeDir
			if tc.want == "source tree" {
				dir = root
			}
			if r.Origin != tc.want || r.Shape != testVM {
				t.Errorf("relay %+v, want from %s", r, tc.want)
			}
			for role, f := range r.Files {
				in := filepath.Dir(f.Path)
				if in != dir && filepath.Dir(in) != dir {
					t.Errorf("%s from %s, not from %s", role, f.Path, dir)
				}
			}
		})
	}
}

// A file the user named is used as given, and never looked for elsewhere: a
// path that does not exist is the error, with the bundled files present
// (GLOBAL-10).
func TestPathIsUsedExclusively(t *testing.T) {
	bundledPlaces(t, []string{"relay-boot.vhdx"}, nil)
	named := filepath.Join(t.TempDir(), "mine.vhdx")
	write(t, named, "disk")
	r, err := Path(testVM, RelayDisk, named, "WARDEN_RELAY_BOOT_VHDX").Relay(
		context.Background())
	if err != nil || r.Files[RelayDisk].Path != named || r.Origin != "WARDEN_RELAY_BOOT_VHDX" {
		t.Fatalf("Relay = %+v, %v", r, err)
	}
	_, err = Path(testVM, RelayDisk, named+".gone", "WARDEN_RELAY_BOOT_VHDX").Relay(
		context.Background())
	var fe *driver.FixableError
	if !errors.As(err, &fe) {
		t.Errorf("a named file that does not exist: %v, want a FixableError", err)
	}
}

// An image the user named is the relay's image, as given, of the shape given.
func TestImage(t *testing.T) {
	r, err := Image(
		"oci-test/v1",
		"registry.example/relay:v1",
		"WARDEN_IMAGE",
	).Relay(context.Background())
	if err != nil || r.Shape != "oci-test/v1" || r.Image != "registry.example/relay:v1" ||
		r.Origin != "WARDEN_IMAGE" || len(r.Files) != 0 {
		t.Errorf("Relay = %+v, %v", r, err)
	}
}

// Verify passes a file whose digest matches the one a configured check
// expects, and refuses one that does not with the file, its origin and the
// configuration that asked named, and no "published" file: the digest is the
// operator's check's, not a producer's (GLOBAL-12).
func TestVerify(t *testing.T) {
	path := filepath.Join(t.TempDir(), "relay")
	write(t, path, "the relay")
	sum := sha256.Sum256([]byte("the relay"))
	good := hex.EncodeToString(sum[:])
	asked := "relay_verify = manifest in /etc/warden.toml"
	r := &Relay{
		Entry:     "binary:linux/native",
		Origin:    "https://mirror.example/relay/",
		CheckedBy: asked,
		Files: map[RelayRole]RelayFile{RelayBinary: {Path: path, Want: good},
			RelayKernel: {Path: filepath.Join(t.TempDir(), "absent")}},
	}
	if err := r.Verify(); err != nil {
		t.Errorf("a matching digest: %v", err)
	}
	r.Files[RelayBinary] = RelayFile{Path: path, Want: "00" + good[2:]}
	err := r.Verify()
	var fe *driver.FixableError
	if !errors.As(err, &fe) ||
		!containsAll(
			fe.Msg,
			path,
			"https://mirror.example/relay/",
			good,
			"00"+good[2:],
			asked,
		) ||
		strings.Contains(fe.Msg, "published") {
		t.Errorf("a mismatching digest: %v, want a FixableError naming the file, "+
			"its origin, its digest, the one expected and the configuration "+
			"that asked", err)
	}
}

// A release whose files state digests, with no check configured, is used
// without hashing anything: Verify reads no file that has no Want, so paths
// that would fail if read pass (GLOBAL-12, relay_verify unset is none).
func TestVerifyNothingUnconfigured(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone")
	r := &Relay{
		Entry:  "binary:linux/amd64",
		Origin: "a release",
		Files: map[RelayRole]RelayFile{
			RelayBinary: {Path: gone + "/relay", Stated: strings.Repeat("a", 64)},
			RelayKernel: {Path: gone + "/vmlinuz", Stated: strings.Repeat("b", 64)},
		},
	}
	if err := r.Verify(); err != nil {
		t.Errorf("no check configured, yet Verify read a file: %v", err)
	}
}

// Binary entries parse and print as binary:<os>/<arch>, and native resolves
// to the architecture given while a concrete one is kept.
func TestBinaryEntry(t *testing.T) {
	for _, s := range []string{linuxNative, "binary:darwin/native", "binary:linux/amd64",
		"binary:windows/arm64"} {
		e, err := ParseBinaryEntry(s)
		if err != nil {
			t.Fatalf("%s: %v", s, err)
		}
		if e.String() != s {
			t.Errorf("%s printed as %s", s, e)
		}
		en, err := ParseEntry(s)
		if err != nil || en.Binary == nil || *en.Binary != e || en.Shape != "" ||
			en.Text != s {
			t.Errorf("ParseEntry(%s) = %+v, %v", s, en, err)
		}
	}
	native := BinaryEntry{OS: "linux", Arch: Native}
	if got := native.Resolve("arm64"); got != (BinaryEntry{OS: "linux", Arch: "arm64"}) {
		t.Errorf("native resolved to %v", got)
	}
	amd := BinaryEntry{OS: "linux", Arch: "amd64"}
	if got := amd.Resolve("arm64"); got != amd {
		t.Errorf("a concrete architecture resolved to %v", got)
	}
	if en, err := ParseEntry("oci-image/v1"); err != nil || en.Shape != "oci-image/v1" ||
		en.Binary != nil {
		t.Errorf("a shape: %+v, %v", en, err)
	}
}

// A bad operating system, architecture or form is refused, naming it.
func TestEntryRefusals(t *testing.T) {
	for s, want := range map[string]string{
		"binary:beos/amd64":    `operating system "beos"`,
		"binary:linux/x86_64":  `architecture "x86_64"`,
		"binary:linux/386":     `architecture "386"`,
		"binary:linux":         "not a binary entry",
		"binary:":              "not a binary entry",
		"self-built":           "neither a shape's name",
		"oci-image":            "neither a shape's name",
		"oci-image/v0":         "neither a shape's name",
		"OCI-image/v1":         "neither a shape's name",
		"go-relay-oci":         "neither a shape's name",
		"binary:Linux/amd64":   `operating system "Linux"`,
		"binary:linux/native/": `architecture "native/"`,
	} {
		_, err := ParseEntry(s)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseEntry(%q) = %v, want an error containing %q", s, err, want)
		}
	}
}

// A preference list is accepted only when each entry is literally one of the
// compatible entries, so native and a concrete architecture never match, and
// none repeats (DRV-C13); compatible entries are each a shape or a binary
// entry, none repeated (DRV-71).
func TestPreferenceAndCompatible(t *testing.T) {
	compatible := []string{"conformance-shape/v1", linuxNative}
	if err := CheckCompatible(compatible); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]string{{linuxNative, linuxNative}, {"self-built"}} {
		if err := CheckCompatible(bad); err == nil {
			t.Errorf("CheckCompatible(%q) passed", bad)
		}
	}
	for _, ok := range [][]string{nil, {linuxNative}, {"conformance-shape/v1", linuxNative}} {
		if err := CheckPreference(ok, compatible); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, tc := range []struct {
		list []string
		want string
	}{
		{[]string{"binary:linux/amd64"}, `"binary:linux/amd64" is not one of the ` +
			`driver's compatible entries (conformance-shape/v1, binary:linux/native)`},
		{[]string{"other/v1"}, "is not one of the driver's compatible entries"},
		{[]string{linuxNative, linuxNative}, `"binary:linux/native" is given twice`},
	} {
		if err := CheckPreference(tc.list, compatible); err == nil ||
			!strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: %v, want %q", tc.list, err, tc.want)
		}
	}
	if err := CheckPreference([]string{"binary:linux/native"}, nil); err == nil ||
		!strings.Contains(err.Error(), "(none)") {
		t.Errorf("no compatible entries: %v", err)
	}
}

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			return false
		}
	}
	return true
}
