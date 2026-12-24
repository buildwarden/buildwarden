package relaysource

import (
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
)

// fakeRelease is a Release of a manifest: the shapes and binaries it
// carries, each file stating a digest, and its manifest's digest. It records
// what a resolver asked of it, in order.
type fakeRelease struct {
	shapes   map[string][]string // shape -> architectures it is carried for
	binaries []string            // os/arch
	digest   string
	single   bool
	asked    []string
}

func (f *fakeRelease) Source() string     { return "https://mirror.example/relay/" }
func (f *fakeRelease) SingleBinary() bool { return f.single }

func (f *fakeRelease) Shape(s Shape, arch string) (ShapeEntry, bool) {
	f.asked = append(f.asked, string(s)+"@"+arch)
	if !slices.Contains(f.shapes[string(s)], arch) {
		return ShapeEntry{}, false
	}
	return ShapeEntry{Files: map[RelayRole]RelayFile{
		"image": {Path: "/rel/" + string(s), Stated: stated(string(s))},
	}}, true
}

func (f *fakeRelease) Binary(goos, goarch string) (RelayFile, bool) {
	p := goos + "/" + goarch
	f.asked = append(f.asked, "binary:"+p)
	if !slices.Contains(f.binaries, p) {
		return RelayFile{}, false
	}
	return RelayFile{Path: "/rel/relay_" + goos + "_" + goarch, Stated: stated(p)}, true
}

func (f *fakeRelease) Digest() (string, error) {
	f.asked = append(f.asked, "digest")
	return f.digest, nil
}

// stated is the digest the fake's manifest states for a file.
func stated(name string) string {
	s := sha256.Sum256([]byte(name))
	return hex.EncodeToString(s[:])
}

var compatible = []string{
	"oci-image/v1",
	"vm-image/v1",
	"binary:linux/native",
	"binary:linux/amd64",
	"binary:darwin/native",
}

// Entries the tests list, and the file of the arm64 binary.
const (
	oci      = "oci-image/v1"
	vm       = "vm-image/v1"
	linuxAmd = "binary:linux/amd64"
	relArm   = "/rel/relay_linux_arm64"
)

// The first entry available in the release is used, whatever the order of
// shapes and binary entries; native is resolved to the relay's architecture
// before it is tried, and a concrete architecture is kept.
func TestResolveOrder(t *testing.T) {
	rel := func() *fakeRelease {
		return &fakeRelease{
			shapes:   map[string][]string{"oci-image/v1": {"amd64", "arm64"}},
			binaries: []string{"linux/amd64", "linux/arm64"},
		}
	}
	for _, tc := range []struct {
		name    string
		entries []string
		arch    string
		want    string // the entry used
		file    string // its file's path
	}{
		{"a shape first", []string{oci, linuxNative}, "amd64", oci, "/rel/oci-image/v1"},
		{"a binary entry first", []string{linuxNative, oci}, "arm64", linuxNative, relArm},
		{"a missing shape, then the binary", []string{vm, linuxNative}, "arm64",
			linuxNative, relArm},
		{"a missing shape, then a shape", []string{vm, oci}, "arm64", oci,
			"/rel/oci-image/v1"},
		{"a concrete architecture on another host", []string{linuxAmd}, "arm64", linuxAmd,
			"/rel/relay_linux_amd64"},
		{"a missing platform, then the binary",
			[]string{"binary:darwin/native", linuxNative}, "arm64", linuxNative,
			relArm},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := Resolve(
				Preference{Entries: tc.entries, Where: "in warden.toml"},
				compatible,
				tc.arch,
				rel(),
				Check{Kind: CheckNone},
			)
			if err != nil {
				t.Fatal(err)
			}
			if r.Entry != tc.want || r.Origin != "https://mirror.example/relay/" {
				t.Errorf("resolved %+v, want %s", r, tc.want)
			}
			for role, f := range r.Files {
				if f.Path != tc.file || f.Want != "" || f.Stated == "" {
					t.Errorf("%s: %+v, want %s, stating, not wanting",
						role,
						f,
						tc.file,
					)
				}
			}
			if (r.Shape != "") != !strings.HasPrefix(tc.want, "binary:") {
				t.Errorf("shape %q for entry %s", r.Shape, tc.want)
			}
		})
	}
}

