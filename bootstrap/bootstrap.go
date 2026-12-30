// Package bootstrap is the declarative configuration a build environment's
// executor fetches from the relay at GET /bootstrap (BOOT-05). It carries
// policy only: no paths, file contents, commands or environment variables.
// Everything the executor installs is derived from this config and the
// relay's CA by warden-io itself. See docs/development/bootstrap.md.
package bootstrap

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Version is the config format version this package reads and writes.
const Version = 1

// Trust modes for the guest's system trust store.
const (
	// TrustAppend adds the warden CA to the system's existing roots.
	TrustAppend = "append"
	// TrustExclusive puts the warden CA in the place of the system's own
	// roots. Every TLS connection from the guest goes through the relay's
	// MITM, so no other root can validate a real connection. On Red Hat style
	// systems a build may add a root of its own beside it.
	TrustExclusive = "exclusive"
)

// Config is the bootstrap document. The zero value is the empty config: append
// trust, which is also what an executor uses against a relay that predates
// the endpoint.
type Config struct {
	Version int   `json:"version"`
	Trust   Trust `json:"trust"`
}

// Trust is the system trust policy.
type Trust struct {
	Mode string `json:"mode,omitempty"`
}

// ForGuest returns the default config for a guest OS family ("linux",
// "windows", "darwin"; empty means linux). Linux guests get exclusive trust;
// the others append until their trust stores get the same treatment.
func ForGuest(guestOS string) Config {
	mode := TrustExclusive
	switch strings.ToLower(guestOS) {
	case "windows", "darwin", "macos":
		mode = TrustAppend
	}
	return Config{Version: Version, Trust: Trust{Mode: mode}}
}

// TrustMode returns the effective trust mode (append when unset).
func (c Config) TrustMode() string {
	if c.Trust.Mode == "" {
		return TrustAppend
	}
	return c.Trust.Mode
}

// Marshal encodes the config as JSON.
func (c Config) Marshal() []byte {
	data, _ := json.Marshal(c) //nolint:errchkjson // plain struct, cannot fail
	return data
}

// Parse decodes and validates a config strictly (bootstrap-config BOOTCFG-10,
// -12, -13): what is not exactly a config of this version is an error, so an
// executor never guesses at a newer one. A body of JSON white space, or none,
// is the empty config.
//
// It reads the members itself: encoding/json matches names without regard to
// case, merges a member given twice, and stops at the object's end.
func Parse(data []byte) (Config, error) {
	if len(bytes.Trim(data, jsonSpace)) == 0 {
		return Config{}, nil
	}
	top, err := members("the config", data, "version", "trust")
	if err != nil {
		return Config{}, err
	}
	v, ok := top["version"]
	if !ok {
		return Config{}, errors.New(`"version" is missing`)
	}
	// The token itself: 1.0 and 1e0 are not how a producer writes it.
	if string(v) != strconv.Itoa(Version) {
		return Config{}, fmt.Errorf(
			`"version" is %s, and this executor reads version %d`, v, Version)
	}
	c := Config{Version: Version}
	trust, ok := top["trust"]
	if !ok || string(trust) == "null" {
		return c, nil
	}
	in, err := members(`"trust"`, trust, "mode")
	if err != nil {
		return Config{}, err
	}
	mode, ok := in["mode"]
	if !ok || string(mode) == "null" {
		return c, nil
	}
	if err := json.Unmarshal(mode, &c.Trust.Mode); err != nil {
		return Config{}, fmt.Errorf(`"mode" of "trust" is %s, not a string`, mode)
	}
	switch c.Trust.Mode {
	case "", TrustAppend, TrustExclusive:
		return c, nil
	}
	return Config{}, fmt.Errorf(`"mode" of "trust" is %q, not %q or %q`,
		c.Trust.Mode, TrustAppend, TrustExclusive)
}

// jsonSpace is JSON's white space, which is less than Unicode's.
const jsonSpace = " \t\r\n"

// members are the members of the one JSON object that data is, by name: each
// of the known names at most once, and no other. What is what the object is
// called in an error.
func members(what string, data []byte, known ...string) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("%s is not a JSON object: %w", what, err)
	}
	if tok != json.Delim('{') {
		return nil, fmt.Errorf("%s is not a JSON object", what)
	}
	out := map[string]json.RawMessage{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", what, err)
		}
		name, _ := tok.(string) // the decoder takes nothing else as a name
		if !slices.Contains(known, name) {
			return nil, fmt.Errorf("%s has the unknown member %q", what, name)
		}
		if _, ok := out[name]; ok {
			return nil, fmt.Errorf("%s has the member %q twice", what, name)
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, fmt.Errorf("%s: the member %q: %w", what, name, err)
		}
		out[name] = v
	}
	if _, err := dec.Token(); err != nil { // the closing brace
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	if rest := data[dec.InputOffset():]; len(bytes.Trim(rest, jsonSpace)) > 0 {
		return nil, fmt.Errorf("%s is followed by more data", what)
	}
	return out, nil
}
