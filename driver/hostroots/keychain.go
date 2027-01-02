package hostroots

import (
	"bytes"
	"crypto/sha1"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// systemRoots is the keychain that holds the roots macOS ships.
const systemRoots = "/System/Library/Keychains/SystemRootCertificates.keychain"

// securityTool runs /usr/bin/security with args and returns its output; a
// run that fails is a *toolError.
type securityTool func(args ...string) ([]byte, error)

type toolError struct {
	args           []string
	stdout, stderr string
	err            error
}

func (e *toolError) Error() string {
	return fmt.Sprintf("security %s: %v: %s", e.args[0], e.err, strings.TrimSpace(e.stderr))
}

func (e *toolError) Unwrap() error { return e.err }

// readKeychains reads a Mac's CA certificates: the system's roots, less those
// whose trust the user or the administrator removed, and the certificates of
// their own that their trust settings allow for TLS.
func readKeychains(run securityTool, now time.Time) (*Roots, error) {
	user, err := readTrustSettings(run)
	if err != nil {
		return nil, err
	}
	admin, err := readTrustSettings(run, "-d")
	if err != nil {
		return nil, err
	}
	b := newBuilder(now)
	system, err := run("find-certificate", "-a", "-p", systemRoots)
	if err != nil {
		return nil, err
	}
	b.addPEM(system, "macOS's system roots", func(der []byte, c *x509.Certificate) string {
		if trustFor(der, c, user, admin) == trustDenied {
			return "its trust was removed in the keychain"
		}
		return ""
	})
	if len(user)+len(admin) == 0 {
		return &b.Roots, nil
	}
	own, err := run("find-certificate", "-a", "-p") // the keychain search list
	if err != nil {
		return nil, err
	}
	ders, _ := pemCertificates(own) // of security's making, which writes whole blocks
	for i, der := range ders {
		id := thumbprint(der)
		if user[id] == nil && admin[id] == nil {
			continue // no root of the host's: a client certificate, say
		}
		name := fmt.Sprintf("certificate %d there", i+1)
		b.add(der, "the keychain's own certificates", name,
			func(der []byte, c *x509.Certificate) string {
				if trustFor(der, c, user, admin) != trustGiven {
					return "its trust settings do not allow it for TLS " +
						"without a condition"
				}
				return ""
			})
	}
	return &b.Roots, nil
}

func thumbprint(der []byte) string {
	sum := sha1.Sum(der)
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

// trust is what a certificate's trust settings say of it for TLS.
type trust int

const (
	trustUnset trust = iota
	trustGiven
	trustDenied
)

// trustSettings are one domain's settings: for each certificate, by its SHA-1
// thumbprint, its usage constraints, as Apple's SecTrustSettings.h describes
// them.
type trustSettings map[string][]map[string]any

// trustFor is what the user's and the administrator's settings say of a
// certificate for TLS; c is nil for one that Go does not read, which is taken as
// self-issued, so that only a setting leaves it out for its trust. A denial in
// either stands; else the user's settings take the place of the
// administrator's, as they do in macOS.
func trustFor(der []byte, c *x509.Certificate, user, admin trustSettings) trust {
	id := thumbprint(der)
	selfIssued := c == nil || bytes.Equal(c.RawIssuer, c.RawSubject)
	u, a := tlsTrust(user, id, selfIssued), tlsTrust(admin, id, selfIssued)
	switch {
	case u == trustDenied || a == trustDenied:
		return trustDenied
	case user[id] != nil:
		return u
	}
	return a
}

// The results of a usage constraint (SecTrustSettingsResult).
const (
	resultTrustRoot   = 1 // also what an absent result means; a self-issued root only
	resultTrustAsRoot = 2
	resultDeny        = 3
)

// The members of a usage constraint that hold its policy and its result.
const (
	policyKey = "kSecTrustSettingsPolicy"
	resultKey = "kSecTrustSettingsResult"
)

// sslPolicy is kSecPolicyAppleSSL, 1.2.840.113635.100.1.3, as the settings
// hold it: the identifier's bytes without a DER header.
var sslPolicy = []byte{0x2a, 0x86, 0x48, 0x86, 0xf7, 0x63, 0x64, 0x01, 0x03}

// tlsTrust reads the settings of the certificate id: a denial in any of its
// constraints stands.
func tlsTrust(s trustSettings, id string, selfIssued bool) trust {
	constraints, ok := s[id]
	if !ok {
		return trustUnset
	}
	if len(constraints) == 0 { // "always trust this certificate"
		constraints = []map[string]any{{}}
	}
	got := trustUnset
	for _, c := range constraints {
		switch constraintTrust(c, selfIssued) {
		case trustDenied:
			return trustDenied
		case trustGiven:
			got = trustGiven
		}
	}
	return got
}

// sslServer is the name the settings give sslPolicy for TLS's servers. Its
// clients have the same identifier and another name, sslClient.
const sslServer = "sslServer"

// constraintTrust reads one usage constraint. One to a host, an application
// or a key use cannot be told to a relay, so trust given under it is not
// trust; neither is trust for TLS's clients, or under anything not known
// here. A denial under any of them is still a denial.
func constraintTrust(c map[string]any, selfIssued bool) trust {
	policy, limited := c[policyKey]
	oid, readable := policy.([]byte)
	if limited && readable && !bytes.Equal(oid, sslPolicy) {
		return trustUnset
	}
	result := int64(resultTrustRoot)
	if v, ok := c[resultKey]; ok {
		result, _ = v.(int64) // parseTrustSettings has seen that it is one
	}
	if result == resultDeny {
		return trustDenied
	}
	if limited && !readable {
		return trustUnset
	}
	if narrowed(c) {
		return trustUnset
	}
	if result == resultTrustAsRoot || result == resultTrustRoot && selfIssued {
		return trustGiven
	}
	return trustUnset
}

// narrowed reports whether a usage constraint for TLS has a condition that a
// relay cannot be told: another use than a server's, a host, an application,
// a key use, or a member that is not known here.
func narrowed(c map[string]any) bool {
	for key, value := range c {
		switch key {
		case policyKey, resultKey:
		case "kSecTrustSettingsAllowedError": // an error to pass over: no limit
		case "kSecTrustSettingsPolicyName":
			if value != sslServer {
				return true
			}
		default: // kSecTrustSettingsPolicyString, ...Application, ...KeyUsage
			return true
		}
	}
	return false
}

// security reports a domain that has no trust settings as an empty list or as
// an export that failed: exportCall, then the message of the status errNoTrustSettings
// (errSecNoTrustSettings). An export can also fail for another reason, with
// another message, and that stops the build. A damaged record is not always
// such a failure: macOS 26 gives an empty list for one that holds junk and
// errNoTrustSettings for an empty file. Both read as no settings here. The
// export is macOS's own reading of the record, so no more is known of it.
const (
	exportCall         = "SecTrustSettingsCreateExternalRepresentation"
	errNoTrustSettings = "-25263"
)

// hasNone reports whether err, a failed export, says that the domain has no
// trust settings. The message is in the user's language, so security is asked
// for its own words for that status.
func hasNone(run securityTool, err error) (bool, error) {
	var te *toolError
	if !errors.As(err, &te) {
		return false, nil
	}
	said, ok := strings.CutPrefix(strings.TrimSpace(te.stderr), exportCall+": ")
	if !ok {
		return false, nil
	}
	message, err := noSettingsMessage(run)
	return err == nil && said == message, err
}

// noSettingsMessage is the message of errNoTrustSettings. security error
// prints "Error: 0xFFFF9D51 -25263 No Trust Settings were found." and, though
// it did what was asked, exits with 1.
func noSettingsMessage(run securityTool) (string, error) {
	out, err := run("error", errNoTrustSettings)
	text := string(out)
	var te *toolError
	switch {
	case errors.As(err, &te):
		text = te.stdout
	case err != nil:
		return "", err
	}
	_, message, ok := strings.Cut(strings.TrimSpace(text), " "+errNoTrustSettings+" ")
	if ok && message != "" {
		return message, nil
	}
	return "", fmt.Errorf("security error %s gives no message for that status: %q",
		errNoTrustSettings, text)
}

// readTrustSettings exports one domain's trust settings: the user's, or the
// administrator's with -d.
func readTrustSettings(run securityTool, domain ...string) (trustSettings, error) {
	dir, err := os.MkdirTemp("", "warden-trust-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "settings.plist")
	args := append([]string{"trust-settings-export"}, domain...)
	if _, err := run(append(args, file)...); err != nil {
		if none, herr := hasNone(run, err); herr != nil || none {
			return nil, herr
		}
		return nil, fmt.Errorf("the keychain's trust settings: %w", err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	s, err := parseTrustSettings(data)
	if err != nil {
		return nil, fmt.Errorf("the keychain's trust settings: %w", err)
	}
	return s, nil
}

func parseTrustSettings(data []byte) (trustSettings, error) {
	v, err := parsePlist(data)
	if err != nil {
		return nil, err
	}
	top, _ := v.(map[string]any)
	list, ok := top["trustList"].(map[string]any)
	if !ok {
		return nil, errors.New("they hold no trustList")
	}
	s := trustSettings{}
	for id, v := range list {
		// Such as the settings of every root that has none of its own, which
		// cannot be passed over: they may take trust away.
		if sum, err := hex.DecodeString(id); err != nil || len(sum) != sha1.Size {
			return nil, fmt.Errorf(
				"they have an entry %q, which names no certificate", id)
		}
		entry, ok := v.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("the entry of %s is not a dictionary", id)
		}
		constraints, err := parseConstraints(entry)
		if err != nil {
			return nil, fmt.Errorf("the settings of %s: %w", id, err)
		}
		key := strings.ToUpper(id)
		if _, twice := s[key]; twice {
			return nil, fmt.Errorf("they have two entries for %s", id)
		}
		s[key] = constraints
	}
	return s, nil
}

// parseConstraints is a certificate's usage constraints; none, and not nil,
// where its entry has none.
func parseConstraints(entry map[string]any) ([]map[string]any, error) {
	constraints := []map[string]any{}
	raw, ok := entry["trustSettings"]
	if !ok {
		return constraints, nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, errors.New("they are not an array")
	}
	for _, it := range items {
		c, ok := it.(map[string]any)
		if !ok {
			return nil, errors.New("one is not a dictionary")
		}
		if r, ok := c[resultKey]; ok {
			if _, ok := r.(int64); !ok {
				return nil, errors.New("a result is not a number")
			}
		}
		constraints = append(constraints, c)
	}
	return constraints, nil
}

// parsePlist reads an XML property list into Go values: map[string]any,
// []any, string, int64, bool and []byte; a date and a real stay strings.
func parsePlist(data []byte) (any, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := d.Token()
		if err != nil {
			return nil, fmt.Errorf("not a property list: %w", err)
		}
		if s, ok := tok.(xml.StartElement); ok && s.Name.Local != "plist" {
			return plistValue(d, s)
		}
	}
}

func plistValue(d *xml.Decoder, start xml.StartElement) (any, error) {
	switch start.Name.Local {
	case "dict", "array":
		return plistContainer(d, start.Name.Local == "dict")
	}
	var text string
	if err := d.DecodeElement(&text, &start); err != nil {
		return nil, err
	}
	switch start.Name.Local {
	case "true", "false":
		return start.Name.Local == "true", nil
	case "integer":
		var n int64
		_, err := fmt.Sscan(text, &n)
		return n, err
	case "data":
		return base64.StdEncoding.DecodeString(strings.Join(strings.Fields(text), ""))
	}
	return text, nil
}

// plistContainer reads up to the end of a dict or an array.
func plistContainer(d *xml.Decoder, dict bool) (any, error) {
	m, items, key := map[string]any{}, []any{}, ""
	for {
		tok, err := d.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			return nil, err
		}
		switch t := tok.(type) {
		case xml.EndElement:
			if dict {
				return m, nil
			}
			return items, nil
		case xml.StartElement:
			v, err := plistValue(d, t)
			switch {
			case err != nil:
				return nil, err
			case t.Name.Local == "key":
				key, _ = v.(string)
			case dict:
				if _, twice := m[key]; twice {
					return nil, fmt.Errorf("a dictionary has %q twice", key)
				}
				m[key] = v
			default:
				items = append(items, v)
			}
		}
	}
}
