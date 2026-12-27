// Package relaysource names the relay a driver runs for a build: the shape or
// the binary entry it runs, the roles of its files, and what the operator
// configured to be checked of them. It is a kit library and not part of the
// driver contract: a driver from outside finds the project's relay however
// it likes, and warden never sees one.
//
// Its vocabulary is seam 8's, relay-release-forms/v1.md in
// buildwarden/buildwarden-specs: a release always carries the relay's native
// binary for each platform it supports, named by a binary entry
// binary:<os>/<arch>, and may carry shapes, prebuilt environments for it,
// each <name>/v<N> and specified by its own document. Get gets a relay from
// such a release. No driver of this repository calls it yet: each adopts it
// in its own M6 item, and until then finds its Go relay with Bundled, Path or
// Image. The roles other than binary are those relays' own, provisional, and
// may change with that adoption.
//
// Nothing here is a trust root. A digest a release states is information
// about it; a file is checked only against a digest the operator's
// configuration asked for (relay_verify), and with none configured nothing is
// hashed (GLOBAL-12).
package relaysource

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/buildwarden/buildwarden/driver"
)

// RelayRole names a file's part in a relay.
type RelayRole string

// The roles of a relay's files.
const (
	// RelayBinary is the relay's native binary, seam 8's one role: run as
	// it is in host mode, or put in an environment a driver builds around
	// it (in a VM's initramfs at /sbin/relay, say).
	RelayBinary RelayRole = "binary"
	// RelayKernel, RelayInitramfs and RelayDisk are the VM drivers' roles
	// for their existing relay VMs: a kernel and an initramfs, or one boot
	// disk. They are provisional, the VM drivers' own and not seam 8's,
	// until their M6 items write their recipes or adopt a shape's roles.
	RelayKernel    RelayRole = "kernel"
	RelayInitramfs RelayRole = "initramfs"
	RelayDisk      RelayRole = "disk"
)

// Relay is the relay one build runs, resolved to local files or an image.
type Relay struct {
	// Shape is the shape it runs, or a driver's provisional name for a
	// relay that is no shape of seam 8 (the container driver's Go relay
	// image). Empty for a binary entry, which Entry names.
	Shape Shape
	// Entry is the entry of the preference list the relay was resolved
	// from (relay_shapes), as it was listed, or empty when it was not
	// resolved from one.
	Entry string
	// CheckedBy is the configuration that asked for the files' digests to
	// be checked, such as "relay_verify = manifest in warden.toml", which
	// Verify names; empty when no check was configured.
	CheckedBy string
	// Version is the release it comes from, as its manifest states it,
	// "dev" for a source-tree build, or "" when unknown (an override, a
	// single binary).
	Version string
	// ManifestDigest is the SHA-256 digest of the release's manifest, or
	// empty for a relay with none. A driver that keeps something it built
	// from the relay's files keys it by this and the source (DRV-77).
	ManifestDigest string
	// MemoryMiB is the least memory, in mebibytes, the release states its
	// entry runs in (memory_mib), or 0 when it states none. Get sets it,
	// and CheckVMSize sizes the relay's virtual machine by it.
	MemoryMiB int
	// Origin says where it came from, for messages: "bundled", "source
	// tree", or the option or variable that named it.
	Origin string
	// Image is the reference to run, for a relay published as an image.
	Image string
	// Files are the relay's files by role.
	Files map[RelayRole]RelayFile
}

// RelayFile is one file of a relay.
type RelayFile struct {
	// Name is the file's name in the release's manifest, for messages, or
	// empty when it has none.
	Name string
	// Path is where it is on this host. A file of a release has none before
	// Get has put it there.
	Path string
	// Size is its length in bytes as the manifest states it, with Stated:
	// information, which a configured check compares too.
	Size int64
	// Stated is the SHA-256 digest the release's source states for the
	// file, or "" when it states none. It is information about the
	// release: Verify never reads it, and only a configured check copies it
	// into Want (Check.Apply).
	Stated string
	// Want is the SHA-256 digest a configured check expects of the file
	// (relay_verify), or "" when no check asked for one. Verify checks
	// every file that has one, and no other.
	Want string
}

// label is the file as a message names it.
func (f RelayFile) label() string {
	if f.Name == "" {
		return f.Path
	}
	return driver.EscapeOutside(f.Name)
}

// Verify hashes each file that has a Want, the digest a configured check
// expects, and refuses a mismatch with a FixableError naming the file, its
// origin and the configuration that asked. A file without a Want is not
// read: with no check configured, nothing is hashed (GLOBAL-12).
func (r *Relay) Verify() error {
	roles := make([]string, 0, len(r.Files))
	for role := range r.Files {
		roles = append(roles, string(role))
	}
	sort.Strings(roles)
	for _, role := range roles {
		f := r.Files[RelayRole(role)]
		if f.Want == "" {
			continue
		}
		got, size, err := fileSHA256(f.Path)
		if err != nil {
			return fmt.Errorf("verifying the relay's %s %s: %w", role, f.Path, err)
		}
		if f.Stated != "" && size != f.Size {
			return driver.Fixable(
				"check the source the file came from, or change "+
					"the check that asked for it",
				"the relay's %s %s (from %s) is %d bytes long, "+
					"not the %d that %s expects",
				role, f.label(), r.Origin, size, f.Size, r.checkedBy())
		}
		if !strings.EqualFold(got, f.Want) {
			return driver.Fixable(
				"check the source the file came from, or change "+
					"the check that asked for it",
				"the relay's %s %s (from %s) has SHA-256 %s, "+
					"not the %s that %s expects",
				role,
				f.label(),
				r.Origin,
				got,
				f.Want,
				r.checkedBy(),
			)
		}
	}
	return nil
}