// native never matches a concrete architecture: binary:linux/amd64 is
// refused for a driver that declares only binary:linux/native, even on an
// amd64 host, and binary:linux/native is not the amd64 entry.
func TestResolveNativeIsNotConcrete(t *testing.T) {
	rel := &fakeRelease{binaries: []string{"linux/amd64"}}
	_, err := Resolve(
		Preference{Entries: []string{"binary:linux/amd64"}, Where: "in warden.toml"},
		[]string{"binary:linux/native"},
		"amd64",
		rel,
		Check{},
	)
	var fe *driver.FixableError
	if !errors.As(err, &fe) || !strings.Contains(fe.Msg, "binary:linux/native") ||
		len(rel.asked) != 0 {
		t.Errorf("a concrete entry against a native one: %v, asked %v", err, rel.asked)
	}
	r, err := Resolve(
		Preference{Entries: []string{"binary:linux/native"}, Where: "in warden.toml"},
		[]string{"binary:linux/native"},
		"amd64",
		rel,
		Check{},
	)
	if err != nil || r.Files[RelayBinary].Path != "/rel/relay_linux_amd64" {
		t.Errorf("native on amd64: %+v, %v", r, err)
	}
}

// When no entry is available the build fails with a FixableError naming the
// list, where it was set and the source, after asking for each entry once,
// and nothing else is tried: no implicit fallback (GLOBAL-10).
func TestResolveNoneAvailable(t *testing.T) {
	rel := &fakeRelease{binaries: []string{"linux/amd64"}}
	_, err := Resolve(
		Preference{
			Entries: []string{"vm-image/v1", "binary:darwin/native"},
			Where:   "in /etc/warden.toml",
		},
		compatible,
		"arm64",
		rel,
		Check{},
	)
	var fe *driver.FixableError
	want := "no entry of relay_shapes [vm-image/v1, binary:darwin/native] in " +
		"/etc/warden.toml is available in the release from " +
		"https://mirror.example/relay/ (the relay's architecture is arm64), " +
		"and nothing else is tried"
	if !errors.As(err, &fe) || fe.Msg != want {
		t.Errorf("no entry available: %v, want %q", err, want)
	}
	if !slices.Equal(rel.asked, []string{"vm-image/v1@arm64", "binary:darwin/arm64"}) {
		t.Errorf("asked %v", rel.asked)
	}
}

// A configured check that fails is the error, and no later entry is
// consulted: the fake records that nothing after the first entry was asked.
func TestResolveFailedCheckStops(t *testing.T) {
	rel := &fakeRelease{shapes: map[string][]string{"oci-image/v1": {"amd64"}},
		binaries: []string{"linux/amd64"}, digest: strings.Repeat("a", 64)}
	c, err := ParseCheck("sha256:"+strings.Repeat("b", 64), "in warden.toml")
	if err != nil {
		t.Fatal(err)
	}
	_, err = Resolve(
		Preference{
			Entries: []string{"oci-image/v1", "binary:linux/native"},
			Where:   "in warden.toml",
		},
		compatible,
		"amd64",
		rel,
		c,
	)
	var fe *driver.FixableError
	if !errors.As(err, &fe) ||
		!strings.Contains(
			fe.Msg,
			"relay_verify = sha256:"+strings.Repeat("b", 64)+" in warden.toml",
		) ||
		!strings.Contains(fe.Msg, "https://mirror.example/relay/") ||
		!strings.Contains(fe.Msg, "manifest") {
		t.Errorf("a failing check: %v", err)
	}
	if !slices.Equal(rel.asked, []string{"oci-image/v1@amd64", "digest"}) {
		t.Errorf("after the failed check the resolver asked %v", rel.asked)
	}
}

