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
// such a release. The roles other than binary are the drivers' own.
//
// Nothing here is a trust root. A digest a release states is information
// about it; a file is checked only against a digest the operator's
// configuration asked for (relay_verify), and with none configured nothing is
// hashed (GLOBAL-12).
package relaysource

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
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
	// for a relay VM: a kernel and an initramfs, or one boot disk. They are
	// the VM drivers' own and not seam 8's.
	RelayKernel    RelayRole = "kernel"
	RelayInitramfs RelayRole = "initramfs"
	RelayDisk      RelayRole = "disk"
)

// Relay is the relay one build runs, resolved to local files or an image.
type Relay struct {
	// Shape is the shape it runs. Empty for a binary entry, which Entry names.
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
	// or "" when unknown (an override, a single binary).
	Version string
	// ManifestDigest is the SHA-256 digest of the release's manifest, or
	// empty for a relay with none. A driver that keeps something it built
	// from the relay's files keys it by this and the source (DRV-77).
	ManifestDigest string
	// MemoryMiB is the least memory, in mebibytes, the release states its
	// entry runs in (memory_mib), or 0 when it states none. Get sets it,
	// and CheckVMSize sizes the relay's virtual machine by it.
	MemoryMiB int
	// Origin says where it came from, for messages: the release's source, or
	// the option or variable that named it.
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