// checkedBy is the configuration that asked for the check, for a message.
func (r *Relay) checkedBy() string {
	if r.CheckedBy == "" {
		return "the configured check"
	}
	return r.CheckedBy
}

func fileSHA256(path string) (digest string, size int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	if size, err = io.Copy(h, f); err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), size, nil
}

// RelaySource resolves the relay for a build.
type RelaySource interface {
	Relay(ctx context.Context) (*Relay, error)
}

// ErrNotFound is what Bundled's Relay wraps when neither place has every
// file; the driver adds its own fix.
var ErrNotFound = errors.New("relay files not found")

// GoBuild is a cmd/ package to find beside the running binary, or to build
// from the source tree, for an OS and architecture (driver.GuestBinary).
type GoBuild struct {
	Package, GOOS, GOARCH string
}

// File is one bundled file: its release name beside the binary and its path
// in the source tree (slash-separated, from the module root), or a cmd/
// package to build.
type File struct {
	Role            RelayRole
	Release, Source string
	Build           *GoBuild
}

// Bundled finds a relay's files beside the running binary, else in the
// source tree, all from one place, and builds or finds a Build file as
// driver.GuestBinary does. Relay returns an error wrapping ErrNotFound when
// neither place has every file.
//
// It serves the frozen copies of the drivers in this repository and goes with
// them. It is not for a driver in its own repository, which embeds its guest
// files and takes its relay with Get.
func Bundled(shape Shape, files ...File) RelaySource {
	return bundled{shape: shape, files: files}
}

type bundled struct {
	shape Shape
	files []File
}

// The two places Bundled looks in; tests replace them.
var (
	executable = os.Executable
	moduleRoot = driver.ModuleRoot
)

// place is where Bundled looks for the files: beside the running binary, or
// in the source tree.
type place struct {
	origin string
	at     func(File) string
}

func (b bundled) Relay(context.Context) (*Relay, error) {
	var places []place
	if exe, err := executable(); err == nil {
		dir := filepath.Dir(exe)
		places = append(places, place{"bundled",
			func(f File) string { return filepath.Join(dir, f.Release) }})
	}
	if root, err := moduleRoot(); err == nil {
		places = append(places, place{"source tree", func(f File) string {
			return filepath.Join(root, filepath.FromSlash(f.Source))
		}})
	}
	for _, p := range places {
		if r, ok := b.findIn(p); ok {
			return r, b.build(r)
		}
	}
	return nil, fmt.Errorf("%w: %s", ErrNotFound, b.names())
}

// findIn is the relay with every file that is not built found at p, or
// false when one is missing there.
func (b bundled) findIn(p place) (*Relay, bool) {
	r := &Relay{Shape: b.shape, Origin: p.origin, Files: map[RelayRole]RelayFile{}}
	if p.origin == "source tree" {
		r.Version = "dev"
	}
	for _, f := range b.files {
		if f.Build != nil {
			continue
		}
		path := p.at(f)
		if _, err := os.Stat(path); err != nil {
			return nil, false
		}
		r.Files[f.Role] = RelayFile{Path: path}
	}
	return r, true
}

// build adds the files built from a cmd/ package.
func (b bundled) build(r *Relay) error {
	for _, f := range b.files {
		if f.Build == nil {
			continue
		}
		path, err := driver.GuestBinary(f.Build.Package, f.Build.GOOS, f.Build.GOARCH)
		if err != nil {
			return err
		}
		r.Files[f.Role] = RelayFile{Path: path}
	}
	return nil
}

func (b bundled) names() string {
	var names []string
	for _, f := range b.files {
		if f.Build == nil {
			names = append(names, f.Release)
		}
	}
	return strings.Join(names, ", ")
}

// Path is a relay file the user named: used as given, never looked up
// elsewhere. origin is the option or variable that named it.
func Path(shape Shape, role RelayRole, path, origin string) RelaySource {
	return pathSource{shape: shape, role: role, path: path, origin: origin}
}

type pathSource struct {
	shape  Shape
	role   RelayRole
	path   string
	origin string
}

func (p pathSource) Relay(context.Context) (*Relay, error) {
	if _, err := os.Stat(p.path); err != nil {
		return nil, driver.Fixable("name an existing file, or remove "+p.origin,
			"the relay %s %s named by %s: %v", p.role, p.path, p.origin, err)
	}
	return &Relay{Shape: p.shape, Origin: p.origin,
		Files: map[RelayRole]RelayFile{p.role: {Path: p.path}}}, nil
}

// Image is an OCI image reference the user named, of the shape given,
// pulled as given.
func Image(shape Shape, ref, origin string) RelaySource {
	return imageSource{shape: shape, ref: ref, origin: origin}
}

type imageSource struct {
	shape       Shape
	ref, origin string
}

func (i imageSource) Relay(context.Context) (*Relay, error) {
	return &Relay{Shape: i.shape, Origin: i.origin, Image: i.ref}, nil
}