// A check sets Want only when configured: an unset relay_verify, the zero
// Check, which is not parsed, and none set nothing; manifest sets each
// file's Want from its stated digest; sha256 compares the manifest's digest
// first and then works as manifest.
func TestCheckApply(t *testing.T) {
	digest := strings.Repeat("c", 64)
	for _, tc := range []struct {
		value string // "" for an unset relay_verify
		want  string // the binary's Want, or "" for none
	}{
		{"", ""},
		{"none", ""},
		{"manifest", stated("linux/amd64")},
		{"sha256:" + digest, stated("linux/amd64")},
	} {
		rel := &fakeRelease{binaries: []string{"linux/amd64"}, digest: digest}
		var c Check
		if tc.value != "" {
			var err error
			if c, err = ParseCheck(tc.value, "in warden.toml"); err != nil {
				t.Fatal(err)
			}
		}
		r, err := Resolve(
			Preference{
				Entries: []string{"binary:linux/native"},
				Where:   "in warden.toml",
			},
			compatible,
			"amd64",
			rel,
			c,
		)
		if err != nil {
			t.Fatalf("%q: %v", tc.value, err)
		}
		if got := r.Files[RelayBinary].Want; got != tc.want {
			t.Errorf("%q: Want %q, want %q", tc.value, got, tc.want)
		}
		if (tc.want != "") != (r.CheckedBy != "") {
			t.Errorf("%q: CheckedBy %q", tc.value, r.CheckedBy)
		}
	}
}

// relay_verify is none, manifest or sha256:<64 lowercase hex>; anything
// else, the empty value included, is a FixableError naming the value and
// where it was set (DRV-C14, GLOBAL-10).
func TestParseCheck(t *testing.T) {
	hex64 := strings.Repeat("0a", 32)
	for value, want := range map[string]Check{
		"none": {Kind: CheckNone},
		"manifest": {Kind: CheckManifest,
			Asked: "relay_verify = manifest in w.toml"},
		"sha256:" + hex64: {Kind: CheckSHA256, Digest: hex64,
			Asked: "relay_verify = sha256:" + hex64 + " in w.toml"},
	} {
		got, err := ParseCheck(value, "in w.toml")
		if err != nil || got != want {
			t.Errorf("ParseCheck(%q) = %+v, %v; want %+v", value, got, err, want)
		}
	}
	for _, bad := range []string{"", "None", "manifests", "sha256:",
		"sha256:" + strings.ToUpper(hex64), "sha256:" + hex64[:62],
		"sha512:" + hex64 + hex64, "signature"} {
		_, err := ParseCheck(bad, "in w.toml")
		var fe *driver.FixableError
		if !errors.As(err, &fe) || !strings.Contains(fe.Msg, bad) ||
			!strings.Contains(fe.Msg, "in w.toml") {
			t.Errorf("ParseCheck(%q) = %v, want a FixableError naming it", bad, err)
		}
	}
}

// Minimal executable headers of each format, for the platform a single
// binary's header states.
func elfHeader(machine uint16) []byte {
	return elfHeaderFor(machine, elf.ELFOSABI_NONE)
}

// elfHeaderFor is an ELF header whose EI_OSABI is osabi.
func elfHeaderFor(machine uint16, osabi elf.OSABI) []byte {
	h := make([]byte, 64)
	copy(h, "\x7fELF")
	h[4], h[5], h[6] = 2, 1, 1 // 64-bit, little-endian, version 1
	h[7] = byte(osabi)
	binary.LittleEndian.PutUint16(h[16:], 2)
	binary.LittleEndian.PutUint16(h[18:], machine)
	binary.LittleEndian.PutUint32(h[20:], 1)
	binary.LittleEndian.PutUint16(h[52:], 64)
	return h
}

func machoHeader(cpu uint32) []byte {
	h := make([]byte, 32)
	binary.LittleEndian.PutUint32(h[0:], 0xfeedfacf)
	binary.LittleEndian.PutUint32(h[4:], cpu)
	binary.LittleEndian.PutUint32(h[12:], 2) // an executable
	return h
}

func peHeader(machine uint16) []byte {
	h := make([]byte, 0x40+4+20+512) // with room for what the reader reads past the header
	copy(h, "MZ")
	binary.LittleEndian.PutUint32(h[0x3c:], 0x40)
	copy(h[0x40:], "PE\x00\x00")
	binary.LittleEndian.PutUint16(h[0x44:], machine)
	return h
}

