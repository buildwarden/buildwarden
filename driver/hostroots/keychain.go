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
	args   []string
	stderr string
	err    error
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
	b.addPEM(system, "macOS's system roots", func(c *x509.Certificate) string {
		if trustFor(c, user, admin) == trustDenied {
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
	for i, der := range pemCertificates(own) {
		id := thumbprint(der)
		if user[id] == nil && admin[id] == nil {
			continue // no root of the host's: a client certificate, say
		}
		name := fmt.Sprintf("certificate %d there", i+1)
		b.add(der, "the keychain's own certificates", name,
			func(c *x509.Certificate) string {
				if trustFor(c, user, admin) != trustGiven {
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

// trustFor is what the user's and the administrator's settings say of c for
// TLS. A denial in either stands; else the user's settings take the place of
// the administrator's, as they do in macOS.
func trustFor(c *x509.Certificate, user, admin trustSettings) trust {
	id := thumbprint(c.Raw)
	selfIssued := bytes.Equal(c.RawIssuer, c.RawSubject)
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

// constraintTrust reads one usage constraint. One to a host, an application
// or a key use cannot be told to a relay, so trust given under it is not
// trust; a denial under it is still a denial.
func constraintTrust(c map[string]any, selfIssued bool) trust {
	policy, limited := c["kSecTrustSettingsPolicy"]
	oid, readable := policy.([]byte)
	if limited && readable && !bytes.Equal(oid, sslPolicy) {
		return trustUnset
	}
	result := int64(resultTrustRoot)
	if v, ok := c["kSecTrustSettingsResult"]; ok {
		result, _ = v.(int64)
	}
	if result == resultDeny {
		return trustDenied
	}
	if limited && !readable {
		return trustUnset
	}
	for _, narrower := range []string{"kSecTrustSettingsPolicyString",
		"kSecTrustSettingsApplication", "kSecTrustSettingsKeyUsage"} {
		if _, ok := c[narrower]; ok {
			return trustUnset
		}
	}
	if result == resultTrustAsRoot || result == resultTrustRoot && selfIssued {
		return trustGiven
	}
	return trustUnset
}

// noTrustSettings is the call security names when a domain's settings cannot
// be exported, which is how it reports that there are none. The words after
// it follow the user's language, so they are not read.
const noTrustSettings = "SecTrustSettingsCreateExternalRepresentation"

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
		var te *toolError
		if errors.As(err, &te) && strings.Contains(te.stderr, noTrustSettings) {
			return nil, nil
		}
		return nil, err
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
		entry, ok := v.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("the entry of %s is not a dictionary", id)
		}
		constraints := []map[string]any{}
		if raw, ok := entry["trustSettings"]; ok {
			items, ok := raw.([]any)
			if !ok {
				return nil, fmt.Errorf("the settings of %s are not an array", id)
			}
			for _, it := range items {
				c, ok := it.(map[string]any)
				if !ok {
					return nil, fmt.Errorf(
						"a setting of %s is not a dictionary", id)
				}
				constraints = append(constraints, c)
			}
		}
		s[strings.ToUpper(id)] = constraints
	}
	return s, nil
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
				m[key] = v
			default:
				items = append(items, v)
			}
		}
	}
}
