package relaysource

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/buildwarden/buildwarden/driver"
)

// The named checks of seam 8, as relay_verify names them.
const (
	// CheckNone checks nothing: the default of an unset relay_verify, so
	// that nothing is verified unless the operator asks (GLOBAL-12).
	CheckNone = "none"
	// CheckManifest checks each file used against the digest the source's
	// own manifest states for it.
	CheckManifest = "manifest"
	// CheckSHA256 checks the source's manifest, or its single binary,
	// against a digest the operator supplies, and then each file used as
	// CheckManifest does.
	CheckSHA256 = "sha256"
)

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Check is the check relay_verify configures.
type Check struct {
	// Kind is CheckNone, CheckManifest or CheckSHA256.
	Kind string
	// Digest is the operator's digest for CheckSHA256: 64 lowercase
	// hexadecimal digits.
	Digest string
	// Asked is the configuration that set it, such as "relay_verify =
	// manifest in /etc/warden.toml", which a failure names; empty for the
	// default.
	Asked string
}

// ParseCheck parses a relay_verify value that was set: none, manifest, or
// sha256: followed by 64 lowercase hexadecimal digits. where is where the
// value was set, such as "in /etc/warden.toml", for Asked and for a
// refusal, which is a FixableError (DRV-C14). The empty value is no check
// and is refused like any other (GLOBAL-10): the default, CheckNone, is an
// unset key's, which is not parsed. A driver that offers further checks of
// its own parses them before it calls this.
func ParseCheck(value, where string) (Check, error) {
	asked := fmt.Sprintf("relay_verify = %s %s", value, where)
	digest, isSHA256 := strings.CutPrefix(value, CheckSHA256+":")
	switch {
	case value == CheckNone:
		return Check{Kind: CheckNone}, nil
	case value == CheckManifest:
		return Check{Kind: CheckManifest, Asked: asked}, nil
	case isSHA256 && sha256Hex.MatchString(digest):
		return Check{Kind: CheckSHA256, Digest: digest, Asked: asked}, nil
	}
	return Check{}, driver.Fixable(
		"set relay_verify to none, manifest or sha256:<64 lowercase hex digits>, "+
			"or remove it to check nothing",
		"relay_verify %q %s is not a check: it is none, manifest, or sha256: followed by "+
			"64 lowercase hexadecimal digits",
		value,
		where,
	)
}

// Apply sets what the check expects of the files of r, the relay resolved
// from the release rel, and checks what it checks of the release itself
// before anything of it is used. CheckNone sets nothing. CheckManifest sets
// each file's Want from the digest the release states for it, and is
// refused for a single-binary source, which has no manifest. CheckSHA256
// compares the operator's digest with the release's manifest's, or its
// single binary's, and then works as CheckManifest, the single binary's Want
// being the operator's digest. Every refusal is a FixableError that names the
// file, the source and the configuration. The files themselves are hashed
// by r.Verify.
func (c Check) Apply(rel Release, r *Relay) error {
	if err := c.checkRelease(rel); err != nil {
		return err
	}
	return c.want(rel, r)
}

// checkRelease checks what the check asks of the release itself, as far as
// it can be before the manifest is parsed.
func (c Check) checkRelease(rel Release) error {
	if c.Kind == CheckNone || c.Kind == "" {
		return nil
	}
	what := "manifest"
	if rel.SingleBinary() {
		what = "binary"
	}
	if c.Kind == CheckManifest && rel.SingleBinary() {
		return driver.Fixable(
			"set relay_verify to sha256:<the binary's digest>, or to none",
			"%s asks for the files to be checked against the source's manifest, "+
				"and the source %s is a single binary, which has no manifest to "+
				"check against",
			c.Asked,
			rel.Source(),
		)
	}
	if c.Kind == CheckSHA256 {
		got, err := rel.Digest()
		if err != nil {
			return fmt.Errorf(
				"the digest of the relay's %s from %s, which %s asks for: %w",
				what,
				rel.Source(),
				c.Asked,
				err,
			)
		}
		if got != c.Digest {
			return driver.Fixable(
				"check the source, or change the digest relay_verify names",
				"the relay's %s from %s has SHA-256 %s, "+
					"not the %s that %s expects",
				what,
				rel.Source(),
				got,
				c.Digest,
				c.Asked,
			)
		}
	}
	return nil
}

// want sets what the check expects of each file of r.
func (c Check) want(rel Release, r *Relay) error {
	if c.Kind == CheckNone || c.Kind == "" {
		return nil
	}
	r.CheckedBy = c.Asked
	if rel.SingleBinary() {
		for _, role := range sortedRoles(r.Files) {
			f := r.Files[role]
			f.Want = c.Digest
			r.Files[role] = f
		}
		return nil
	}
	if r.Image != "" {
		return driver.Fixable(
			"list another entry in relay_shapes, or change relay_verify",
			"%s asks for the relay's files to be checked, and the shape %s of %s "+
				"is an image, for which the manifest states no digest",
			c.Asked, r.Shape, rel.Source())
	}
	for _, role := range sortedRoles(r.Files) {
		f := r.Files[role]
		if f.Stated == "" {
			return driver.Fixable(
				"check the source's manifest, or change relay_verify",
				"%s asks for the relay's %s %s to be checked against the "+
					"manifest of %s, which states no digest for it",
				c.Asked,
				role,
				f.label(),
				rel.Source(),
			)
		}
		f.Want = f.Stated
		r.Files[role] = f
	}
	return nil
}