// A single-binary source's platform is what its executable's header states,
// never its name; a header that cannot be read is a FixableError naming the
// file and the source.
func TestSingleBinary(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		header       []byte
		goos, goarch string
	}{
		{elfHeader(62), "linux", "amd64"},
		{elfHeader(183), "linux", "arm64"},
		{elfHeaderFor(62, elf.ELFOSABI_LINUX), "linux", "amd64"},
		{machoHeader(0x01000007), "darwin", "amd64"},
		{machoHeader(0x0100000c), "darwin", "arm64"},
		{peHeader(0x8664), "windows", "amd64"},
		{peHeader(0xaa64), "windows", "arm64"},
	} {
		// The name says another platform: it is never read for one.
		path := filepath.Join(dir, "relay_plan9_386_"+tc.goos+tc.goarch)
		write(t, path, string(tc.header))
		rel, err := SingleBinary(path, "/opt/relay")
		if err != nil {
			t.Fatalf("%s/%s: %v", tc.goos, tc.goarch, err)
		}
		if f, ok := rel.Binary(tc.goos, tc.goarch); !ok || f.Path != path ||
			!rel.SingleBinary() {
			t.Errorf("%s/%s: not carried", tc.goos, tc.goarch)
		}
		if _, ok := rel.Binary("plan9", "386"); ok {
			t.Errorf(
				"%s/%s: carried for the platform its name says",
				tc.goos,
				tc.goarch,
			)
		}
	}
	// A script has no executable header, and a FreeBSD ELF file's states
	// an operating system that is not Linux (FORM-21).
	for name, body := range map[string][]byte{
		"relay_linux_amd64": []byte("#!/bin/sh\necho relay\n"),
		"relay_linux_arm64": elfHeaderFor(62, elf.ELFOSABI_FREEBSD),
	} {
		bad := filepath.Join(dir, name)
		write(t, bad, string(body))
		_, err := SingleBinary(bad, "/opt/relay")
		var fe *driver.FixableError
		if !errors.As(err, &fe) || !strings.Contains(fe.Msg, bad) ||
			!strings.Contains(fe.Msg, "/opt/relay") {
			t.Errorf("an unreadable header in %s: %v", name, err)
		}
	}
}

// For a single-binary source, manifest is refused, naming the source, since
// there is no manifest to check against; and sha256: checks the binary
// itself.
func TestSingleBinaryChecks(t *testing.T) {
	var fe *driver.FixableError
	path := filepath.Join(t.TempDir(), "relay")
	write(t, path, string(elfHeader(62)))
	sum := sha256.Sum256(elfHeader(62))
	digest := hex.EncodeToString(sum[:])
	pref := Preference{Entries: []string{"binary:linux/native"}, Where: "in w.toml"}
	rel, err := SingleBinary(path, "/opt/relay")
	if err != nil {
		t.Fatal(err)
	}
	m, _ := ParseCheck("manifest", "in w.toml")
	if _, err := Resolve(pref, compatible, "amd64", rel, m); !errors.As(err, &fe) ||
		!strings.Contains(
			fe.Msg,
			"/opt/relay",
		) || !strings.Contains(fe.Msg, "no manifest") {
		t.Errorf("manifest for a single binary: %v", err)
	}
	s, _ := ParseCheck("sha256:"+digest, "in w.toml")
	r, err := Resolve(pref, compatible, "amd64", rel, s)
	if err != nil || r.Files[RelayBinary].Want != digest {
		t.Fatalf("sha256 of the binary: %+v, %v", r, err)
	}
	if err := r.Verify(); err != nil {
		t.Errorf("the binary its digest names: %v", err)
	}
	other, _ := ParseCheck("sha256:"+strings.Repeat("d", 64), "in w.toml")
	if _, err := Resolve(pref, compatible, "amd64", rel, other); !errors.As(err, &fe) ||
		!strings.Contains(fe.Msg, "binary") || !strings.Contains(fe.Msg, digest) {
		t.Errorf("another digest for the binary: %v", err)
	}
}
