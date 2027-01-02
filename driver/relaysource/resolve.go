package relaysource

import (
	"fmt"
	"strings"

	"github.com/buildwarden/buildwarden/driver"
)

// Preference is a driver's preference list, relay_shapes, and where it was
// set, such as "in /etc/warden.toml" or "by the driver's default", which a
// refusal names.
type Preference struct {
	Entries []string
	Where   string
}

// Resolve resolves the relay a build runs from the release rel: it tries
// the entries of p in order and uses the first one available in rel, a
// shape that rel carries for an environment of the architecture arch, or a
// binary entry whose binary rel carries for its operating system and its
// architecture, native resolved to arch, the architecture of the machine
// whose processor executes the relay binary. It then applies the check c to
// that entry's files, before anything is used.
//
// There is no fallback (GLOBAL-10): an entry is never tried after an
// earlier one was found, so a check that fails is the build's error and no
// later entry is consulted; and when no entry is available, the result is a
// FixableError naming the list, where it was set and the source. Each entry
// must be literally one of the driver's compatible entries (DRV-C13); the
// driver has refused any other when it read its configuration, and Resolve
// refuses it again rather than guess.
//
// The relay's Files have each file's Stated digest, information, and the
// Want a configured check set; Verify hashes them.
func Resolve(
	p Preference,
	compatible []string,
	arch string,
	rel Release,
	c Check,
) (*Relay, error) {
	if err := CheckPreference(p.Entries, compatible); err != nil {
		return nil, driver.Fixable(
			"list only the driver's compatible entries in relay_shapes",
			"relay_shapes %s: %v",
			p.Where,
			err,
		)
	}
	for _, text := range p.Entries {
		e, err := ParseEntry(text)
		if err != nil {
			return nil, driver.Fixable(
				"list only the driver's compatible entries in relay_shapes",
				"relay_shapes %s: %v",
				p.Where,
				err,
			)
		}
		r := &Relay{Entry: text, Origin: rel.Source()}
		switch {
		case e.Binary != nil:
			b := e.Binary.Resolve(arch)
			f, ok := rel.Binary(b.OS, b.Arch)
			if !ok {
				continue
			}
			r.Files = map[RelayRole]RelayFile{RelayBinary: f}
		default:
			sh, ok := rel.Shape(e.Shape, arch)
			if !ok {
				continue
			}
			r.Shape = e.Shape
			r.Files, r.Image = sh.Files, sh.Image
		}
		if err := c.Apply(rel, r); err != nil {
			return nil, err
		}
		return r, nil
	}
	return nil, driver.Fixable(
		"list an entry the release carries in relay_shapes, or set relay_source "+
			"to a release that carries one of them",
		"no entry of relay_shapes %s is available in the release from %s (the relay's "+
			"architecture is %s), and nothing else is tried",
		p,
		rel.Source(),
		arch,
	)
}

// String is the preference list as a message names it.
func (p Preference) String() string {
	return fmt.Sprintf("[%s] %s", strings.Join(p.Entries, ", "), p.Where)
}
