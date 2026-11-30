package relaysource

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Shape names a relay shape, a prebuilt environment for the relay specified
// by its own document under seam 8: <name>/v<N>, as the ledger names the
// types of environments. The set is open; version 1 of seam 8 defines none.
type Shape string

// shapeName is a shape's form: lowercase letters, digits and hyphens, a
// slash, v and a decimal number with no leading zero.
var shapeName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*/v[1-9][0-9]*$`)

// ParseShape parses a shape's name, refusing one that is not <name>/v<N>.
func ParseShape(s string) (Shape, error) {
	if !shapeName.MatchString(s) {
		return "", fmt.Errorf("%q is not a shape's name, <name>/v<N>", s)
	}
	return Shape(s), nil
}

// Native is the architecture of a binary entry that stands for the
// architecture of the machine whose processor executes the relay binary,
// which the driver resolves before it tries the entries.
const Native = "native"

// binaryPrefix starts every binary entry; seam 8 reserves the names, and no
// shape takes one.
const binaryPrefix = "binary:"

// BinaryArchs are the architectures a binary entry names.
var BinaryArchs = []string{"amd64", "arm64", Native}

// BinaryOSes are Go's names for the operating systems a binary entry names.
var BinaryOSes = []string{"aix", "android", "darwin", "dragonfly", "freebsd", "hurd",
	"illumos", "ios", "js", "linux", "netbsd", "openbsd", "plan9", "solaris", "wasip1",
	"windows", "zos"}

// BinaryEntry names the relay's native binary that a driver builds its
// relay's environment around, with a recipe of its own: binary:<os>/<arch>.
type BinaryEntry struct {
	// OS is Go's name for the binary's operating system.
	OS string
	// Arch is amd64, arm64 or Native.
	Arch string
}

// ParseBinaryEntry parses binary:<os>/<arch>, refusing an operating system
// that is not one of Go's names and an architecture other than amd64, arm64
// and native.
func ParseBinaryEntry(s string) (BinaryEntry, error) {
	rest, ok := strings.CutPrefix(s, binaryPrefix)
	if !ok {
		return BinaryEntry{}, fmt.Errorf("%q is not a binary entry, binary:<os>/<arch>", s)
	}
	goos, arch, ok := strings.Cut(rest, "/")
	switch {
	case !ok:
		return BinaryEntry{}, fmt.Errorf("%q is not a binary entry, binary:<os>/<arch>", s)
	case !slices.Contains(BinaryOSes, goos):
		return BinaryEntry{}, fmt.Errorf(
			"%q names the operating system %q, which is not one of Go's names",
			s,
			goos,
		)
	case !slices.Contains(BinaryArchs, arch):
		return BinaryEntry{}, fmt.Errorf(
			"%q names the architecture %q; a binary entry's is %s",
			s,
			arch,
			strings.Join(BinaryArchs, ", "),
		)
	}
	return BinaryEntry{OS: goos, Arch: arch}, nil
}

// String is the entry as it is written, binary:<os>/<arch>.
func (e BinaryEntry) String() string { return binaryPrefix + e.OS + "/" + e.Arch }

// Resolve is the entry with Native replaced by arch, the architecture of the
// machine whose processor executes the relay binary. A concrete
// architecture is kept: it names that binary whatever the host.
func (e BinaryEntry) Resolve(arch string) BinaryEntry {
	if e.Arch == Native {
		e.Arch = arch
	}
	return e
}

// Entry is one entry of a preference list or of a driver's compatible
// entries: a shape, or a binary entry.
type Entry struct {
	// Text is the entry as it was written.
	Text string
	// Shape is set for a shape, and Binary for a binary entry.
	Shape  Shape
	Binary *BinaryEntry
}

// ParseEntry parses an entry, a shape's name or a binary entry.
func ParseEntry(s string) (Entry, error) {
	if strings.HasPrefix(s, binaryPrefix) {
		b, err := ParseBinaryEntry(s)
		if err != nil {
			return Entry{}, err
		}
		return Entry{Text: s, Binary: &b}, nil
	}
	sh, err := ParseShape(s)
	if err != nil {
		return Entry{}, fmt.Errorf(
			"%q is neither a shape's name, <name>/v<N>, "+
				"nor a binary entry, binary:<os>/<arch>",
			s,
		)
	}
	return Entry{Text: s, Shape: sh}, nil
}

// CheckCompatible checks a driver's compatible entries, as it declares them
// in describe.capabilities.relay_shapes: each a shape or a binary entry, and
// none given twice (DRV-71).
func CheckCompatible(entries []string) error {
	for i, e := range entries {
		if _, err := ParseEntry(e); err != nil {
			return err
		}
		if slices.Contains(entries[:i], e) {
			return fmt.Errorf("%q is given twice", e)
		}
	}
	return nil
}

// CheckPreference checks a preference list, relay_shapes, against the
// driver's compatible entries: an entry is accepted only if it is literally
// one of them, so that native and a concrete architecture never match each
// other, and none may be given twice (DRV-C13). The error names the entry
// and the compatible entries; the caller names the file and the key.
func CheckPreference(list, compatible []string) error {
	for i, e := range list {
		if !slices.Contains(compatible, e) {
			return fmt.Errorf(
				"%q is not one of the driver's compatible entries (%s)",
				e,
				describeList(compatible),
			)
		}
		if slices.Contains(list[:i], e) {
			return fmt.Errorf("%q is given twice", e)
		}
	}
	return nil
}

// describeList is a list for a message, or "none" for an empty one.
func describeList(l []string) string {
	if len(l) == 0 {
		return "none"
	}
	return strings.Join(l, ", ")
}
